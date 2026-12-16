package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

func (a *appCtx) cmdPresetInstall(args []string) error {
	var projectPath, modeFlag string
	var globalScope bool
	var rawTargets []string
	var yes, overwriteConflicts, skipConflicts, copyShorthand, dryRun bool
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("global", "g", &globalScope)
	p.stringSliceFlag("target", "t", &rawTargets)
	p.stringFlag("mode", "", &modeFlag)
	p.boolFlag("copy", "", &copyShorthand)
	p.boolFlag("dry-run", "", &dryRun)
	p.boolFlag("yes", "y", &yes)
	p.boolFlag("overwrite-conflicts", "", &overwriteConflicts)
	p.boolFlag("skip-conflicts", "", &skipConflicts)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset install <preset> (--project <dir> | --global) [--target <target>...] [--mode symlink|copy] [--copy] [--dry-run] [-y] [--overwrite-conflicts | --skip-conflicts] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 || (globalScope && projectPath != "") || (!globalScope && projectPath == "") || (overwriteConflicts && skipConflicts) {
		return fmt.Errorf("usage: kitter preset install <preset> (--project <dir> | --global) --target <target>...: %w", domain.ErrInvalidArgument)
	}
	mode, err := parseInstallModeFlags(modeFlag, copyShorthand)
	if err != nil {
		return err
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	if len(rawTargets) == 0 {
		rawTargets = []string{string(domain.UniversalTarget)}
	}
	targets, err := svc.ParseInstallTargets(rawTargets)
	if err != nil {
		return err
	}

	if dryRun {
		actions, err := a.planPresetInstallDryRun(svc, pos[0], projectPath, globalScope, targets, mode, yes)
		if err != nil {
			return err
		}
		return WriteDryRun(a.stdout, jsonOut, "preset install", actions)
	}

	var res core.PresetInstallResult
	err = withTemporaryInstallMode(svc, mode, func() error {
		var installErr error
		res, installErr = svc.InstallPreset(a.ctx, core.PresetInstallRequest{
			PresetSelector:     pos[0],
			ProjectDir:         projectPath,
			Global:             globalScope,
			Targets:            targets,
			OverwriteConflicts: overwriteConflicts,
			SkipConflicts:      skipConflicts,
		})
		return installErr
	})
	if err != nil {
		return formatPresetFileConflictErr(err)
	}

	failures := make([]string, 0, len(res.Report.Failures))
	for _, f := range res.Report.Failures {
		failures = append(failures, fmt.Sprintf("%s: %s", f.Skill, f.Error))
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"preset":    res.Preset.Name,
			"id":        res.Preset.ID,
			"project":   res.Destination,
			"installed": res.Report.Installed,
			"failures":  failures,
		})
	}
	if len(failures) > 0 {
		return finishBatch(a.stdout, a.stderr, "cli.synced_projects", 0, failures)
	}
	fmt.Fprintf(a.stdout, "Installed preset %s into %s (%d skill(s))\n", res.Preset.Name, res.Destination, res.Report.Installed)
	return nil
}

func (a *appCtx) cmdPresetSync(args []string) error {
	var projectPath, modeFlag string
	var globalScope bool
	var force, overwriteConflicts, skipConflicts, copyShorthand, dryRun bool
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("global", "g", &globalScope)
	p.boolFlag("force", "", &force)
	p.stringFlag("mode", "", &modeFlag)
	p.boolFlag("copy", "", &copyShorthand)
	p.boolFlag("dry-run", "", &dryRun)
	p.boolFlag("overwrite-conflicts", "", &overwriteConflicts)
	p.boolFlag("skip-conflicts", "", &skipConflicts)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset sync [<preset>] [--project <dir> | --global] [--force] [--mode symlink|copy] [--copy] [--dry-run] [--overwrite-conflicts | --skip-conflicts] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 1 || (overwriteConflicts && skipConflicts) || (globalScope && projectPath != "") {
		return fmt.Errorf("usage: kitter preset sync [<preset>] [--project <dir> | --global] [--force]: %w", domain.ErrInvalidArgument)
	}
	mode, err := parseInstallModeFlags(modeFlag, copyShorthand)
	if err != nil {
		return err
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	presetSel := ""
	if len(pos) == 1 {
		presetSel = pos[0]
	}

	if dryRun {
		actions, err := a.planPresetSyncDryRun(svc, presetSel, projectPath, globalScope, mode)
		if err != nil {
			return err
		}
		return WriteDryRun(a.stdout, jsonOut, "preset sync", actions)
	}

	var res core.PresetSyncBatchResult
	err = withTemporaryInstallMode(svc, mode, func() error {
		var syncErr error
		res, syncErr = svc.SyncPresets(a.ctx, core.PresetSyncBatchRequest{
			PresetSelector:     presetSel,
			ProjectDir:         projectPath,
			Global:             globalScope,
			Force:              force,
			OverwriteConflicts: overwriteConflicts,
			SkipConflicts:      skipConflicts,
		})
		return syncErr
	})
	if err != nil {
		return formatPresetFileConflictErr(err)
	}

	if jsonOut {
		failures := res.Failures
		if failures == nil {
			failures = []string{}
		}
		return a.writeJSON(map[string]any{
			"synced":   res.Synced,
			"failures": failures,
		})
	}
	return finishBatch(a.stdout, a.stderr, "cli.synced_projects", res.Synced, res.Failures)
}

func (a *appCtx) cmdPresetUninstall(args []string) error {
	var projectPath, modeFlag string
	var globalScope, copyShorthand, dryRun bool
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("global", "g", &globalScope)
	p.stringFlag("mode", "", &modeFlag)
	p.boolFlag("copy", "", &copyShorthand)
	p.boolFlag("dry-run", "", &dryRun)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset uninstall <preset> (--project <dir> | --global) [--mode symlink|copy] [--copy] [--dry-run] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 || (globalScope && projectPath != "") || (!globalScope && projectPath == "") {
		return fmt.Errorf("usage: kitter preset uninstall <preset> (--project <dir> | --global): %w", domain.ErrInvalidArgument)
	}
	if _, err := parseInstallModeFlags(modeFlag, copyShorthand); err != nil {
		return err
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	if dryRun {
		actions, err := a.planPresetUninstallDryRun(svc, pos[0], projectPath, globalScope)
		if err != nil {
			return err
		}
		return WriteDryRun(a.stdout, jsonOut, "preset uninstall", actions)
	}

	pr, destDir, report, err := svc.UninstallPreset(a.ctx, pos[0], projectPath, globalScope)
	if err != nil {
		return err
	}
	failures := make([]string, 0, len(report.Failures))
	for _, f := range report.Failures {
		failures = append(failures, fmt.Sprintf("%s: %s", f.Skill, f.Error))
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"preset":   pr.Name,
			"project":  destDir,
			"removed":  report.Removed,
			"failures": failures,
		})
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

	svc, err := a.service()
	if err != nil {
		return err
	}
	presetSel := ""
	if len(pos) == 1 {
		presetSel = pos[0]
	}
	entries, err := svc.PresetStatuses(a.ctx, presetSel, projectPath, globalScope)
	if err != nil {
		return err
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

func formatPresetFileConflictErr(err error) error {
	var conflict *domain.FileConflictError
	if errors.As(err, &conflict) {
		return fmt.Errorf("file conflict(s): %s (%s): %w", strings.Join(conflict.Paths, ", "), i18n.T("cli.file_conflict_hint"), conflict)
	}
	return err
}

func presetFailureStrings(failures []preset.SkillFailure) []string {
	out := make([]string, 0, len(failures))
	for _, f := range failures {
		out = append(out, fmt.Sprintf("%s: %s", f.Skill, f.Error))
	}
	return out
}
