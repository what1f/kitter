package jsrt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/MoeForge/moejs"
)

const (
	// DefaultMemoryLimit caps each pooled JS runtime at 64 MiB.
	DefaultMemoryLimit int64 = 64 << 20
	// DefaultTimeout bounds synchronous plugin evaluation and hook execution.
	DefaultTimeout = 2 * time.Second
)

// NativeBridge defines the host functions exposed solely through the virtual
// "kitter-native" module. No network or filesystem write primitives exist here.
type NativeBridge struct {
	XMLEscape  func(string) string
	Truncate   func(string, int) string
	ByteLength func(string) int
	Roots      func(declJSON, hostJSON []byte) ([]byte, error)
}

// Options configures an isolated moejs plugin engine.
type Options struct {
	PreludeSource string
	Native        NativeBridge
	MemoryLimit   int64
	Timeout       time.Duration
}

// Error is a structured JavaScript execution or compilation failure.
type Error struct {
	Message        string
	Stack          string
	TimedOut       bool
	MemoryExceeded bool
	Err            error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// FormatError converts a moejs error into a structured sandbox Error.
func FormatError(rt *moejs.Runtime, err error) *Error {
	if err == nil {
		return nil
	}
	var existing *Error
	if errors.As(err, &existing) {
		return existing
	}

	if errors.Is(err, moejs.ErrMemoryLimit) {
		var mle *moejs.MemoryLimitError
		stack := ""
		msg := "plugin exceeded memory limit"
		if errors.As(err, &mle) {
			stack = mle.Stack
			msg = fmt.Sprintf("plugin exceeded memory limit (%d / %d bytes)", mle.Allocated, mle.Limit)
		}
		return &Error{
			Message:        msg,
			Stack:          stack,
			MemoryExceeded: true,
			Err:            err,
		}
	}

	var interrupted *moejs.InterruptedError
	if errors.As(err, &interrupted) {
		if errors.Is(err, context.DeadlineExceeded) || interrupted.Value == context.DeadlineExceeded {
			return &Error{
				Message:  "plugin execution timed out",
				TimedOut: true,
				Err:      err,
			}
		}
		if errors.Is(err, context.Canceled) || interrupted.Value == context.Canceled {
			return &Error{
				Message:  "plugin execution canceled",
				TimedOut: true,
				Err:      err,
			}
		}
		return &Error{
			Message: fmt.Sprintf("plugin execution interrupted: %v", interrupted.Value),
			Err:     err,
		}
	}

	var exc *moejs.Exception
	if errors.As(err, &exc) {
		stack := ""
		if rt != nil {
			stack = rt.StackTrace(exc)
		}
		return &Error{
			Message: exc.Error(),
			Stack:   stack,
			Err:     err,
		}
	}

	return &Error{
		Message: err.Error(),
		Err:     err,
	}
}

func isTaintedError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, moejs.ErrMemoryLimit) {
		return true
	}
	var interrupted *moejs.InterruptedError
	if errors.As(err, &interrupted) {
		return true
	}
	var internal *moejs.InternalError
	return errors.As(err, &internal)
}

func buildNativeBridge(b NativeBridge) map[string]any {
	xmlEscape := b.XMLEscape
	if xmlEscape == nil {
		xmlEscape = func(s string) string { return s }
	}
	truncate := b.Truncate
	if truncate == nil {
		truncate = func(s string, _ int) string { return s }
	}
	byteLength := b.ByteLength
	if byteLength == nil {
		byteLength = func(s string) int { return len(s) }
	}
	roots := b.Roots
	if roots == nil {
		roots = func(_, _ []byte) ([]byte, error) { return []byte("[]"), nil }
	}

	return map[string]any{
		"xmlEscape": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			s, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			return moejs.String(xmlEscape(s.String())), nil
		}),
		"truncate": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			s, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			n, err := r.ToInt32(moejs.Arg(args, 1))
			if err != nil {
				return moejs.Undefined(), err
			}
			limit := int(n)
			if limit < 0 {
				limit = 0
			}
			return moejs.String(truncate(s.String(), limit)), nil
		}),
		"byteLength": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			s, err := r.ToString(moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			return r.FromGo(byteLength(s.String()))
		}),
		"roots": moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			declJSON, _, err := r.AppendJSON(nil, moejs.Arg(args, 0))
			if err != nil {
				return moejs.Undefined(), err
			}
			hostJSON, _, err := r.AppendJSON(nil, moejs.Arg(args, 1))
			if err != nil {
				return moejs.Undefined(), err
			}
			out, err := roots(declJSON, hostJSON)
			if err != nil {
				return moejs.Undefined(), err
			}
			return r.FromGo(json.RawMessage(out))
		}),
	}
}
