package app

import (
	"context"
	"maps"

	"github.com/egoist/mygo/ui"
	"github.com/what1f/kitter/internal/domain"
	extsync "github.com/what1f/kitter/internal/ext/sync"
	"github.com/what1f/kitter/internal/platform"
)

// SyncStore manages Sync/Backup plugins, connection state, OAuth device flow,
// 3-way sync execution, snapshot versions, and pending conflict resolution.
type SyncStore struct {
	root *Store

	Plugins     *ui.Signal[[]domain.SyncPluginDescriptor]
	Diagnostics *ui.Signal[[]domain.PluginDiagnostic]
	Status      *ui.Signal[domain.SyncStatus]
	Versions    *ui.Signal[[]domain.SyncSnapshot]
	Conflicts   *ui.Signal[[]domain.SyncConflict]
	Syncing     *ui.Signal[bool]
	DeviceFlow  *ui.Signal[*domain.SyncDeviceFlowStart]
	LastError   *ui.Signal[string]
}

func newSyncStore(root *Store) *SyncStore {
	return &SyncStore{
		root:        root,
		Plugins:     ui.NewSignalFunc[[]domain.SyncPluginDescriptor](nil, nil),
		Diagnostics: ui.NewSignalFunc[[]domain.PluginDiagnostic](nil, nil),
		Status:      ui.NewSignal(domain.SyncStatus{State: domain.SyncStateDisconnected}),
		Versions:    ui.NewSignalFunc[[]domain.SyncSnapshot](nil, nil),
		Conflicts:   ui.NewSignalFunc[[]domain.SyncConflict](nil, nil),
		Syncing:     ui.NewSignal(false),
		DeviceFlow:  ui.NewSignalFunc[*domain.SyncDeviceFlowStart](nil, nil),
		LastError:   ui.NewSignal(""),
	}
}

// Refresh syncs local Sync plugin descriptors, diagnostics, connection status, and pending conflicts.
// Remote snapshot listing is intentionally fetched asynchronously via RefreshVersions or sync actions.
func (s *SyncStore) Refresh() error {
	plugins := append([]domain.SyncPluginDescriptor(nil), s.root.svc.ListSyncPlugins()...)
	diags := append([]domain.PluginDiagnostic(nil), s.root.svc.SyncDiagnostics()...)
	status, _ := s.root.svc.SyncStatus(context.Background())
	conflicts, _ := s.root.svc.ListSyncConflicts()
	conflictsCopy := append([]domain.SyncConflict(nil), conflicts...)

	s.root.Post(func() {
		s.Plugins.Set(plugins)
		s.Diagnostics.Set(diags)
		s.Status.Set(status)
		s.Conflicts.Set(conflictsCopy)
		if status.State == domain.SyncStateDisconnected || status.PluginID == "" {
			s.Versions.Set(nil)
		}
	})
	return nil
}

// RefreshVersions fetches restorable remote snapshots from the active Sync plugin.
func (s *SyncStore) RefreshVersions() <-chan error {
	return s.runOp(false, func() error {
		return s.loadVersions(context.Background())
	})
}

// Connect connects and activates pluginID with cfg (secrets stored via platform keychain).
func (s *SyncStore) Connect(pluginID string, cfg map[string]string) <-chan error {
	cfgCopy := maps.Clone(cfg)
	return s.runOp(true, func() error {
		if _, err := s.root.svc.ConnectSync(context.Background(), pluginID, cfgCopy); err != nil {
			return err
		}
		s.root.Post(func() { s.DeviceFlow.Set(nil) })
		if err := s.Refresh(); err != nil {
			return err
		}
		_ = s.loadVersionsIfSupported(context.Background())
		return nil
	})
}

// Disconnect disconnects pluginID (or the active plugin when empty) and clears its secrets.
func (s *SyncStore) Disconnect(pluginID string) <-chan error {
	return s.runOp(true, func() error {
		if err := s.root.svc.DisconnectSync(context.Background(), pluginID); err != nil {
			return err
		}
		s.root.Post(func() {
			s.DeviceFlow.Set(nil)
			s.Versions.Set(nil)
		})
		return s.Refresh()
	})
}

// StartDeviceFlow starts OAuth Device Flow for pluginID and publishes the user code to DeviceFlow.
func (s *SyncStore) StartDeviceFlow(pluginID string) <-chan error {
	return s.runOp(false, func() error {
		start, err := s.root.svc.StartSyncDeviceFlow(context.Background(), pluginID)
		if err != nil {
			return err
		}
		cp := start
		s.root.Post(func() { s.DeviceFlow.Set(&cp) })
		return nil
	})
}

// PollDeviceFlow polls OAuth Device Flow status for pluginID. When authorization completes,
// DeviceFlow is cleared and SyncStore refreshes automatically.
func (s *SyncStore) PollDeviceFlow(pluginID, deviceCode string) <-chan extsync.DeviceFlowPollResult {
	ch := make(chan extsync.DeviceFlowPollResult, 1)
	s.root.bgWG.Add(1)
	go func() {
		defer s.root.bgWG.Done()
		res, err := s.root.svc.PollSyncDeviceFlow(context.Background(), pluginID, deviceCode)
		if err != nil {
			if res.Status == "" {
				res.Status = "error"
			}
			if res.Error == "" {
				res.Error = err.Error()
			}
		}
		if res.Status == "complete" {
			s.root.Post(func() { s.DeviceFlow.Set(nil) })
			_ = s.Refresh()
			_ = s.loadVersionsIfSupported(context.Background())
		}
		ch <- res
		close(ch)
	}()
	return ch
}

// CancelDeviceFlow clears any in-progress OAuth Device Flow prompt.
func (s *SyncStore) CancelDeviceFlow() {
	s.root.Post(func() { s.DeviceFlow.Set(nil) })
}

// SyncNow executes a full 3-way sync cycle against the active Sync plugin and reloads all stores.
func (s *SyncStore) SyncNow() <-chan error {
	return s.runOp(true, func() error {
		ctx := context.Background()
		if _, err := s.root.svc.SyncNow(ctx); err != nil {
			_ = s.Refresh()
			return err
		}
		if err := s.refreshAfterDataChange(); err != nil {
			return err
		}
		_ = s.loadVersionsIfSupported(ctx)
		return nil
	})
}

// CreateSnapshot packs the current portable state and pushes a named backup snapshot.
func (s *SyncStore) CreateSnapshot(message string) <-chan error {
	return s.runOp(true, func() error {
		ctx := context.Background()
		if err := s.root.svc.CreateSyncSnapshot(ctx, message); err != nil {
			return err
		}
		if err := s.Refresh(); err != nil {
			return err
		}
		_ = s.loadVersionsIfSupported(ctx)
		return nil
	})
}

// RestoreVersion restores a historical snapshot and reloads library, presets, tags, and sources.
func (s *SyncStore) RestoreVersion(versionID string) <-chan error {
	return s.runOp(true, func() error {
		ctx := context.Background()
		if err := s.root.svc.RestoreSyncVersion(ctx, versionID); err != nil {
			return err
		}
		if err := s.refreshAfterDataChange(); err != nil {
			return err
		}
		_ = s.loadVersionsIfSupported(ctx)
		return nil
	})
}

// ResolveConflict resolves a pending per-skill sync conflict and reloads affected stores.
func (s *SyncStore) ResolveConflict(storageName string, choice domain.SyncConflictChoice) <-chan error {
	return s.runOp(true, func() error {
		if err := s.root.svc.ResolveSyncConflict(context.Background(), storageName, choice); err != nil {
			return err
		}
		return s.refreshAfterDataChange()
	})
}

// SetAutoSync toggles automatic background sync in sync.json.
func (s *SyncStore) SetAutoSync(enabled bool) <-chan error {
	return s.runOp(false, func() error {
		if err := s.root.svc.SetSyncAutoSync(enabled); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// SetDeviceName updates the human-readable device name persisted in sync.json.
func (s *SyncStore) SetDeviceName(name string) <-chan error {
	return s.runOp(false, func() error {
		if err := s.root.svc.SetSyncDeviceName(name); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// AddPluginFromLocal validates and installs a local .js Sync plugin.
func (s *SyncStore) AddPluginFromLocal(path string) <-chan error {
	return s.runOp(false, func() error {
		if _, err := s.root.svc.AddSyncPluginFromLocal(context.Background(), path); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// AddPluginFromGit clones a Git repository, validates discovered .js Sync plugin(s), and installs them.
func (s *SyncStore) AddPluginFromGit(repoURL, subPath string) <-chan error {
	return s.runOp(false, func() error {
		if _, err := s.root.svc.AddSyncPluginFromGit(context.Background(), repoURL, subPath); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// RemovePlugin deletes a user-installed Sync plugin by ID and reloads the registry.
func (s *SyncStore) RemovePlugin(id string) <-chan error {
	return s.runOp(false, func() error {
		if err := s.root.svc.RemoveSyncPlugin(context.Background(), id); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// ReloadPlugins reloads all built-in and user Sync plugins from disk.
func (s *SyncStore) ReloadPlugins() <-chan error {
	return s.runOp(false, func() error {
		if err := s.root.svc.ReloadSyncPlugins(context.Background()); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// OpenDir ensures the user Sync plugins directory exists and opens it in the OS file manager.
func (s *SyncStore) OpenDir() (string, error) {
	dir := s.root.svc.SyncPluginsDir()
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

func (s *SyncStore) loadVersions(ctx context.Context) error {
	versions, err := s.root.svc.ListSyncVersions(ctx)
	if err != nil {
		return err
	}
	cp := append([]domain.SyncSnapshot(nil), versions...)
	s.root.Post(func() { s.Versions.Set(cp) })
	return nil
}

func (s *SyncStore) loadVersionsIfSupported(ctx context.Context) error {
	status, err := s.root.svc.SyncStatus(ctx)
	if err != nil || status.PluginID == "" || status.State == domain.SyncStateDisconnected {
		s.root.Post(func() { s.Versions.Set(nil) })
		return nil
	}
	for _, p := range s.root.svc.ListSyncPlugins() {
		if p.ID == status.PluginID && p.SupportsVersions {
			return s.loadVersions(ctx)
		}
	}
	return nil
}

func (s *SyncStore) refreshAfterDataChange() error {
	s.root.syncFromCore()
	if err := s.Refresh(); err != nil {
		return err
	}
	_ = s.root.Skills.Refresh()
	_ = s.root.Projects.Refresh()
	_ = s.root.Presets.Refresh()
	_ = s.root.Sources.Refresh()
	_ = s.root.Settings.Refresh()
	return nil
}

func (s *SyncStore) runOp(markSyncing bool, fn func() error) <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() {
			if markSyncing {
				s.Syncing.Set(true)
			}
			s.LastError.Set("")
		})
		if markSyncing {
			defer s.root.Post(func() { s.Syncing.Set(false) })
		}
		if err := fn(); err != nil {
			s.reportError(err)
			return err
		}
		return nil
	})
}

func (s *SyncStore) reportError(err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	s.root.Post(func() { s.LastError.Set(msg) })
	s.root.Notify(ToastError, msg, "")
}
