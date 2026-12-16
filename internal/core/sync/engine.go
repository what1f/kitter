package sync

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// Backend is the backend-agnostic sync storage port implemented by Sync plugins or native adapters.
type Backend interface {
	ID() string
	Name() string
	SupportsVersions() bool
	Pull(ctx context.Context, stagingDir string) error
	Push(ctx context.Context, bundleDir string, message string) error
	ListVersions(ctx context.Context) ([]domain.SyncSnapshot, error)
	RestoreVersion(ctx context.Context, versionID string, stagingDir string) error
}

// EngineOption configures an Engine instance.
type EngineOption func(*Engine)

// WithLock registers an optional repository lock callback acquired around mutating sync operations.
func WithLock(fn func() (func(), error)) EngineOption {
	return func(e *Engine) { e.lockFn = fn }
}

// WithDeviceName overrides the device identifier embedded into packed sync bundles.
func WithDeviceName(name string) EngineOption {
	return func(e *Engine) {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			e.deviceName = trimmed
		}
	}
}

// SyncResult summarizes one completed SyncNow cycle.
type SyncResult struct {
	Pulled          int                   `json:"pulled"`
	Pushed          bool                  `json:"pushed"`
	Merged          int                   `json:"merged"`
	Deleted         int                   `json:"deleted"`
	Conflicts       []domain.SyncConflict `json:"conflicts"`
	SkippedTooLarge []string              `json:"skipped_too_large,omitempty"`
	SyncedAt        uint64                `json:"synced_at"`
}

// Engine orchestrates portable bundle packing, 3-way skill merges, and version snapshots.
type Engine struct {
	dataDir    string
	libraryDir string
	deviceName string
	lockFn     func() (func(), error)
}

// NewEngine creates a Sync Engine targeting dataDir and libraryDir.
func NewEngine(dataDir, libraryDir string, opts ...EngineOption) *Engine {
	host, _ := os.Hostname()
	if strings.TrimSpace(host) == "" {
		host = "unknown-device"
	}
	e := &Engine{dataDir: filepath.Clean(dataDir), libraryDir: filepath.Clean(libraryDir), deviceName: host}
	for _, opt := range opts {
		if opt != nil {
			opt(e)
		}
	}
	return e
}

// SyncNow executes pack local -> pull remote -> 3-way merge -> apply non-conflicted -> push merged -> save base.
func (e *Engine) SyncNow(ctx context.Context, backend Backend) (*SyncResult, error) {
	ctx, unlock, err := e.beginLocked(ctx, backend)
	if err != nil {
		return nil, err
	}
	defer unlock()

	var res *SyncResult
	err = withTempDir("kitter-sync-*", func(workDir string) error {
		localDir, remoteDir, pushDir := filepath.Join(workDir, "local"), filepath.Join(workDir, "remote"), filepath.Join(workDir, "push")
		localManifest, err := PackBundle(e.dataDir, e.libraryDir, localDir, e.deviceName)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("%v: %w", err, domain.ErrCanceled)
		}
		remoteManifest, remoteEmpty, err := pullRemoteManifest(ctx, backend, remoteDir)
		if err != nil {
			return err
		}
		baseManifest, err := readBaseManifest(e.dataDir, backend.ID())
		if err != nil {
			return err
		}
		plan := PlanMerge(baseManifest, localManifest, remoteManifest)
		res = &SyncResult{
			Conflicts:       append([]domain.SyncConflict(nil), plan.Conflicts...),
			SkippedTooLarge: collectSkippedTooLarge(localManifest),
		}
		conflicted := map[string]bool{}
		if err := e.applyPlan(plan, remoteDir, res, conflicted); err != nil {
			return err
		}
		if !remoteEmpty && plan.LocalChanged {
			if err := applyPortableExtras(remoteDir, e.dataDir); err != nil {
				return err
			}
		}
		if err := SavePendingConflicts(e.dataDir, plan.Conflicts); err != nil {
			return err
		}
		mergedManifest, err := PackBundle(e.dataDir, e.libraryDir, pushDir, e.deviceName)
		if err != nil {
			return err
		}
		if plan.RemoteChanged || remoteEmpty {
			if err := preserveConflictedRemoteInBundle(pushDir, remoteDir, mergedManifest, remoteManifest, conflicted); err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("%v: %w", err, domain.ErrCanceled)
			}
			if err := backend.Push(ctx, pushDir, fmt.Sprintf("sync from %s", e.deviceName)); err != nil {
				return err
			}
			res.Pushed = true
		}
		res.SyncedAt = uint64(time.Now().UnixMilli())
		return platform.SaveJSON(baseManifestPath(e.dataDir, backend.ID()), buildNextBaseManifest(baseManifest, mergedManifest, conflicted))
	})
	return res, err
}

// CreateSnapshot packs the current local library and pushes a named snapshot to backend.
func (e *Engine) CreateSnapshot(ctx context.Context, backend Backend, msg string) error {
	ctx, unlock, err := e.beginLocked(ctx, backend)
	if err != nil {
		return err
	}
	defer unlock()

	return withTempDir("kitter-snap-*", func(workDir string) error {
		if _, err := PackBundle(e.dataDir, e.libraryDir, workDir, e.deviceName); err != nil {
			return err
		}
		if strings.TrimSpace(msg) == "" {
			msg = fmt.Sprintf("snapshot from %s", e.deviceName)
		}
		return backend.Push(ctx, workDir, msg)
	})
}

// ListVersions queries the backend for restorable snapshots.
func (e *Engine) ListVersions(ctx context.Context, backend Backend) ([]domain.SyncSnapshot, error) {
	ctx, err := validateBackendCtx(ctx, backend)
	if err != nil {
		return nil, err
	}
	return backend.ListVersions(ctx)
}

// RestoreVersion restores a historical snapshot after saving a local safety snapshot first.
func (e *Engine) RestoreVersion(ctx context.Context, backend Backend, versionID string) error {
	if strings.TrimSpace(versionID) == "" {
		return fmt.Errorf("versionID is required: %w", domain.ErrInvalidArgument)
	}
	ctx, unlock, err := e.beginLocked(ctx, backend)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := SaveSafetySnapshot(e.dataDir, e.libraryDir, "pre-restore"); err != nil {
		return err
	}
	return withTempDir("kitter-restore-*", func(stagingDir string) error {
		if err := backend.RestoreVersion(ctx, versionID, stagingDir); err != nil {
			return err
		}
		manifest, err := ReadBundleManifest(stagingDir)
		if err != nil {
			return err
		}
		if err := e.applyRestoredManifest(stagingDir, manifest); err != nil {
			return err
		}
		if err := applyPortableExtras(stagingDir, e.dataDir); err != nil {
			return err
		}
		_ = SavePendingConflicts(e.dataDir, nil)
		return platform.SaveJSON(baseManifestPath(e.dataDir, backend.ID()), manifest)
	})
}

func (e *Engine) applyRestoredManifest(stagingDir string, manifest *BundleManifest) error {
	return withRegAndTags(e.dataDir, func(reg *portableRegistry, tagStore *tags.Store) (bool, error) {
		for st, rec := range reg.Skills {
			eff := rec.EffectiveStorageName()
			if eff == "" {
				eff = st
			}
			if eff != domain.BuiltinSkillStorage && !rec.Origin.IsBuiltin() {
				if _, exists := manifest.Skills[eff]; !exists {
					removeSkillLocal(e.libraryDir, reg, tagStore, st, eff)
				}
			}
		}
		for st, entry := range manifest.Skills {
			if st != domain.BuiltinSkillStorage && !entry.SkippedTooLarge {
				if err := ApplySkillFromBundle(stagingDir, e.libraryDir, st); err != nil {
					return false, err
				}
				applySkillEntryMetadata(reg, tagStore, st, entry)
			}
		}
		return true, nil
	})
}

func (e *Engine) applyPlan(plan MergePlan, remoteDir string, res *SyncResult, conflicted map[string]bool) error {
	return withRegAndTags(e.dataDir, func(reg *portableRegistry, tagStore *tags.Store) (bool, error) {
		mutated := false
		for _, d := range plan.Decisions {
			switch d.Action {
			case ActionTakeRemote:
				if d.Remote == nil {
					continue
				}
				if err := ApplySkillFromBundle(remoteDir, e.libraryDir, d.StorageName); err != nil {
					return false, err
				}
				applySkillEntryMetadata(reg, tagStore, d.StorageName, *d.Remote)
				mutated = true
				res.Pulled++
			case ActionDeleteLocal:
				if validateStorageName(d.StorageName) == nil && d.StorageName != domain.BuiltinSkillStorage {
					removeSkillLocal(e.libraryDir, reg, tagStore, d.StorageName, d.StorageName)
					mutated = true
					res.Deleted++
				}
			case ActionMergeMetaAndContent:
				if d.ContentFrom == "remote" && d.Remote != nil {
					if err := ApplySkillFromBundle(remoteDir, e.libraryDir, d.StorageName); err != nil {
						return false, err
					}
				}
				if d.MetaFrom == "remote" && d.Remote != nil {
					applySkillEntryMetadata(reg, tagStore, d.StorageName, *d.Remote)
					mutated = true
				}
				res.Merged++
			case ActionConflict:
				conflicted[d.StorageName] = true
				if d.Remote != nil {
					if err := PersistConflictRemoteCopy(e.dataDir, remoteDir, d.StorageName, *d.Remote); err != nil {
						return false, err
					}
				}
			}
		}
		return mutated, nil
	})
}

func validateBackendCtx(ctx context.Context, backend Backend) (context.Context, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return ctx, fmt.Errorf("%v: %w", ctx.Err(), domain.ErrCanceled)
	}
	if backend == nil {
		return ctx, fmt.Errorf("sync backend is required: %w", domain.ErrInvalidArgument)
	}
	return ctx, nil
}

func (e *Engine) beginLocked(ctx context.Context, backend Backend) (context.Context, func(), error) {
	ctx, err := validateBackendCtx(ctx, backend)
	if err != nil || e.lockFn == nil {
		return ctx, func() {}, err
	}
	unlock, err := e.lockFn()
	if err != nil || unlock == nil {
		return ctx, func() {}, err
	}
	return ctx, unlock, nil
}

func withTempDir(prefix string, fn func(string) error) error {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	return fn(dir)
}

func removeSkillLocal(libraryDir string, reg *portableRegistry, tagStore *tags.Store, regKey, storageName string) {
	_ = os.RemoveAll(filepath.Join(libraryDir, storageName))
	delete(reg.Skills, regKey)
	delete(reg.TriggerOverrides, storageName)
	tagStore.Skills.RemoveItem(storageName)
}

func pullRemoteManifest(ctx context.Context, backend Backend, remoteDir string) (*BundleManifest, bool, error) {
	if err := platform.EnsureDir(remoteDir); err != nil {
		return nil, false, err
	}
	empty := &BundleManifest{Version: BundleVersion, Skills: map[string]BundleSkillEntry{}}
	if err := backend.Pull(ctx, remoteDir); errors.Is(err, domain.ErrNotFound) {
		return empty, true, nil
	} else if err != nil {
		return nil, false, err
	}
	m, err := ReadBundleManifest(remoteDir)
	if errors.Is(err, os.ErrNotExist) {
		return empty, true, nil
	}
	return m, false, err
}

func preserveConflictedRemoteInBundle(pushDir, remoteDir string, pushManifest, remoteManifest *BundleManifest, conflicted map[string]bool) error {
	if len(conflicted) == 0 {
		return nil
	}
	for st := range conflicted {
		rEntry, ok := remoteManifest.Skills[st]
		src := filepath.Join(remoteDir, "skills", st)
		if info, err := os.Stat(src); ok && err == nil && info.IsDir() {
			if err := replaceDirAtomically(src, filepath.Join(pushDir, "skills", st)); err != nil {
				return err
			}
			pushManifest.Skills[st] = rEntry
		}
	}
	return platform.SaveJSON(filepath.Join(pushDir, BundleManifestFile), pushManifest)
}

func buildNextBaseManifest(prevBase, merged *BundleManifest, conflicted map[string]bool) *BundleManifest {
	next := &BundleManifest{
		Version: BundleVersion, DeviceName: merged.DeviceName,
		CreatedAt: uint64(time.Now().UnixMilli()), Skills: make(map[string]BundleSkillEntry, len(merged.Skills)),
	}
	for k, v := range merged.Skills {
		if !conflicted[k] {
			next.Skills[k] = v
		} else if old := lookupEntry(prevBase, k); old != nil {
			next.Skills[k] = *old
		}
	}
	return next
}

func applyPortableExtras(bundleDir, dataDir string) error {
	var rPresets, lPresets domain.PresetDocument
	if ok, _ := loadOptionalJSON(filepath.Join(bundleDir, "presets.json"), &rPresets); ok {
		_, _ = loadOptionalJSON(filepath.Join(dataDir, "presets.json"), &lPresets)
		lPresets.Presets = rPresets.Presets
		if lPresets.Presets == nil {
			lPresets.Presets = []domain.Preset{}
		}
		if lPresets.Installations == nil {
			lPresets.Installations = []domain.PresetInstallation{}
		}
		if err := platform.SaveJSON(filepath.Join(dataDir, "presets.json"), &lPresets); err != nil {
			return err
		}
		for _, p := range rPresets.Presets {
			src := filepath.Join(bundleDir, "presets", p.ID)
			if info, err := os.Stat(src); validateStorageName(p.ID) == nil && err == nil && info.IsDir() {
				if err := replaceDirAtomically(src, filepath.Join(dataDir, "presets", p.ID)); err != nil {
					return err
				}
			}
		}
	}
	var rAgents, lAgents domain.AgentSettings
	if ok, _ := loadOptionalJSON(filepath.Join(bundleDir, "agents.json"), &rAgents); ok {
		_, _ = loadOptionalJSON(filepath.Join(dataDir, "agents.json"), &lAgents)
		rAgents.Sources = mergeLocalEntries(lAgents.Sources, rAgents.Sources, func(v domain.AgentSourceRecord) bool { return v.Kind == "local" })
		if err := platform.SaveJSON(filepath.Join(dataDir, "agents.json"), &rAgents); err != nil {
			return err
		}
	}
	var rSources, lSources domain.SourcePluginSettings
	if ok, _ := loadOptionalJSON(filepath.Join(bundleDir, "sources.json"), &rSources); ok {
		_, _ = loadOptionalJSON(filepath.Join(dataDir, "sources.json"), &lSources)
		rSources.Origins = mergeLocalEntries(lSources.Origins, rSources.Origins, func(v domain.PluginOrigin) bool { return v.Kind == "local" })
		return platform.SaveJSON(filepath.Join(dataDir, "sources.json"), &rSources)
	}
	return nil
}

func mergeLocalEntries[V any](local, remote map[string]V, isLocal func(V) bool) map[string]V {
	out := make(map[string]V, len(remote))
	for k, v := range local {
		if isLocal(v) {
			out[k] = v
		}
	}
	for k, v := range remote {
		out[k] = v
	}
	return out
}

func baseManifestPath(dataDir, backendID string) string {
	return filepath.Join(dataDir, "sync-state", sanitizeSnapshotLabel(backendID)+".base.json")
}

func readBaseManifest(dataDir, backendID string) (*BundleManifest, error) {
	var m BundleManifest
	if ok, err := loadOptionalJSON(baseManifestPath(dataDir, backendID), &m); err != nil || !ok {
		return nil, err
	}
	if m.Skills == nil {
		m.Skills = map[string]BundleSkillEntry{}
	}
	return &m, nil
}

func collectSkippedTooLarge(m *BundleManifest) []string {
	var out []string
	if m != nil {
		for k, e := range m.Skills {
			if e.SkippedTooLarge {
				out = append(out, k)
			}
		}
	}
	sort.Strings(out)
	return out
}
