package core

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// InstallSkillsRequest specifies installing one or more library skills into a project or global scope.
type InstallSkillsRequest struct {
	Skills     []domain.SkillSummary
	ProjectDir string
	Global     bool
	Targets    []domain.InstallTarget
	Overwrite  bool
	Mode       domain.InstallMode
	Force      bool
	DryRun     bool
}

// InstallSkillsResult summarizes an install operation.
type InstallSkillsResult struct {
	Installed   int
	Destination string
	Actions     []project.DeployAction
}

// InstallWithOptions deploys one or more library skills with explicit Mode, Force, and DryRun support.
// All targets across all requested skills are pre-flighted before mutating disk or manifest.
func (s *Service) InstallWithOptions(ctx context.Context, req InstallSkillsRequest) ([]project.DeployAction, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(req.Skills) == 0 {
		return nil, fmt.Errorf("at least one skill is required: %w", domain.ErrInvalidArgument)
	}
	if len(req.Targets) == 0 {
		return nil, fmt.Errorf("at least one target is required: %w", domain.ErrInvalidArgument)
	}

	s.mu.RLock()
	reg := s.agents
	homeDir := s.homeDir
	defaultMode := s.cfg.DefaultInstallMode
	manifestPath := project.ResolveManifestPath(s.dataDir)
	s.mu.RUnlock()

	destDir, err := resolveScopeDestDir(req.Global, req.ProjectDir, homeDir)
	if err != nil {
		return nil, err
	}

	mode := req.Mode
	if mode == "" {
		mode = defaultMode
	}
	mode = domain.NormalizeInstallMode(mode)
	force := req.Force || req.Overwrite

	// Pre-flight across every requested skill before mutating anything on disk.
	var planned []project.DeployAction
	var allTargetConflicts []domain.TargetConflictDetail
	var allLocalModPaths []string
	var localModSkill string
	seenDestOwner := make(map[string]string)

	for _, sk := range req.Skills {
		storage := sk.Record.EffectiveStorageName()
		opts := project.InstallOptions{
			Mode:         mode,
			Force:        force,
			DryRun:       true,
			ManifestPath: manifestPath,
			SkillStorage: storage,
		}
		acts, dErr := project.DeploySkill(ctx, reg, destDir, sk.Path, sk.Record.Name, req.Targets, opts)
		for _, act := range acts {
			key := project.InstallationKey(act.Path)
			if prev, exists := seenDestOwner[key]; exists && prev != storage {
				return planned, fmt.Errorf("conflicting destination %s between skills %q and %q: %w", act.Path, prev, storage, domain.ErrAlreadyExists)
			}
			seenDestOwner[key] = storage
		}
		planned = append(planned, acts...)
		if dErr != nil {
			var tcErr *domain.TargetConflictError
			var lmErr *domain.LocalModConflictError
			switch {
			case errors.As(dErr, &tcErr):
				allTargetConflicts = append(allTargetConflicts, tcErr.Conflicts...)
			case errors.As(dErr, &lmErr):
				if localModSkill == "" {
					localModSkill = lmErr.SkillName
				}
				allLocalModPaths = append(allLocalModPaths, lmErr.Paths...)
			default:
				return planned, dErr
			}
		}
	}

	if len(allTargetConflicts) > 0 {
		return planned, &domain.TargetConflictError{Conflicts: allTargetConflicts}
	}
	if len(allLocalModPaths) > 0 {
		return planned, &domain.LocalModConflictError{SkillName: localModSkill, Paths: allLocalModPaths}
	}
	if req.DryRun {
		return planned, nil
	}

	var executed []project.DeployAction
	for _, sk := range req.Skills {
		opts := project.InstallOptions{
			Mode:         mode,
			Force:        force,
			DryRun:       false,
			ManifestPath: manifestPath,
			SkillStorage: sk.Record.EffectiveStorageName(),
		}
		acts, dErr := project.DeploySkill(ctx, reg, destDir, sk.Path, sk.Record.Name, req.Targets, opts)
		executed = append(executed, acts...)
		if dErr != nil {
			return executed, dErr
		}
	}

	if !req.Global && !platform.SamePath(destDir, homeDir) {
		s.mu.Lock()
		config.TouchProject(&s.cfg, destDir)
		_ = config.SaveTo(s.dataDir, s.cfg)
		s.lib.Config = s.cfg
		s.mu.Unlock()
	}
	return executed, nil
}

// InstallSkills plans, validates conflicts, executes installation, and updates remembered projects.
func (s *Service) InstallSkills(ctx context.Context, req InstallSkillsRequest) (InstallSkillsResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	homeDir := s.homeDir
	s.mu.RUnlock()

	destDir, err := resolveScopeDestDir(req.Global, req.ProjectDir, homeDir)
	if err != nil {
		return InstallSkillsResult{}, err
	}
	actions, err := s.InstallWithOptions(ctx, req)
	if err != nil {
		return InstallSkillsResult{Destination: destDir, Actions: actions}, err
	}
	return InstallSkillsResult{
		Installed:   len(req.Skills),
		Destination: destDir,
		Actions:     actions,
	}, nil
}

// UninstallSkillsRequest selects project or global skill installations for removal.
type UninstallSkillsRequest struct {
	SkillSelectors   []string
	Paths            []string
	ProjectDir       string
	Global           bool
	Targets          []domain.InstallTarget
	IncludeUnmanaged bool
	Force            bool
	DryRun           bool
}

type matchedRemoval struct {
	skillName string
	inst      project.SkillInstallation
}

// UninstallWithOptions plans and removes matching installations with Force and DryRun support,
// protecting unmanaged paths and locally modified copy-mode deployments.
func (s *Service) UninstallWithOptions(ctx context.Context, req UninstallSkillsRequest) ([]project.DeployAction, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	matches, manifestPath, err := s.planUninstallMatches(ctx, req)
	if err != nil {
		return nil, err
	}

	actions := make([]project.DeployAction, 0, len(matches))
	toRemove := make([]domain.ProjectSkillInstallation, 0, len(matches))
	seen := make(map[string]bool, len(matches))

	for _, m := range matches {
		key := project.InstallationKey(m.inst.Path)
		if seen[key] {
			continue
		}
		seen[key] = true
		mode := m.inst.InstallMode
		if mode == "" {
			mode = domain.InstallModeSymlink
		}
		actions = append(actions, project.DeployAction{
			SkillName: m.skillName,
			Target:    m.inst.Target,
			Path:      m.inst.Path,
			Mode:      mode,
			Action:    project.ActionRemove,
		})
		toRemove = append(toRemove, domain.ProjectSkillInstallation{
			Target:  m.inst.Target,
			Path:    m.inst.Path,
			Managed: m.inst.Managed,
		})
	}

	if req.DryRun {
		return actions, nil
	}

	s.mu.RLock()
	reg := s.agents
	s.mu.RUnlock()

	report := project.RemoveSkillsWithManifest(ctx, reg, toRemove, manifestPath)
	if len(report.Failures) > 0 {
		return actions, fmt.Errorf("failed to remove %d installation(s): %s", len(report.Failures), report.Failures[0])
	}
	return actions, nil
}

// UninstallSkills validates and removes matching skill installations.
// If any matched installation is unmanaged and IncludeUnmanaged is false, it returns
// *UnmanagedInstallError without removing anything. Locally modified copy deployments
// return *domain.LocalModConflictError unless Force is true.
func (s *Service) UninstallSkills(ctx context.Context, req UninstallSkillsRequest) (project.RemovalReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	matches, manifestPath, err := s.planUninstallMatches(ctx, req)
	if err != nil {
		return project.RemovalReport{}, err
	}
	if req.DryRun {
		return project.RemovalReport{Removed: len(matches)}, nil
	}

	toRemove := make([]domain.ProjectSkillInstallation, 0, len(matches))
	for _, m := range matches {
		toRemove = append(toRemove, domain.ProjectSkillInstallation{
			Target:  m.inst.Target,
			Path:    m.inst.Path,
			Managed: m.inst.Managed,
		})
	}

	s.mu.RLock()
	reg := s.agents
	s.mu.RUnlock()
	return project.RemoveSkillsWithManifest(ctx, reg, toRemove, manifestPath), nil
}

func (s *Service) planUninstallMatches(ctx context.Context, req UninstallSkillsRequest) ([]matchedRemoval, string, error) {
	if len(req.SkillSelectors) == 0 && len(req.Paths) == 0 {
		return nil, "", fmt.Errorf("specify at least one skill name or --path to uninstall: %w", domain.ErrInvalidArgument)
	}

	s.mu.RLock()
	reg := s.agents
	lib := s.lib
	homeDir := s.homeDir
	manifestPath := project.ResolveManifestPath(s.dataDir)
	s.mu.RUnlock()

	destDir, err := resolveScopeDestDir(req.Global, req.ProjectDir, homeDir)
	if err != nil {
		return nil, "", err
	}

	var targetFilter map[domain.InstallTarget]bool
	if len(req.Targets) > 0 {
		targetFilter = make(map[domain.InstallTarget]bool, len(req.Targets))
		for _, t := range req.Targets {
			targetFilter[t] = true
		}
	}

	installed, err := project.InstalledSkills(ctx, reg, destDir, lib.LibraryDir(), manifestPath)
	if err != nil {
		return nil, "", err
	}

	skillNames := make(map[string]bool, len(req.SkillSelectors))
	skillStorages := make(map[string]bool, len(req.SkillSelectors))
	for _, sel := range req.SkillSelectors {
		if sk, err := lib.Resolve(ctx, sel); err == nil {
			skillNames[sk.Record.Name] = true
			skillStorages[sk.Record.EffectiveStorageName()] = true
		} else {
			skillNames[sel] = true
		}
	}
	pathKeys := make(map[string]bool, len(req.Paths))
	for _, rp := range req.Paths {
		abs, err := filepath.Abs(rp)
		if err != nil {
			return nil, "", err
		}
		pathKeys[project.InstallationKey(abs)] = true
	}

	var matches []matchedRemoval
	var unmanagedPaths []string
	var localModPaths []string
	var localModSkill string

	for _, ps := range installed {
		for _, inst := range ps.Installations {
			matched := skillNames[ps.Name] ||
				(inst.SkillStorage != "" && skillStorages[inst.SkillStorage]) ||
				pathKeys[project.InstallationKey(inst.Path)]
			if !matched {
				continue
			}
			if targetFilter != nil && !targetFilter[inst.Target] {
				continue
			}
			if !inst.Managed && !req.IncludeUnmanaged && !req.Force {
				unmanagedPaths = append(unmanagedPaths, inst.Path)
				continue
			}
			if inst.Managed && inst.InstallMode == domain.InstallModeCopy && inst.DeployedHash != "" && !req.Force {
				if curHash, hErr := platform.HashDirSHA256(inst.Path); hErr != nil || curHash != inst.DeployedHash {
					if localModSkill == "" {
						localModSkill = ps.Name
					}
					localModPaths = append(localModPaths, inst.Path)
					continue
				}
			}
			matches = append(matches, matchedRemoval{skillName: ps.Name, inst: inst})
		}
	}

	if len(unmanagedPaths) > 0 {
		return nil, manifestPath, &UnmanagedInstallError{Paths: unmanagedPaths}
	}
	if len(localModPaths) > 0 {
		return nil, manifestPath, &domain.LocalModConflictError{SkillName: localModSkill, Paths: localModPaths}
	}
	return matches, manifestPath, nil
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
	return project.RemoveSkillWithManifest(ctx, reg, inst, manifestPath)
}

// UninstallSkillByStorage removes managed symlink or copy deployments of storageName in projectDir.
func (s *Service) UninstallSkillByStorage(ctx context.Context, projectDir, storageName string, targets []domain.InstallTarget) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	reg := s.agents
	lib := s.lib
	manifestPath := project.ResolveManifestPath(s.dataDir)
	s.mu.RUnlock()

	rec, err := lib.RecordByStorage(storageName)
	if err != nil {
		return err
	}
	srcDir, err := lib.SkillPathByStorage(storageName)
	if err != nil {
		return err
	}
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
	lib := s.lib
	manifestPath := project.ResolveManifestPath(s.dataDir)
	s.mu.RUnlock()

	rec, err := lib.RecordByStorage(storageName)
	if err != nil {
		return nil, err
	}
	srcDir, err := lib.SkillPathByStorage(storageName)
	if err != nil {
		return nil, err
	}
	return project.RefreshCopyDeployments(manifestPath, storageName, rec.Name, srcDir, force)
}

func resolveScopeDestDir(isGlobal bool, projectDir, homeDir string) (string, error) {
	if isGlobal {
		return homeDir, nil
	}
	return CanonicalProjectDir(projectDir)
}
