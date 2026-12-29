package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// SourcesStore manages loaded Source plugins, ordering, enablement, user plugin lifecycle,
// tracked rescannable sources, and Source-plugin skill scan sessions.
type SourcesStore struct {
	root *Store

	Sources        *ui.Signal[[]domain.SourcePluginDescriptor]
	TrackedSources *ui.Signal[[]domain.TrackedSource]
	Diagnostics    *ui.Signal[[]domain.PluginDiagnostic]
	Busy           *ui.Signal[bool]
	LastError      *ui.Signal[string]
}

func newSourcesStore(root *Store) *SourcesStore {
	return &SourcesStore{
		root:           root,
		Sources:        ui.NewSignalFunc[[]domain.SourcePluginDescriptor](nil, nil),
		TrackedSources: ui.NewSignalFunc[[]domain.TrackedSource](nil, nil),
		Diagnostics:    ui.NewSignalFunc[[]domain.PluginDiagnostic](nil, nil),
		Busy:           ui.NewSignal(false),
		LastError:      ui.NewSignal(""),
	}
}

// Refresh syncs Source plugin descriptors, tracked rescannable sources, and diagnostics from core.Service.
func (s *SourcesStore) Refresh() error {
	list := append([]domain.SourcePluginDescriptor(nil), s.root.svc.ListSources()...)
	tracked := append([]domain.TrackedSource(nil), s.root.svc.ListTrackedSources()...)
	diags := append([]domain.PluginDiagnostic(nil), s.root.svc.SourceDiagnostics()...)
	s.root.Post(func() {
		s.Sources.Set(list)
		s.TrackedSources.Set(tracked)
		s.Diagnostics.Set(diags)
	})
	return nil
}

// RefreshTracked updates only TrackedSources from core.Service.
func (s *SourcesStore) RefreshTracked() {
	if s == nil || s.root == nil || s.root.svc == nil {
		return
	}
	tracked := append([]domain.TrackedSource(nil), s.root.svc.ListTrackedSources()...)
	s.root.Post(func() {
		s.TrackedSources.Set(tracked)
	})
}

// EnabledSources returns all currently enabled Source plugins in configured priority order.
func (s *SourcesStore) EnabledSources() []domain.SourcePluginDescriptor {
	all := s.root.svc.ListSources()
	out := make([]domain.SourcePluginDescriptor, 0, len(all))
	for _, desc := range all {
		if desc.Enabled {
			out = append(out, desc)
		}
	}
	return out
}

// SourceScanSession wraps *core.SourceScanSession so UI dialogs can preview discovered
// candidates and trigger an async import with automatic Store refresh.
type SourceScanSession struct {
	store *SourcesStore
	sess  *core.SourceScanSession
}

// ScanSource fetches candidate skills from sourceID (or auto-matches an enabled Source
// plugin when sourceID is empty). Call Close when finished.
func (s *SourcesStore) ScanSource(ctx context.Context, sourceID, input string) (*SourceScanSession, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	sess, err := s.root.svc.ScanSource(ctx, sourceID, input)
	if err != nil {
		return nil, err
	}
	return &SourceScanSession{store: s, sess: sess}, nil
}

// ScanSourceAsync runs ScanSource on the Store's tracked background worker and posts
// the result to the UI thread via onDone.
func (s *SourcesStore) ScanSourceAsync(
	ctx context.Context,
	sourceID, input string,
	onDone func(*SourceScanSession, error),
) {
	s.root.runAsync(func() error {
		sess, err := s.ScanSource(ctx, sourceID, input)
		s.root.Post(func() {
			if onDone != nil {
				onDone(sess, err)
			}
		})
		return nil
	})
}

// RescanTrackedSourceAsync rescans a tracked source by key on the Store's background worker.
func (s *SourcesStore) RescanTrackedSourceAsync(
	ctx context.Context,
	sourceKey string,
	onDone func(*SourceScanSession, domain.TrackedSource, error),
) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.root.runAsync(func() error {
		sess, ts, err := s.root.svc.RescanSource(ctx, sourceKey)
		var wrapped *SourceScanSession
		if err == nil && sess != nil {
			wrapped = &SourceScanSession{store: s, sess: sess}
		}
		s.root.Post(func() {
			if onDone != nil {
				onDone(wrapped, ts, err)
			}
		})
		return nil
	})
}

// DismissSourceNewSkills acknowledges pending new skills for sourceKey and refreshes tracked sources.
func (s *SourcesStore) DismissSourceNewSkills(sourceKey string) <-chan error {
	return s.runOp(func() error {
		if err := s.root.svc.DismissSourceNewSkills(sourceKey); err != nil {
			return err
		}
		s.root.syncFromCore()
		s.RefreshTracked()
		return nil
	})
}

// IsKnownSource reports whether this scan session matched a previously recorded source.
func (ss *SourceScanSession) IsKnownSource() bool {
	if ss == nil || ss.sess == nil || ss.sess.Result == nil {
		return false
	}
	return ss.sess.Result.IsKnownSource
}

// Result returns the underlying SourceFetchResult, or nil if closed/empty.
func (ss *SourceScanSession) Result() *domain.SourceFetchResult {
	if ss == nil || ss.sess == nil {
		return nil
	}
	return ss.sess.Result
}

// Candidates returns a copy of the discovered skill candidates.
func (ss *SourceScanSession) Candidates() []domain.SourceCandidate {
	if ss == nil || ss.sess == nil || ss.sess.Result == nil {
		return nil
	}
	return append([]domain.SourceCandidate(nil), ss.sess.Result.Candidates...)
}

// DefaultGroupName returns the suggested group name for imported skills.
func (ss *SourceScanSession) DefaultGroupName() string {
	if ss == nil || ss.sess == nil || ss.sess.Result == nil {
		return ""
	}
	return ss.sess.Result.DefaultGroupName
}

// SourceLabel returns the human-readable source label.
func (ss *SourceScanSession) SourceLabel() string {
	if ss == nil || ss.sess == nil || ss.sess.Result == nil {
		return ""
	}
	return ss.sess.Result.SourceLabel
}

// SourceID returns the ID of the Source plugin that produced this scan.
func (ss *SourceScanSession) SourceID() string {
	if ss == nil || ss.sess == nil || ss.sess.Result == nil {
		return ""
	}
	return ss.sess.Result.SourceID
}

// Import imports selected candidate names (or all when selectedNames is empty) into the
// library asynchronously and refreshes Skills and Projects stores.
func (ss *SourceScanSession) Import(selectedNames []string, groupName string) <-chan error {
	return ss.store.runOp(func() error {
		if ss == nil || ss.sess == nil {
			return fmt.Errorf("source scan session is empty: %w", domain.ErrInvalidArgument)
		}
		if _, err := ss.sess.Import(selectedNames, groupName); err != nil {
			return err
		}
		ss.store.root.syncFromCore()
		if err := ss.store.root.Skills.Refresh(); err != nil {
			return err
		}
		ss.store.RefreshTracked()
		_ = ss.store.root.Projects.Refresh()
		return nil
	})
}

// Close removes the temporary staging directory owned by this scan session.
func (ss *SourceScanSession) Close() error {
	if ss == nil || ss.sess == nil {
		return nil
	}
	return ss.sess.Close()
}

// Toggle enables or disables a Source plugin by ID and refreshes the list.
func (s *SourcesStore) Toggle(id string, enabled bool) <-chan error {
	return s.runOp(func() error {
		if err := s.root.svc.ToggleSource(context.Background(), id, enabled); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// Reorder updates the priority order of Source plugins and refreshes the list.
func (s *SourcesStore) Reorder(order []string) <-chan error {
	cp := append([]string(nil), order...)
	return s.runOp(func() error {
		if err := s.root.svc.ReorderSources(context.Background(), cp); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// Move reorders Source plugin id immediately before or after targetID.
func (s *SourcesStore) Move(id, targetID string, after bool) <-chan error {
	return s.runOp(func() error {
		if id == targetID {
			return nil
		}
		all := s.root.svc.ListSources()
		ids := make([]string, 0, len(all))
		hasID, hasTarget := false, false
		for _, d := range all {
			if d.ID == id {
				hasID = true
				continue
			}
			if d.ID == targetID {
				hasTarget = true
			}
			ids = append(ids, d.ID)
		}
		if !hasID {
			return fmt.Errorf("unknown source plugin %q: %w", id, domain.ErrNotFound)
		}
		if !hasTarget {
			return fmt.Errorf("unknown target source plugin %q: %w", targetID, domain.ErrNotFound)
		}
		idx := slices.Index(ids, targetID)
		if after {
			idx++
		}
		order := make([]string, 0, len(ids)+1)
		order = append(order, ids[:idx]...)
		order = append(order, id)
		order = append(order, ids[idx:]...)

		if err := s.root.svc.ReorderSources(context.Background(), order); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// AddFromLocal validates and installs a local .js Source plugin.
func (s *SourcesStore) AddFromLocal(path string) <-chan error {
	return s.runOp(func() error {
		if _, err := s.root.svc.AddSourceFromLocal(context.Background(), path); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// AddFromGit clones a Git repository, validates discovered .js Source plugin(s), and installs them.
func (s *SourcesStore) AddFromGit(repoURL, subPath string) <-chan error {
	return s.runOp(func() error {
		if _, err := s.root.svc.AddSourceFromGit(context.Background(), repoURL, subPath); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// Remove deletes a user-installed Source plugin by ID and reloads the registry.
func (s *SourcesStore) Remove(id string) <-chan error {
	return s.runOp(func() error {
		if err := s.root.svc.RemoveSource(context.Background(), id); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// Reload reloads all built-in and user Source plugins from disk.
func (s *SourcesStore) Reload() <-chan error {
	return s.runOp(func() error {
		if err := s.root.svc.ReloadSources(context.Background()); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// OpenDir ensures the user Source plugins directory exists and opens it in the OS file manager.
func (s *SourcesStore) OpenDir() (string, error) {
	dir := s.root.svc.SourcesDir()
	s.root.mu.RLock()
	opener := s.root.dirOpener
	s.root.mu.RUnlock()

	if err := platform.EnsureDir(dir); err != nil {
		return "", err
	}
	if opener != nil {
		if err := opener(dir); err != nil {
			return dir, err
		}
	}
	return dir, nil
}

func (s *SourcesStore) runOp(fn func() error) <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() {
			s.Busy.Set(true)
			s.LastError.Set("")
		})
		defer s.root.Post(func() { s.Busy.Set(false) })
		if err := fn(); err != nil {
			s.reportError(err)
			return err
		}
		return nil
	})
}

func (s *SourcesStore) reportError(err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	s.root.Post(func() { s.LastError.Set(msg) })
	s.root.Notify(ToastError, msg, "")
}
