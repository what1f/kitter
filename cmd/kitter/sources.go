package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

func (a *appCtx) cmdSources(args []string) error {
	if len(args) == 0 {
		return a.cmdSourcesList(nil)
	}
	if strings.HasPrefix(args[0], "-") {
		if wantsHelp(args) {
			printSourcesHelp(a.stdout)
			return errHelpRequested
		}
		return a.cmdSourcesList(args)
	}

	action := args[0]
	rest := args[1:]
	switch action {
	case "list", "ls":
		return a.cmdSourcesList(rest)
	case "enable":
		return a.cmdSourcesSetEnabled(rest, true)
	case "disable":
		return a.cmdSourcesSetEnabled(rest, false)
	case "add":
		return a.cmdSourcesAdd(rest)
	case "remove", "rm":
		return a.cmdSourcesRemove(rest)
	case "reorder":
		return a.cmdSourcesReorder(rest)
	case "reload":
		return a.cmdSourcesReload(rest)
	default:
		return fmt.Errorf("unknown sources subcommand %q: %w", action, domain.ErrInvalidArgument)
	}
}

func printSourcesHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  kitter sources [list] [--json]
  kitter sources enable <id> [--json]
  kitter sources disable <id> [--json]
  kitter sources add <path-or-git-url> [--subpath <dir>] [--json]
  kitter sources remove <id> [--json]
  kitter sources reorder <id1> <id2>... [--json]
  kitter sources reload [--json]
`)
}

func (a *appCtx) cmdSourcesList(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		printSourcesHelp(a.stdout)
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s: %w", strings.Join(pos, " "), domain.ErrInvalidArgument)
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	sources := svc.ListSources()
	if sources == nil {
		sources = []domain.SourcePluginDescriptor{}
	}
	diags := svc.SourceDiagnostics()
	if diags == nil {
		diags = []domain.PluginDiagnostic{}
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"sources":     sources,
			"plugin_dir":  svc.SourcesDir(),
			"diagnostics": diags,
		})
	}
	if len(sources) == 0 {
		fmt.Fprintln(a.stdout, "No source plugins loaded.")
		return nil
	}
	for _, s := range sources {
		origin := "user"
		if s.Builtin {
			origin = "builtin"
		}
		state := "enabled"
		if !s.Enabled {
			state = "disabled"
		}
		fmt.Fprintf(a.stdout, "%-16s %-22s %-8s %-8s %s\n", s.ID, s.Name, s.InputKind, origin, state)
	}
	for _, d := range diags {
		fmt.Fprintf(a.stderr, "warning: %s\n", d.Message)
	}
	return nil
}

func (a *appCtx) cmdSourcesSetEnabled(args []string, enabled bool) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	verb := "enable"
	if !enabled {
		verb = "disable"
	}
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintf(a.stdout, "Usage: kitter sources %s <id> [--json]\n", verb)
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter sources %s <id>: %w", verb, domain.ErrInvalidArgument)
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	if err := svc.ToggleSource(a.ctx, pos[0], enabled); err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"id":      pos[0],
			"enabled": enabled,
		})
	}
	if enabled {
		fmt.Fprintf(a.stdout, "Enabled source plugin %s\n", pos[0])
	} else {
		fmt.Fprintf(a.stdout, "Disabled source plugin %s\n", pos[0])
	}
	return nil
}

func (a *appCtx) cmdSourcesAdd(args []string) error {
	var subpath string
	jsonOut := a.jsonOut
	p := newArgParser()
	p.stringFlag("subpath", "", &subpath)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter sources add <path-or-git-url> [--subpath <dir>] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter sources add <path-or-git-url> [--subpath <dir>]: %w", domain.ErrInvalidArgument)
	}

	svc, err := a.service()
	if err != nil {
		return err
	}

	var added []domain.SourcePluginDescriptor
	isGit, resolvedTarget := classifyPluginSourceTarget(pos[0], subpath)
	if isGit {
		added, err = svc.AddSourceFromGit(a.ctx, resolvedTarget, subpath)
	} else {
		var desc domain.SourcePluginDescriptor
		desc, err = svc.AddSourceFromLocal(a.ctx, resolvedTarget)
		if err == nil {
			added = []domain.SourcePluginDescriptor{desc}
		}
	}
	if err != nil {
		return err
	}
	if added == nil {
		added = []domain.SourcePluginDescriptor{}
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"added": added,
		})
	}
	ids := make([]string, 0, len(added))
	for _, d := range added {
		ids = append(ids, d.ID)
	}
	fmt.Fprintf(a.stdout, "Added %d source plugin(s): %s\n", len(added), strings.Join(ids, ", "))
	return nil
}

func (a *appCtx) cmdSourcesRemove(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter sources remove <id> [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter sources remove <id>: %w", domain.ErrInvalidArgument)
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	if err := svc.RemoveSource(a.ctx, pos[0]); err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"removed": pos[0],
		})
	}
	fmt.Fprintf(a.stdout, "Removed source plugin %s\n", pos[0])
	return nil
}

func (a *appCtx) cmdSourcesReorder(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter sources reorder <id1> <id2>... [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("usage: kitter sources reorder <id1> <id2>...: %w", domain.ErrInvalidArgument)
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	if err := svc.ReorderSources(a.ctx, pos); err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"order":   pos,
			"sources": svc.ListSources(),
		})
	}
	fmt.Fprintf(a.stdout, "Reordered source plugins: %s\n", strings.Join(pos, ", "))
	return nil
}

func (a *appCtx) cmdSourcesReload(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter sources reload [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s: %w", strings.Join(pos, " "), domain.ErrInvalidArgument)
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	if err := svc.ReloadSources(a.ctx); err != nil {
		return err
	}
	sources := svc.ListSources()
	diags := svc.SourceDiagnostics()
	if diags == nil {
		diags = []domain.PluginDiagnostic{}
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"reloaded":    true,
			"sources":     sources,
			"diagnostics": diags,
		})
	}
	fmt.Fprintf(a.stdout, "Reloaded %d source plugin(s)\n", len(sources))
	return nil
}

// classifyPluginSourceTarget determines whether raw refers to a Git repository URL or a local .js file.
func classifyPluginSourceTarget(raw, subpath string) (isGit bool, target string) {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	if strings.TrimSpace(subpath) != "" ||
		strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "ssh://") ||
		strings.HasPrefix(lower, "git://") ||
		strings.HasPrefix(lower, "file://") ||
		strings.HasPrefix(lower, "git@") ||
		strings.HasSuffix(lower, ".git") {
		return true, trimmed
	}

	expanded := trimmed
	if p, err := expandTilde(trimmed); err == nil {
		expanded = p
	}
	if info, err := os.Stat(expanded); err == nil {
		if info.IsDir() {
			if _, gitErr := os.Stat(filepath.Join(expanded, ".git")); gitErr == nil {
				return true, expanded
			}
		}
		return false, expanded
	}
	if parts := strings.Split(trimmed, "/"); len(parts) == 2 &&
		parts[0] != "" && parts[1] != "" &&
		!strings.HasPrefix(trimmed, ".") && !strings.HasPrefix(trimmed, "~") &&
		!strings.HasSuffix(lower, ".js") {
		return true, "https://github.com/" + trimmed
	}
	return false, expanded
}
