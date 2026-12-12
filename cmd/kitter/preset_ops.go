package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

func (a *appCtx) cmdPresetInstall(args []string) error {
	var projectPath string
	var globalScope bool
	var rawTargets []string
	var yes, overwriteConflicts, skipConflicts bool
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("global", "g", &globalScope)
	p.stringSliceFlag("target", "t", &rawTargets)
	p.boolFlag("yes", "y", &yes)
	p.boolFlag("overwrite-conflicts", "", &overwriteConflicts)
	p.boolFlag("skip-conflicts", "", &skipConflicts)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset install <preset> (--project <dir> | --global) [--target <target>...] [-y] [--overwrite-conflicts | --skip-conflicts]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 || (overwriteConflicts && skipConflicts) || (globalScope && projectPath != "") || (!globalScope && projectPath == "") {
		return fmt.Errorf("usage: kitter preset install <preset> (--project <dir> | --global) [--target <target>...]")
	}

	reg, err := a.registry()
	if err != nil {
		return err
	}
	if len(rawTargets) == 0 {
		rawTargets = []string{string(domain.UniversalTarget)}
	}
	targets, err := parseTargets(reg, rawTargets)
	if err != nil {
		return err
	}

	destDir, err := resolvePresetTargetDir(projectPath, globalScope)
	if err != nil {
		return err
	}
	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Resolve(pos[0])
	if err != nil {
		return err
	}
	lib, err := a.library()
	if err != nil {
		return err
	}
	skills, err := lib.ListSummaries(a.ctx)
	if err != nil {
		return err
	}

	decisions, err := buildPresetFileDecisions(store, pr.ID, destDir, overwriteConflicts, skipConflicts)
	if err != nil {
		return err
	}
	report, err := store.InstallWithDecisions(a.ctx, pr.ID, destDir, targets, skills, decisions)
	if err != nil {
		return err
	}
	if !globalScope {
		_, _ = project.RegisterProject(a.dataDir, destDir)
	}
	failures := presetFailureStrings(report.Failures)
	if jsonOut {
		return a.writeJSON(map[string]any{
			"preset":    pr.Name,
			"project":   destDir,
			"targets":   targets,
			"installed": report.Installed,
			"removed":   report.Removed,
			"failures":  failures,
		})
	}
	if len(failures) > 0 {
		return fmt.Errorf("%s", i18n.TN("cli.operations_failed", len(failures), "failures", strings.Join(failures, "; ")))
	}
	fmt.Fprintf(a.stdout, "Installed preset %s into %s (%d skill(s))\n", pr.Name, destDir, report.Installed)
	return nil
}

func (a *appCtx) cmdPresetSync(args []string) error {
	var projectPath string
	var globalScope bool
	var force, overwriteConflicts, skipConflicts bool
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("global", "g", &globalScope)
	p.boolFlag("force", "", &force)
	p.boolFlag("overwrite-conflicts", "", &overwriteConflicts)
	p.boolFlag("skip-conflicts", "", &skipConflicts)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset sync [<preset>] [--project <dir> | --global] [--force] [--overwrite-conflicts | --skip-conflicts]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 1 || (overwriteConflicts && skipConflicts) || (globalScope && projectPath != "") {
		return fmt.Errorf("usage: kitter preset sync [<preset>] [--project <dir> | --global] [--force]")
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	lib, err := a.library()
	if err != nil {
		return err
	}
	skills, err := lib.ListSummaries(a.ctx)
	if err != nil {
		return err
	}

	var presetIDs []string
	if len(pos) == 1 {
		pr, err := store.Resolve(pos[0])
		if err != nil {
			return err
		}
		presetIDs = []string{pr.ID}
	} else {
		for _, pr := range store.List() {
			presetIDs = append(presetIDs, pr.ID)
		}
	}

	var filterDir string
	if globalScope || projectPath != "" {
		filterDir, err = resolvePresetTargetDir(projectPath, globalScope)
		if err != nil {
			return err
		}
	}

	synced := 0
	var failures []string
	for _, pid := range presetIDs {
		for _, inst := range store.Installations(pid) {
			if filterDir != "" && !platform.SamePath(inst.Project, filterDir) {
				continue
			}
			decisions, err := buildPresetFileDecisions(store, pid, inst.Project, overwriteConflicts, skipConflicts)
			if err != nil {
				failures = append(failures, fmt.Sprintf("%s: %v", inst.Project, err))
				continue
			}
			report, err := store.SyncWithOptions(a.ctx, pid, inst.Project, skills, preset.SyncOptions{
				OverwriteModified: force,
				Decisions:         decisions,
			})
			if err != nil {
				failures = append(failures, fmt.Sprintf("%s: %v", inst.Project, err))
				continue
			}
			failures = append(failures, presetFailureStrings(report.Failures)...)
			synced++
		}
	}

	if jsonOut {
		if failures == nil {
			failures = []string{}
		}
		return a.writeJSON(map[string]any{
			"synced":   synced,
			"failures": failures,
		})
	}
	return finishBatch(a.stdout, a.stderr, "cli.synced_projects", synced, failures)
}

func (a *appCtx) cmdPresetUninstall(args []string) error {
	var projectPath string
	var globalScope bool
	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("global", "g", &globalScope)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset uninstall <preset> (--project <dir> | --global)")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 || (globalScope && projectPath != "") || (!globalScope && projectPath == "") {
		return fmt.Errorf("usage: kitter preset uninstall <preset> (--project <dir> | --global)")
	}

	destDir, err := resolvePresetTargetDir(projectPath, globalScope)
	if err != nil {
		return err
	}
	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Resolve(pos[0])
	if err != nil {
		return err
	}
	lib, err := a.library()
	if err != nil {
		return err
	}
	skills, err := lib.ListSummaries(a.ctx)
	if err != nil {
		return err
	}
	report, err := store.Uninstall(a.ctx, pr.ID, destDir, skills)
	if err != nil {
		return err
	}
	if len(report.Failures) > 0 {
		return fmt.Errorf("%s", strings.Join(presetFailureStrings(report.Failures), "; "))
	}
	fmt.Fprintf(a.stdout, "Uninstalled preset %s from %s\n", pr.Name, destDir)
	return nil
}

func (a *appCtx) cmdPresetStatus(args []string) error {
	var projectPath string
	var globalScope bool
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("global", "g", &globalScope)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset status [<preset>] [--project <dir> | --global] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 1 || (globalScope && projectPath != "") {
		return fmt.Errorf("usage: kitter preset status [<preset>] [--project <dir> | --global] [--json]")
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	lib, err := a.library()
	if err != nil {
		return err
	}
	skills, err := lib.ListSummaries(a.ctx)
	if err != nil {
		return err
	}

	var presets []domain.Preset
	if len(pos) == 1 {
		pr, err := store.Resolve(pos[0])
		if err != nil {
			return err
		}
		presets = []domain.Preset{pr}
	} else {
		presets = store.List()
	}

	var filterDir string
	if globalScope || projectPath != "" {
		filterDir, err = resolvePresetTargetDir(projectPath, globalScope)
		if err != nil {
			return err
		}
	}

	type statusEntry struct {
		Preset  string              `json:"preset"`
		ID      string              `json:"id"`
		Project string              `json:"project"`
		Status  domain.PresetStatus `json:"status"`
	}
	entries := []statusEntry{}
	for _, pr := range presets {
		for _, inst := range store.Installations(pr.ID) {
			if filterDir != "" && !platform.SamePath(inst.Project, filterDir) {
				continue
			}
			st, err := store.Status(a.ctx, pr.ID, inst.Project, skills)
			if err != nil {
				return err
			}
			entries = append(entries, statusEntry{
				Preset:  pr.Name,
				ID:      pr.ID,
				Project: inst.Project,
				Status:  st,
			})
		}
	}
	if jsonOut {
		return a.writeJSON(entries)
	}
	if len(entries) == 0 {
		fmt.Fprintln(a.stdout, i18n.T("cli.no_presets"))
		return nil
	}
	for _, e := range entries {
		state := "current"
		if e.Status.HasPendingChanges {
			state = "needs-sync"
		}
		fmt.Fprintf(a.stdout, "%-20s %-12s %s\n", e.Preset, state, e.Project)
	}
	return nil
}
