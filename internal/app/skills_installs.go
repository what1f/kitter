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
		lib := s.root.lib
		homeDir := s.root.homeDir
		s.root.mu.RUnlock()

		rec, err := lib.RecordByStorage(storageName)
		if err != nil {
			return err
		}
		srcDir, err := lib.SkillPathByStorage(storageName)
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
		if _, err := s.root.svc.InstallWithOptions(ctx, req); err != nil {
			return err
		}
		s.root.syncFromCore()
		if err := s.Refresh(); err != nil {
			return err
		}
		_ = s.root.Projects.Refresh()
		return nil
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
		if _, err := s.root.svc.UninstallWithOptions(ctx, req); err != nil {
			return err
		}
		if err := s.Refresh(); err != nil {
			return err
		}
		_ = s.root.Projects.Refresh()
		return nil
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
	libraryDir string,
	homeDir string,
	projects []string,
	skillName string,
) []SkillProjectInstall {
	if reg == nil || len(projects) == 0 {
		return nil
	}
	enabled := reg.Agents()
	out := make([]SkillProjectInstall, 0, len(projects))
	for _, dir := range projects {
		isGlobal := homeDir != "" && platform.SamePath(dir, homeDir)
		entry := SkillProjectInstall{
			Project:  dir,
			IsGlobal: isGlobal,
		}
		list, err := project.List(ctx, reg, dir, libraryDir)
		if err == nil {
			for _, ps := range list {
				if ps.Name != skillName {
					continue
				}
				seenTarget := map[domain.InstallTarget]bool{}
				seenAgent := map[domain.AgentID]bool{}
				hasUniversal := false
				for _, inst := range ps.Installations {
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
				break
			}
		}
		out = append(out, entry)
	}
	return out
}
