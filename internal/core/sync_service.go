package core

import (
	"context"
	"fmt"
	"time"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/preset"
	coresync "github.com/what1f/kitter/internal/core/sync"
	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/domain"
	extsync "github.com/what1f/kitter/internal/ext/sync"
	"github.com/what1f/kitter/internal/platform"
)

const syncRepoLockTimeout = 30 * time.Second

// syncPluginBackend adapts *extsync.Registry + pluginID to coresync.Backend.
type syncPluginBackend struct {
	reg              *extsync.Registry
	pluginID         string
	pluginName       string
	supportsVersions bool
	deviceName       string
}

var _ coresync.Backend = (*syncPluginBackend)(nil)

func (b *syncPluginBackend) ID() string             { return b.pluginID }
func (b *syncPluginBackend) Name() string           { return b.pluginName }
func (b *syncPluginBackend) SupportsVersions() bool { return b.supportsVersions }

func (b *syncPluginBackend) Pull(ctx context.Context, stagingDir string) error {
	res, err := b.reg.Pull(ctx, b.pluginID, stagingDir)
	if err != nil {
		return err
	}
	if res.Empty {
		return domain.ErrNotFound
	}
	return nil
}

func (b *syncPluginBackend) Push(ctx context.Context, bundleDir string, message string) error {
	_, err := b.reg.Push(ctx, b.pluginID, bundleDir, extsync.PushMeta{
		Message:    message,
		DeviceName: b.deviceName,
	})
	return err
}

func (b *syncPluginBackend) ListVersions(ctx context.Context) ([]domain.SyncSnapshot, error) {
	return b.reg.ListVersions(ctx, b.pluginID)
}

func (b *syncPluginBackend) RestoreVersion(ctx context.Context, versionID string, stagingDir string) error {
	_, err := b.reg.RestoreVersion(ctx, b.pluginID, versionID, stagingDir)
	return err
}

// ListSyncPlugins returns descriptors for all loaded Sync plugins.
func (s *Service) ListSyncPlugins() []domain.SyncPluginDescriptor {
	s.mu.RLock()
	reg := s.syncReg
	s.mu.RUnlock()
	if reg == nil {
		return []domain.SyncPluginDescriptor{}
	}
	return reg.List()
}

// SyncDiagnostics returns load-time diagnostics for Sync plugins.
func (s *Service) SyncDiagnostics() []domain.PluginDiagnostic {
	s.mu.RLock()
	reg := s.syncReg
	s.mu.RUnlock()
	if reg == nil {
		return nil
	}
	return reg.Diagnostics()
}

// SyncPluginsDir returns the user Sync plugin directory under the active data directory.
func (s *Service) SyncPluginsDir() string {
	s.mu.RLock()
	dataDir := s.dataDir
	s.mu.RUnlock()
	return extsync.PluginDir(dataDir)
}

// AddSyncPluginFromLocal validates and installs a local .js Sync plugin.
func (s *Service) AddSyncPluginFromLocal(ctx context.Context, path string) (domain.SyncPluginDescriptor, error) {
	reg, ctx, err := s.requireSyncReg(ctx)
	if err != nil {
		return domain.SyncPluginDescriptor{}, err
	}
	return reg.AddFromLocal(ctx, path)
}

// AddSyncPluginFromGit clones a Git repository, validates discovered .js Sync plugin(s), and installs them.
func (s *Service) AddSyncPluginFromGit(ctx context.Context, repoURL, subPath string) ([]domain.SyncPluginDescriptor, error) {
	reg, ctx, err := s.requireSyncReg(ctx)
	if err != nil {
		return nil, err
	}
	return reg.AddFromGit(ctx, repoURL, subPath)
}

// RemoveSyncPlugin removes a user-installed Sync plugin by ID and reloads the registry.
func (s *Service) RemoveSyncPlugin(ctx context.Context, id string) error {
	reg, ctx, err := s.requireSyncReg(ctx)
	if err != nil {
		return err
	}
	return reg.Remove(ctx, id)
}

// ReloadSyncPlugins reloads all built-in and user Sync plugins from disk.
func (s *Service) ReloadSyncPlugins(ctx context.Context) error {
	reg, ctx, err := s.requireSyncReg(ctx)
	if err != nil {
		return err
	}
	return reg.Reload(ctx)
}

// SyncStatus returns the current status of the active Sync plugin including pending conflicts.
func (s *Service) SyncStatus(ctx context.Context) (domain.SyncStatus, error) {
	reg, ctx, err := s.requireSyncReg(ctx)
	if err != nil {
		return domain.SyncStatus{State: domain.SyncStateDisconnected}, err
	}
	s.mu.RLock()
	dataDir := s.dataDir
	s.mu.RUnlock()

	st, err := reg.Status(ctx, "")
	if pending, pErr := coresync.ListPendingConflicts(dataDir); pErr == nil {
		st.PendingConflicts = len(pending)
		if len(pending) > 0 && st.State == domain.SyncStateIdle {
			st.State = domain.SyncStateConflict
		}
	}
	return st, err
}

// ConnectSync connects and activates pluginID with cfg (secrets are stored via platform keychain).
func (s *Service) ConnectSync(ctx context.Context, pluginID string, cfg map[string]string) (domain.SyncStatus, error) {
	reg, ctx, err := s.requireSyncReg(ctx)
	if err != nil {
		return domain.SyncStatus{}, err
	}
	s.mu.RLock()
	dataDir := s.dataDir
	s.mu.RUnlock()

	st, err := reg.Connect(ctx, pluginID, cfg)
	if err != nil {
		return st, err
	}
	if pending, pErr := coresync.ListPendingConflicts(dataDir); pErr == nil {
		st.PendingConflicts = len(pending)
	}
	return st, nil
}

// DisconnectSync disconnects pluginID (or the active plugin when empty) and deletes its secrets.
func (s *Service) DisconnectSync(ctx context.Context, pluginID string) error {
	reg, ctx, err := s.requireSyncReg(ctx)
	if err != nil {
		return err
	}
	return reg.Disconnect(ctx, pluginID)
}

// StartSyncDeviceFlow initiates OAuth Device Flow for pluginID.
func (s *Service) StartSyncDeviceFlow(ctx context.Context, pluginID string) (domain.SyncDeviceFlowStart, error) {
	reg, ctx, err := s.requireSyncReg(ctx)
	if err != nil {
		return domain.SyncDeviceFlowStart{}, err
	}
	return reg.DeviceFlowStart(ctx, pluginID)
}

// PollSyncDeviceFlow polls OAuth Device Flow status and activates pluginID when completed.
func (s *Service) PollSyncDeviceFlow(ctx context.Context, pluginID, deviceCode string) (extsync.DeviceFlowPollResult, error) {
	reg, ctx, err := s.requireSyncReg(ctx)
	if err != nil {
		return extsync.DeviceFlowPollResult{}, err
	}
	return reg.DeviceFlowPoll(ctx, pluginID, deviceCode)
}

// SyncNow executes a full 3-way sync cycle against the active Sync plugin,
// reloads in-memory library/presets/tags/sources after remote changes, and records last sync time.
func (s *Service) SyncNow(ctx context.Context) (*coresync.SyncResult, error) {
	eng, backend, reg, settings, ctx, err := s.prepareSyncEngine(ctx)
	if err != nil {
		return nil, err
	}

	res, err := eng.SyncNow(ctx, backend)
	if err != nil {
		return res, err
	}
	if err := s.reloadStoresAfterSync(ctx, true); err != nil {
		return res, err
	}
	_ = reg.MarkSynced(settings.RemoteLabel, res.SyncedAt)
	return res, nil
}

// CreateSyncSnapshot packs the current portable state and pushes a named snapshot.
func (s *Service) CreateSyncSnapshot(ctx context.Context, message string) error {
	eng, backend, _, _, ctx, err := s.prepareSyncEngine(ctx)
	if err != nil {
		return err
	}
	return eng.CreateSnapshot(ctx, backend, message)
}

// ListSyncVersions lists restorable remote backup snapshots from the active Sync plugin.
func (s *Service) ListSyncVersions(ctx context.Context) ([]domain.SyncSnapshot, error) {
	eng, backend, _, _, ctx, err := s.prepareSyncEngine(ctx)
	if err != nil {
		return nil, err
	}
	return eng.ListVersions(ctx, backend)
}

// RestoreSyncVersion restores a historical snapshot (after saving a local safety snapshot)
// and reloads in-memory library, presets, tags, and sources.
func (s *Service) RestoreSyncVersion(ctx context.Context, versionID string) error {
	eng, backend, _, _, ctx, err := s.prepareSyncEngine(ctx)
	if err != nil {
		return err
	}
	if err := eng.RestoreVersion(ctx, backend, versionID); err != nil {
		return err
	}
	return s.reloadStoresAfterSync(ctx, true)
}

// ListSyncConflicts returns all unresolved per-skill sync conflicts.
func (s *Service) ListSyncConflicts() ([]domain.SyncConflict, error) {
	s.mu.RLock()
	dataDir := s.dataDir
	s.mu.RUnlock()
	return coresync.ListPendingConflicts(dataDir)
}

// ResolveSyncConflict resolves one pending sync conflict and reloads the library and tags.
func (s *Service) ResolveSyncConflict(ctx context.Context, storageName string, choice domain.SyncConflictChoice) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	dataDir := s.dataDir
	libDir := s.lib.LibraryDir()
	s.mu.RUnlock()

	lock, err := platform.AcquireRepoLock(dataDir, syncRepoLockTimeout)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()

	if err := coresync.ResolveConflict(dataDir, libDir, storageName, choice); err != nil {
		return err
	}
	return s.reloadStoresAfterSync(ctx, false)
}

// SetSyncAutoSync enables or disables automatic background sync in sync.json.
func (s *Service) SetSyncAutoSync(enabled bool) error {
	reg, _, err := s.requireSyncReg(context.Background())
	if err != nil {
		return err
	}
	return reg.SetAutoSync(enabled)
}

// SetSyncDeviceName updates the human-readable device name persisted in sync.json.
func (s *Service) SetSyncDeviceName(name string) error {
	reg, _, err := s.requireSyncReg(context.Background())
	if err != nil {
		return err
	}
	return reg.SetDeviceName(name)
}

func (s *Service) requireSyncReg(ctx context.Context) (*extsync.Registry, context.Context, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	reg := s.syncReg
	s.mu.RUnlock()
	if reg == nil {
		return nil, ctx, fmt.Errorf("sync plugin registry is not initialized: %w", domain.ErrInvalidArgument)
	}
	return reg, ctx, nil
}

func (s *Service) prepareSyncEngine(
	ctx context.Context,
) (*coresync.Engine, *syncPluginBackend, *extsync.Registry, domain.SyncSettings, context.Context, error) {
	reg, ctx, err := s.requireSyncReg(ctx)
	if err != nil {
		return nil, nil, nil, domain.SyncSettings{}, ctx, err
	}
	def, ok := reg.Active()
	if !ok {
		return nil, nil, nil, domain.SyncSettings{}, ctx, fmt.Errorf("no active sync plugin configured: %w", domain.ErrNotFound)
	}
	settings := reg.Settings()

	s.mu.RLock()
	dataDir := s.dataDir
	libDir := s.lib.LibraryDir()
	s.mu.RUnlock()

	eng := coresync.NewEngine(
		dataDir,
		libDir,
		coresync.WithDeviceName(settings.DeviceName),
		coresync.WithLock(func() (func(), error) {
			lock, err := platform.AcquireRepoLock(dataDir, syncRepoLockTimeout)
			if err != nil {
				return nil, err
			}
			return func() { _ = lock.Release() }, nil
		}),
	)
	backend := &syncPluginBackend{
		reg:              reg,
		pluginID:         def.ID,
		pluginName:       def.Spec.Name,
		supportsVersions: def.Spec.SupportsVersions,
		deviceName:       settings.DeviceName,
	}
	return eng, backend, reg, settings, ctx, nil
}

func (s *Service) reloadStoresAfterSync(ctx context.Context, reloadPlugins bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	lib, err := library.OpenWithAgents(s.dataDir, s.agents)
	if err != nil {
		return err
	}
	tagStore, err := tags.Load(s.dataDir)
	if err != nil {
		return err
	}
	s.linker.Bind(s.agents, lib, s.homeDir)
	s.linker.SetInstallMode(s.cfg.DefaultInstallMode)

	presetStore, err := preset.Open(s.dataDir, s.agents, s.linker)
	if err != nil {
		return err
	}
	presetStore.WithHomeDir(s.homeDir)

	s.lib = lib
	s.tags = tagStore
	s.presets = presetStore

	if reloadPlugins && s.sourceReg != nil {
		_ = s.sourceReg.Reload(ctx)
	}
	return nil
}
