package jsrt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/what1f/kitter/internal/domain"
)

const (
	// DefaultCapabilityMemoryLimit caps capability plugin runtimes at 128 MiB.
	DefaultCapabilityMemoryLimit int64 = 128 << 20
	// DefaultCapabilityTimeout bounds I/O-capable plugin actions.
	DefaultCapabilityTimeout = 2 * time.Minute

	// VirtualModuleCap is the virtual module exposing controlled host capabilities.
	VirtualModuleCap = "kitter-cap"
	virtualCapEntry  = "__kitter_cap_entry__"
	capGlobalKey     = "__kitter_cap"
)

const capModuleSource = `
const c = globalThis.__kitter_cap;
delete globalThis.__kitter_cap;
export const __cap = c;
export const httpFetch = c.httpFetch;
export const gitRun = c.gitRun;
export const execRun = c.execRun;
export const execFind = c.execFind;
export const extractZip = c.extractZip;
export const createZip = c.createZip;
export const fsReadText = c.fsReadText;
export const fsWriteText = c.fsWriteText;
export const fsListDir = c.fsListDir;
export const fsExists = c.fsExists;
export const fsCopyDir = c.fsCopyDir;
export const fsHashDir = c.fsHashDir;
export const fsStat = c.fsStat;
export const fsMkdir = c.fsMkdir;
export const fsRemove = c.fsRemove;
export const secretGet = c.secretGet;
export const secretSet = c.secretSet;
export const secretDelete = c.secretDelete;
export const deviceFlowStart = c.deviceFlowStart;
export const deviceFlowPoll = c.deviceFlowPoll;
export const scanUnmanaged = c.scanUnmanaged;
`

// CapabilityBridge configures the scoped I/O permissions for one plugin invocation.
type CapabilityBridge struct {
	PluginID        string
	StagingDir      string
	WriteRoots      []string
	ReadRoots       []string
	MaxHTTPBytes    int64
	MaxArchiveBytes int64
	RequireHTTPS    bool
	ProxyURL        string
	AllowIO         bool
	HostInfo        map[string]any
	ScanUnmanaged   func(ctx context.Context) ([]byte, error)
}

// CapabilityOptions configures a CapabilityEngine for Source or Sync plugins.
type CapabilityOptions struct {
	PreludeModule string // e.g. "kitter-source" or "kitter-sync"
	PreludeSource string
	MemoryLimit   int64
	Timeout       time.Duration
}

type compiledCapPlugin struct {
	module       *moejs.Module
	describeHook moejs.Hook
	actionHook   moejs.Hook
}

// CapabilityEngine compiles, caches, and executes controlled-IO ES module plugins.
type CapabilityEngine struct {
	opts       CapabilityOptions
	capMod     *moejs.Module
	preludeMod *moejs.Module
	harnessMod *moejs.Module

	mu    sync.RWMutex
	cache map[string]*compiledCapPlugin
}

// NewCapabilityEngine creates a reusable moejs capability runtime engine.
func NewCapabilityEngine(opts CapabilityOptions) (*CapabilityEngine, error) {
	if strings.TrimSpace(opts.PreludeModule) == "" {
		return nil, fmt.Errorf("prelude module name is required: %w", domain.ErrInvalidArgument)
	}
	if opts.MemoryLimit <= 0 {
		opts.MemoryLimit = DefaultCapabilityMemoryLimit
	}
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultCapabilityTimeout
	}

	capMod, err := moejs.Compile(VirtualModuleCap, capModuleSource)
	if err != nil {
		return nil, fmt.Errorf("compile virtual module %q: %w", VirtualModuleCap, err)
	}
	preludeMod, err := moejs.Compile(opts.PreludeModule, opts.PreludeSource)
	if err != nil {
		return nil, fmt.Errorf("compile virtual module %q: %w", opts.PreludeModule, err)
	}
	harnessSrc := fmt.Sprintf(`
import def from %q;
import { __describe, __callAction } from %q;
export function __describeDefault() { return __describe(def); }
export function __invokeAction(action, args, hostInfo) { return __callAction(def, action, args, hostInfo); }
`, virtualCapEntry, opts.PreludeModule)
	harnessMod, err := moejs.Compile("__kitter_cap_harness__", harnessSrc)
	if err != nil {
		return nil, fmt.Errorf("compile capability harness: %w", err)
	}

	return &CapabilityEngine{
		opts:       opts,
		capMod:     capMod,
		preludeMod: preludeMod,
		harnessMod: harnessMod,
		cache:      make(map[string]*compiledCapPlugin),
	}, nil
}

// EvalCapabilityPlugin compiles and describes a capability plugin without enabling I/O.
func EvalCapabilityPlugin(ctx context.Context, opts CapabilityOptions, name, source string) ([]byte, error) {
	eng, err := NewCapabilityEngine(opts)
	if err != nil {
		return nil, err
	}
	return eng.EvalCapabilityPlugin(ctx, name, source)
}

// RunModuleAction compiles and runs one exported plugin action with a scoped CapabilityBridge.
func RunModuleAction(
	ctx context.Context,
	opts CapabilityOptions,
	name, source, action string,
	argsJSON [][]byte,
	bridge CapabilityBridge,
) ([]byte, error) {
	eng, err := NewCapabilityEngine(opts)
	if err != nil {
		return nil, err
	}
	return eng.RunModuleAction(ctx, name, source, action, argsJSON, bridge)
}

// EvalCapabilityPlugin describes the plugin default export with I/O disabled.
func (e *CapabilityEngine) EvalCapabilityPlugin(ctx context.Context, name, source string) ([]byte, error) {
	compiled, err := e.compile(ctx, name, source)
	if err != nil {
		return nil, err
	}
	runCtx, cancel := e.withTimeout(ctx, 5*time.Second)
	defer cancel()

	var out []byte
	rt := moejs.NewRuntime(moejs.Options{MemoryLimit: e.opts.MemoryLimit})
	runErr := rt.RunContext(runCtx, func(r *moejs.Runtime) error {
		if err := r.SetGlobal(capGlobalKey, buildCapBridge(runCtx, CapabilityBridge{AllowIO: false})); err != nil {
			return err
		}
		if err := r.Load(compiled.module); err != nil {
			return err
		}
		val, callErr := r.Call(compiled.describeHook)
		if callErr != nil {
			return callErr
		}
		if val.IsUndefined() {
			return errors.New("plugin default export is undefined")
		}
		encoded, encErr := r.AppendJSON(nil, val)
		if encErr != nil {
			return encErr
		}
		out = append([]byte(nil), encoded...)
		return nil
	})
	if runErr != nil {
		return nil, FormatError(rt, runErr)
	}
	return out, nil
}

// RunModuleAction invokes a named action on the plugin default export with scoped I/O capabilities.
func (e *CapabilityEngine) RunModuleAction(
	ctx context.Context,
	name, source, action string,
	argsJSON [][]byte,
	bridge CapabilityBridge,
) ([]byte, error) {
	compiled, err := e.compile(ctx, name, source)
	if err != nil {
		return nil, err
	}
	runCtx, cancel := e.withTimeout(ctx, e.opts.Timeout)
	defer cancel()

	var out []byte
	rt := moejs.NewRuntime(moejs.Options{MemoryLimit: e.opts.MemoryLimit})
	runErr := rt.RunContext(runCtx, func(r *moejs.Runtime) error {
		if err := r.SetGlobal(capGlobalKey, buildCapBridge(runCtx, bridge)); err != nil {
			return err
		}
		if err := r.Load(compiled.module); err != nil {
			return err
		}
		argsVal, err := parseArgsArray(r, argsJSON)
		if err != nil {
			return err
		}
		hostInfo := bridge.HostInfo
		if hostInfo == nil {
			hostInfo = map[string]any{}
		}
		hostVal, err := r.FromGo(hostInfo)
		if err != nil {
			return err
		}
		val, callErr := r.Call(compiled.actionHook, moejs.String(action), argsVal, hostVal)
		if callErr != nil {
			return callErr
		}
		if val.IsUndefined() {
			out = []byte("null")
			return nil
		}
		encoded, encErr := r.AppendJSON(nil, val)
		if encErr != nil {
			return encErr
		}
		out = append([]byte(nil), encoded...)
		return nil
	})
	if runErr != nil {
		return nil, FormatError(rt, runErr)
	}
	return out, nil
}

func (e *CapabilityEngine) compile(ctx context.Context, name, source string) (*compiledCapPlugin, error) {
	key := cacheKey(name, source)
	e.mu.RLock()
	if cached, ok := e.cache[key]; ok {
		e.mu.RUnlock()
		return cached, nil
	}
	e.mu.RUnlock()

	compileCtx, cancel := e.withTimeout(ctx, 5*time.Second)
	defer cancel()

	entryMod, err := moejs.CompileWith(name, source, moejs.CompileOptions{Context: compileCtx})
	if err != nil {
		return nil, FormatError(nil, err)
	}
	linked, err := moejs.Link(e.harnessMod, func(referrer moejs.Referrer, specifier string) (*moejs.Module, error) {
		switch specifier {
		case virtualCapEntry:
			if referrer == e.harnessMod {
				return entryMod, nil
			}
			return nil, fmt.Errorf("module import %q is not allowed", specifier)
		case e.opts.PreludeModule:
			return e.preludeMod, nil
		case VirtualModuleCap:
			return e.capMod, nil
		default:
			return nil, fmt.Errorf("module import %q is not allowed in plugin sandbox", specifier)
		}
	})
	if err != nil {
		return nil, FormatError(nil, err)
	}
	descHook, err := linked.Hook("__describeDefault")
	if err != nil {
		return nil, FormatError(nil, err)
	}
	actHook, err := linked.Hook("__invokeAction")
	if err != nil {
		return nil, FormatError(nil, err)
	}

	compiled := &compiledCapPlugin{module: linked, describeHook: descHook, actionHook: actHook}
	e.mu.Lock()
	e.cache[key] = compiled
	e.mu.Unlock()
	return compiled, nil
}

func (e *CapabilityEngine) withTimeout(ctx context.Context, fallback time.Duration) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, fallback)
}

func parseArgsArray(r *moejs.Runtime, argsJSON [][]byte) (moejs.Value, error) {
	raws := make([]json.RawMessage, len(argsJSON))
	for i, raw := range argsJSON {
		if len(raw) == 0 {
			raws[i] = json.RawMessage("null")
		} else {
			raws[i] = json.RawMessage(raw)
		}
	}
	data, err := json.Marshal(raws)
	if err != nil {
		return moejs.Undefined(), err
	}
	return r.ParseJSON(data)
}
