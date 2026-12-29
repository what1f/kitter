package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

func (a *appCtx) cmdRescan(args []string) error {
	if len(args) > 0 && (args[0] == "list" || args[0] == "ls") {
		return a.cmdRescanList(args[1:])
	}

	var listOnly, all, dryRun, includeSkipped, dismiss bool
	var selectedSkills []string
	var groupName string
	jsonOut := a.jsonOut

	p := newArgParser()
	p.boolFlag("list", "l", &listOnly)
	p.boolFlag("all", "", &all)
	p.boolFlag("dry-run", "", &dryRun)
	p.boolFlag("include-skipped", "", &includeSkipped)
	p.boolFlag("dismiss", "", &dismiss)
	p.stringSliceFlag("skill", "", &selectedSkills)
	p.stringFlag("group", "", &groupName)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		printRescanHelp(a.stdout)
		return errHelpRequested
	}
	if err != nil {
		return err
	}

	if listOnly {
		if len(pos) > 0 {
			return fmt.Errorf("unexpected arguments with --list: %s: %w", strings.Join(pos, " "), domain.ErrInvalidArgument)
		}
		return a.writeRescanList(jsonOut)
	}
	if all && len(pos) > 0 {
		return fmt.Errorf("cannot combine --all with explicit source names: %w", domain.ErrInvalidArgument)
	}
	if !all && len(pos) == 0 {
		return fmt.Errorf("usage: kitter rescan (<source|group>... | --all | --list): %w", domain.ErrInvalidArgument)
	}
	if dismiss && (dryRun || includeSkipped || len(selectedSkills) > 0 || strings.TrimSpace(groupName) != "") {
		return fmt.Errorf("cannot combine --dismiss with --dry-run, --include-skipped, --skill, or --group: %w", domain.ErrInvalidArgument)
	}
	if len(selectedSkills) > 0 {
		cleaned := make([]string, 0, len(selectedSkills))
		for _, s := range selectedSkills {
			trimmed := strings.TrimSpace(s)
			if trimmed == "" {
				return fmt.Errorf("--skill name cannot be empty: %w", domain.ErrInvalidArgument)
			}
			cleaned = append(cleaned, trimmed)
		}
		selectedSkills = cleaned
	}

	svc, err := a.service()
	if err != nil {
		return err
	}

	targets, err := resolveRescanTargets(svc, pos, all)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		if jsonOut {
			return a.writeJSON(map[string]any{
				"dry_run":  dryRun,
				"added":    0,
				"skipped":  0,
				"results":  []any{},
				"failures": []string{},
			})
		}
		fmt.Fprintln(a.stdout, i18n.T("cli.no_tracked_sources"))
		return nil
	}

	if dismiss {
		return a.runRescanDismiss(svc, targets, jsonOut)
	}

	type rescanItemReport struct {
		Key       string   `json:"key"`
		Label     string   `json:"label"`
		SourceID  string   `json:"source_id"`
		New       []string `json:"new"`
		Available []string `json:"available"`
		Installed []string `json:"installed"`
		Added     int      `json:"added"`
		Skipped   int      `json:"skipped"`
	}

	results := make([]rescanItemReport, 0, len(targets))
	failures := make([]string, 0)
	totalAdded := 0
	totalSkipped := 0

	for _, ts := range targets {
		sess, _, err := svc.RescanSource(a.ctx, ts.Key)
		if err != nil {
			if len(targets) == 1 {
				return err
			}
			failures = append(failures, fmt.Sprintf("%s: %s", ts.Label, err.Error()))
			continue
		}

		var newNames, availNames, instNames []string
		for _, c := range sess.Result.Candidates {
			switch c.Status {
			case domain.CandidateStatusInstalled:
				instNames = append(instNames, c.Name)
			case domain.CandidateStatusAvailable:
				availNames = append(availNames, c.Name)
			default:
				newNames = append(newNames, c.Name)
			}
		}
		if newNames == nil {
			newNames = []string{}
		}
		if availNames == nil {
			availNames = []string{}
		}
		if instNames == nil {
			instNames = []string{}
		}

		var matchedSelected []string
		if len(selectedSkills) > 0 {
			candSet := make(map[string]bool, len(sess.Result.Candidates))
			for _, c := range sess.Result.Candidates {
				candSet[c.Name] = true
			}
			var missing []string
			for _, want := range selectedSkills {
				if candSet[want] {
					matchedSelected = append(matchedSelected, want)
				} else {
					missing = append(missing, want)
				}
			}
			if len(missing) > 0 && len(targets) == 1 {
				_ = sess.Close()
				return fmt.Errorf("skill(s) not found in %s: %s: %w", ts.Label, strings.Join(missing, ", "), domain.ErrNotFound)
			}
		}

		var summary source.ImportSummary
		if !dryRun {
			targetGroup := strings.TrimSpace(groupName)
			if targetGroup == "" {
				targetGroup = strings.TrimSpace(sess.Result.DefaultGroupName)
			}
			var impErr error
			switch {
			case len(selectedSkills) > 0:
				if len(matchedSelected) > 0 {
					summary, impErr = sess.Import(matchedSelected, targetGroup)
				}
			case includeSkipped:
				wanted := append(append([]string(nil), newNames...), availNames...)
				if len(wanted) == 0 {
					summary, impErr = sess.ImportNew(targetGroup)
				} else {
					summary, impErr = sess.Import(wanted, targetGroup)
				}
			default:
				summary, impErr = sess.ImportNew(targetGroup)
			}
			_ = sess.Close()
			if impErr != nil {
				if len(targets) == 1 {
					return impErr
				}
				failures = append(failures, fmt.Sprintf("%s: %s", ts.Label, impErr.Error()))
				continue
			}
		} else {
			_ = sess.Close()
		}

		totalAdded += summary.Added
		totalSkipped += summary.Skipped
		results = append(results, rescanItemReport{
			Key:       ts.Key,
			Label:     ts.Label,
			SourceID:  ts.SourceID,
			New:       newNames,
			Available: availNames,
			Installed: instNames,
			Added:     summary.Added,
			Skipped:   summary.Skipped,
		})
	}

	if jsonOut {
		return a.writeJSON(map[string]any{
			"dry_run":  dryRun,
			"added":    totalAdded,
			"skipped":  totalSkipped,
			"results":  results,
			"failures": failures,
		})
	}

	if dryRun {
		for _, r := range results {
			fmt.Fprintf(a.stdout, "%s (%s): %d new, %d available, %d installed\n",
				r.Label, r.SourceID, len(r.New), len(r.Available), len(r.Installed))
			if len(r.New) > 0 {
				fmt.Fprintf(a.stdout, "  new: %s\n", strings.Join(r.New, ", "))
			}
			if len(r.Available) > 0 {
				fmt.Fprintf(a.stdout, "  skipped previously: %s\n", strings.Join(r.Available, ", "))
			}
		}
		if len(failures) > 0 {
			return fmt.Errorf("%s", strings.Join(failures, "; "))
		}
		return nil
	}

	fmt.Fprintln(a.stdout, i18n.T("cli.added_summary", "added", totalAdded, "skipped", totalSkipped))
	if len(failures) > 0 {
		for _, f := range failures {
			fmt.Fprintln(a.stderr, f)
		}
		return fmt.Errorf("%s", strings.Join(failures, "; "))
	}
	return nil
}

func (a *appCtx) cmdRescanList(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		printRescanHelp(a.stdout)
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s: %w", strings.Join(pos, " "), domain.ErrInvalidArgument)
	}
	return a.writeRescanList(jsonOut)
}

func (a *appCtx) writeRescanList(jsonOut bool) error {
	svc, err := a.service()
	if err != nil {
		return err
	}
	tracked := svc.ListTrackedSources()
	if tracked == nil {
		tracked = []domain.TrackedSource{}
	}
	if jsonOut {
		return a.writeJSON(map[string]any{"sources": tracked})
	}
	if len(tracked) == 0 {
		fmt.Fprintln(a.stdout, i18n.T("cli.no_tracked_sources"))
		return nil
	}
	for _, ts := range tracked {
		extra := ""
		if len(ts.PendingNewSkills) > 0 {
			extra = fmt.Sprintf("  new: %s", strings.Join(ts.PendingNewSkills, ", "))
		}
		fmt.Fprintf(a.stdout, "%-28s %-14s %d installed%s\n", ts.Label, ts.SourceID, ts.AddedCount, extra)
	}
	return nil
}

func (a *appCtx) runRescanDismiss(svc *core.Service, targets []domain.TrackedSource, jsonOut bool) error {
	dismissed := 0
	for _, ts := range targets {
		if err := svc.DismissSourceNewSkills(ts.Key); err != nil {
			return err
		}
		dismissed++
	}
	if jsonOut {
		return a.writeJSON(map[string]any{"dismissed": dismissed})
	}
	fmt.Fprintln(a.stdout, i18n.TN("cli.dismissed_sources", dismissed))
	return nil
}

func resolveRescanTargets(svc *core.Service, selectors []string, all bool) ([]domain.TrackedSource, error) {
	if all {
		return svc.ListTrackedSources(), nil
	}
	seen := make(map[string]bool, len(selectors))
	out := make([]domain.TrackedSource, 0, len(selectors))
	for _, sel := range selectors {
		ts, err := svc.ResolveTrackedSource(sel)
		if err != nil {
			return nil, err
		}
		if !seen[ts.Key] {
			seen[ts.Key] = true
			out = append(out, ts)
		}
	}
	return out, nil
}

func printRescanHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  kitter rescan --list [--json]
  kitter rescan (<source|group>... | --all) [--dry-run] [--include-skipped] [--skill <name>...] [--group <group>] [--dismiss] [--json]

Options:
  --list, -l           List active rescannable sources and any pending new skills
  --all                Rescan all active tracked sources
  --dry-run            Scan and preview new/skipped/installed candidates without importing
  --include-skipped    Also import previously skipped or removed candidates
  --skill <name>       Import specific candidate skill(s) by name (including previously skipped)
  --group <group>      Override target group for imported skills
  --dismiss            Acknowledge and clear pending new skill alerts
`)
}
