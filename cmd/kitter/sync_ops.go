package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

func (a *appCtx) cmdSyncPlugins(args []string) error {
	_, jsonOut, err := a.parseSyncJSON(args, "kitter sync plugins [--json]", 0, 0)
	if err != nil {
		return err
	}
	svc, err := a.service()
	if err != nil {
		return err
	}
	plugins := svc.ListSyncPlugins()
	if plugins == nil {
		plugins = []domain.SyncPluginDescriptor{}
	}
	diags := svc.SyncDiagnostics()
	if diags == nil {
		diags = []domain.PluginDiagnostic{}
	}
	if jsonOut {
		return a.writeJSON(map[string]any{"plugins": plugins, "plugin_dir": svc.SyncPluginsDir(), "diagnostics": diags})
	}
	if len(plugins) == 0 {
		fmt.Fprintln(a.stdout, "No sync plugins loaded.")
		return nil
	}
	for _, pl := range plugins {
		origin, vers := "user", "no-versions"
		if pl.Builtin {
			origin = "builtin"
		}
		if pl.SupportsVersions {
			vers = "versions"
		}
		fmt.Fprintf(a.stdout, "%-16s %-22s %-12s %-11s %s\n", pl.ID, pl.Name, pl.AuthMode, vers, origin)
	}
	for _, d := range diags {
		fmt.Fprintf(a.stderr, "warning: %s\n", d.Message)
	}
	return nil
}

func (a *appCtx) cmdSyncAddPlugin(args []string) error {
	var subpath string
	jsonOut := a.jsonOut
	p := newArgParser()
	p.stringFlag("subpath", "", &subpath)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter sync add-plugin <path-or-git-url> [--subpath <dir>] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter sync add-plugin <path-or-git-url> [--subpath <dir>]: %w", domain.ErrInvalidArgument)
	}
	svc, err := a.service()
	if err != nil {
		return err
	}
	var added []domain.SyncPluginDescriptor
	isGit, resolvedTarget := classifyPluginSourceTarget(pos[0], subpath)
	if isGit {
		added, err = svc.AddSyncPluginFromGit(a.ctx, resolvedTarget, subpath)
	} else {
		var desc domain.SyncPluginDescriptor
		desc, err = svc.AddSyncPluginFromLocal(a.ctx, resolvedTarget)
		if err == nil {
			added = []domain.SyncPluginDescriptor{desc}
		}
	}
	if err != nil {
		return err
	}
	if added == nil {
		added = []domain.SyncPluginDescriptor{}
	}
	if jsonOut {
		return a.writeJSON(map[string]any{"added": added})
	}
	ids := make([]string, 0, len(added))
	for _, d := range added {
		ids = append(ids, d.ID)
	}
	fmt.Fprintf(a.stdout, "Added %d sync plugin(s): %s\n", len(added), strings.Join(ids, ", "))
	return nil
}

func (a *appCtx) cmdSyncRemovePlugin(args []string) error {
	pos, jsonOut, err := a.parseSyncJSON(args, "kitter sync remove-plugin <id> [--json]", 1, 1)
	if err != nil {
		return err
	}
	svc, err := a.service()
	if err != nil {
		return err
	}
	if err := svc.RemoveSyncPlugin(a.ctx, pos[0]); err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{"removed": pos[0]})
	}
	fmt.Fprintf(a.stdout, "Removed sync plugin %s\n", pos[0])
	return nil
}

func (a *appCtx) cmdSyncSnapshot(args []string) error {
	pos, jsonOut, err := a.parseSyncJSON(args, "kitter sync snapshot [<message>] [--json]", 0, -1)
	if err != nil {
		return err
	}
	msg := strings.TrimSpace(strings.Join(pos, " "))
	svc, err := a.service()
	if err != nil {
		return err
	}
	if err := svc.CreateSyncSnapshot(a.ctx, msg); err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{"ok": true, "message": msg})
	}
	if msg != "" {
		fmt.Fprintf(a.stdout, "Created sync snapshot: %s\n", msg)
	} else {
		fmt.Fprintln(a.stdout, "Created sync snapshot")
	}
	return nil
}

func (a *appCtx) cmdSyncVersions(args []string) error {
	_, jsonOut, err := a.parseSyncJSON(args, "kitter sync versions [--json]", 0, 0)
	if err != nil {
		return err
	}
	svc, err := a.service()
	if err != nil {
		return err
	}
	versions, err := svc.ListSyncVersions(a.ctx)
	if err != nil {
		return err
	}
	if versions == nil {
		versions = []domain.SyncSnapshot{}
	}
	if jsonOut {
		return a.writeJSON(versions)
	}
	if len(versions) == 0 {
		fmt.Fprintln(a.stdout, "No sync versions found.")
		return nil
	}
	for _, v := range versions {
		fmt.Fprintf(a.stdout, "%-16s %-20s %-16s %s\n", v.ID, formatUnixTime(v.CreatedAt), v.DeviceName, v.Message)
	}
	return nil
}

func (a *appCtx) cmdSyncRestore(args []string) error {
	pos, jsonOut, err := a.parseSyncJSON(args, "kitter sync restore <version-id> [--json]", 1, 1)
	if err != nil {
		return err
	}
	svc, err := a.service()
	if err != nil {
		return err
	}
	if err := svc.RestoreSyncVersion(a.ctx, pos[0]); err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{"restored": pos[0]})
	}
	fmt.Fprintf(a.stdout, "Restored sync version %s\n", pos[0])
	return nil
}

func (a *appCtx) cmdSyncConflicts(args []string) error {
	_, jsonOut, err := a.parseSyncJSON(args, "kitter sync conflicts [--json]", 0, 0)
	if err != nil {
		return err
	}
	svc, err := a.service()
	if err != nil {
		return err
	}
	conflicts, err := svc.ListSyncConflicts()
	if err != nil {
		return err
	}
	if conflicts == nil {
		conflicts = []domain.SyncConflict{}
	}
	if jsonOut {
		return a.writeJSON(conflicts)
	}
	if len(conflicts) == 0 {
		fmt.Fprintln(a.stdout, "No pending sync conflicts.")
		return nil
	}
	for _, c := range conflicts {
		fmt.Fprintf(a.stdout, "%-24s %-24s %s\n", c.StorageName, c.SkillName, c.Summary)
	}
	return nil
}

func (a *appCtx) cmdSyncResolve(args []string) error {
	var choiceStr string
	jsonOut := a.jsonOut
	p := newArgParser()
	p.stringFlag("choice", "", &choiceStr)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter sync resolve <skill-storage> --choice <local|remote|both> [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 || strings.TrimSpace(choiceStr) == "" {
		return fmt.Errorf("usage: kitter sync resolve <skill-storage> --choice <local|remote|both>: %w", domain.ErrInvalidArgument)
	}
	choice := domain.SyncConflictChoice(strings.ToLower(strings.TrimSpace(choiceStr)))
	if choice != domain.SyncChoiceLocal && choice != domain.SyncChoiceRemote && choice != domain.SyncChoiceBoth {
		return fmt.Errorf("invalid --choice %q (expected local, remote, or both): %w", choiceStr, domain.ErrInvalidArgument)
	}
	svc, err := a.service()
	if err != nil {
		return err
	}
	if err := svc.ResolveSyncConflict(a.ctx, pos[0], choice); err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{"resolved": pos[0], "choice": choice})
	}
	fmt.Fprintf(a.stdout, "Resolved sync conflict for %s (%s)\n", pos[0], choice)
	return nil
}
