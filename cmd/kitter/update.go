package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/core/updater"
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

	lib, err := a.library()
	if err != nil {
		return err
	}
	available, err := source.CheckUpdates(a.ctx, lib, nil)
	if err != nil {
		return err
	}
	if jsonOut {
		summaries, err := lib.ListSummaries(a.ctx)
		if err != nil {
			return err
		}
		tagStore, err := tags.Load(a.dataDir)
		if err != nil {
			return err
		}
		items := make([]skillOutput, 0, len(summaries))
		for _, s := range summaries {
			items = append(items, buildSkillOutput(lib, tagStore.Skills, s))
		}
		return a.writeJSON(map[string]any{
			"updates_available": available,
			"skills":            items,
		})
	}
	fmt.Fprintln(a.stdout, i18n.TN("cli.update_count", available))
	return nil
}

func (a *appCtx) cmdUpdate(args []string) error {
	var all bool
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("all", "", &all)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter update (<skill>... | --all) [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if all && len(pos) > 0 {
		return fmt.Errorf("cannot combine --all with explicit skill names")
	}
	if !all && len(pos) == 0 {
		return fmt.Errorf("usage: kitter update (<skill>... | --all)")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}

	var storageNames []string
	if all {
		summaries, err := lib.ListSummaries(a.ctx)
		if err != nil {
			return err
		}
		for _, s := range summaries {
			if source.CanUpdate(lib, s.Record) {
				storageNames = append(storageNames, s.Record.EffectiveStorageName())
			}
		}
	} else {
		skills, err := resolveSkills(a.ctx, lib, pos)
		if err != nil {
			return err
		}
		for _, s := range skills {
			storageNames = append(storageNames, s.Record.EffectiveStorageName())
		}
	}

	report, err := source.UpdateAll(a.ctx, lib, storageNames, nil)
	if err != nil {
		return err
	}
	failures := make([]string, 0, len(report.Failures))
	for _, f := range report.Failures {
		failures = append(failures, fmt.Sprintf("%s: %s", f.Name, f.Error))
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"updated":  report.Updated,
			"failures": failures,
		})
	}
	return finishBatch(a.stdout, a.stderr, "cli.updated_skills", report.Updated, failures)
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
