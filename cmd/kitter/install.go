package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

func (a *appCtx) cmdInstall(args []string) error {
	var projectPath string
	var globalScope bool
	var rawTargets []string
	var yes, force, copyShorthand, dryRun bool
	var modeFlag string
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("global", "g", &globalScope)
	p.stringSliceFlag("target", "t", &rawTargets)
	p.stringFlag("mode", "", &modeFlag)
	p.boolFlag("copy", "", &copyShorthand)
	p.boolFlag("force", "", &force)
	p.boolFlag("dry-run", "", &dryRun)
	p.boolFlag("yes", "y", &yes)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter install <skill>... (--project <dir> | --global) [--target <target>...] [--mode symlink|copy] [--copy] [--force] [--dry-run] [-y|--yes] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("usage: kitter install <skill>... (--project <dir> | --global) --target <target>...: %w", domain.ErrInvalidArgument)
	}
	if globalScope && projectPath != "" {
		return fmt.Errorf("cannot combine --global with --project: %w", domain.ErrInvalidArgument)
	}
	if !globalScope && projectPath == "" {
		return fmt.Errorf("either --project <dir> or --global is required: %w", domain.ErrInvalidArgument)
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
	skills, err := svc.ResolveSkills(a.ctx, pos)
	if err != nil {
		return err
	}

	req := core.InstallSkillsRequest{
		Skills:     skills,
		ProjectDir: projectPath,
		Global:     globalScope,
		Targets:    targets,
		Overwrite:  yes,
		Mode:       mode,
		Force:      force || yes,
		DryRun:     dryRun,
	}

	if dryRun {
		actions, err := svc.InstallWithOptions(a.ctx, req)
		if err != nil {
			return err
		}
		return WriteDryRun(a.stdout, jsonOut, "install", deployActionsToDryRun(actions))
	}

	res, err := svc.InstallSkills(a.ctx, req)
	if err != nil {
		return err
	}

	if jsonOut {
		names := make([]string, 0, len(skills))
		for _, s := range skills {
			names = append(names, s.Record.Name)
		}
		effectiveMode := mode
		if effectiveMode == "" {
			effectiveMode = domain.NormalizeInstallMode(svc.Config().DefaultInstallMode)
		}
		return a.writeJSON(map[string]any{
			"scope":   scopeLabel(globalScope),
			"project": res.Destination,
			"targets": targets,
			"skills":  names,
			"mode":    effectiveMode,
			"actions": res.Actions,
		})
	}
	fmt.Fprintf(a.stdout, "Installed %d skill(s) into %s\n", res.Installed, res.Destination)
	return nil
}

func (a *appCtx) cmdUninstall(args []string) error {
	var projectPath string
	var globalScope bool
	var rawTargets []string
	var rawPaths []string
	var includeUnmanaged, force, copyShorthand, dryRun bool
	var modeFlag string
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("global", "g", &globalScope)
	p.stringSliceFlag("target", "t", &rawTargets)
	p.stringSliceFlag("path", "", &rawPaths)
	p.boolFlag("include-unmanaged", "", &includeUnmanaged)
	p.stringFlag("mode", "", &modeFlag)
	p.boolFlag("copy", "", &copyShorthand)
	p.boolFlag("force", "", &force)
	p.boolFlag("dry-run", "", &dryRun)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter uninstall [<skill>...] [--path <path>...] (--project <dir> | --global) [--target <target>...] [--include-unmanaged] [--mode symlink|copy] [--copy] [--force] [--dry-run] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) == 0 && len(rawPaths) == 0 {
		return fmt.Errorf("specify at least one skill name or --path to uninstall: %w", domain.ErrInvalidArgument)
	}
	if globalScope && projectPath != "" {
		return fmt.Errorf("cannot combine --global with --project: %w", domain.ErrInvalidArgument)
	}
	if !globalScope && projectPath == "" {
		return fmt.Errorf("either --project <dir> or --global is required: %w", domain.ErrInvalidArgument)
	}
	if _, err := parseInstallModeFlags(modeFlag, copyShorthand); err != nil {
		return err
	}

	svc, err := a.service()
	if err != nil {
		return err
	}

	var targets []domain.InstallTarget
	if len(rawTargets) > 0 {
		targets, err = svc.ParseInstallTargets(rawTargets)
		if err != nil {
			return err
		}
	}

	req := core.UninstallSkillsRequest{
		SkillSelectors:   pos,
		Paths:            rawPaths,
		ProjectDir:       projectPath,
		Global:           globalScope,
		Targets:          targets,
		IncludeUnmanaged: includeUnmanaged,
		Force:            force,
		DryRun:           dryRun,
	}

	if dryRun {
		actions, err := svc.UninstallWithOptions(a.ctx, req)
		if err != nil {
			return err
		}
		return WriteDryRun(a.stdout, jsonOut, "uninstall", deployActionsToDryRun(actions))
	}

	report, err := svc.UninstallSkills(a.ctx, req)
	if err != nil {
		return err
	}

	if jsonOut {
		failures := report.Failures
		if failures == nil {
			failures = []string{}
		}
		return a.writeJSON(map[string]any{
			"removed":  report.Removed,
			"failures": failures,
		})
	}
	return finishBatch(a.stdout, a.stderr, "cli.removed_installations", report.Removed, report.Failures)
}

func (a *appCtx) cmdProjects(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter projects [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(pos, " "))
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	paths := svc.RememberedProjects()
	if jsonOut {
		type projectItem struct {
			Path   string `json:"path"`
			Skills int    `json:"skills"`
		}
		out := make([]projectItem, 0, len(paths))
		for _, proj := range paths {
			count := 0
			if list, err := svc.ListProjectSkills(a.ctx, proj); err == nil {
				count = len(list)
			}
			out = append(out, projectItem{Path: proj, Skills: count})
		}
		return a.writeJSON(out)
	}
	if len(paths) == 0 {
		fmt.Fprintln(a.stdout, i18n.T("cli.no_installations"))
		return nil
	}
	for _, p := range paths {
		fmt.Fprintln(a.stdout, p)
	}
	return nil
}

func scopeLabel(global bool) string {
	if global {
		return "global"
	}
	return "project"
}

func parseInstallModeFlags(modeStr string, copyShorthand bool) (domain.InstallMode, error) {
	trimmed := strings.ToLower(strings.TrimSpace(modeStr))
	if trimmed != "" && copyShorthand && trimmed != string(domain.InstallModeCopy) {
		return "", fmt.Errorf("cannot combine --copy with --mode %s: %w", modeStr, domain.ErrInvalidArgument)
	}
	if copyShorthand {
		return domain.InstallModeCopy, nil
	}
	switch trimmed {
	case "":
		return "", nil
	case string(domain.InstallModeSymlink):
		return domain.InstallModeSymlink, nil
	case string(domain.InstallModeCopy):
		return domain.InstallModeCopy, nil
	default:
		return "", fmt.Errorf("invalid --mode %q (expected symlink or copy): %w", modeStr, domain.ErrInvalidArgument)
	}
}

func deployActionsToDryRun(actions []project.DeployAction) []DryRunAction {
	out := make([]DryRunAction, 0, len(actions))
	for _, act := range actions {
		var details []string
		if act.SkillName != "" {
			details = append(details, act.SkillName)
		}
		if act.Target != "" {
			details = append(details, "target="+string(act.Target))
		}
		if act.Mode != "" {
			details = append(details, "mode="+string(act.Mode))
		}
		if act.Conflict != "" {
			details = append(details, "conflict="+act.Conflict)
		}
		out = append(out, DryRunAction{
			Op:     act.Action,
			Target: act.Path,
			Detail: strings.Join(details, ", "),
		})
	}
	return out
}
