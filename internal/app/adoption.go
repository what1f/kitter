package app

import (
	"context"
	"errors"
	"maps"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/core/adoption"
	"github.com/what1f/kitter/internal/domain"
)

// AdoptionStore manages asynchronous UI state for scanning and adopting unmanaged skills.
// All scanning, selectability/conflict evaluation, and adoption execution live in core.Service.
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
	lastView    *core.AdoptionScanView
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

// StartScan cancels any prior scan and discovers unmanaged skills asynchronously via core.Service.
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

		view, err := a.root.svc.ScanAdoption(ctx, rootsCopy...)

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

		sel := maps.Clone(view.DefaultIDs)
		if sel == nil {
			sel = map[string]bool{}
		}

		a.mu.Lock()
		a.lastView = view
		a.selectedIDs = maps.Clone(sel)
		a.mu.Unlock()

		cands := append([]domain.AdoptionCandidate(nil), view.Raw.Candidates...)
		skipped := append([]string(nil), view.Skipped...)
		a.root.Post(func() {
			a.Candidates.Set(cands)
			a.SelectedIDs.Set(sel)
			a.Skipped.Set(skipped)
			a.Scanning.Set(false)
		})
		return nil
	})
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

// SelectAll checks every unambiguously selectable candidate from the core scan.
func (a *AdoptionStore) SelectAll() {
	a.mu.Lock()
	next := map[string]bool{}
	if a.lastView != nil {
		for id, ok := range a.lastView.DefaultIDs {
			if ok {
				next[id] = true
			}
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

// AdoptSelected delegates adoption and relinking to core.Service and refreshes UI stores.
func (a *AdoptionStore) AdoptSelected() <-chan error {
	return a.root.runAsync(func() error {
		a.mu.Lock()
		view := a.lastView
		selMap := maps.Clone(a.selectedIDs)
		a.mu.Unlock()

		if view == nil || view.Raw == nil || len(selMap) == 0 {
			return nil
		}

		var selected []domain.AdoptionCandidate
		for _, c := range view.Raw.Candidates {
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

		report, err := a.root.svc.AdoptCandidates(context.Background(), view.Raw, selected)
		if err != nil {
			a.reportError(err)
			return err
		}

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
		for i := range view.Raw.Candidates {
			if adoptedByID[view.Raw.Candidates[i].ID] {
				view.Raw.Candidates[i].InLibrary = true
				delete(a.selectedIDs, view.Raw.Candidates[i].ID)
			}
		}
		updatedCands := append([]domain.AdoptionCandidate(nil), view.Raw.Candidates...)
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
