package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core/adoption"
	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

type adoptionOutput struct {
	ID             string                  `json:"id"`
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
	var all bool
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringSliceFlag("source", "", &sources)
	p.boolFlag("all", "", &all)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter adopt [<roots>...] [--source <path>...] [--all] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if all && len(sources) > 0 {
		return fmt.Errorf("cannot combine --all with --source")
	}

	reg, err := a.registry()
	if err != nil {
		return err
	}
	lib, err := a.library()
	if err != nil {
		return err
	}
	home, err := platform.UserHome()
	if err != nil {
		return err
	}
	managed, err := lib.ListSummaries(a.ctx)
	if err != nil {
		return err
	}

	var roots []string
	for _, r := range pos {
		abs, err := canonicalProject(r)
		if err != nil {
			return err
		}
		roots = append(roots, abs)
	}

	scanner := adoption.NewScanner(reg)
	scanRes, err := scanner.Scan(a.ctx, adoption.ScanOptions{
		HomeDir:    home,
		Projects:   config.ProjectPaths(lib.Config),
		Roots:      roots,
		LibraryDir: lib.LibraryDir(),
		Managed:    managed,
	})
	if err != nil {
		return err
	}

	// Count duplicate candidate names to flag naming conflicts.
	nameCounts := map[string]int{}
	for _, c := range scanRes.Candidates {
		nameCounts[c.Name]++
	}

	outputs := make([]adoptionOutput, 0, len(scanRes.Candidates))
	for _, c := range scanRes.Candidates {
		detail := scanRes.Details[c.ID]
		var issuePtr *string
		if detail.Issue != "" {
			v := detail.Issue
			issuePtr = &v
		}
		conflict := nameCounts[c.Name] > 1
		alreadyManaged := c.InLibrary || detail.ExistingStorage != ""
		selectable := detail.Issue == "" && !conflict && !alreadyManaged
		refs := c.References
		if refs == nil {
			refs = []domain.SkillReference{}
		}
		outputs = append(outputs, adoptionOutput{
			ID:             c.ID,
			Name:           c.Name,
			Source:         c.Source,
			Origin:         detail.Origin,
			References:     refs,
			Issue:          issuePtr,
			Conflict:       conflict,
			AlreadyManaged: alreadyManaged,
			Selectable:     selectable,
		})
	}

	// Scan-only mode when neither --all nor --source is given.
	if !all && len(sources) == 0 {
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

	// Select candidates to adopt.
	var selected []domain.AdoptionCandidate
	if all {
		for i, c := range scanRes.Candidates {
			if outputs[i].Selectable {
				selected = append(selected, c)
			}
		}
	} else {
		wanted := make([]string, 0, len(sources))
		for _, s := range sources {
			abs, err := filepath.Abs(s)
			if err != nil {
				return err
			}
			wanted = append(wanted, abs)
		}
		for _, target := range wanted {
			matched := false
			for _, c := range scanRes.Candidates {
				if platform.SamePath(c.Source, target) {
					selected = append(selected, c)
					matched = true
					break
				}
			}
			if !matched {
				return fmt.Errorf("adoption source %q was not found in scan results", target)
			}
		}
	}

	importer := adoption.LibraryImporterFunc(func(_ context.Context, req adoption.ImportRequest) (adoption.ImportResult, error) {
		origin := req.Origin
		if origin.Type == "" {
			origin = domain.SkillOrigin{
				Type:        domain.OriginLocal,
				Path:        req.Candidate.Source,
				SourceRoot:  filepath.Dir(req.Candidate.Source),
				InstallMode: domain.LocalInstallCopy,
			}
		}
		rec, err := lib.Import(req.Candidate.Source, domain.SkillRecord{
			Name:   req.Candidate.Name,
			Origin: origin,
		})
		if err != nil {
			return adoption.ImportResult{}, err
		}
		storage := rec.EffectiveStorageName()
		_ = lib.SetAdoptedSource(storage, domain.AdoptedSource{
			Source:     req.Candidate.Source,
			References: req.Candidate.References,
		})
		libPath, err := lib.SkillPathByStorage(storage)
		if err != nil {
			return adoption.ImportResult{}, err
		}
		return adoption.ImportResult{
			StorageName: storage,
			LibraryPath: libPath,
		}, nil
	})

	report, err := adoption.Adopt(a.ctx, scanRes, selected, importer)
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
			"adopted":        adopted,
			"relinked_count": report.RelinkedCount,
			"failures":       failures,
		})
	}
	if len(failures) > 0 {
		return fmt.Errorf("%s", i18n.TN("cli.operations_failed", len(failures), "failures", strings.Join(failures, "; ")))
	}
	fmt.Fprintf(a.stdout, "Adopted %d skill(s), relinked %d reference(s)\n", len(report.Adopted), report.RelinkedCount)
	return nil
}
