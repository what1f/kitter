package agent

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/jsrt"
)

//go:embed prelude.js
var preludeJS string

// SkillEntryRoot mirrors the JS SkillEntry.root payload passed to hooks.
type SkillEntryRoot struct {
	Path   string              `json:"path"`
	Scope  domain.RootScope    `json:"scope"`
	Plugin *domain.PluginBadge `json:"plugin"`
}

// SkillEntry mirrors the JS SkillEntry object passed to filter/resolve/catalog.render.
type SkillEntry struct {
	Key                    int                     `json:"key"`
	ID                     string                  `json:"id"`
	Name                   string                  `json:"name"`
	Description            string                  `json:"description"`
	WhenToUse              *string                 `json:"whenToUse"`
	HasExplicitDescription bool                    `json:"hasExplicitDescription"`
	File                   string                  `json:"file"`
	Dir                    string                  `json:"dir"`
	Root                   *SkillEntryRoot         `json:"root"`
	Scope                  domain.RootScope        `json:"scope"`
	Frontmatter            map[string]any          `json:"frontmatter"`
	Visibility             domain.SkillVisibility  `json:"visibility"`
	PromptPath             *string                 `json:"promptPath"`
	Source                 domain.SkillEntrySource `json:"source"`
}

// SkillEntryUpdate captures the validated mutable fields returned by filter/resolve hooks.
type SkillEntryUpdate struct {
	Key        int                    `json:"key"`
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	Visibility domain.SkillVisibility `json:"visibility"`
	PromptPath *string                `json:"promptPath,omitempty"`
}

// BuiltinSkillInput is one synthetic skill returned by skills.builtins(ctx).
type BuiltinSkillInput struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	WhenToUse   *string                `json:"whenToUse,omitempty"`
	Visibility  domain.SkillVisibility `json:"visibility,omitempty"`
	Scope       domain.RootScope       `json:"scope,omitempty"`
}

// CatalogRenderResult is the normalized output of skills.catalog.render(entries, ctx).
type CatalogRenderResult struct {
	Text     string
	Included int
}

// Executor runs agent plugin specs and synchronous hooks on a shared pooled moejs Engine.
type Executor struct {
	engine *jsrt.Engine
}

// NewExecutor constructs an Executor using the default 64 MiB / 2s sandbox policy.
func NewExecutor() (*Executor, error) {
	return NewExecutorWithOptions(jsrt.DefaultMemoryLimit, jsrt.DefaultTimeout)
}

// NewExecutorWithOptions constructs an Executor with custom memory limit and timeout.
func NewExecutorWithOptions(memoryLimit int64, timeout time.Duration) (*Executor, error) {
	eng, err := jsrt.NewEngine(jsrt.Options{
		PreludeSource: preludeJS,
		MemoryLimit:   memoryLimit,
		Timeout:       timeout,
		Native: jsrt.NativeBridge{
			XMLEscape:  XMLEscape,
			Truncate:   TruncateChars,
			ByteLength: func(s string) int { return len(s) },
			Roots:      nativeExpandRootsBridge,
		},
	})
	if err != nil {
		return nil, err
	}
	return &Executor{engine: eng}, nil
}

// Engine exposes the underlying moejs Engine for diagnostics/metrics.
func (e *Executor) Engine() *jsrt.Engine { return e.engine }

func nativeExpandRootsBridge(declJSON, hostJSON []byte) ([]byte, error) {
	var decl RootsDecl
	if err := decodeStrict(declJSON, &decl); err != nil {
		return nil, err
	}
	var rawHost struct {
		Home     string  `json:"home"`
		Cwd      string  `json:"cwd"`
		RepoRoot *string `json:"repoRoot"`
		IsGlobal bool    `json:"isGlobal"`
	}
	if err := json.Unmarshal(hostJSON, &rawHost); err != nil {
		return nil, err
	}
	hc := HostContext{
		Home:     rawHost.Home,
		Cwd:      rawHost.Cwd,
		IsGlobal: rawHost.IsGlobal,
	}
	if rawHost.RepoRoot != nil {
		hc.RepoRoot = *rawHost.RepoRoot
	}
	roots := ExpandRoots(&decl, hc)
	return json.Marshal(roots)
}

// Describe compiles, evaluates, and strictly validates a plugin source.
func (e *Executor) Describe(ctx context.Context, src PluginSource) (*AgentSpec, *domain.PluginDiagnostic) {
	raw, err := e.engine.Describe(ctx, src.Name, src.Code)
	if err != nil {
		return nil, diagnosticFromError("", src.Name, err)
	}
	spec, err := ParseSpec(raw)
	if err != nil {
		return nil, &domain.PluginDiagnostic{
			File:    src.Name,
			Message: err.Error(),
		}
	}
	return spec, nil
}

// InstallProject resolves an agent's project-scoped skill installation directory.
// Returns ("", false, nil) when installation is unavailable for the project.
func (e *Executor) InstallProject(ctx context.Context, def *AgentDef, projectDir, homeDir string) (string, bool, *domain.PluginDiagnostic) {
	if def == nil || def.Spec.Install == nil {
		return "", false, nil
	}
	pv := def.Spec.Install.Project
	if !pv.IsHook() {
		return filepath.Join(projectDir, pv.Template), true, nil
	}
	host := HostContext{
		Home:     homeDir,
		Cwd:      projectDir,
		RepoRoot: FindRepoRoot(projectDir),
		IsGlobal: false,
	}
	return e.callOptionalAbsolutePath(ctx, def, pv.Hook, host)
}

// InstallGlobal resolves an agent's user/global skill installation directory.
func (e *Executor) InstallGlobal(ctx context.Context, def *AgentDef, homeDir string) (string, bool, *domain.PluginDiagnostic) {
	if def == nil || def.Spec.Install == nil {
		return "", false, nil
	}
	return e.resolveGlobalPathValue(ctx, def, def.Spec.Install.Global, homeDir)
}

// InstructionsGlobal resolves an agent's optional global instructions file path.
func (e *Executor) InstructionsGlobal(ctx context.Context, def *AgentDef, homeDir string) (string, bool, *domain.PluginDiagnostic) {
	if def == nil || def.Spec.Instructions == nil || def.Spec.Instructions.Global == nil {
		return "", false, nil
	}
	return e.resolveGlobalPathValue(ctx, def, *def.Spec.Instructions.Global, homeDir)
}

func (e *Executor) resolveGlobalPathValue(ctx context.Context, def *AgentDef, pv PathValue, homeDir string) (string, bool, *domain.PluginDiagnostic) {
	if !pv.IsHook() {
		return ExpandPath(pv.Template, homeDir, homeDir), true, nil
	}
	host := HostContext{
		Home:     homeDir,
		Cwd:      homeDir,
		IsGlobal: true,
	}
	return e.callOptionalAbsolutePath(ctx, def, pv.Hook, host)
}

func (e *Executor) callOptionalAbsolutePath(ctx context.Context, def *AgentDef, hook HookPath, host HostContext) (string, bool, *domain.PluginDiagnostic) {
	raw, err := e.engine.CallHook(ctx, def.Source.Name, def.Source.Code, string(hook), nil, false, host.ToJSMap())
	if err != nil {
		return "", false, diagnosticFromError(string(def.ID), def.Source.Name, err)
	}
	if !isPresent(raw) {
		return "", false, nil
	}
	var out string
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", false, &domain.PluginDiagnostic{
			AgentID: string(def.ID),
			File:    def.Source.Name,
			Message: fmt.Sprintf("hook %s must return string or null: %v", hook, err),
		}
	}
	if !isAbsoluteOrRooted(out) {
		return "", false, nil
	}
	return out, true, nil
}

// SkillsRoots resolves declarative or hooked skill discovery roots.
func (e *Executor) SkillsRoots(ctx context.Context, def *AgentDef, host HostContext) ([]domain.RootSpec, *domain.PluginDiagnostic) {
	if def == nil || def.Spec.Skills == nil {
		return nil, nil
	}
	rs := def.Spec.Skills.Roots
	if rs.Hook == "" {
		return ExpandRoots(rs.Decl, host), nil
	}
	raw, err := e.engine.CallHook(ctx, def.Source.Name, def.Source.Code, string(rs.Hook), nil, false, host.ToJSMap())
	if err != nil {
		return nil, diagnosticFromError(string(def.ID), def.Source.Name, err)
	}
	var roots []domain.RootSpec
	if err := decodeStrict(raw, &roots); err != nil {
		return nil, &domain.PluginDiagnostic{
			AgentID: string(def.ID),
			File:    def.Source.Name,
			Message: fmt.Sprintf("invalid skills.roots return value: %v", err),
		}
	}
	for i, r := range roots {
		if r.Path == "" {
			return nil, &domain.PluginDiagnostic{
				AgentID: string(def.ID),
				File:    def.Source.Name,
				Message: fmt.Sprintf("skills.roots[%d] missing path", i),
			}
		}
		if !validScope(r.Scope) {
			return nil, &domain.PluginDiagnostic{
				AgentID: string(def.ID),
				File:    def.Source.Name,
				Message: fmt.Sprintf("skills.roots[%d] invalid scope %q", i, r.Scope),
			}
		}
	}
	return roots, nil
}

// SkillsBuiltins invokes skills.builtins(ctx) if declared.
func (e *Executor) SkillsBuiltins(ctx context.Context, def *AgentDef, host HostContext) ([]BuiltinSkillInput, *domain.PluginDiagnostic) {
	if def == nil || def.Spec.Skills == nil || def.Spec.Skills.Builtins == "" {
		return nil, nil
	}
	raw, err := e.engine.CallHook(ctx, def.Source.Name, def.Source.Code, string(def.Spec.Skills.Builtins), nil, false, host.ToJSMap())
	if err != nil {
		return nil, diagnosticFromError(string(def.ID), def.Source.Name, err)
	}
	var items []BuiltinSkillInput
	if err := decodeStrict(raw, &items); err != nil {
		return nil, &domain.PluginDiagnostic{
			AgentID: string(def.ID),
			File:    def.Source.Name,
			Message: fmt.Sprintf("invalid skills.builtins return value: %v", err),
		}
	}
	for i := range items {
		if items[i].Visibility == "" {
			items[i].Visibility = domain.VisibilityAutomatic
		} else if !validVisibility(items[i].Visibility) {
			return nil, &domain.PluginDiagnostic{
				AgentID: string(def.ID),
				File:    def.Source.Name,
				Message: fmt.Sprintf("skills.builtins[%d] invalid visibility %q", i, items[i].Visibility),
			}
		}
		if items[i].Scope == "" {
			items[i].Scope = domain.ScopeSystem
		} else if !validScope(items[i].Scope) {
			return nil, &domain.PluginDiagnostic{
				AgentID: string(def.ID),
				File:    def.Source.Name,
				Message: fmt.Sprintf("skills.builtins[%d] invalid scope %q", i, items[i].Scope),
			}
		}
	}
	return items, nil
}

// SkillsFilter invokes skills.filter(entries, ctx) if declared.
func (e *Executor) SkillsFilter(ctx context.Context, def *AgentDef, entries []SkillEntry, host HostContext) ([]SkillEntryUpdate, *domain.PluginDiagnostic) {
	if def == nil || def.Spec.Skills == nil || def.Spec.Skills.Filter == "" {
		return identityUpdates(entries), nil
	}
	return e.callEntryTransformHook(ctx, def, def.Spec.Skills.Filter, entries, host)
}

// SkillsResolve invokes skills.resolve(entries, ctx) if declared.
func (e *Executor) SkillsResolve(ctx context.Context, def *AgentDef, entries []SkillEntry, host HostContext) ([]SkillEntryUpdate, *domain.PluginDiagnostic) {
	if def == nil || def.Spec.Skills == nil || def.Spec.Skills.Resolve == "" {
		return identityUpdates(entries), nil
	}
	return e.callEntryTransformHook(ctx, def, def.Spec.Skills.Resolve, entries, host)
}

func (e *Executor) callEntryTransformHook(
	ctx context.Context,
	def *AgentDef,
	hook HookPath,
	entries []SkillEntry,
	host HostContext,
) ([]SkillEntryUpdate, *domain.PluginDiagnostic) {
	if entries == nil {
		entries = []SkillEntry{}
	}
	knownKeys := make(map[int]bool, len(entries))
	for _, entry := range entries {
		knownKeys[entry.Key] = true
	}
	inputJSON, err := json.Marshal(entries)
	if err != nil {
		return nil, diagnosticFromError(string(def.ID), def.Source.Name, err)
	}
	raw, err := e.engine.CallHook(ctx, def.Source.Name, def.Source.Code, string(hook), inputJSON, true, host.ToJSMap())
	if err != nil {
		return nil, diagnosticFromError(string(def.ID), def.Source.Name, err)
	}
	var updates []SkillEntryUpdate
	if err := json.Unmarshal(raw, &updates); err != nil {
		return nil, &domain.PluginDiagnostic{
			AgentID: string(def.ID),
			File:    def.Source.Name,
			Message: fmt.Sprintf("invalid %s return value: %v", hook, err),
		}
	}
	for i, u := range updates {
		if !knownKeys[u.Key] {
			return nil, &domain.PluginDiagnostic{
				AgentID: string(def.ID),
				File:    def.Source.Name,
				Message: fmt.Sprintf("%s[%d] returned unknown entry key %d", hook, i, u.Key),
			}
		}
		if !validVisibility(u.Visibility) {
			return nil, &domain.PluginDiagnostic{
				AgentID: string(def.ID),
				File:    def.Source.Name,
				Message: fmt.Sprintf("%s[%d] returned invalid visibility %q", hook, i, u.Visibility),
			}
		}
	}
	return updates, nil
}

// SkillsCatalogRender renders the prompt catalog for visible skills using either
// the built-in XML format or the plugin's custom skills.catalog.render hook.
func (e *Executor) SkillsCatalogRender(ctx context.Context, def *AgentDef, entries []SkillEntry, host HostContext) (CatalogRenderResult, *domain.PluginDiagnostic) {
	if def == nil || def.Spec.Skills == nil {
		return CatalogRenderResult{}, nil
	}
	if entries == nil {
		entries = []SkillEntry{}
	}
	cat := def.Spec.Skills.Catalog
	if cat.Render == "" {
		return CatalogRenderResult{
			Text:     RenderXMLCatalog(entries),
			Included: len(entries),
		}, nil
	}
	inputJSON, err := json.Marshal(entries)
	if err != nil {
		return CatalogRenderResult{}, diagnosticFromError(string(def.ID), def.Source.Name, err)
	}
	raw, err := e.engine.CallHook(ctx, def.Source.Name, def.Source.Code, string(cat.Render), inputJSON, true, host.ToJSMap())
	if err != nil {
		return CatalogRenderResult{}, diagnosticFromError(string(def.ID), def.Source.Name, err)
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return CatalogRenderResult{Text: text, Included: len(entries)}, nil
	}
	var obj struct {
		Text     *string `json:"text"`
		Included *int    `json:"included"`
	}
	if err := decodeStrict(raw, &obj); err != nil || obj.Text == nil || obj.Included == nil || *obj.Included < 0 {
		return CatalogRenderResult{}, &domain.PluginDiagnostic{
			AgentID: string(def.ID),
			File:    def.Source.Name,
			Message: "skills.catalog.render must return string or { text, included }",
		}
	}
	return CatalogRenderResult{Text: *obj.Text, Included: *obj.Included}, nil
}

// RenderXMLCatalog renders the standard <available_skills> XML catalog.
func RenderXMLCatalog(entries []SkillEntry) string {
	if len(entries) == 0 {
		return ""
	}
	out := "<available_skills>\n"
	for i, e := range entries {
		if i > 0 {
			out += "\n"
		}
		out += fmt.Sprintf(
			"  <skill>\n    <name>%s</name>\n    <description>%s</description>\n  </skill>",
			XMLEscape(e.Name),
			XMLEscape(e.Description),
		)
	}
	return out + "\n</available_skills>"
}

func identityUpdates(entries []SkillEntry) []SkillEntryUpdate {
	out := make([]SkillEntryUpdate, len(entries))
	for i, e := range entries {
		out[i] = SkillEntryUpdate{
			Key:        e.Key,
			ID:         e.ID,
			Name:       e.Name,
			Visibility: e.Visibility,
			PromptPath: e.PromptPath,
		}
	}
	return out
}

func validScope(s domain.RootScope) bool {
	switch s {
	case domain.ScopeLocal, domain.ScopeRepository, domain.ScopeUser, domain.ScopeSystem:
		return true
	default:
		return false
	}
}

func validVisibility(v domain.SkillVisibility) bool {
	switch v {
	case domain.VisibilityAutomatic, domain.VisibilityNameOnly, domain.VisibilityManualOnly, domain.VisibilityConditional:
		return true
	default:
		return false
	}
}

func diagnosticFromError(agentID, file string, err error) *domain.PluginDiagnostic {
	if err == nil {
		return nil
	}
	var jsErr *jsrt.Error
	if errors.As(err, &jsErr) {
		return &domain.PluginDiagnostic{
			AgentID: agentID,
			File:    file,
			Message: jsErr.Message,
			Stack:   jsErr.Stack,
		}
	}
	return &domain.PluginDiagnostic{
		AgentID: agentID,
		File:    file,
		Message: err.Error(),
	}
}
