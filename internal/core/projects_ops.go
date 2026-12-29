package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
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
	if !req.DryRun {
		s.deployMu.Lock()
	}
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
				if !req.DryRun {
					s.deployMu.Unlock()
				}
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
				if !req.DryRun {
					s.deployMu.Unlock()
				}
				return planned, dErr
			}
		}
	}

	if len(allTargetConflicts) > 0 {
		if !req.DryRun {
			s.deployMu.Unlock()
		}
		return planned, &domain.TargetConflictError{Conflicts: allTargetConflicts}
	}
	if len(allLocalModPaths) > 0 {
		if !req.DryRun {
			s.deployMu.Unlock()
		}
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
			s.deployMu.Unlock()
			return executed, dErr
		}
	}
	s.deployMu.Unlock()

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
	s.mu.RLock()
	reg, homeDir, libDir, manifestPath := s.agents, s.homeDir, s.lib.LibraryDir(), project.ResolveManifestPath(s.dataDir)
	sel, err := resolveUninstallSelectors(ctx, s.lib, req.SkillSelectors, req.Paths)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}

	if !req.DryRun {
		s.deployMu.Lock()
		defer s.deployMu.Unlock()
	}
	matches, err := planUninstallMatches(ctx, reg, libDir, homeDir, manifestPath, req, sel)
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
	s.mu.RLock()
	reg, homeDir, libDir, manifestPath := s.agents, s.homeDir, s.lib.LibraryDir(), project.ResolveManifestPath(s.dataDir)
	sel, err := resolveUninstallSelectors(ctx, s.lib, req.SkillSelectors, req.Paths)
	s.mu.RUnlock()
	if err != nil {
		return project.RemovalReport{}, err
	}

	if !req.DryRun {
		s.deployMu.Lock()
		defer s.deployMu.Unlock()
	}
	matches, err := planUninstallMatches(ctx, reg, libDir, homeDir, manifestPath, req, sel)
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
	return project.RemoveSkillsWithManifest(ctx, reg, toRemove, manifestPath), nil
}

type resolvedUninstallSelectors struct {
	exactStorages  map[string]bool
	unmanagedNames map[string]bool
	rawNames       map[string]bool
	pathKeys       map[string]bool
}

func resolveUninstallSelectors(
	ctx context.Context,
	lib *library.Library,
	skillSelectors, paths []string,
) (resolvedUninstallSelectors, error) {
	if len(skillSelectors) == 0 && len(paths) == 0 {
		return resolvedUninstallSelectors{}, fmt.Errorf("specify at least one skill name or --path to uninstall: %w", domain.ErrInvalidArgument)
	}
	sel := resolvedUninstallSelectors{
		exactStorages:  make(map[string]bool, len(skillSelectors)),
		unmanagedNames: make(map[string]bool, len(skillSelectors)),
		rawNames:       make(map[string]bool, len(skillSelectors)),
		pathKeys:       make(map[string]bool, len(paths)),
	}
	for _, s := range skillSelectors {
		if rawStorage, isExplicitID := strings.CutPrefix(s, "id:"); isExplicitID {
			if sk, err := lib.Resolve(ctx, s); err == nil {
				sel.exactStorages[sk.Record.EffectiveStorageName()] = true
			} else if trimmed := strings.TrimSpace(rawStorage); trimmed != "" {
				sel.exactStorages[trimmed] = true
			}
			continue
		}
		if sk, err := lib.Resolve(ctx, s); err == nil {
			sel.exactStorages[sk.Record.EffectiveStorageName()] = true
			sel.unmanagedNames[sk.Record.Name] = true
		} else if errors.Is(err, domain.ErrNotFound) {
			sel.rawNames[s] = true
		} else {
			return resolvedUninstallSelectors{}, err
		}
	}
	for _, rp := range paths {
		abs, err := filepath.Abs(rp)
		if err != nil {
			return resolvedUninstallSelectors{}, err
		}
		sel.pathKeys[project.InstallationKey(abs)] = true
	}
	return sel, nil
}

func planUninstallMatches(
	ctx context.Context,
	reg *agent.Registry,
	libDir, homeDir, manifestPath string,
	req UninstallSkillsRequest,
	sel resolvedUninstallSelectors,
) ([]matchedRemoval, error) {
	destDir, err := resolveScopeDestDir(req.Global, req.ProjectDir, homeDir)
	if err != nil {
		return nil, err
	}

	var targetFilter map[domain.InstallTarget]bool
	if len(req.Targets) > 0 {
		targetFilter = make(map[domain.InstallTarget]bool, len(req.Targets))
		for _, t := range req.Targets {
			targetFilter[t] = true
		}
	}

	installed, err := project.InstalledSkills(ctx, reg, destDir, libDir, manifestPath)
	if err != nil {
		return nil, err
	}

	var matches []matchedRemoval
	matchedPathKeys := make(map[string]bool)
	rawStorageByName := make(map[string]string)
	var unmanagedPaths, localModPaths []string
	var localModSkill string

	matchEntry := func(pk, name, storage string) bool {
		switch {
		case sel.pathKeys[pk]:
			return true
		case storage != "":
			return sel.exactStorages[storage] || sel.rawNames[name]
		default:
			return sel.unmanagedNames[name] || sel.rawNames[name]
		}
	}
	checkRawAmbiguity := func(name, storage string) error {
		if !sel.rawNames[name] || storage == "" {
			return nil
		}
		if prev, ok := rawStorageByName[name]; ok && prev != storage {
			return fmt.Errorf("%s: %w", i18n.T("errors.skill_id_required"), domain.ErrInvalidArgument)
		}
		rawStorageByName[name] = storage
		return nil
	}

	for _, ps := range installed {
		for _, inst := range ps.Installations {
			if err := checkRawAmbiguity(ps.Name, inst.SkillStorage); err != nil {
				return nil, err
			}
			pk := project.InstallationKey(inst.Path)
			if !matchEntry(pk, ps.Name, inst.SkillStorage) || (targetFilter != nil && !targetFilter[inst.Target]) {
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
			matchedPathKeys[pk] = true
			matches = append(matches, matchedRemoval{skillName: ps.Name, inst: inst})
		}
	}

	if manifest, mErr := project.LoadManifest(manifestPath); mErr == nil {
		for _, rec := range project.FindDeploymentsByProject(manifest, destDir) {
			if rec.Mode != domain.InstallModeSymlink || rec.Path == "" {
				continue
			}
			pk := project.InstallationKey(rec.Path)
			if matchedPathKeys[pk] {
				continue
			}
			if isLink, _ := platform.IsDirLink(rec.Path); !isLink {
				continue
			}
			if _, resolveErr := platform.ResolvePath(rec.Path); !errors.Is(resolveErr, os.ErrNotExist) {
				continue
			}
			if err := checkRawAmbiguity(rec.SkillName, rec.SkillStorage); err != nil {
				return nil, err
			}
			if targetFilter != nil && !targetFilter[rec.Target] {
				continue
			}
			if !matchEntry(pk, rec.SkillName, rec.SkillStorage) {
				continue
			}
			matchedPathKeys[pk] = true
			matches = append(matches, matchedRemoval{
				skillName: rec.SkillName,
				inst: project.SkillInstallation{
					Target: rec.Target, Path: rec.Path, Managed: true,
					InstallMode: domain.InstallModeSymlink, SkillStorage: rec.SkillStorage,
				},
			})
		}
	}

	if len(unmanagedPaths) > 0 {
		return nil, &UnmanagedInstallError{Paths: unmanagedPaths}
	}
	if len(localModPaths) > 0 {
		return nil, &domain.LocalModConflictError{SkillName: localModSkill, Paths: localModPaths}
	}
	return matches, nil
}
