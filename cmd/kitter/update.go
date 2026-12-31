package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/core/updater"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

func (a *appCtx) cmdCheck(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter check [--json]")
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
	available, checkErr := svc.CheckSkillUpdates(a.ctx, nil)
	type newSourceSummary struct {
		Key       string   `json:"key"`
		SourceID  string   `json:"source_id"`
		Label     string   `json:"label"`
		NewSkills []string `json:"new_skills"`
	}
	newSources := []newSourceSummary{}
	newCount := 0
	for _, ts := range svc.ListTrackedSources() {
		if len(ts.PendingNewSkills) > 0 {
			newCount += len(ts.PendingNewSkills)
			newSources = append(newSources, newSourceSummary{
				Key:       ts.Key,
				SourceID:  ts.SourceID,
				Label:     ts.Label,
				NewSkills: ts.PendingNewSkills,
			})
		}
	}
	if jsonOut {
		out := map[string]any{
			"updates":          available,
			"new_skills_count": newCount,
			"new_sources":      newSources,
		}
		if checkErr != nil {
			out["failures"] = []string{checkErr.Error()}
		}
		if err := a.writeJSON(out); err != nil {
			return err
		}
		return checkErr
	}
	if checkErr == nil || available > 0 {
		fmt.Fprintln(a.stdout, i18n.TN("cli.update_count", available))
	}
	if newCount > 0 {
		fmt.Fprintln(a.stdout, i18n.TN("cli.new_skills_found", newCount))
		for _, ns := range newSources {
			fmt.Fprintf(a.stdout, "  %s: %s\n", ns.Label, strings.Join(ns.NewSkills, ", "))
		}
	}
	return checkErr
}

func (a *appCtx) cmdUpdate(args []string) error {
	var all, force bool
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("all", "", &all)
	p.boolFlag("force", "", &force)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter update (<skill>... | --all) [--force] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if all && len(pos) > 0 {
		return fmt.Errorf("cannot combine --all with explicit skill names: %w", domain.ErrInvalidArgument)
	}
	if !all && len(pos) == 0 {
		return fmt.Errorf("usage: kitter update (<skill>... | --all) [--force]: %w", domain.ErrInvalidArgument)
	}

	svc, err := a.service()
	if err != nil {
		return err
	}

	var selectors []string
	if all {
		lib := svc.Library()
		summaries, err := svc.ListSkills(a.ctx, "")
		if err != nil {
			return err
		}
		pluginUpdatable := make(map[string]bool)
		for _, src := range svc.ListSources() {
			if src.Enabled && src.SupportsUpdate {
				pluginUpdatable[src.ID] = true
			}
		}
		for _, s := range summaries {
			isPlugin := s.Record.Origin.Type == domain.OriginPlugin && pluginUpdatable[s.Record.Origin.SourceID]
			if isPlugin || source.CanUpdate(lib, s.Record) {
				selectors = append(selectors, "id:"+s.Record.EffectiveStorageName())
			}
		}
	} else {
		selectors = pos
	}

	updated := 0
	var failures []string
	var modSkill string
	var modPaths []string

	for _, sel := range selectors {
		if err := svc.UpdateSkill(a.ctx, sel, force); err != nil {
			var lmErr *domain.LocalModConflictError
			if errors.As(err, &lmErr) {
				if modSkill == "" {
					modSkill = lmErr.SkillName
				}
				modPaths = append(modPaths, lmErr.Paths...)
				continue
			}
			if len(selectors) == 1 {
				return err
			}
			failures = append(failures, fmt.Sprintf("%s: %s", sel, err.Error()))
			continue
		}
		updated++
	}

	if len(modPaths) > 0 {
		return &domain.LocalModConflictError{
			SkillName: modSkill,
			Paths:     modPaths,
		}
	}

	if failures == nil {
		failures = []string{}
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"updated":  updated,
			"failures": failures,
		})
	}
	return finishBatch(a.stdout, a.stderr, "cli.updated_skills", updated, failures)
}

func (a *appCtx) cmdSelfUpdate(args []string) error {
	var checkOnly bool
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("check", "", &checkOnly)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter self-update [--check] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(pos, " "))
	}

	client := updater.NewClient()
	rel, err := client.CheckLatest(a.ctx)
	if err != nil {
		return err
	}
	available := updater.HasUpdate(Version, rel)
	installed := false
	installedPath := ""

	if available && !checkOnly {
		var lastLine string
		path, err := client.UpdateCLI(a.ctx, rel, func(pr updater.Progress) {
			if jsonOut {
				return
			}
			var line string
			switch pr.Stage {
			case "downloading":
				pct := int64(0)
				if pr.Total > 0 {
					pct = (pr.Done * 100) / pr.Total
					if pct > 100 {
						pct = 100
					}
				}
				line = i18n.T("cli.update_downloading", "percent", pct)
			case "installing":
				line = i18n.T("settings.update_installing")
			}
			if line != "" && line != lastLine {
				fmt.Fprintln(a.stderr, line)
				lastLine = line
			}
		})
		if err != nil {
			return err
		}
		installed = true
		installedPath = path
	}

	if jsonOut {
		return a.writeJSON(map[string]any{
			"current":          Version,
			"latest":           rel.Version,
			"update_available": available,
			"updated":          installed,
		})
	}
	if installed {
		fmt.Fprintln(a.stdout, i18n.T("cli.update_done", "version", rel.Version, "path", installedPath))
	} else if !available {
		fmt.Fprintln(a.stdout, i18n.T("cli.update_latest", "version", Version))
	} else {
		fmt.Fprintln(a.stdout, i18n.T("cli.update_available", "version", rel.Version, "current", Version))
	}
	return nil
}

func (a *appCtx) cmdLocation(args []string) error {
	var setPath string
	jsonOut := a.jsonOut
	p := newArgParser()
	p.stringFlag("set", "", &setPath)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter location [--set <path>] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(pos, " "))
	}

	if strings.TrimSpace(setPath) == "" {
		cur := config.CurrentDataDir()
		if jsonOut {
			return a.writeJSON(map[string]any{
				"data_dir":    cur,
				"library_dir": filepath.Join(cur, "library"),
			})
		}
		fmt.Fprintln(a.stdout, cur)
		return nil
	}

	absTarget, err := filepath.Abs(setPath)
	if err != nil {
		return err
	}
	reg, err := a.registry()
	if err != nil {
		return err
	}
	var extraRoots []string
	if ps, err := a.presetStore(); err == nil {
		extraRoots = ps.Projects()
	}
	kind, report, err := config.ChangeLocation(a.ctx, reg, absTarget, extraRoots...)
	if err != nil {
		return err
	}

	if jsonOut {
		stale := report.StaleLinks
		if stale == nil {
			stale = []string{}
		}
		return a.writeJSON(map[string]any{
			"path":        absTarget,
			"kind":        string(kind),
			"stale_links": stale,
		})
	}
	switch kind {
	case config.DataFolderEmpty:
		fmt.Fprintln(a.stdout, i18n.T("cli.data_moved", "path", absTarget))
	case config.DataFolderExisting:
		fmt.Fprintln(a.stdout, i18n.T("cli.data_switched", "path", absTarget))
	}
	if len(report.StaleLinks) > 0 {
		fmt.Fprintln(a.stderr, i18n.T("cli.data_stale_links"))
		for _, link := range report.StaleLinks {
			fmt.Fprintf(a.stderr, "  %s\n", link)
		}
	}
	return nil
}

func (a *appCtx) cmdLibrary(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter library [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(pos, " "))
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]string{"library_dir": lib.LibraryDir()})
	}
	fmt.Fprintln(a.stdout, lib.LibraryDir())
	return nil
}
