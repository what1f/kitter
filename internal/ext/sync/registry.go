package sync

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	gosync "sync"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// Registry manages built-in and user Sync plugins, settings in <dataDir>/sync.json
// (stripping secret fields into platform secrets), and plugin execution.
type Registry struct {
	mu          gosync.RWMutex
	dataDir     string
	exec        *Executor
	all         []*PluginDef
	byID        map[string]*PluginDef
	diagnostics []domain.PluginDiagnostic
	settings    domain.SyncSettings
}

// Load loads all built-in Sync plugins, user plugins in <dataDir>/sync/*.js,
// and <dataDir>/sync.json settings.
func Load(ctx context.Context, dataDir string) (*Registry, error) {
	exec, err := NewExecutor()
	if err != nil {
		return nil, err
	}
	return LoadWithExecutor(ctx, exec, dataDir)
}

// LoadWithExecutor loads a Sync Registry using a caller-supplied Executor.
func LoadWithExecutor(ctx context.Context, exec *Executor, dataDir string) (*Registry, error) {
	if exec == nil {
		var err error
		exec, err = NewExecutor()
		if err != nil {
			return nil, err
		}
	}
	reg := &Registry{
		dataDir: dataDir,
		exec:    exec,
	}
	if err := reg.Reload(ctx); err != nil {
		return nil, err
	}
	return reg, nil
}

// Reload re-scans built-in plugins, <dataDir>/sync/*.js, and <dataDir>/sync.json.
func (r *Registry) Reload(ctx context.Context) error {
	builtins, err := BuiltinPlugins()
	if err != nil {
		return err
	}
	var userFiles []string
	var diags []domain.PluginDiagnostic
	settings := defaultSettings()

	if r.dataDir != "" {
		userFiles, diags = scanUserPluginFiles(PluginDir(r.dataDir))
		if loaded, sErr := ReadSettings(r.dataDir); sErr != nil {
			diags = append(diags, domain.PluginDiagnostic{
				File:    SettingsPath(r.dataDir),
				Message: sErr.Error(),
			})
		} else {
			settings = loaded
		}
	}

	var defs []*PluginDef
	slotIdx := make(map[string]int, len(builtins))

	for _, src := range builtins {
		spec, err := r.exec.Describe(ctx, src)
		if err != nil {
			diags = append(diags, domain.PluginDiagnostic{File: src.Name, Message: err.Error()})
			continue
		}
		def := &PluginDef{ID: spec.ID, Spec: spec, Builtin: true, Source: src}
		slotIdx[spec.ID] = len(defs)
		defs = append(defs, def)
	}

	for _, filePath := range userFiles {
		raw, err := os.ReadFile(filePath)
		if err != nil {
			diags = append(diags, domain.PluginDiagnostic{File: filePath, Message: err.Error()})
			continue
		}
		src := PluginSource{Name: filePath, Code: string(raw)}
		spec, err := r.exec.Describe(ctx, src)
		if err != nil {
			diags = append(diags, domain.PluginDiagnostic{File: filePath, Message: err.Error()})
			continue
		}
		src.ID = spec.ID
		var origin *domain.PluginOrigin
		if orig, ok := settings.Origins[spec.ID]; ok {
			cp := orig
			origin = &cp
		}
		def := &PluginDef{
			ID:      spec.ID,
			Spec:    spec,
			Builtin: false,
			Path:    filePath,
			Origin:  origin,
			Source:  src,
		}
		if pos, exists := slotIdx[spec.ID]; exists {
			defs[pos] = def
		} else {
			slotIdx[spec.ID] = len(defs)
			defs = append(defs, def)
		}
	}

	byID := make(map[string]*PluginDef, len(defs))
	for _, d := range defs {
		byID[d.ID] = d
	}

	r.mu.Lock()
	r.all = defs
	r.byID = byID
	r.diagnostics = diags
	r.settings = settings
	r.mu.Unlock()
	return nil
}

// List returns descriptors for all loaded Sync plugins.
func (r *Registry) List() []domain.SyncPluginDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.SyncPluginDescriptor, 0, len(r.all))
	for _, d := range r.all {
		out = append(out, d.Descriptor())
	}
	return out
}

// Get returns a loaded Sync plugin by ID.
func (r *Registry) Get(id string) (*PluginDef, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.byID[strings.TrimSpace(id)]
	return d, ok
}

// Active returns the currently connected Sync plugin, if any.
func (r *Registry) Active() (*PluginDef, bool) {
	r.mu.RLock()
	activeID := r.settings.ActivePlugin
	d, ok := r.byID[activeID]
	r.mu.RUnlock()
	return d, ok
}

// Settings returns a snapshot of the persisted SyncSettings (never contains secrets).
func (r *Registry) Settings() domain.SyncSettings {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.settings
}

// Diagnostics returns load-time plugin diagnostics.
func (r *Registry) Diagnostics() []domain.PluginDiagnostic {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]domain.PluginDiagnostic(nil), r.diagnostics...)
}

func (r *Registry) resolvePlugin(pluginID string) (*PluginDef, error) {
	id := strings.TrimSpace(pluginID)
	if id == "" {
		r.mu.RLock()
		id = r.settings.ActivePlugin
		r.mu.RUnlock()
	}
	if id == "" {
		return nil, fmt.Errorf("no active sync plugin configured: %w", domain.ErrNotFound)
	}
	def, ok := r.Get(id)
	if !ok {
		return nil, fmt.Errorf("sync plugin %q not found: %w", id, domain.ErrNotFound)
	}
	return def, nil
}

func (r *Registry) callOptions(def *PluginDef) CallOptions {
	r.mu.RLock()
	s := r.settings
	r.mu.RUnlock()

	cfg := make(map[string]string)
	if saved, ok := s.PluginConfigs[def.ID]; ok {
		for k, v := range saved {
			cfg[k] = v
		}
	}
	workDir := ""
	if r.dataDir != "" {
		workDir = WorkDir(r.dataDir, def.ID)
	}
	return CallOptions{
		WorkDir:    workDir,
		DeviceName: s.DeviceName,
		Config:     cfg,
	}
}

// Status returns the current SyncStatus for pluginID (or the active plugin when empty).
func (r *Registry) Status(ctx context.Context, pluginID string) (domain.SyncStatus, error) {
	r.mu.RLock()
	s := r.settings
	r.mu.RUnlock()

	if strings.TrimSpace(pluginID) == "" && s.ActivePlugin == "" {
		return domain.SyncStatus{
			State:      domain.SyncStateDisconnected,
			DeviceName: s.DeviceName,
			AutoSync:   s.AutoSync,
		}, nil
	}
	def, err := r.resolvePlugin(pluginID)
	if err != nil {
		return domain.SyncStatus{State: domain.SyncStateDisconnected, DeviceName: s.DeviceName}, err
	}
	st, err := r.exec.Status(ctx, def, r.callOptions(def))
	st.AutoSync = s.AutoSync
	st.LastSyncAt = s.LastSyncAt
	if st.RemoteLabel == "" {
		st.RemoteLabel = s.RemoteLabel
	}
	return st, err
}

// Connect stores secret fields via platform secrets, calls plugin connect(), and
// persists ONLY non-secret config to <dataDir>/sync.json.
func (r *Registry) Connect(ctx context.Context, pluginID string, cfg map[string]string) (domain.SyncStatus, error) {
	def, err := r.resolvePlugin(pluginID)
	if err != nil {
		return domain.SyncStatus{}, err
	}

	secretKeys := def.Spec.SecretKeys()
	cleanCfg := make(map[string]string, len(cfg))
	for k, v := range cfg {
		if secretKeys[k] {
			if strings.TrimSpace(v) != "" {
				if err := platform.SaveSecret(def.ID, k, v); err != nil {
					return domain.SyncStatus{}, fmt.Errorf("save secret %q: %w", k, err)
				}
			}
			continue
		}
		cleanCfg[k] = v
	}

	opts := r.callOptions(def)
	for k, v := range cleanCfg {
		opts.Config[k] = v
	}
	res, err := r.exec.Connect(ctx, def, cleanCfg, opts)
	if err != nil {
		return domain.SyncStatus{}, err
	}

	finalCfg := make(map[string]string)
	for k, v := range cleanCfg {
		if !secretKeys[k] {
			finalCfg[k] = v
		}
	}
	for k, v := range res.Config {
		if !secretKeys[k] {
			finalCfg[k] = v
		}
	}

	if err := r.persistActiveConnection(def.ID, res.RemoteLabel, finalCfg); err != nil {
		return domain.SyncStatus{}, err
	}
	return r.Status(ctx, def.ID)
}

// Disconnect disconnects the plugin, deletes its stored secrets, and clears active state.
func (r *Registry) Disconnect(ctx context.Context, pluginID string) error {
	def, err := r.resolvePlugin(pluginID)
	if err != nil {
		return err
	}
	_ = r.exec.Disconnect(ctx, def, r.callOptions(def))
	for k := range def.Spec.SecretKeys() {
		_ = platform.DeleteSecret(def.ID, k)
	}
	_ = platform.DeleteSecret(def.ID, "token")

	r.mu.Lock()
	s := r.settings
	if s.ActivePlugin == def.ID {
		s.ActivePlugin = ""
		s.RemoteLabel = ""
	}
	delete(s.PluginConfigs, def.ID)
	r.settings = s
	r.mu.Unlock()

	if r.dataDir != "" {
		return WriteSettings(r.dataDir, s)
	}
	return nil
}

// DeviceFlowStart initiates OAuth Device Flow on pluginID.
func (r *Registry) DeviceFlowStart(ctx context.Context, pluginID string) (domain.SyncDeviceFlowStart, error) {
	def, err := r.resolvePlugin(pluginID)
	if err != nil {
		return domain.SyncDeviceFlowStart{}, err
	}
	return r.exec.DeviceFlowStart(ctx, def, r.callOptions(def))
}

// DeviceFlowPoll polls OAuth Device Flow and activates the plugin when complete.
func (r *Registry) DeviceFlowPoll(ctx context.Context, pluginID, deviceCode string) (DeviceFlowPollResult, error) {
	def, err := r.resolvePlugin(pluginID)
	if err != nil {
		return DeviceFlowPollResult{}, err
	}
	res, err := r.exec.DeviceFlowPoll(ctx, def, deviceCode, r.callOptions(def))
	if err != nil {
		return res, err
	}
	if res.Status == "complete" {
		secretKeys := def.Spec.SecretKeys()
		cleanCfg := make(map[string]string, len(res.Config))
		for k, v := range res.Config {
			if !secretKeys[k] {
				cleanCfg[k] = v
			}
		}
		if err := r.persistActiveConnection(def.ID, res.RemoteLabel, cleanCfg); err != nil {
			return res, err
		}
	}
	return res, nil
}

// Pull downloads the remote sync bundle into stagingDir.
func (r *Registry) Pull(ctx context.Context, pluginID, stagingDir string) (PullResult, error) {
	def, err := r.resolvePlugin(pluginID)
	if err != nil {
		return PullResult{}, err
	}
	return r.exec.Pull(ctx, def, stagingDir, r.callOptions(def))
}

// Push uploads bundleDir to the remote sync target.
func (r *Registry) Push(ctx context.Context, pluginID, bundleDir string, meta PushMeta) (PushResult, error) {
	def, err := r.resolvePlugin(pluginID)
	if err != nil {
		return PushResult{}, err
	}
	opts := r.callOptions(def)
	if meta.DeviceName == "" {
		meta.DeviceName = opts.DeviceName
	}
	return r.exec.Push(ctx, def, bundleDir, meta, opts)
}

// ListVersions returns restorable remote snapshots for pluginID (or active plugin).
func (r *Registry) ListVersions(ctx context.Context, pluginID string) ([]domain.SyncSnapshot, error) {
	def, err := r.resolvePlugin(pluginID)
	if err != nil {
		return nil, err
	}
	return r.exec.ListVersions(ctx, def, r.callOptions(def))
}

// RestoreVersion restores versionID into stagingDir.
func (r *Registry) RestoreVersion(ctx context.Context, pluginID, versionID, stagingDir string) (PullResult, error) {
	def, err := r.resolvePlugin(pluginID)
	if err != nil {
		return PullResult{}, err
	}
	return r.exec.RestoreVersion(ctx, def, versionID, stagingDir, r.callOptions(def))
}

func (r *Registry) persistActiveConnection(pluginID, remoteLabel string, cleanCfg map[string]string) error {
	r.mu.Lock()
	s := normalizeSettings(r.settings)
	s.ActivePlugin = pluginID
	if remoteLabel != "" {
		s.RemoteLabel = remoteLabel
	}
	s.PluginConfigs[pluginID] = cleanCfg
	r.settings = s
	r.mu.Unlock()

	if r.dataDir != "" {
		return WriteSettings(r.dataDir, s)
	}
	return nil
}

func userPluginPath(dataDir, id string) string {
	return filepath.Join(PluginDir(dataDir), id+".js")
}
