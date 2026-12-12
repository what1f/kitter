package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

func (a *appCtx) cmdInstall(args []string) error {
	var projectPath string
	var globalScope bool
	var rawTargets []string
	var yes bool
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("global", "g", &globalScope)
	p.stringSliceFlag("target", "t", &rawTargets)
	p.boolFlag("yes", "y", &yes)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter install <skill>... (--project <dir> | --global) --target <target>... [-y|--yes]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("usage: kitter install <skill>... (--project <dir> | --global) --target <target>...")
	}
	if globalScope && projectPath != "" {
		return fmt.Errorf("cannot combine --global with --project")
	}
	if !globalScope && projectPath == "" {
		return fmt.Errorf("either --project <dir> or --global is required")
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

	lib, err := a.library()
	if err != nil {
		return err
	}
	skills, err := resolveSkills(a.ctx, lib, pos)
	if err != nil {
		return err
	}

	var destDir string
	if globalScope {
		destDir, err = platform.UserHome()
		if err != nil {
			return err
		}
	} else {
		destDir, err = canonicalProject(projectPath)
		if err != nil {
			return err
		}
	}

	var plan project.InstallPlan
	for _, s := range skills {
		if err := plan.Add(a.ctx, reg, destDir, s.Path, s.Record.Name, targets); err != nil {
			return err
		}
	}
	if conflicts := plan.Conflicts(); len(conflicts) > 0 && !yes {
		paths := make([]string, 0, len(conflicts))
		for _, c := range conflicts {
			paths = append(paths, c.Destination)
		}
		return fmt.Errorf("existing installations would be overwritten (%s); re-run with --yes to confirm", strings.Join(paths, ", "))
	}
	if err := plan.Execute(); err != nil {
		return err
	}
	if !globalScope {
		_, _ = project.RegisterProject(a.dataDir, destDir)
	}

	if jsonOut {
		names := make([]string, 0, len(skills))
		for _, s := range skills {
			names = append(names, s.Record.Name)
		}
		return a.writeJSON(map[string]any{
			"scope":   scopeLabel(globalScope),
			"project": destDir,
			"targets": targets,
			"skills":  names,
		})
	}
	fmt.Fprintf(a.stdout, "Installed %d skill(s) into %s\n", len(skills), destDir)
	return nil
}

func (a *appCtx) cmdUninstall(args []string) error {
	var projectPath string
	var globalScope bool
	var rawTargets []string
	var rawPaths []string
	var includeUnmanaged bool
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("global", "g", &globalScope)
	p.stringSliceFlag("target", "t", &rawTargets)
	p.stringSliceFlag("path", "", &rawPaths)
	p.boolFlag("include-unmanaged", "", &includeUnmanaged)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter uninstall [<skill>...] [--path <path>...] (--project <dir> | --global) [--target <target>...] [--include-unmanaged]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) == 0 && len(rawPaths) == 0 {
		return fmt.Errorf("specify at least one skill name or --path to uninstall")
	}
	if globalScope && projectPath != "" {
		return fmt.Errorf("cannot combine --global with --project")
	}
	if !globalScope && projectPath == "" {
		return fmt.Errorf("either --project <dir> or --global is required")
	}

	reg, err := a.registry()
	if err != nil {
		return err
	}
	lib, err := a.library()
	if err != nil {
		return err
	}

	var destDir string
	if globalScope {
		destDir, err = platform.UserHome()
		if err != nil {
			return err
		}
	} else {
		destDir, err = canonicalProject(projectPath)
		if err != nil {
			return err
		}
	}

	var targetFilter map[domain.InstallTarget]bool
	if len(rawTargets) > 0 {
		parsed, err := parseTargets(reg, rawTargets)
		if err != nil {
			return err
		}
		targetFilter = map[domain.InstallTarget]bool{}
		for _, t := range parsed {
			targetFilter[t] = true
		}
	}

	installed, err := project.List(a.ctx, reg, destDir, lib.LibraryDir())
	if err != nil {
		return err
	}

	// Build selected skill names (supporting both library selector and direct folder name).
	skillNames := map[string]bool{}
	for _, sel := range pos {
		if s, err := lib.Resolve(a.ctx, sel); err == nil {
			skillNames[s.Record.Name] = true
		} else {
			skillNames[sel] = true
		}
	}
	pathKeys := map[string]bool{}
	for _, rp := range rawPaths {
		abs, err := filepath.Abs(rp)
		if err != nil {
			return err
		}
		pathKeys[project.InstallationKey(abs)] = true
	}

	var toRemove []domain.ProjectSkillInstallation
	for _, ps := range installed {
		for _, inst := range ps.Installations {
			matched := skillNames[ps.Name] || pathKeys[project.InstallationKey(inst.Path)]
			if !matched {
				continue
			}
			if targetFilter != nil && !targetFilter[inst.Target] {
				continue
			}
			if !inst.Managed && !includeUnmanaged {
				continue
			}
			toRemove = append(toRemove, inst)
		}
	}

	report := project.RemoveSkills(a.ctx, reg, toRemove)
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

	cfg, err := config.LoadFrom(a.dataDir)
	if err != nil {
		return err
	}
	paths := config.ProjectPaths(cfg)
	if paths == nil {
		paths = []string{}
	}

	if jsonOut {
		reg, _ := a.registry()
		lib, _ := a.library()
		type projectItem struct {
			Path   string `json:"path"`
			Skills int    `json:"skills"`
		}
		out := make([]projectItem, 0, len(paths))
		for _, proj := range paths {
			count := 0
			if reg != nil && lib != nil {
				if list, err := project.List(a.ctx, reg, proj, lib.LibraryDir()); err == nil {
					count = len(list)
				}
			}
			out = append(out, projectItem{Path: proj, Skills: count})
		}
		return a.writeJSON(out)
	}
	if len(paths) == 0 {
		fmt.Fprintln(a.stdout, i18n.T("cli.no_installations"))
		return nil
	}
	for _, proj := range paths {
		fmt.Fprintln(a.stdout, proj)
	}
	return nil
}

func scopeLabel(global bool) string {
	if global {
		return "global"
	}
	return "project"
}
