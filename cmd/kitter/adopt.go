package main

import (
	"errors"
	"fmt"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/core/adoption"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

type adoptionOutput struct {
	Name           string                  `json:"name"`
	Source         string                  `json:"source"`
	Origin         domain.SkillOrigin      `json:"origin"`
	References     []domain.SkillReference `json:"references"`
	Issue          *string                 `json:"issue"`
	Conflict       bool                    `json:"conflict"`
	AlreadyManaged bool                    `json:"already_managed"`
	Selectable     bool                    `json:"selectable"`
}

func (a *appCtx) cmdAdopt(args []string) error {
	var sources []string
	var all, dryRun bool
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringSliceFlag("source", "", &sources)
	p.boolFlag("all", "", &all)
	p.boolFlag("dry-run", "", &dryRun)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter adopt [<roots>...] [--source <path>...] [--all] [--dry-run] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if all && len(sources) > 0 {
		return fmt.Errorf("cannot combine --all with --source: %w", domain.ErrInvalidArgument)
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	view, err := svc.ScanAdoption(a.ctx, pos...)
	if err != nil {
		return err
	}

	outputs := make([]adoptionOutput, 0, len(view.Items))
	for _, item := range view.Items {
		var issuePtr *string
		if item.Issue != "" {
			v := item.Issue
			issuePtr = &v
		}
		refs := item.Candidate.References
		if refs == nil {
			refs = []domain.SkillReference{}
		}
		outputs = append(outputs, adoptionOutput{
			Name:           item.Candidate.Name,
			Source:         item.Candidate.Source,
			Origin:         item.Origin,
			References:     refs,
			Issue:          issuePtr,
			Conflict:       item.Conflict,
			AlreadyManaged: item.AlreadyManaged,
			Selectable:     item.Selectable,
		})
	}

	// Scan-only mode when neither --all, --source, nor --dry-run is given.
	if !all && len(sources) == 0 && !dryRun {
		if jsonOut {
			return a.writeJSON(outputs)
		}
		if len(outputs) == 0 {
			fmt.Fprintln(a.stdout, i18n.T("cli.no_installations"))
			return nil
		}
		for _, item := range outputs {
			status := i18n.T("cli.ready")
			if item.AlreadyManaged {
				status = i18n.T("cli.managed")
			} else if item.Issue != nil {
				status = i18n.T("cli.unavailable")
			} else if item.Conflict {
				status = i18n.T("cli.choose_source")
			}
			fmt.Fprintf(a.stdout, "%-24s %-14s %s\n", item.Name, status, item.Source)
		}
		fmt.Fprintln(a.stdout, i18n.T("cli.adopt_hint"))
		return nil
	}

	var selected []domain.AdoptionCandidate
	if all || (dryRun && len(sources) == 0) {
		selected = core.SelectAllSelectableAdoption(view)
	} else {
		selected, err = core.SelectAdoptionBySources(view, sources)
		if err != nil {
			return err
		}
	}

	if dryRun {
		actions := make([]DryRunAction, 0, len(selected))
		for _, cand := range selected {
			actions = append(actions, DryRunAction{
				Op:     "adopt",
				Target: cand.Source,
				Detail: cand.Name,
			})
			for _, ref := range cand.References {
				if ref.Kind == domain.ReferenceLink {
					actions = append(actions, DryRunAction{
						Op:     "relink",
						Target: ref.Path,
						Detail: cand.Name,
					})
				}
			}
		}
		return WriteDryRun(a.stdout, jsonOut, "adopt", actions)
	}

	report, err := svc.AdoptCandidates(a.ctx, view.Raw, selected)
	if err != nil {
		return err
	}

	failures := make([]string, 0, len(report.Failures))
	for _, f := range report.Failures {
		failures = append(failures, fmt.Sprintf("%s: %s", f.Name, f.Error))
	}

	if jsonOut {
		adopted := report.Adopted
		if adopted == nil {
			adopted = []adoption.ImportResult{}
		}
		return a.writeJSON(map[string]any{
			"adopted":  adopted,
			"relinked": report.RelinkedCount,
			"failures": failures,
		})
	}
	return finishBatch(a.stdout, a.stderr, "cli.adopted_skills", len(report.Adopted), failures)
}
