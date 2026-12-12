package app

import (
	"context"
	"errors"
	"maps"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/what1f/kitter/internal/core/adoption"
	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/domain"
)

// AdoptionStore manages asynchronous scanning of unmanaged on-disk skills,
// candidate selection, and executing adoption into the Kitter library.
type AdoptionStore struct {
	root *Store

	Scanning    *ui.Signal[bool]
	Adopting    *ui.Signal[bool]
	Candidates  *ui.Signal[[]domain.AdoptionCandidate]
	SelectedIDs *ui.Signal[map[string]bool]
	Skipped     *ui.Signal[[]string]
	LastReport  *ui.Signal[*adoption.AdoptReport]
	LastError   *ui.Signal[string]

	mu          sync.Mutex
	scanCancel  context.CancelFunc
	scanSeq     uint64
	lastScan    *adoption.ScanResult
	selectedIDs map[string]bool
}

func newAdoptionStore(root *Store) *AdoptionStore {
	return &AdoptionStore{
		root:        root,
		Scanning:    ui.NewSignal(false),
		Adopting:    ui.NewSignal(false),
		Candidates:  ui.NewSignalFunc[[]domain.AdoptionCandidate](nil, nil),
		SelectedIDs: ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil),
		Skipped:     ui.NewSignalFunc[[]string](nil, nil),
		LastReport:  ui.NewSignalFunc[*adoption.AdoptReport](nil, nil),
		LastError:   ui.NewSignal(""),
		selectedIDs: map[string]bool{},
	}
}

// CancelScan cancels any in-flight adoption discovery scan.
func (a *AdoptionStore) CancelScan() {
	a.mu.Lock()
	cancel := a.scanCancel
	a.scanCancel = nil
	a.scanSeq++
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	a.root.Post(func() { a.Scanning.Set(false) })
}

// StartScan cancels any prior scan and discovers unmanaged skills asynchronously.
// When explicitRoots is empty, HomeDir and all known recent projects are scanned.
func (a *AdoptionStore) StartScan(explicitRoots ...string) <-chan error {
	a.mu.Lock()
	if a.scanCancel != nil {
		a.scanCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.scanCancel = cancel
	a.scanSeq++
	seq := a.scanSeq
	a.mu.Unlock()

	rootsCopy := append([]string(nil), explicitRoots...)

	return a.root.runAsync(func() error {
		defer cancel()
		a.root.Post(func() {
			a.Scanning.Set(true)
			a.LastError.Set("")
		})

		a.root.mu.RLock()
		scanner := a.root.adoption
		lib := a.root.lib
		cfg := a.root.cfg
		homeDir := a.root.homeDir
		a.root.mu.RUnlock()

		managed, err := lib.ListSummaries(ctx)
		if err != nil {
			a.finishScanError(seq, err)
			return err
		}

		res, err := scanner.Scan(ctx, adoption.ScanOptions{
			HomeDir:    homeDir,
			Projects:   config.ProjectPaths(cfg),
			Roots:      rootsCopy,
			LibraryDir: lib.LibraryDir(),
			Managed:    managed,
		})

		a.mu.Lock()
		stale := a.scanSeq != seq
		if !stale {
			a.scanCancel = nil
		}
		a.mu.Unlock()
		if stale {
			return nil
		}

		if err != nil {
			if errors.Is(err, context.Canceled) {
				a.root.Post(func() { a.Scanning.Set(false) })
				return nil
			}
			a.reportError(err)
			a.root.Post(func() { a.Scanning.Set(false) })
			return err
		}

		sel := make(map[string]bool, len(res.Candidates))
		for _, c := range res.Candidates {
			if !c.InLibrary {
				sel[c.ID] = true
			}
		}

		a.mu.Lock()
		a.lastScan = res
		a.selectedIDs = maps.Clone(sel)
		a.mu.Unlock()

		cands := append([]domain.AdoptionCandidate(nil), res.Candidates...)
		skipped := append([]string(nil), res.Skipped...)
		a.root.Post(func() {
			a.Candidates.Set(cands)
			a.SelectedIDs.Set(sel)
			a.Skipped.Set(skipped)
			a.Scanning.Set(false)
		})
		return nil
	})
}

func (a *AdoptionStore) finishScanError(seq uint64, err error) {
	a.mu.Lock()
	stale := a.scanSeq != seq
	if !stale {
		a.scanCancel = nil
	}
	a.mu.Unlock()
	if stale {
		return
	}
	if !errors.Is(err, context.Canceled) {
		a.reportError(err)
	}
	a.root.Post(func() { a.Scanning.Set(false) })
}

// ToggleCandidate flips the checked state of candidate id.
func (a *AdoptionStore) ToggleCandidate(id string) {
	a.mu.Lock()
	if a.selectedIDs[id] {
		delete(a.selectedIDs, id)
	} else {
		a.selectedIDs[id] = true
	}
	snap := maps.Clone(a.selectedIDs)
	a.mu.Unlock()

	a.root.Post(func() { a.SelectedIDs.Set(snap) })
}

// SetCandidateSelected explicitly checks or unchecks candidate id.
func (a *AdoptionStore) SetCandidateSelected(id string, selected bool) {
	a.mu.Lock()
	if selected {
		a.selectedIDs[id] = true
	} else {
		delete(a.selectedIDs, id)
	}
	snap := maps.Clone(a.selectedIDs)
	a.mu.Unlock()

	a.root.Post(func() { a.SelectedIDs.Set(snap) })
}

// SelectAll checks every discovered candidate.
func (a *AdoptionStore) SelectAll() {
	a.mu.Lock()
	next := map[string]bool{}
	if a.lastScan != nil {
		for _, c := range a.lastScan.Candidates {
			next[c.ID] = true
		}
	}
	a.selectedIDs = maps.Clone(next)
	a.mu.Unlock()

	a.root.Post(func() { a.SelectedIDs.Set(next) })
}

// ClearSelection unchecks all candidates.
func (a *AdoptionStore) ClearSelection() {
	a.mu.Lock()
	a.selectedIDs = map[string]bool{}
	a.mu.Unlock()

	a.root.Post(func() { a.SelectedIDs.Set(map[string]bool{}) })
}

// AdoptSelected imports all checked candidates into the skill library, relinks
// any symlink/junction references, and refreshes SkillsStore and ProjectsStore.
func (a *AdoptionStore) AdoptSelected() <-chan error {
	return a.root.runAsync(func() error {
		a.mu.Lock()
		scan := a.lastScan
		selMap := maps.Clone(a.selectedIDs)
		a.mu.Unlock()

		if scan == nil || len(selMap) == 0 {
			return nil
		}

		var selected []domain.AdoptionCandidate
		for _, c := range scan.Candidates {
			if selMap[c.ID] {
				selected = append(selected, c)
			}
		}
		if len(selected) == 0 {
			return nil
		}

		a.root.Post(func() {
			a.Adopting.Set(true)
			a.LastError.Set("")
		})
		defer a.root.Post(func() { a.Adopting.Set(false) })

		importer := adoption.LibraryImporterFunc(func(_ context.Context, req adoption.ImportRequest) (adoption.ImportResult, error) {
			a.root.mu.Lock()
			defer a.root.mu.Unlock()

			lib := a.root.lib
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

		report, err := adoption.Adopt(context.Background(), scan, selected, importer)
		if err != nil {
			a.reportError(err)
			return err
		}

		// Mark adopted candidates as in-library and unselect them.
		adoptedByID := make(map[string]bool, len(selected))
		failedByID := make(map[string]bool, len(report.Failures))
		for _, f := range report.Failures {
			failedByID[f.CandidateID] = true
		}
		for _, c := range selected {
			if !failedByID[c.ID] {
				adoptedByID[c.ID] = true
			}
		}

		a.mu.Lock()
		for i := range scan.Candidates {
			if adoptedByID[scan.Candidates[i].ID] {
				scan.Candidates[i].InLibrary = true
				delete(a.selectedIDs, scan.Candidates[i].ID)
			}
		}
		updatedCands := append([]domain.AdoptionCandidate(nil), scan.Candidates...)
		updatedSel := maps.Clone(a.selectedIDs)
		a.mu.Unlock()

		reportCopy := report
		a.root.Post(func() {
			a.Candidates.Set(updatedCands)
			a.SelectedIDs.Set(updatedSel)
			a.LastReport.Set(&reportCopy)
		})

		if err := a.root.Skills.Refresh(); err != nil {
			a.reportError(err)
			return err
		}
		_ = a.root.Projects.Refresh()
		return nil
	})
}

func (a *AdoptionStore) reportError(err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	a.root.Post(func() { a.LastError.Set(msg) })
	a.root.Notify(ToastError, msg, "")
}
