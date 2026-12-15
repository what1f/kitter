package preset

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/what1f/kitter/internal/domain"
)

// SyncOptions controls conflict handling during preset sync.
type SyncOptions struct {
	OverwriteModified       bool
	Decisions               FileDecisions
	DefaultConflictDecision domain.FileConflictDecision
}

// Install installs a preset into project for the specified targets.
func (s *Store) Install(
	ctx context.Context,
	id, project string,
	targets []domain.InstallTarget,
	skills []domain.SkillSummary,
) (SyncReport, error) {
	return s.InstallWithOptions(ctx, id, project, targets, skills, SyncOptions{OverwriteModified: true})
}

// InstallWithDecisions installs a preset into project, applying file conflict decisions.
func (s *Store) InstallWithDecisions(
	ctx context.Context,
	id, project string,
	targets []domain.InstallTarget,
	skills []domain.SkillSummary,
	decisions FileDecisions,
) (SyncReport, error) {
	return s.InstallWithOptions(ctx, id, project, targets, skills, SyncOptions{
		OverwriteModified: true,
		Decisions:         decisions,
	})
}

// InstallWithOptions installs a preset into project with explicit conflict handling options.
func (s *Store) InstallWithOptions(
	ctx context.Context,
	id, project string,
	targets []domain.InstallTarget,
	skills []domain.SkillSummary,
	opts SyncOptions,
) (SyncReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	p, err := s.findPreset(id)
	if err != nil {
		return SyncReport{}, err
	}
	if len(targets) == 0 {
		return SyncReport{}, fmt.Errorf("at least one install target is required: %w", domain.ErrInvalidArgument)
	}
	info, err := os.Stat(project)
	if err != nil || !info.IsDir() {
		return SyncReport{}, fmt.Errorf("project directory %q does not exist: %w", project, domain.ErrNotFound)
	}
	if err := s.checkFileDecisions(id, project, true, opts.Decisions, opts.DefaultConflictDecision); err != nil {
		return SyncReport{}, err
	}

	if s.isHome(project) {
		hasSkills := len(p.Skills) > 0
		hasMD := s.HasAgentsMD(id)
		if !hasSkills && !hasMD {
			return SyncReport{}, fmt.Errorf("global preset install requires skills or AGENTS.md: %w", domain.ErrInvalidArgument)
		}
		if hasMD {
			globalPaths, err := s.globalAgentsMDPaths(ctx, project, targets)
			if err != nil {
				return SyncReport{}, err
			}
			if len(globalPaths) == 0 {
				return SyncReport{}, fmt.Errorf("no selected target supports global instructions: %w", domain.ErrInvalidArgument)
			}
		}
	}

	projKey := projectKey(project)
	if idx := s.installationIndex(id, projKey); idx >= 0 {
		inst := &s.doc.Installations[idx]
		for _, t := range targets {
			if !containsTarget(inst.Targets, t) {
				inst.Targets = append(inst.Targets, t)
			}
		}
	} else {
		s.doc.Installations = append(s.doc.Installations, persistedInstallation{
			Preset:         id,
			Project:        projKey,
			Targets:        append([]domain.InstallTarget(nil), targets...),
			Owned:          []domain.OwnedLink{},
			GlobalAgentsMd: []domain.OwnedAgentsMd{},
			Files:          []domain.OwnedFile{},
			CreatedDirs:    []string{},
			SkippedFiles:   []string{},
		})
	}

	opts.OverwriteModified = true
	return s.SyncWithOptions(ctx, id, projKey, skills, opts)
}

// Sync brings a project installation in line with the preset, returning *domain.FileConflictError
// if any conflicted or locally modified files lack a decision.
func (s *Store) Sync(
	ctx context.Context,
	id, project string,
	skills []domain.SkillSummary,
	decisions FileDecisions,
) (SyncReport, error) {
	return s.SyncWithOptions(ctx, id, project, skills, SyncOptions{
		OverwriteModified: false,
		Decisions:         decisions,
	})
}

// SyncWithOptions brings a project installation in line with the preset.
func (s *Store) SyncWithOptions(
	ctx context.Context,
	id, project string,
	skills []domain.SkillSummary,
	opts SyncOptions,
) (SyncReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	projKey := projectKey(project)
	p, err := s.findPreset(id)
	if err != nil {
		return SyncReport{}, err
	}
	presetCopy := clonePreset(*p)

	idx := s.installationIndex(id, projKey)
	if idx < 0 {
		return SyncReport{}, fmt.Errorf("preset %q is not installed in %s: %w", id, projKey, domain.ErrNotFound)
	}
	inst := s.doc.Installations[idx]

	_, agentsModified, _, err := s.agentsMDStatus(ctx, id, &inst)
	if err != nil {
		return SyncReport{}, err
	}
	if agentsModified && !opts.OverwriteModified {
		return SyncReport{}, fmt.Errorf("AGENTS.md block was modified locally: %w", domain.ErrPresetConflict)
	}

	if err := s.checkFileDecisions(id, projKey, opts.OverwriteModified, opts.Decisions, opts.DefaultConflictDecision); err != nil {
		return SyncReport{}, err
	}

	fileInst := clonePersistedInstallation(inst)
	if err := s.syncFiles(id, &fileInst, opts.OverwriteModified, opts.Decisions, opts.DefaultConflictDecision); err != nil {
		return SyncReport{}, err
	}

	var report SyncReport
	owned := append([]domain.OwnedLink(nil), inst.Owned...)

	for _, storage := range presetCopy.Skills {
		skill, ok := findSkillSummary(skills, storage)
		if !ok {
			continue
		}
		var missing []domain.InstallTarget
		for _, target := range inst.Targets {
			if !s.targetSupported(ctx, projKey, target) {
				continue
			}
			if s.linker == nil || !s.linker.HasSkill(ctx, projKey, skill, target) {
				missing = append(missing, target)
			}
		}
		if len(missing) == 0 {
			continue
		}
		if s.linker == nil {
			report.Failures = append(report.Failures, SkillFailure{
				Skill: skill.Record.Name,
				Error: "skill linker not configured",
			})
			continue
		}
		if err := s.linker.InstallToProject(ctx, projKey, skill, missing); err != nil {
			report.Failures = append(report.Failures, SkillFailure{
				Skill: skill.Record.Name,
				Error: err.Error(),
			})
			continue
		}
		report.Installed++
		for _, target := range missing {
			link := domain.OwnedLink{Skill: storage, Target: target}
			if !containsOwnedLink(owned, link) {
				owned = append(owned, link)
			}
		}
	}

	var extra, kept []domain.OwnedLink
	for _, link := range owned {
		if containsString(presetCopy.Skills, link.Skill) {
			kept = append(kept, link)
		} else {
			extra = append(extra, link)
		}
	}
	s.releaseLinks(ctx, projKey, id, extra, skills, &report)

	mdContent, err := s.AgentsMD(id)
	if err != nil {
		return SyncReport{}, err
	}
	var projHash *string
	var globalWritten []domain.OwnedAgentsMd
	if s.isHome(projKey) {
		targetPaths, err := s.globalAgentsMDPaths(ctx, projKey, inst.Targets)
		if err != nil {
			return SyncReport{}, err
		}
		for _, old := range inst.GlobalAgentsMd {
			if !containsSamePath(targetPaths, old.Path) {
				if err := RemoveAgentsMDBlock(old.Path, id); err != nil {
					return SyncReport{}, err
				}
			}
		}
		for _, targetPath := range targetPaths {
			h, err := WriteAgentsMDBlock(targetPath, id, mdContent)
			if err != nil {
				return SyncReport{}, err
			}
			if h != nil {
				globalWritten = append(globalWritten, domain.OwnedAgentsMd{
					Path: targetPath,
					Hash: *h,
				})
			}
		}
	} else {
		projHash, err = WriteAgentsMDBlock(filepath.Join(projKey, agentsMDName), id, mdContent)
		if err != nil {
			return SyncReport{}, err
		}
	}

	dst := &s.doc.Installations[idx]
	dst.Owned = kept
	if dst.Owned == nil {
		dst.Owned = []domain.OwnedLink{}
	}
	dst.AgentsMdHash = projHash
	dst.GlobalAgentsMd = globalWritten
	dst.Files = fileInst.Files
	dst.CreatedDirs = fileInst.CreatedDirs
	dst.SkippedFiles = fileInst.SkippedFiles

	if err := s.save(); err != nil {
		return report, err
	}
	return report, nil
}

// Uninstall removes only preset-owned files, directories, skill links, and AGENTS.md blocks,
// leaving all user-written content and unmodified/shared links intact.
func (s *Store) Uninstall(
	ctx context.Context,
	id, project string,
	skills []domain.SkillSummary,
) (SyncReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	projKey := projectKey(project)
	idx := s.installationIndex(id, projKey)
	if idx < 0 {
		return SyncReport{}, fmt.Errorf("preset %q is not installed in %s: %w", id, projKey, domain.ErrNotFound)
	}
	inst := clonePersistedInstallation(s.doc.Installations[idx])

	if err := releaseFiles(projKey, inst.Files); err != nil {
		return SyncReport{}, err
	}
	dirs := append([]string(nil), inst.CreatedDirs...)
	cleanupDirs(projKey, &dirs)

	s.doc.Installations = append(s.doc.Installations[:idx], s.doc.Installations[idx+1:]...)

	var report SyncReport
	s.releaseLinks(ctx, projKey, id, inst.Owned, skills, &report)

	if s.isHome(projKey) {
		var paths []string
		for _, entry := range inst.GlobalAgentsMd {
			paths = append(paths, entry.Path)
		}
		targetPaths, err := s.globalAgentsMDPaths(ctx, projKey, inst.Targets)
		if err == nil {
			for _, tp := range targetPaths {
				if !containsSamePath(paths, tp) {
					paths = append(paths, tp)
				}
			}
		}
		for _, p := range paths {
			if err := RemoveAgentsMDBlock(p, id); err != nil {
				return report, err
			}
		}
	} else {
		if err := RemoveAgentsMDBlock(filepath.Join(projKey, agentsMDName), id); err != nil {
			return report, err
		}
	}

	if err := s.save(); err != nil {
		return report, err
	}
	return report, nil
}
