package sync

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/jsrt"
	"github.com/what1f/kitter/internal/platform"
)

const preludeModuleName = "kitter-sync"

//go:embed prelude.js
var preludeJS string

// CallOptions supplies per-call host context for Sync plugin actions.
type CallOptions struct {
	WorkDir    string
	DeviceName string
	Config     map[string]string
	ProxyURL   string
}

// ConnectResult holds the remote label and updated non-secret config returned by connect().
type ConnectResult struct {
	RemoteLabel string            `json:"remoteLabel"`
	Config      map[string]string `json:"config,omitempty"`
}

// PullResult holds the revision and empty-remote indicator returned by pull() / restoreVersion().
type PullResult struct {
	Revision string `json:"revision"`
	Empty    bool   `json:"empty"`
}

// PushMeta provides commit/snapshot metadata to push(ctx, bundleDir, meta).
type PushMeta struct {
	Message    string `json:"message,omitempty"`
	DeviceName string `json:"deviceName,omitempty"`
	Summary    string `json:"summary,omitempty"`
}

// PushResult holds the new remote revision and whether remote changed.
type PushResult struct {
	Revision string `json:"revision"`
	Changed  bool   `json:"changed"`
}

// DeviceFlowPollResult reports OAuth Device Flow polling state.
type DeviceFlowPollResult struct {
	Status      string            `json:"status"` // "pending" | "complete" | "error"
	RemoteLabel string            `json:"remoteLabel,omitempty"`
	Config      map[string]string `json:"config,omitempty"`
	Error       string            `json:"error,omitempty"`
}

// Executor runs Sync plugin specs and actions on a shared CapabilityEngine.
type Executor struct {
	engine *jsrt.CapabilityEngine
}

// NewExecutor constructs a Sync plugin executor with default limits.
func NewExecutor() (*Executor, error) {
	return NewExecutorWithOptions(jsrt.DefaultCapabilityMemoryLimit, jsrt.DefaultCapabilityTimeout)
}

// NewExecutorWithOptions constructs a Sync plugin executor with custom limits.
func NewExecutorWithOptions(memoryLimit int64, timeout time.Duration) (*Executor, error) {
	eng, err := jsrt.NewCapabilityEngine(jsrt.CapabilityOptions{
		PreludeModule: preludeModuleName,
		PreludeSource: preludeJS,
		MemoryLimit:   memoryLimit,
		Timeout:       timeout,
	})
	if err != nil {
		return nil, err
	}
	return &Executor{engine: eng}, nil
}

// Describe evaluates a Sync plugin with I/O disabled and returns its validated Spec.
func (e *Executor) Describe(ctx context.Context, src PluginSource) (*Spec, error) {
	raw, err := e.engine.EvalCapabilityPlugin(ctx, src.Name, src.Code)
	if err != nil {
		return nil, err
	}
	return ParseSpec(raw)
}

func (e *Executor) invoke(
	ctx context.Context,
	def *PluginDef,
	action string,
	args []any,
	opts CallOptions,
	writeRoots []string,
	readRoots []string,
) ([]byte, error) {
	if def == nil || def.Spec == nil {
		return nil, fmt.Errorf("sync plugin is nil: %w", domain.ErrInvalidArgument)
	}
	if opts.WorkDir != "" {
		if err := platform.EnsureDir(opts.WorkDir); err != nil {
			return nil, err
		}
	}
	for _, w := range writeRoots {
		if strings.TrimSpace(w) != "" {
			if err := platform.EnsureDir(w); err != nil {
				return nil, err
			}
		}
	}

	argsJSON := make([][]byte, len(args))
	for i, a := range args {
		raw, err := json.Marshal(a)
		if err != nil {
			return nil, err
		}
		argsJSON[i] = raw
	}

	home, _ := platform.UserHome()
	cfgCopy := make(map[string]string, len(opts.Config))
	for k, v := range opts.Config {
		cfgCopy[k] = v
	}

	bridge := jsrt.CapabilityBridge{
		PluginID:   def.ID,
		StagingDir: opts.WorkDir,
		WriteRoots: writeRoots,
		ReadRoots:  readRoots,
		ProxyURL:   opts.ProxyURL,
		AllowIO:    true,
		HostInfo: map[string]any{
			"workDir":       opts.WorkDir,
			"config":        cfgCopy,
			"deviceName":    opts.DeviceName,
			"home":          home,
			"platform":      jsPlatformName(),
			"pluginId":      def.ID,
			"githubApiBase": strings.TrimSpace(os.Getenv("KITTER_GITHUB_API_BASE")),
			"oauthClientId": strings.TrimSpace(os.Getenv("KITTER_GITHUB_OAUTH_CLIENT_ID")),
		},
	}
	return e.engine.RunModuleAction(ctx, def.Source.Name, def.Source.Code, action, argsJSON, bridge)
}

// Status queries the plugin's current connection status.
func (e *Executor) Status(ctx context.Context, def *PluginDef, opts CallOptions) (domain.SyncStatus, error) {
	base := domain.SyncStatus{
		PluginID:   def.ID,
		PluginName: def.Spec.Name,
		State:      domain.SyncStateDisconnected,
		DeviceName: opts.DeviceName,
	}
	if !def.Spec.HasStatus {
		return base, nil
	}
	raw, err := e.invoke(ctx, def, "status", nil, opts, nil, nil)
	if err != nil {
		base.State = domain.SyncStateError
		base.LastError = err.Error()
		return base, err
	}
	var wire struct {
		State            domain.SyncState `json:"state"`
		RemoteLabel      string           `json:"remote_label"`
		RemoteLabelCamel string           `json:"remoteLabel"`
		LastError        string           `json:"last_error"`
		LastErrorCamel   string           `json:"lastError"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return base, err
	}
	if wire.State != "" {
		base.State = wire.State
	}
	base.RemoteLabel = firstNonEmpty(wire.RemoteLabel, wire.RemoteLabelCamel)
	base.LastError = firstNonEmpty(wire.LastError, wire.LastErrorCamel)
	return base, nil
}

// Connect invokes connect(ctx, cfg) on the Sync plugin.
func (e *Executor) Connect(ctx context.Context, def *PluginDef, cfg map[string]string, opts CallOptions) (ConnectResult, error) {
	if !def.Spec.HasConnect {
		return ConnectResult{Config: cfg}, nil
	}
	raw, err := e.invoke(ctx, def, "connect", []any{cfg}, opts, nil, nil)
	if err != nil {
		return ConnectResult{}, err
	}
	var wire struct {
		RemoteLabel      string            `json:"remote_label"`
		RemoteLabelCamel string            `json:"remoteLabel"`
		Config           map[string]string `json:"config"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return ConnectResult{}, err
	}
	return ConnectResult{
		RemoteLabel: firstNonEmpty(wire.RemoteLabel, wire.RemoteLabelCamel),
		Config:      wire.Config,
	}, nil
}

// Disconnect invokes disconnect(ctx) on the Sync plugin.
func (e *Executor) Disconnect(ctx context.Context, def *PluginDef, opts CallOptions) error {
	if !def.Spec.HasDisconnect {
		return nil
	}
	_, err := e.invoke(ctx, def, "disconnect", nil, opts, nil, nil)
	return err
}

// DeviceFlowStart begins an OAuth Device Flow authorization handshake.
func (e *Executor) DeviceFlowStart(ctx context.Context, def *PluginDef, opts CallOptions) (domain.SyncDeviceFlowStart, error) {
	if !def.Spec.HasDeviceFlowStart {
		return domain.SyncDeviceFlowStart{}, fmt.Errorf("sync plugin %q does not support OAuth device flow: %w", def.ID, domain.ErrInvalidArgument)
	}
	raw, err := e.invoke(ctx, def, "deviceFlowStart", nil, opts, nil, nil)
	if err != nil {
		return domain.SyncDeviceFlowStart{}, err
	}
	var res domain.SyncDeviceFlowStart
	if err := json.Unmarshal(raw, &res); err != nil {
		return domain.SyncDeviceFlowStart{}, err
	}
	return res, nil
}

// DeviceFlowPoll polls for completion of an OAuth Device Flow session.
func (e *Executor) DeviceFlowPoll(ctx context.Context, def *PluginDef, deviceCode string, opts CallOptions) (DeviceFlowPollResult, error) {
	if !def.Spec.HasDeviceFlowPoll {
		return DeviceFlowPollResult{}, fmt.Errorf("sync plugin %q does not support OAuth device flow: %w", def.ID, domain.ErrInvalidArgument)
	}
	raw, err := e.invoke(ctx, def, "deviceFlowPoll", []any{deviceCode}, opts, nil, nil)
	if err != nil {
		return DeviceFlowPollResult{}, err
	}
	var wire struct {
		Status           string            `json:"status"`
		RemoteLabel      string            `json:"remote_label"`
		RemoteLabelCamel string            `json:"remoteLabel"`
		Config           map[string]string `json:"config"`
		Error            string            `json:"error"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return DeviceFlowPollResult{}, err
	}
	return DeviceFlowPollResult{
		Status:      wire.Status,
		RemoteLabel: firstNonEmpty(wire.RemoteLabel, wire.RemoteLabelCamel),
		Config:      wire.Config,
		Error:       wire.Error,
	}, nil
}

// Pull downloads the remote sync bundle into stagingDir.
func (e *Executor) Pull(ctx context.Context, def *PluginDef, stagingDir string, opts CallOptions) (PullResult, error) {
	if strings.TrimSpace(stagingDir) == "" {
		return PullResult{}, fmt.Errorf("stagingDir is required: %w", domain.ErrInvalidArgument)
	}
	raw, err := e.invoke(ctx, def, "pull", []any{stagingDir}, opts, []string{stagingDir}, nil)
	if err != nil {
		return PullResult{}, err
	}
	var res PullResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return PullResult{}, err
	}
	return res, nil
}

// Push uploads bundleDir to the remote sync target.
func (e *Executor) Push(ctx context.Context, def *PluginDef, bundleDir string, meta PushMeta, opts CallOptions) (PushResult, error) {
	if strings.TrimSpace(bundleDir) == "" {
		return PushResult{}, fmt.Errorf("bundleDir is required: %w", domain.ErrInvalidArgument)
	}
	raw, err := e.invoke(ctx, def, "push", []any{bundleDir, meta}, opts, nil, []string{bundleDir})
	if err != nil {
		return PushResult{}, err
	}
	var res PushResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return PushResult{}, err
	}
	return res, nil
}

// ListVersions lists restorable remote backup snapshots.
func (e *Executor) ListVersions(ctx context.Context, def *PluginDef, opts CallOptions) ([]domain.SyncSnapshot, error) {
	if !def.Spec.SupportsVersions || !def.Spec.HasListVersions {
		return nil, nil
	}
	raw, err := e.invoke(ctx, def, "listVersions", nil, opts, nil, nil)
	if err != nil {
		return nil, err
	}
	var out []domain.SyncSnapshot
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// RestoreVersion extracts a historical snapshot into stagingDir.
func (e *Executor) RestoreVersion(ctx context.Context, def *PluginDef, versionID, stagingDir string, opts CallOptions) (PullResult, error) {
	if !def.Spec.SupportsVersions || !def.Spec.HasRestoreVersion {
		return PullResult{}, fmt.Errorf("sync plugin %q does not support version restore: %w", def.ID, domain.ErrInvalidArgument)
	}
	if strings.TrimSpace(stagingDir) == "" {
		return PullResult{}, fmt.Errorf("stagingDir is required: %w", domain.ErrInvalidArgument)
	}
	raw, err := e.invoke(ctx, def, "restoreVersion", []any{versionID, stagingDir}, opts, []string{stagingDir}, nil)
	if err != nil {
		return PullResult{}, err
	}
	var res PullResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return PullResult{}, err
	}
	return res, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func jsPlatformName() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	default:
		return "linux"
	}
}
