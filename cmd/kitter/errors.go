package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

// CLIErrorEnvelope is the stable machine-readable error payload emitted when --json is active.
type CLIErrorEnvelope struct {
	OK      bool                `json:"ok"`
	Code    domain.CLIErrorCode `json:"code"`
	Message string              `json:"message"`
	Details any                 `json:"details,omitempty"`
}

// ClassifyError maps a Go error into a structured CLIErrorEnvelope with stable error codes and details.
func ClassifyError(err error) CLIErrorEnvelope {
	if err == nil {
		return CLIErrorEnvelope{OK: true}
	}

	env := CLIErrorEnvelope{
		OK:      false,
		Code:    domain.CodeInternal,
		Message: err.Error(),
	}

	var targetErr *domain.TargetConflictError
	if errors.As(err, &targetErr) {
		env.Code = domain.CodeTargetConflict
		env.Details = map[string]any{
			"conflicts": targetErr.Conflicts,
		}
		return env
	}

	var localModErr *domain.LocalModConflictError
	if errors.As(err, &localModErr) {
		env.Code = domain.CodeLocalModified
		env.Details = map[string]any{
			"skill": localModErr.SkillName,
			"paths": localModErr.Paths,
		}
		return env
	}

	var fileConflictErr *domain.FileConflictError
	if errors.As(err, &fileConflictErr) {
		env.Code = domain.CodePresetConflict
		env.Details = map[string]any{
			"paths": fileConflictErr.Paths,
		}
		return env
	}

	switch {
	case errors.Is(err, domain.ErrTargetConflict):
		env.Code = domain.CodeTargetConflict
	case errors.Is(err, domain.ErrLocalModification):
		env.Code = domain.CodeLocalModified
	case errors.Is(err, domain.ErrPresetConflict):
		env.Code = domain.CodePresetConflict
	case errors.Is(err, domain.ErrSyncConflict):
		env.Code = domain.CodeSyncConflict
	case errors.Is(err, domain.ErrNotFound):
		env.Code = domain.CodeNotFound
	case errors.Is(err, domain.ErrAlreadyExists):
		env.Code = domain.CodeAlreadyExists
	case errors.Is(err, domain.ErrInvalidArgument):
		env.Code = domain.CodeInvalidArgument
	case errors.Is(err, domain.ErrInvalidPlugin), errors.Is(err, domain.ErrInvalidTheme):
		env.Code = domain.CodePluginError
	case errors.Is(err, domain.ErrCanceled), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		env.Code = domain.CodeCanceled
	}
	return env
}

// WriteCLIError formats err as a JSON envelope when jsonOut is true, or plain text otherwise.
func WriteCLIError(stderr io.Writer, jsonOut bool, err error) {
	if err == nil || stderr == nil {
		return
	}
	if jsonOut {
		enc := json.NewEncoder(stderr)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		_ = enc.Encode(ClassifyError(err))
		return
	}
	fmt.Fprintln(stderr, i18n.T("cli.error", "error", err.Error()))
}

// DryRunAction represents one planned filesystem or state change under --dry-run.
type DryRunAction struct {
	Op     string `json:"op"`
	Target string `json:"target"`
	Detail string `json:"detail,omitempty"`
}

// DryRunEnvelope is the machine-readable output contract for --dry-run --json commands.
type DryRunEnvelope struct {
	OK      bool           `json:"ok"`
	DryRun  bool           `json:"dry_run"`
	Command string         `json:"command"`
	Actions []DryRunAction `json:"actions"`
}

// WriteDryRun outputs a planned dry-run summary in JSON or concise human-readable form.
func WriteDryRun(w io.Writer, jsonOut bool, command string, actions []DryRunAction) error {
	if actions == nil {
		actions = []DryRunAction{}
	}
	if jsonOut {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(DryRunEnvelope{
			OK:      true,
			DryRun:  true,
			Command: command,
			Actions: actions,
		})
	}
	for _, act := range actions {
		if act.Detail != "" {
			fmt.Fprintf(w, "[dry-run] %s %s (%s)\n", act.Op, act.Target, act.Detail)
		} else {
			fmt.Fprintf(w, "[dry-run] %s %s\n", act.Op, act.Target)
		}
	}
	return nil
}
