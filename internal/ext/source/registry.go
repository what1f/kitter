package source

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/what1f/kitter/internal/domain"
)

// Registry manages built-in and user Source plugins, ordering, enable/disable state,
// and execution via a shared Executor.
type Registry struct {
	mu          sync.RWMutex
	dataDir     string
	exec        *Executor
	all         []*PluginDef
	enabled     []*PluginDef
	byID        map[string]*PluginDef
	diagnostics []domain.PluginDiagnostic
	settings    domain.SourcePluginSettings
}

// Load loads all built-in Source plugins, user plugins in <dataDir>/sources/*.js,
// and applies <dataDir>/sources.json settings.
func Load(ctx context.Context, dataDir string) (*Registry, error) {
	exec, err := NewExecutor()
	if err != nil {
		return nil, err
	}
	return LoadWithExecutor(ctx, exec, dataDir)
}

// LoadWithExecutor loads a Source Registry using a caller-supplied Executor.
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

// Reload re-scans built-in plugins, <dataDir>/sources/*.js, and <dataDir>/sources.json.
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

	defs, loadDiags := r.loadPlugins(ctx, builtins, userFiles, settings)
	diags = append(diags, loadDiags...)

	disabledSet := make(map[string]bool, len(settings.Disabled))
	for _, id := range settings.Disabled {
		disabledSet[id] = true
	}

	ordered := applyOrder(defs, settings.Order)
	byID := make(map[string]*PluginDef, len(ordered))
	enabled := make([]*PluginDef, 0, len(ordered))
	for i, d := range ordered {
		d.Order = i
		d.Enabled = !disabledSet[d.ID]
		byID[d.ID] = d
		if d.Enabled {
			enabled = append(enabled, d)
		}
	}

	r.mu.Lock()
	r.all = ordered
	r.enabled = enabled
	r.byID = byID
	r.diagnostics = diags
	r.settings = settings
	r.mu.Unlock()
	return nil
}

func (r *Registry) loadPlugins(
	ctx context.Context,
	builtins []PluginSource,
	userFiles []string,
	settings domain.SourcePluginSettings,
) ([]*PluginDef, []domain.PluginDiagnostic) {
	var defs []*PluginDef
	slotIdx := make(map[string]int, len(builtins))
	var diags []domain.PluginDiagnostic

	for _, src := range builtins {
		spec, err := r.exec.Describe(ctx, src)
		if err != nil {
			diags = append(diags, domain.PluginDiagnostic{
				File:    src.Name,
				Message: err.Error(),
			})
			continue
		}
		def := &PluginDef{
			ID:      spec.ID,
			Spec:    spec,
			Builtin: true,
			Source:  src,
		}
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

	return defs, diags
}

func applyOrder(defs []*PluginDef, order []string) []*PluginDef {
	if len(order) == 0 {
		return defs
	}
	byID := make(map[string]*PluginDef, len(defs))
	for _, d := range defs {
		byID[d.ID] = d
	}
	out := make([]*PluginDef, 0, len(defs))
	placed := make(map[string]bool, len(defs))
	for _, id := range order {
		if d, ok := byID[id]; ok && !placed[id] {
			out = append(out, d)
			placed[id] = true
		}
	}
	for _, d := range defs {
		if !placed[d.ID] {
			out = append(out, d)
		}
	}
	return out
}

// List returns descriptors for all loaded Source plugins in configured order.
func (r *Registry) List() []domain.SourcePluginDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.SourcePluginDescriptor, 0, len(r.all))
	for _, d := range r.all {
		out = append(out, d.Descriptor())
	}
	return out
}

// Enabled returns descriptors for all enabled Source plugins in configured order.
func (r *Registry) Enabled() []domain.SourcePluginDescriptor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.SourcePluginDescriptor, 0, len(r.enabled))
	for _, d := range r.enabled {
		out = append(out, d.Descriptor())
	}
	return out
}

// Get returns a Source plugin definition by ID.
func (r *Registry) Get(id string) (*PluginDef, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.byID[strings.TrimSpace(id)]
	return d, ok
}

// Diagnostics returns any load-time plugin diagnostics.
func (r *Registry) Diagnostics() []domain.PluginDiagnostic {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]domain.PluginDiagnostic(nil), r.diagnostics...)
}

// Match returns the first enabled Source plugin whose match(input) returns true.
func (r *Registry) Match(ctx context.Context, input string) (*PluginDef, bool, error) {
	r.mu.RLock()
	candidates := append([]*PluginDef(nil), r.enabled...)
	r.mu.RUnlock()

	for _, def := range candidates {
		if !def.Spec.HasMatch {
			continue
		}
		ok, err := r.exec.Match(ctx, def, input)
		if err != nil {
			continue
		}
		if ok {
			return def, true, nil
		}
	}
	return nil, false, nil
}

// Fetch runs fetch(ctx, input) on the named Source plugin (or auto-matches if sourceID is empty).
func (r *Registry) Fetch(
	ctx context.Context,
	sourceID string,
	input string,
	stagingDir string,
	cb Callbacks,
) (*domain.SourceFetchResult, error) {
	var def *PluginDef
	if strings.TrimSpace(sourceID) == "" {
		matched, ok, err := r.Match(ctx, input)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("no source plugin matched input %q: %w", input, domain.ErrNotFound)
		}
		def = matched
	} else {
		var ok bool
		def, ok = r.Get(sourceID)
		if !ok {
			return nil, fmt.Errorf("source plugin %q not found: %w", sourceID, domain.ErrNotFound)
		}
		if !def.Enabled {
			return nil, fmt.Errorf("source plugin %q is disabled: %w", sourceID, domain.ErrInvalidArgument)
		}
	}
	return r.exec.Fetch(ctx, def, input, stagingDir, cb)
}

// CheckUpdate runs checkUpdate(ctx, origin) on the named Source plugin.
func (r *Registry) CheckUpdate(
	ctx context.Context,
	sourceID string,
	origin domain.SkillOrigin,
	cb Callbacks,
) (*domain.SourceCheckResult, error) {
	id := strings.TrimSpace(sourceID)
	if id == "" {
		id = origin.SourceID
	}
	def, ok := r.Get(id)
	if !ok {
		return &domain.SourceCheckResult{Status: domain.SourceUpdateUnsupported}, nil
	}
	return r.exec.CheckUpdate(ctx, def, origin, cb)
}

// Executor exposes the underlying Executor.
func (r *Registry) Executor() *Executor { return r.exec }

// DataDir returns the registry's data directory.
func (r *Registry) DataDir() string { return r.dataDir }

func userPluginPath(dataDir, id string) string {
	return filepath.Join(PluginDir(dataDir), id+".js")
}
