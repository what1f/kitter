package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/effective"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// InstallConflictError reports destination paths that would be overwritten without confirmation.
type InstallConflictError struct {
	Conflicts []project.InstallConflict
}

func (e *InstallConflictError) Error() string {
	paths := make([]string, 0, len(e.Conflicts))
	for _, c := range e.Conflicts {
		paths = append(paths, c.Destination)
	}
	return fmt.Sprintf("existing installations would be overwritten (pass -y/--yes to confirm): %s", strings.Join(paths, ", "))
}

// UnmanagedInstallError reports matched installations that are external links or direct directories
// when removal was requested without IncludeUnmanaged.
type UnmanagedInstallError struct {
	Paths []string
}

func (e *UnmanagedInstallError) Error() string {
	return i18n.T("errors.unmanaged_confirmation", "paths", strings.Join(e.Paths, ", "))
}

// TargetOption describes one selectable install target for CLI or GUI.
type TargetOption struct {
	Target            domain.InstallTarget
	Label             string
	IsUniversal       bool
	GlobalOnly        bool
	HasGlobalInstall  bool
	HasProjectInstall bool
}

// CanonicalProjectDir resolves and validates an existing directory path.
func CanonicalProjectDir(raw string) (string, error) {
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("project %s: %w", raw, domain.ErrNotFound)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory: %w", raw, domain.ErrInvalidArgument)
	}
	if resolved, err := platform.ResolvePath(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}

func (s *Service) manifestPath() string {
	s.mu.RLock()
	dataDir := s.dataDir
	s.mu.RUnlock()
	return project.ResolveManifestPath(dataDir)
}

// RememberedProjects returns the normalized list of remembered projects from config.
func (s *Service) RememberedProjects() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	paths := config.ProjectPaths(s.cfg)
	if paths == nil {
		return []string{}
	}
	return paths
}

// AddProject registers projectDir in config and returns its canonical path.
func (s *Service) AddProject(projectDir string) (string, error) {
	canon, err := CanonicalProjectDir(projectDir)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !platform.SamePath(canon, s.homeDir) {
		config.TouchProject(&s.cfg, canon)
		if err := config.SaveTo(s.dataDir, s.cfg); err != nil {
			return "", err
		}
		s.lib.Config = s.cfg
	}
	return canon, nil
}

// RemoveProject unregisters projectDir from remembered projects and project tags.
func (s *Service) RemoveProject(projectDir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := project.UnregisterProject(s.dataDir, projectDir)
	if err != nil {
		return err
	}
	s.cfg = cfg
	s.lib.Config = cfg
	s.tags.Projects.RemoveItem(projectDir)
	return s.tags.Save()
}

// InstallTargets returns all selectable install targets for either global or project scope.
func (s *Service) InstallTargets(isGlobal bool) []TargetOption {
	s.mu.RLock()
	reg := s.agents
	s.mu.RUnlock()
	return BuildTargetOptions(reg, isGlobal)
}

// BuildTargetOptions builds the list of selectable install targets for reg and scope.
func BuildTargetOptions(reg *agent.Registry, isGlobal bool) []TargetOption {
	opts := []TargetOption{{
		Target:            domain.UniversalTarget,
		Label:             "Universal (.agents/skills)",
		IsUniversal:       true,
		HasGlobalInstall:  true,
		HasProjectInstall: true,
	}}
	if reg == nil {
		return opts
	}
	for _, def := range reg.Agents() {
		if def == nil || def.Spec == nil {
			continue
		}
		hasProj := def.Spec.Install != nil && (def.Spec.Install.Project.Template != "" || def.Spec.Install.Project.IsHook())
		hasGlob := def.Spec.Install != nil && (def.Spec.Install.Global.Template != "" || def.Spec.Install.Global.IsHook())
		if !isGlobal && def.Spec.GlobalOnly {
			continue
		}
		if isGlobal && !hasGlob && !def.Spec.GlobalOnly {
			continue
		}
		if !isGlobal && !hasProj {
			continue
		}
		opts = append(opts, TargetOption{
			Target:            domain.InstallTarget(def.ID),
			Label:             def.Spec.Name,
			GlobalOnly:        def.Spec.GlobalOnly,
			HasGlobalInstall:  hasGlob,
			HasProjectInstall: hasProj,
		})
	}
	return opts
}

// ParseInstallTargets parses user-supplied target strings into deduplicated domain.InstallTargets.
func (s *Service) ParseInstallTargets(raw []string) ([]domain.InstallTarget, error) {
	s.mu.RLock()
	reg := s.agents
	s.mu.RUnlock()

	seen := make(map[domain.InstallTarget]bool, len(raw))
	out := make([]domain.InstallTarget, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		var target domain.InstallTarget
		if strings.EqualFold(trimmed, string(domain.UniversalTarget)) {
			target = domain.UniversalTarget
		} else {
			id, ok := reg.Resolve(trimmed)
			if !ok {
				return nil, fmt.Errorf("unknown target %q: %w", trimmed, domain.ErrInvalidArgument)
			}
			target = domain.InstallTarget(id)
		}
		if !seen[target] {
			seen[target] = true
			out = append(out, target)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("at least one --target is required: %w", domain.ErrInvalidArgument)
	}
	return out, nil
}

// ParseAgentID resolves a single agent ID or alias.
func (s *Service) ParseAgentID(raw string) (domain.AgentID, error) {
	s.mu.RLock()
	reg := s.agents
	s.mu.RUnlock()
	id, ok := reg.Resolve(strings.TrimSpace(raw))
	if !ok {
		return "", fmt.Errorf("unknown agent %q: %w", raw, domain.ErrInvalidArgument)
	}
	return id, nil
}

// ProjectInspection holds direct installations and effective skills for a project.
type ProjectInspection struct {
	Path                string
	DirectInstallations []domain.ProjectSkill
	Estimates           []domain.AgentContextEstimate
	Diagnostics         []domain.PluginDiagnostic
}

// InspectProject inspects direct installations and effective skills for projectDir.
func (s *Service) InspectProject(
	ctx context.Context,
	projectDir string,
	agentIDs []string,
	srcFilter effective.SourceFilter,
) (*ProjectInspection, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	canon, err := CanonicalProjectDir(projectDir)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	reg := s.agents
	lib := s.lib
	eng := s.effective
	homeDir := s.homeDir
	manifestPath := project.ResolveManifestPath(s.dataDir)
	s.mu.RUnlock()

	direct, err := project.ListWithManifest(ctx, reg, canon, lib.LibraryDir(), manifestPath)
	if err != nil {
		return nil, err
	}
	if direct == nil {
		direct = []domain.ProjectSkill{}
	}

	evalRes, err := eng.Evaluate(ctx, effective.EvalOptions{
		HomeDir:      homeDir,
		ProjectDir:   canon,
		LibraryDir:   lib.LibraryDir(),
		ManifestPath: manifestPath,
		View:         effective.ViewAll,
		SourceFilter: srcFilter,
		AgentIDs:     agentIDs,
		Parallel:     true,
	})
	if err != nil {
		return nil, err
	}
	estimates := evalRes.Estimates
	if estimates == nil {
		estimates = []domain.AgentContextEstimate{}
	}
	return &ProjectInspection{
		Path:                canon,
		DirectInstallations: direct,
		Estimates:           estimates,
		Diagnostics:         evalRes.Diagnostics,
	}, nil
}

// EvaluateEffective runs effective skill discovery and token estimation for project or global scope.
func (s *Service) EvaluateEffective(ctx context.Context, opts effective.EvalOptions) (*effective.EvalResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	eng := s.effective
	homeDir := s.homeDir
	libDir := s.lib.LibraryDir()
	manifestPath := project.ResolveManifestPath(s.dataDir)
	s.mu.RUnlock()

	if opts.HomeDir == "" {
		opts.HomeDir = homeDir
	}
	if opts.LibraryDir == "" {
		opts.LibraryDir = libDir
	}
	if opts.ManifestPath == "" {
		opts.ManifestPath = manifestPath
	}
	return eng.Evaluate(ctx, opts)
}

// ListProjectSkills returns direct skill installations in dir (project or global home).
func (s *Service) ListProjectSkills(ctx context.Context, dir string) ([]domain.ProjectSkill, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	reg := s.agents
	libDir := s.lib.LibraryDir()
	manifestPath := project.ResolveManifestPath(s.dataDir)
	s.mu.RUnlock()
	return project.ListWithManifest(ctx, reg, dir, libDir, manifestPath)
}

// ListInstalledSkills returns direct skill installations in dir including deployment mode metadata.
func (s *Service) ListInstalledSkills(ctx context.Context, dir string) ([]project.InstalledSkill, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	reg := s.agents
	libDir := s.lib.LibraryDir()
	manifestPath := project.ResolveManifestPath(s.dataDir)
	s.mu.RUnlock()
	return project.InstalledSkills(ctx, reg, dir, libDir, manifestPath)
}

// FindBrokenLinks returns broken skill links in projectDir.
func (s *Service) FindBrokenLinks(ctx context.Context, projectDir string) ([]project.BrokenLink, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	reg := s.agents
	s.mu.RUnlock()
	return project.FindBrokenLinks(ctx, reg, projectDir)
}

// RepairBrokenLinks repairs broken links in projectDir using the library.
func (s *Service) RepairBrokenLinks(ctx context.Context, projectDir string, removeUnrepairable bool) (project.RepairReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	reg := s.agents
	libDir := s.lib.LibraryDir()
	manifestPath := project.ResolveManifestPath(s.dataDir)
	s.mu.RUnlock()

	s.deployMu.Lock()
	defer s.deployMu.Unlock()
	return project.RepairBrokenLinksWithManifest(ctx, reg, projectDir, libDir, manifestPath, removeUnrepairable)
}

// CleanBrokenLinks removes all broken links in projectDir.
func (s *Service) CleanBrokenLinks(ctx context.Context, projectDir string) (project.RepairReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	reg := s.agents
	manifestPath := project.ResolveManifestPath(s.dataDir)
	s.mu.RUnlock()

	s.deployMu.Lock()
	defer s.deployMu.Unlock()
	return project.CleanBrokenLinksWithManifest(ctx, reg, projectDir, manifestPath)
}

// RemoveInstallation removes a single explicitly selected installation entry and updates the manifest.
func (s *Service) RemoveInstallation(ctx context.Context, inst domain.ProjectSkillInstallation) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	reg := s.agents
	manifestPath := project.ResolveManifestPath(s.dataDir)
	s.mu.RUnlock()

	s.deployMu.Lock()
	defer s.deployMu.Unlock()
	return project.RemoveSkillWithManifest(ctx, reg, inst, manifestPath)
}

// UninstallSkillByStorage removes managed symlink or copy deployments of storageName in projectDir.
func (s *Service) UninstallSkillByStorage(ctx context.Context, projectDir, storageName string, targets []domain.InstallTarget) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	reg := s.agents
	manifestPath := project.ResolveManifestPath(s.dataDir)
	rec, err := s.lib.RecordByStorage(storageName)
	var srcDir string
	if err == nil {
		srcDir, err = s.lib.SkillPathByStorage(storageName)
	}
	s.mu.RUnlock()
	if err != nil {
		return err
	}

	s.deployMu.Lock()
	defer s.deployMu.Unlock()
	_, err = project.UninstallSkill(ctx, reg, projectDir, srcDir, rec.Name, targets, project.InstallOptions{
		ManifestPath: manifestPath,
		SkillStorage: storageName,
	})
	return err
}

// RefreshCopyDeployments updates all unmodified copy-mode deployments of storageName
// after the library copy has been updated.
func (s *Service) RefreshCopyDeployments(ctx context.Context, storageName string, force bool) ([]project.DeployAction, error) {
	s.mu.RLock()
	manifestPath := project.ResolveManifestPath(s.dataDir)
	rec, err := s.lib.RecordByStorage(storageName)
	var srcDir string
	if err == nil {
		srcDir, err = s.lib.SkillPathByStorage(storageName)
	}
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}

	s.deployMu.Lock()
	defer s.deployMu.Unlock()
	return project.RefreshCopyDeployments(manifestPath, storageName, rec.Name, srcDir, force)
}

func resolveScopeDestDir(isGlobal bool, projectDir, homeDir string) (string, error) {
	if isGlobal {
		return homeDir, nil
	}
	return CanonicalProjectDir(projectDir)
}
