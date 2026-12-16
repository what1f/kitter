package app

import (
	"context"
	"strings"

	"github.com/what1f/kitter/internal/core/adoption"
	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/effective"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/core/updater"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
)

// Re-exported core types and constants so internal/ui/features/* can interact with
// internal/app without importing any internal/core/* package.
type (
	ScopeView           = effective.ScopeView
	SourceFilter        = effective.SourceFilter
	FileDecisions       = preset.FileDecisions
	BrokenLink          = project.BrokenLink
	RemovalKind         = project.RemovalKind
	RemovalInfo         = project.RemovalInfo
	AdoptReport         = adoption.AdoptReport
	DataFolder          = config.DataFolder
	Release             = updater.Release
	ScannedSkill        = source.ScannedSkill
	UpdateCheckProgress = source.UpdateCheckProgress
	UpdateProgress      = source.UpdateProgress
	AgentCandidate      = agent.Candidate
	AgentCandidateState = agent.CandidateStatus
)

const (
	ScopeViewAll     ScopeView = effective.ViewAll
	ScopeViewProject ScopeView = effective.ViewProject
	ScopeViewGlobal  ScopeView = effective.ViewGlobal

	SourceFilterAll     SourceFilter = effective.SourceAll
	SourceFilterSkills  SourceFilter = effective.SourceSkills
	SourceFilterPlugins SourceFilter = effective.SourcePlugins

	RemovalManaged      RemovalKind = project.RemovalManaged
	RemovalExternalLink RemovalKind = project.RemovalExternalLink
	RemovalSourceFiles  RemovalKind = project.RemovalSourceFiles

	DataFolderEmpty    DataFolder = config.DataFolderEmpty
	DataFolderExisting DataFolder = config.DataFolderExisting

	AgentCandidateReady        AgentCandidateState = agent.CandidateReady
	AgentCandidateOverride     AgentCandidateState = agent.CandidateOverride
	AgentCandidateAlreadyAdded AgentCandidateState = agent.CandidateAlreadyAdded
	AgentCandidateInvalid      AgentCandidateState = agent.CandidateInvalid
)

// InstallTargetOption describes one selectable skill/preset installation target for UI pickers.
type InstallTargetOption struct {
	Target            domain.InstallTarget
	Name              string
	Icon              domain.AgentIcon
	Universal         bool
	SupportsUniversal bool
	GlobalOnly        bool
	RelativePath      string
}

// ClassifyRemoval reports whether deleting inst removes a managed link, an external link,
// or direct source files.
func ClassifyRemoval(inst domain.ProjectSkillInstallation) RemovalInfo {
	return project.ClassifyRemoval(inst)
}

// InstallTargetOptions returns available installation targets (Universal + enabled agents).
// When global is false, global-only agents are omitted.
func (s *Store) InstallTargetOptions(global bool) []InstallTargetOption {
	s.mu.RLock()
	reg := s.agents
	s.mu.RUnlock()

	uniPath := ".agents/skills"
	if global {
		uniPath = "~/.agents/skills"
	}
	opts := []InstallTargetOption{{
		Target:       domain.UniversalTarget,
		Name:         "Universal",
		Universal:    true,
		RelativePath: uniPath,
	}}
	if reg == nil {
		return opts
	}
	for _, def := range reg.Agents() {
		if !global && def.Spec.GlobalOnly {
			continue
		}
		var rel string
		if def.Spec.Install != nil {
			if global {
				rel = def.Spec.Install.Global.Template
			} else {
				rel = def.Spec.Install.Project.Template
			}
		}
		supportsUni := agentSupportsUniversal(def.Spec, global)
		opts = append(opts, InstallTargetOption{
			Target:            domain.InstallTarget(def.ID),
			Name:              def.Spec.Name,
			Icon:              def.Spec.Icon,
			SupportsUniversal: supportsUni,
			GlobalOnly:        def.Spec.GlobalOnly,
			RelativePath:      rel,
		})
	}
	return opts
}

func agentSupportsUniversal(spec *agent.AgentSpec, global bool) bool {
	if spec == nil {
		return false
	}
	if spec.Install != nil {
		tpl := spec.Install.Project.Template
		if global {
			tpl = spec.Install.Global.Template
		}
		if strings.Contains(tpl, ".agents/skills") {
			return true
		}
	}
	if spec.Skills == nil || spec.Skills.Roots.Decl == nil {
		return false
	}
	roots := spec.Skills.Roots.Decl.Project
	if global {
		roots = spec.Skills.Roots.Decl.User
	}
	for _, r := range roots {
		if strings.Contains(r, ".agents/skills") {
			return true
		}
	}
	return false
}

// SkillScanSession wraps a pending local or remote skill scan so UI dialogs can
// preview discovered skills before importing selected items.
type SkillScanSession struct {
	store *SkillsStore
	scan  *source.SkillScan
}

// ScanLocal scans root for candidate skills without importing them yet.
// Call Close when the dialog closes.
func (s *SkillsStore) ScanLocal(root string) (*SkillScanSession, error) {
	scan, err := source.ScanLocal(root)
	if err != nil {
		return nil, err
	}
	return &SkillScanSession{store: s, scan: scan}, nil
}

// ScanRemote scans a Git/GitHub/npx/Claude source for candidate skills without importing yet.
// Call Close when the dialog closes.
func (s *SkillsStore) ScanRemote(ctx context.Context, input string) (*SkillScanSession, error) {
	s.root.mu.RLock()
	reg := s.root.agents
	s.root.mu.RUnlock()

	trimmed := strings.TrimSpace(input)
	lower := strings.ToLower(trimmed)
	var (
		scan *source.SkillScan
		err  error
	)
	switch {
	case strings.HasPrefix(lower, "claude "):
		scan, err = source.ScanClaude(ctx, trimmed)
	case strings.HasPrefix(lower, "npx "):
		scan, err = source.ScanNpx(ctx, trimmed, reg)
	default:
		scan, err = source.ScanGit(ctx, trimmed, reg)
	}
	if err != nil {
		return nil, err
	}
	return &SkillScanSession{store: s, scan: scan}, nil
}

// Skills returns the discovered skills in this scan session.
func (ss *SkillScanSession) Skills() []ScannedSkill { return ss.scan.Skills() }

// DefaultGroupName suggests a default group name derived from the scanned source.
func (ss *SkillScanSession) DefaultGroupName() string { return ss.scan.DefaultGroupName() }

// SourceLabel returns a human-readable source identifier.
func (ss *SkillScanSession) SourceLabel() string { return ss.scan.SourceLabel() }

// Import imports the chosen skill names (or all when selected is empty) asynchronously.
func (ss *SkillScanSession) Import(selected []string, groupName string, mode domain.LocalInstallMode) <-chan error {
	return ss.store.runMutation(func() error {
		ss.store.root.mu.Lock()
		_, err := ss.scan.ImportSelected(ss.store.root.lib, selected, groupName, mode)
		ss.store.root.mu.Unlock()
		if err != nil {
			return err
		}
		return ss.store.Refresh()
	})
}

// Close releases any temporary checkout directory owned by this scan session.
func (ss *SkillScanSession) Close() error {
	if ss == nil || ss.scan == nil {
		return nil
	}
	return ss.scan.Close()
}

// AgentFetchSession wraps fetched user agent plugin candidates for preview-before-install UIs.
type AgentFetchSession struct {
	store   *SettingsStore
	fetched *agent.FetchedSource
}

// FetchAgents scans a local .js/directory or GitHub repository for candidate agent plugins.
// Call Close when finished.
func (s *SettingsStore) FetchAgents(ctx context.Context, sourceInput string) (*AgentFetchSession, error) {
	parsed, err := agent.ParseSource(sourceInput)
	if err != nil {
		return nil, err
	}
	s.root.mu.RLock()
	dataDir := s.root.dataDir
	exec := s.root.agents.Executor()
	s.root.mu.RUnlock()

	fetched, err := agent.Fetch(ctx, exec, dataDir, parsed)
	if err != nil {
		return nil, err
	}
	return &AgentFetchSession{store: s, fetched: fetched}, nil
}

// Candidates returns discovered agent plugin candidates and their validation status.
func (af *AgentFetchSession) Candidates() []AgentCandidate {
	return append([]AgentCandidate(nil), af.fetched.Candidates...)
}

// Install installs the selected candidate IDs and reloads the agent registry asynchronously.
func (af *AgentFetchSession) Install(ids []string) <-chan error {
	return af.store.runAgentOp(func() error {
		af.store.root.mu.RLock()
		dataDir := af.store.root.dataDir
		af.store.root.mu.RUnlock()

		if err := agent.Add(dataDir, af.fetched, ids); err != nil {
			return err
		}
		if err := af.store.root.svc.ReloadAgents(context.Background()); err != nil {
			return err
		}
		return af.store.refreshAfterAgentReload()
	})
}

// Close cleans up any temporary git checkout owned by this fetch session.
func (af *AgentFetchSession) Close() error {
	if af == nil || af.fetched == nil {
		return nil
	}
	return af.fetched.Close()
}
