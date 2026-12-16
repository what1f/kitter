package core

import (
	"context"
	"path/filepath"

	"github.com/what1f/kitter/internal/core/adoption"
	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// AdoptionScanView pairs raw scan output with canonical evaluated candidates and default selection.
type AdoptionScanView struct {
	Raw        *adoption.ScanResult
	Items      []adoption.EvaluatedCandidate
	DefaultIDs map[string]bool
	Skipped    []string
}

// ScanAdoption discovers scattered skill installations across explicitRoots (or HomeDir + known projects).
func (s *Service) ScanAdoption(ctx context.Context, explicitRoots ...string) (*AdoptionScanView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	scanner := s.adoption
	lib := s.lib
	cfg := s.cfg
	homeDir := s.homeDir
	s.mu.RUnlock()

	managed, err := lib.ListSummaries(ctx)
	if err != nil {
		return nil, err
	}

	var roots []string
	for _, r := range explicitRoots {
		if r == "" {
			continue
		}
		abs, err := filepath.Abs(r)
		if err != nil {
			return nil, err
		}
		roots = append(roots, abs)
	}

	res, err := scanner.Scan(ctx, adoption.ScanOptions{
		HomeDir:    homeDir,
		Projects:   config.ProjectPaths(cfg),
		Roots:      roots,
		LibraryDir: lib.LibraryDir(),
		Managed:    managed,
	})
	if err != nil {
		return nil, err
	}

	items := res.EvaluateCandidates()
	defaults := res.DefaultSelectedIDs()
	return &AdoptionScanView{
		Raw:        res,
		Items:      items,
		DefaultIDs: defaults,
		Skipped:    append([]string(nil), res.Skipped...),
	}, nil
}

// SelectAdoptionBySources returns candidates matching the given source paths from scan.
func SelectAdoptionBySources(scan *AdoptionScanView, sourcePaths []string) ([]domain.AdoptionCandidate, error) {
	if scan == nil || scan.Raw == nil {
		return nil, nil
	}
	wanted := make([]string, 0, len(sourcePaths))
	for _, p := range sourcePaths {
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		wanted = append(wanted, abs)
	}
	var selected []domain.AdoptionCandidate
	for _, c := range scan.Raw.Candidates {
		for _, w := range wanted {
			if platform.SamePath(c.Source, w) {
				selected = append(selected, c)
				break
			}
		}
	}
	return selected, nil
}

// SelectAllSelectableAdoption returns all unambiguously selectable candidates from scan.
func SelectAllSelectableAdoption(scan *AdoptionScanView) []domain.AdoptionCandidate {
	if scan == nil {
		return nil
	}
	var selected []domain.AdoptionCandidate
	for _, item := range scan.Items {
		if item.Selectable {
			selected = append(selected, item.Candidate)
		}
	}
	return selected
}

// AdoptCandidates imports selected candidates into the library and relinks Link references
// using the single shared LibraryImporter implementation.
func (s *Service) AdoptCandidates(
	ctx context.Context,
	scan *adoption.ScanResult,
	selected []domain.AdoptionCandidate,
) (adoption.AdoptReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(selected) == 0 {
		return adoption.AdoptReport{}, nil
	}

	importer := adoption.LibraryImporterFunc(func(_ context.Context, req adoption.ImportRequest) (adoption.ImportResult, error) {
		s.mu.Lock()
		defer s.mu.Unlock()

		lib := s.lib
		if req.ExistingStorage != "" {
			if p, err := lib.SkillPathByStorage(req.ExistingStorage); err == nil {
				return adoption.ImportResult{
					StorageName: req.ExistingStorage,
					LibraryPath: p,
				}, nil
			}
		}

		rec := domain.SkillRecord{
			Name:        req.Candidate.Name,
			Description: req.Candidate.Description,
			Origin:      req.Origin,
		}
		imported, err := lib.Import(req.Candidate.Source, rec)
		if err != nil {
			return adoption.ImportResult{}, err
		}
		storage := imported.EffectiveStorageName()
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

	return adoption.Adopt(ctx, scan, selected, importer)
}
