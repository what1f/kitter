package app

import (
	"context"
	"errors"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

// InstallWithMode deploys storageName into projectDir (or global scope when projectDir is empty,
// GlobalProjectPath, or the user home directory) using the chosen symlink or copy mode.
// Locally modified copy-mode conflicts are returned as *domain.LocalModConflictError without
// emitting a toast so callers can prompt the user before retrying with force=true.
func (s *SkillsStore) InstallWithMode(
	storageName, projectDir string,
	targets []domain.InstallTarget,
	mode domain.InstallMode,
	force bool,
) <-chan error {
	targetsCopy := append([]domain.InstallTarget(nil), targets...)
	return s.runInteractiveMutation(func() error {
		ctx := context.Background()
		s.root.mu.RLock()
		homeDir := s.root.homeDir
		s.root.mu.RUnlock()

		rec, srcDir, err := s.root.svc.SkillRecordPathByStorage(storageName)
		if err != nil {
			return err
		}
		isGlobal := isGlobalProjectDir(projectDir, homeDir)
		req := core.InstallSkillsRequest{
			Skills:     []domain.SkillSummary{{Record: rec, Path: srcDir}},
			ProjectDir: projectDir,
			Global:     isGlobal,
			Targets:    targetsCopy,
			Mode:       mode,
			Force:      force,
		}
		_, err = s.root.svc.InstallWithOptions(ctx, req)
		if isPreFlightInstallConflict(err) {
			return err
		}
		s.root.syncFromCore()
		refreshErr := s.Refresh()
		_ = s.root.Projects.Refresh()
		_ = <-s.root.Projects.RefreshEffective()
		if err != nil {
			return err
		}
		return refreshErr
	})
}

// UninstallWithForce removes managed deployments for storageName from projectDir (or global scope).
// Locally modified copy-mode deployments return *domain.LocalModConflictError unless force is true.
func (s *SkillsStore) UninstallWithForce(
	storageName, projectDir string,
	targets []domain.InstallTarget,
	force bool,
) <-chan error {
	targetsCopy := append([]domain.InstallTarget(nil), targets...)
	return s.runInteractiveMutation(func() error {
		ctx := context.Background()
		s.root.mu.RLock()
		homeDir := s.root.homeDir
		s.root.mu.RUnlock()

		isGlobal := isGlobalProjectDir(projectDir, homeDir)
		req := core.UninstallSkillsRequest{
			SkillSelectors: []string{"id:" + storageName},
			ProjectDir:     projectDir,
			Global:         isGlobal,
			Targets:        targetsCopy,
			Force:          force,
		}
		_, err := s.root.svc.UninstallWithOptions(ctx, req)
		if isLocalModConflict(err) {
			return err
		}
		refreshErr := s.Refresh()
		_ = s.root.Projects.Refresh()
		_ = <-s.root.Projects.RefreshEffective()
		if err != nil {
			return err
		}
		return refreshErr
	})
}

func isGlobalProjectDir(projectDir, homeDir string) bool {
	if projectDir == "" || projectDir == GlobalProjectPath {
		return true
	}
	return homeDir != "" && platform.SamePath(projectDir, homeDir)
}

func isLocalModConflict(err error) bool {
	var lmErr *domain.LocalModConflictError
	return errors.As(err, &lmErr)
}

func isPreFlightInstallConflict(err error) bool {
	if isLocalModConflict(err) {
		return true
	}
	var tcErr *domain.TargetConflictError
	return errors.As(err, &tcErr)
}

func (s *SkillsStore) runInteractiveMutation(fn func() error) <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() { s.LastError.Set("") })
		if err := fn(); err != nil {
			if !isLocalModConflict(err) {
				s.reportError(err)
			}
			return err
		}
		return nil
	})
}

func buildSkillProjectInstalls(
	ctx context.Context,
	reg *agent.Registry,
	homeDir string,
	candidates []string,
	sourceDir string,
	skillName string,
	manifestPath string,
	skillStorage string,
) ([]string, []SkillProjectInstall) {
	if reg == nil || len(candidates) == 0 {
		return nil, nil
	}
	enabled := reg.Agents()
	var installedProjects []string
	var out []SkillProjectInstall
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		foundInsts, err := project.FindSkillInstallations(ctx, reg, dir, sourceDir, skillName, manifestPath, skillStorage)
		if err != nil || len(foundInsts) == 0 {
			continue
		}
		isGlobal := homeDir != "" && platform.SamePath(dir, homeDir)
		entry := SkillProjectInstall{
			Project:  dir,
			IsGlobal: isGlobal,
		}
		seenTarget := map[domain.InstallTarget]bool{}
		seenAgent := map[domain.AgentID]bool{}
		hasUniversal := false
		for _, inst := range foundInsts {
			if !seenTarget[inst.Target] {
				seenTarget[inst.Target] = true
				entry.Targets = append(entry.Targets, inst.Target)
			}
			if inst.Target.IsUniversal() {
				hasUniversal = true
			} else if def, ok := reg.Agent(string(inst.Target)); ok && def.Spec != nil && !seenAgent[def.ID] {
				seenAgent[def.ID] = true
				entry.AgentNames = append(entry.AgentNames, def.Spec.Name)
				entry.AgentIcons = append(entry.AgentIcons, def.Spec.Icon)
			}
		}
		if hasUniversal {
			for _, def := range enabled {
				if def.Spec != nil && !seenAgent[def.ID] && (!isGlobal || !def.Spec.GlobalOnly || def.Spec.Install != nil) {
					seenAgent[def.ID] = true
					entry.AgentNames = append(entry.AgentNames, def.Spec.Name)
					entry.AgentIcons = append(entry.AgentIcons, def.Spec.Icon)
				}
			}
		}
		installedProjects = append(installedProjects, dir)
		out = append(out, entry)
	}
	return installedProjects, out
}
