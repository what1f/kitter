package effective

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

// ScopeView selects which discovery scope to evaluate and return.
type ScopeView string

const (
	// ViewAll evaluates project + user + system scopes (or user + system in global mode).
	ViewAll ScopeView = "all"
	// ViewProject evaluates in project context and retains only local/repository skills.
	ViewProject ScopeView = "project"
	// ViewGlobal evaluates in global context (cwd == home, no project-local roots).
	ViewGlobal ScopeView = "global"
)

// SourceFilter optionally filters effective skills by filesystem/builtin vs plugin origin.
type SourceFilter string

const (
	SourceAll     SourceFilter = "all"
	SourceSkills  SourceFilter = "skills"
	SourcePlugins SourceFilter = "plugins"
)

// EvalOptions configures an effective-skills evaluation pass.
type EvalOptions struct {
	HomeDir      string
	ProjectDir   string
	LibraryDir   string
	ManifestPath string
	View         ScopeView
	SourceFilter SourceFilter
	AgentIDs     []string
	Parallel     bool
	EnvLookup    func(string) (string, bool)
}

// EvalResult holds estimates for all evaluated agents alongside non-fatal diagnostics.
type EvalResult struct {
	Estimates        []domain.AgentContextEstimate
	Diagnostics      []domain.PluginDiagnostic
	RenderedCatalogs map[domain.AgentID]string
}

// Engine executes the agent-agnostic effective-skill discovery and token estimation pipeline.
type Engine struct {
	registry *agent.Registry
}

// New constructs an effective-skills Engine backed by an agent.Registry.
func New(registry *agent.Registry) *Engine {
	return &Engine{registry: registry}
}

// Evaluate runs the effective-skill pipeline across enabled agents (or opts.AgentIDs).
func (e *Engine) Evaluate(ctx context.Context, opts EvalOptions) (*EvalResult, error) {
	if e == nil || e.registry == nil {
		return nil, fmt.Errorf("agent registry is required: %w", domain.ErrInvalidArgument)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	resolvedOpts, err := normalizeEvalOptions(opts)
	if err != nil {
		return nil, err
	}

	isGlobal := buildHostContext(resolvedOpts).IsGlobal
	defs := e.selectAgents(resolvedOpts.AgentIDs, isGlobal)
	res := &EvalResult{
		Estimates:        make([]domain.AgentContextEstimate, 0, len(defs)),
		RenderedCatalogs: make(map[domain.AgentID]string, len(defs)),
	}
	if len(defs) == 0 {
		return res, nil
	}

	type slotResult struct {
		est     domain.AgentContextEstimate
		catalog string
		diag    *domain.PluginDiagnostic
		valid   bool
	}
	slots := make([]slotResult, len(defs))

	copyStorageByPath := loadCopyDeployments(resolvedOpts.ManifestPath)

	evalOne := func(idx int, def *agent.AgentDef) {
		if ctx.Err() != nil {
			return
		}
		est, catalog, diag := e.evaluateAgent(ctx, def, resolvedOpts, copyStorageByPath)
		slots[idx] = slotResult{
			est:     est,
			catalog: catalog,
			diag:    diag,
			valid:   diag == nil,
		}
	}

	if resolvedOpts.Parallel && len(defs) > 1 {
		var wg sync.WaitGroup
		wg.Add(len(defs))
		for i, def := range defs {
			go func(idx int, d *agent.AgentDef) {
				defer wg.Done()
				evalOne(idx, d)
			}(i, def)
		}
		wg.Wait()
	} else {
		for i, def := range defs {
			if err := ctx.Err(); err != nil {
				return nil, fmt.Errorf("%w: %v", domain.ErrCanceled, err)
			}
			evalOne(i, def)
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrCanceled, err)
	}

	for _, s := range slots {
		if s.diag != nil {
			res.Diagnostics = append(res.Diagnostics, *s.diag)
			continue
		}
		if s.valid {
			res.Estimates = append(res.Estimates, s.est)
			res.RenderedCatalogs[s.est.AgentID] = s.catalog
		}
	}
	return res, nil
}

// EvaluateAgent runs the full pipeline for a single AgentDef:
// roots -> builtins -> scan/metadata/validate -> canonical dedup -> filter ->
// collision -> resolve -> view/source filter -> visible -> catalog.render -> token estimate.
func (e *Engine) EvaluateAgent(
	ctx context.Context,
	def *agent.AgentDef,
	opts EvalOptions,
) (domain.AgentContextEstimate, string, *domain.PluginDiagnostic) {
	resolvedOpts, err := normalizeEvalOptions(opts)
	if err != nil {
		return domain.AgentContextEstimate{
				AgentID:   def.ID,
				AgentName: def.Spec.Name,
				Skills:    []domain.EffectiveSkill{},
			}, "", &domain.PluginDiagnostic{
				AgentID: string(def.ID),
				File:    def.Source.Name,
				Message: err.Error(),
			}
	}
	return e.evaluateAgent(ctx, def, resolvedOpts, loadCopyDeployments(resolvedOpts.ManifestPath))
}

func (e *Engine) evaluateAgent(
	ctx context.Context,
	def *agent.AgentDef,
	resolvedOpts EvalOptions,
	copyStorageByPath map[string]string,
) (domain.AgentContextEstimate, string, *domain.PluginDiagnostic) {
	baseEst := domain.AgentContextEstimate{
		AgentID:   def.ID,
		AgentName: def.Spec.Name,
		Skills:    []domain.EffectiveSkill{},
	}
	if def.Spec.Skills == nil {
		return baseEst, "", nil
	}

	skillsSpec := def.Spec.Skills
	exec := e.registry.Executor()
	host := buildHostContext(resolvedOpts)

	roots, diag := exec.SkillsRoots(ctx, def, host)
	if diag != nil {
		return baseEst, "", diag
	}

	result := make([]agent.SkillEntry, 0)
	if skillsSpec.Builtins != "" {
		builtins, bDiag := exec.SkillsBuiltins(ctx, def, host)
		if bDiag != nil {
			return baseEst, "", bDiag
		}
		for _, item := range builtins {
			result = append(result, agent.SkillEntry{
				Key:                    len(result),
				ID:                     item.ID,
				Name:                   item.Name,
				Description:            item.Description,
				WhenToUse:              item.WhenToUse,
				HasExplicitDescription: true,
				File:                   "<built-in>",
				Dir:                    "",
				Root:                   nil,
				Scope:                  item.Scope,
				Frontmatter:            map[string]any{},
				Visibility:             item.Visibility,
				PromptPath:             nil,
				Source:                 domain.EntrySourceBuiltin,
			})
		}
	}

	scanned := scanEntries(roots, skillsSpec, len(result))

	if skillsSpec.Filter != "" {
		updates, fDiag := exec.SkillsFilter(ctx, def, scanned, host)
		if fDiag != nil {
			return baseEst, "", fDiag
		}
		scanned = applyUpdates(scanned, updates)
	}

	result = applyCollision(result, scanned, skillsSpec.Collision)

	if skillsSpec.Resolve != "" {
		updates, rDiag := exec.SkillsResolve(ctx, def, result, host)
		if rDiag != nil {
			return baseEst, "", rDiag
		}
		result = applyUpdates(result, updates)
	}

	result = filterEntries(result, resolvedOpts.View, resolvedOpts.SourceFilter)

	visible := make([]agent.SkillEntry, 0, len(result))
	for _, entry := range result {
		if entry.Visibility == domain.VisibilityAutomatic || entry.Visibility == domain.VisibilityNameOnly {
			visible = append(visible, entry)
		}
	}

	cat, cDiag := exec.SkillsCatalogRender(ctx, def, visible, host)
	if cDiag != nil {
		return baseEst, "", cDiag
	}

	canonicalLib := ""
	if resolvedOpts.LibraryDir != "" {
		canonicalLib = canonicalOrClean(resolvedOpts.LibraryDir)
	}
	effectiveSkills := make([]domain.EffectiveSkill, 0, len(result))
	for _, entry := range result {
		effectiveSkills = append(effectiveSkills, toEffectiveSkill(entry, canonicalLib, copyStorageByPath))
	}

	baseEst.Skills = effectiveSkills
	baseEst.IncludedCount = cat.Included
	baseEst.CatalogBytes = len(cat.Text)
	baseEst.EstimatedTokens = ApproxTokenCount(cat.Text)
	return baseEst, cat.Text, nil
}

// AgentsReadingRoot returns the IDs of enabled agents whose resolved skill
// discovery roots include root (matched by normalized/canonical path, excluding
// exact-file entries).
func (e *Engine) AgentsReadingRoot(
	ctx context.Context,
	opts EvalOptions,
	root string,
) map[domain.AgentID]bool {
	readers := make(map[domain.AgentID]bool)
	if e == nil || e.registry == nil || root == "" {
		return readers
	}
	if ctx == nil {
		ctx = context.Background()
	}

	resolvedOpts, err := normalizeEvalOptions(opts)
	if err != nil {
		return readers
	}

	host := buildHostContext(resolvedOpts)
	defs := e.selectAgents(resolvedOpts.AgentIDs, host.IsGlobal)
	if len(defs) == 0 {
		return readers
	}

	exec := e.registry.Executor()
	targetNorm := platform.NormalizePath(root)
	for _, def := range defs {
		if def == nil || def.Spec == nil || def.Spec.Skills == nil {
			continue
		}
		roots, diag := exec.SkillsRoots(ctx, def, host)
		if diag != nil {
			continue
		}
		for _, candidate := range roots {
			if candidate.ExactFile != "" {
				continue
			}
			if platform.SamePath(candidate.Path, targetNorm) {
				readers[def.ID] = true
				break
			}
		}
	}
	return readers
}

func (e *Engine) selectAgents(agentIDs []string, isGlobal bool) []*agent.AgentDef {
	var raw []*agent.AgentDef
	if len(agentIDs) == 0 {
		raw = e.registry.Agents()
	} else {
		raw = make([]*agent.AgentDef, 0, len(agentIDs))
		seen := make(map[domain.AgentID]bool, len(agentIDs))
		for _, idStr := range agentIDs {
			id, ok := e.registry.Resolve(idStr)
			if !ok || seen[id] {
				continue
			}
			if def, exists := e.registry.Agent(string(id)); exists {
				seen[id] = true
				raw = append(raw, def)
			}
		}
	}
	if isGlobal {
		return raw
	}
	defs := make([]*agent.AgentDef, 0, len(raw))
	for _, def := range raw {
		if def != nil && def.Spec != nil && def.Spec.GlobalOnly {
			continue
		}
		defs = append(defs, def)
	}
	return defs
}

func normalizeEvalOptions(opts EvalOptions) (EvalOptions, error) {
	if opts.HomeDir == "" {
		home, err := platform.UserHome()
		if err != nil {
			return opts, err
		}
		opts.HomeDir = home
	}
	opts.HomeDir = filepath.Clean(opts.HomeDir)
	if opts.ProjectDir != "" {
		opts.ProjectDir = filepath.Clean(opts.ProjectDir)
	}
	if opts.View == "" {
		opts.View = ViewAll
	}
	if opts.SourceFilter == "" {
		opts.SourceFilter = SourceAll
	}
	return opts, nil
}

func buildHostContext(opts EvalOptions) agent.HostContext {
	isGlobal := opts.View == ViewGlobal ||
		opts.ProjectDir == "" ||
		platform.SamePath(opts.ProjectDir, opts.HomeDir)
	cwd := opts.ProjectDir
	repoRoot := ""
	if isGlobal {
		cwd = opts.HomeDir
	} else if r, ok := platform.FindRepoRoot(cwd); ok {
		repoRoot = r
	}
	return agent.HostContext{
		Home:      opts.HomeDir,
		Cwd:       cwd,
		RepoRoot:  repoRoot,
		IsGlobal:  isGlobal,
		EnvLookup: opts.EnvLookup,
	}
}
