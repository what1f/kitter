package agent

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/resources"
)

// UniversalInstallTarget is the reserved target ID representing .agents/skills.
const UniversalInstallTarget = "universal"

// BuiltinOrder defines the default display and priority order of built-in agents.
var BuiltinOrder = []string{
	"codex",
	"claude-code",
	"cursor",
	"opencode",
	"pi",
	"omp",
	"dimagent",
	"grok",
	"openclaw",
	"hermes",
	"droid",
	"amp",
	"antigravity",
	"copilot",
	"trae",
	"rovodev",
}

// PluginOriginKind classifies where an agent definition was loaded from.
type PluginOriginKind string

const (
	OriginBuiltin  PluginOriginKind = "builtin"
	OriginUser     PluginOriginKind = "user"
	OriginOverride PluginOriginKind = "override"
)

// PluginOrigin records whether a plugin is built-in, user-added, or overriding a built-in.
type PluginOrigin struct {
	Kind PluginOriginKind
	Path string
}

// PluginSource holds the module name and ES module JS code of one agent plugin.
type PluginSource struct {
	ID   string // expected filename stem / canonical id (empty if unknown)
	Name string // display/diagnostic name, e.g. "builtin:codex.js" or file path
	Code string
}

// AgentDef is a loaded, validated Agent plugin definition.
type AgentDef struct {
	ID     domain.AgentID
	Spec   *AgentSpec
	Origin PluginOrigin
	Source PluginSource
}

// BuiltinPlugins reads all embedded built-in resources/agents/*.js in canonical order.
func BuiltinPlugins() ([]PluginSource, error) {
	out := make([]PluginSource, 0, len(BuiltinOrder))
	seen := make(map[string]bool, len(BuiltinOrder))

	for _, id := range BuiltinOrder {
		raw, err := fs.ReadFile(resources.FS, "agents/"+id+".js")
		if err != nil {
			return nil, fmt.Errorf("read embedded builtin agent %q: %w", id, err)
		}
		seen[id] = true
		out = append(out, PluginSource{
			ID:   id,
			Name: "builtin:" + id + ".js",
			Code: string(raw),
		})
	}

	entries, err := fs.ReadDir(resources.FS, "agents")
	if err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".js") {
				continue
			}
			id := strings.TrimSuffix(entry.Name(), ".js")
			if seen[id] {
				continue
			}
			raw, err := fs.ReadFile(resources.FS, "agents/"+entry.Name())
			if err != nil {
				return nil, fmt.Errorf("read embedded builtin agent %q: %w", id, err)
			}
			out = append(out, PluginSource{
				ID:   id,
				Name: "builtin:" + id + ".js",
				Code: string(raw),
			})
		}
	}
	return out, nil
}

// Registry holds loaded built-in and user agent plugins, diagnostics, and a shared Executor.
type Registry struct {
	executor    *Executor
	allAgents   []*AgentDef
	agents      []*AgentDef
	byID        map[string]*AgentDef
	allByID     map[string]*AgentDef
	aliases     map[string]domain.AgentID
	diagnostics []domain.PluginDiagnostic
	settings    domain.AgentSettings
}

// Load loads all built-in plugins, user plugins in <dataDir>/agents/*.js, and
// applies <dataDir>/agents.json settings.
func Load(ctx context.Context, dataDir string) (*Registry, error) {
	exec, err := NewExecutor()
	if err != nil {
		return nil, err
	}
	return LoadWithExecutor(ctx, exec, dataDir)
}

// LoadWithExecutor loads the registry using a caller-supplied Executor.
func LoadWithExecutor(ctx context.Context, exec *Executor, dataDir string) (*Registry, error) {
	builtins, err := BuiltinPlugins()
	if err != nil {
		return nil, err
	}
	var userFiles []string
	var preDiags []domain.PluginDiagnostic
	settings := defaultSettings()

	if dataDir != "" {
		userFiles, preDiags = scanUserPluginFiles(PluginDir(dataDir))
		var sErr error
		settings, sErr = ReadSettings(dataDir)
		if sErr != nil {
			preDiags = append(preDiags, domain.PluginDiagnostic{
				File:    SettingsPath(dataDir),
				Message: sErr.Error(),
			})
			settings = defaultSettings()
		}
	}

	reg := LoadCustom(ctx, exec, builtins, userFiles, &settings)
	if len(preDiags) > 0 {
		reg.diagnostics = append(preDiags, reg.diagnostics...)
	}
	return reg, nil
}

// LoadCustom loads a registry from explicit builtin sources, user file paths, and optional settings.
func LoadCustom(
	ctx context.Context,
	exec *Executor,
	builtins []PluginSource,
	userFiles []string,
	settings *domain.AgentSettings,
) *Registry {
	type slot struct {
		id    string
		agent *AgentDef
	}
	slots := make([]slot, 0, len(builtins)+len(userFiles))
	slotIdx := make(map[string]int, len(builtins))
	var diagnostics []domain.PluginDiagnostic

	for _, src := range builtins {
		def, diag := loadOneAgent(ctx, exec, src, PluginOrigin{Kind: OriginBuiltin}, src.ID)
		if diag != nil {
			diag.AgentID = src.ID
			diagnostics = append(diagnostics, *diag)
			slotIdx[src.ID] = len(slots)
			slots = append(slots, slot{id: src.ID, agent: nil})
			continue
		}
		slotIdx[src.ID] = len(slots)
		slots = append(slots, slot{id: src.ID, agent: def})
	}

	for _, filePath := range userFiles {
		stem := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
		validStem := ValidAgentID(stem)
		pos, isOverride := -1, false
		if validStem {
			if idx, ok := slotIdx[stem]; ok {
				pos = idx
				isOverride = true
			}
		}
		origin := PluginOrigin{Kind: OriginUser, Path: filePath}
		if isOverride {
			origin.Kind = OriginOverride
		}

		if !validStem {
			diagnostics = append(diagnostics, domain.PluginDiagnostic{
				File:    filePath,
				Message: "invalid plugin filename",
			})
			continue
		}

		code, err := os.ReadFile(filePath)
		if err != nil {
			if isOverride {
				slots[pos].agent = nil
			}
			diagnostics = append(diagnostics, domain.PluginDiagnostic{
				AgentID: stem,
				File:    filePath,
				Message: err.Error(),
			})
			continue
		}

		src := PluginSource{ID: stem, Name: filePath, Code: string(code)}
		def, diag := loadOneAgent(ctx, exec, src, origin, stem)
		if diag != nil {
			if isOverride {
				slots[pos].agent = nil
			}
			diag.AgentID = stem
			diagnostics = append(diagnostics, *diag)
			continue
		}

		if isOverride {
			slots[pos].agent = def
		} else {
			slotIdx[stem] = len(slots)
			slots = append(slots, slot{id: stem, agent: def})
		}
	}

	allAgents := make([]*AgentDef, 0, len(slots))
	for _, s := range slots {
		if s.agent != nil {
			allAgents = append(allAgents, s.agent)
		}
	}

	effSettings := defaultSettings()
	if settings != nil {
		effSettings = normalizeSettings(*settings)
	}

	reg := &Registry{
		executor:    exec,
		allAgents:   allAgents,
		diagnostics: diagnostics,
		settings:    effSettings,
	}
	reg.rebuildIndexes()
	return reg
}

func (r *Registry) rebuildIndexes() {
	orderPos := make(map[string]int, len(r.settings.Order))
	for i, id := range r.settings.Order {
		if _, exists := orderPos[id]; !exists {
			orderPos[id] = i
		}
	}
	sort.SliceStable(r.allAgents, func(i, j int) bool {
		pi, oki := orderPos[string(r.allAgents[i].ID)]
		pj, okj := orderPos[string(r.allAgents[j].ID)]
		if oki && okj {
			return pi < pj
		}
		return oki && !okj
	})

	disabledSet := make(map[string]bool, len(r.settings.Disabled))
	for _, id := range r.settings.Disabled {
		disabledSet[id] = true
	}

	r.agents = make([]*AgentDef, 0, len(r.allAgents))
	r.byID = make(map[string]*AgentDef, len(r.allAgents))
	r.allByID = make(map[string]*AgentDef, len(r.allAgents))
	r.aliases = make(map[string]domain.AgentID)

	for _, def := range r.allAgents {
		idStr := string(def.ID)
		r.allByID[idStr] = def
		for _, alias := range def.Spec.Aliases {
			if _, exists := r.aliases[alias]; !exists {
				r.aliases[alias] = def.ID
			}
		}
		if !disabledSet[idStr] {
			r.agents = append(r.agents, def)
			r.byID[idStr] = def
		}
	}
}

func loadOneAgent(
	ctx context.Context,
	exec *Executor,
	src PluginSource,
	origin PluginOrigin,
	expectedID string,
) (*AgentDef, *domain.PluginDiagnostic) {
	spec, diag := exec.Describe(ctx, src)
	if diag != nil {
		return nil, diag
	}
	if expectedID != "" && string(spec.ID) != expectedID {
		return nil, &domain.PluginDiagnostic{
			AgentID: expectedID,
			File:    src.Name,
			Message: "plugin id must match its filename",
		}
	}
	return &AgentDef{
		ID:     spec.ID,
		Spec:   spec,
		Origin: origin,
		Source: src,
	}, nil
}

func scanUserPluginFiles(dir string) ([]string, []domain.PluginDiagnostic) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []domain.PluginDiagnostic{{File: dir, Message: err.Error()}}
	}
	var paths []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".js") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		if isRegularFile(full) {
			paths = append(paths, full)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

// Executor returns the shared pooled moejs Executor.
func (r *Registry) Executor() *Executor { return r.executor }

// Agents returns enabled agents in user-configured display order.
func (r *Registry) Agents() []*AgentDef { return r.agents }

// AllAgents returns both enabled and disabled agents in user-configured order.
func (r *Registry) AllAgents() []*AgentDef { return r.allAgents }

// Diagnostics returns all non-fatal plugin load/settings diagnostics.
func (r *Registry) Diagnostics() []domain.PluginDiagnostic { return r.diagnostics }

// Settings returns the effective AgentSettings snapshot.
func (r *Registry) Settings() domain.AgentSettings { return r.settings }

// Agent looks up an enabled agent by canonical id.
func (r *Registry) Agent(id string) (*AgentDef, bool) {
	def, ok := r.byID[id]
	return def, ok
}

// AgentAny looks up any loaded agent (enabled or disabled) by canonical id.
func (r *Registry) AgentAny(id string) (*AgentDef, bool) {
	def, ok := r.allByID[id]
	return def, ok
}

// IsEnabled reports whether the canonical agent id is loaded and enabled.
func (r *Registry) IsEnabled(id string) bool {
	_, ok := r.byID[id]
	return ok
}

// Resolve maps a canonical id or plugin-declared alias to an enabled AgentID.
func (r *Registry) Resolve(input string) (domain.AgentID, bool) {
	if def, ok := r.byID[input]; ok {
		return def.ID, true
	}
	if canonical, ok := r.aliases[input]; ok {
		if _, enabled := r.byID[string(canonical)]; enabled {
			return canonical, true
		}
	}
	return "", false
}

// ResolveAny maps a canonical id or plugin-declared alias to any loaded AgentID.
func (r *Registry) ResolveAny(input string) (domain.AgentID, bool) {
	if def, ok := r.allByID[input]; ok {
		return def.ID, true
	}
	if canonical, ok := r.aliases[input]; ok {
		return canonical, true
	}
	return "", false
}

// InstallTargets returns "universal" followed by enabled agents that declare
// either install targets or a global instructions file.
func (r *Registry) InstallTargets() []string {
	targets := make([]string, 0, len(r.agents)+1)
	targets = append(targets, UniversalInstallTarget)
	for _, def := range r.agents {
		if def.Spec.Install != nil || (def.Spec.Instructions != nil && def.Spec.Instructions.Global != nil) {
			targets = append(targets, string(def.ID))
		}
	}
	return targets
}

// AllAdoptionIgnoreDirs aggregates adoption.ignoreDirs across all loaded plugins.
func (r *Registry) AllAdoptionIgnoreDirs() [][]string {
	var out [][]string
	for _, def := range r.allAgents {
		if def.Spec.Adoption == nil {
			continue
		}
		for _, seq := range def.Spec.Adoption.IgnoreDirs {
			cp := append([]string(nil), seq...)
			out = append(out, cp)
		}
	}
	return out
}

// AllTriggerRules aggregates trigger rules declared by all loaded plugins.
func (r *Registry) AllTriggerRules() []domain.AgentTriggerRule {
	var out []domain.AgentTriggerRule
	for _, def := range r.allAgents {
		if def.Spec.Trigger != nil {
			out = append(out, *def.Spec.Trigger)
		}
	}
	return out
}
