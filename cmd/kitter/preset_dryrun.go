package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/domain"
)

func withTemporaryInstallMode(svc *core.Service, mode domain.InstallMode, fn func() error) error {
	if mode == "" {
		return fn()
	}
	prev := svc.Config().DefaultInstallMode
	if domain.NormalizeInstallMode(prev) == domain.NormalizeInstallMode(mode) {
		return fn()
	}
	if err := svc.SetDefaultInstallMode(mode); err != nil {
		return err
	}
	defer func() { _ = svc.SetDefaultInstallMode(prev) }()
	return fn()
}

func (a *appCtx) planPresetInstallDryRun(
	svc *core.Service,
	presetSel, projectPath string,
	globalScope bool,
	targets []domain.InstallTarget,
	mode domain.InstallMode,
	overwrite bool,
) ([]DryRunAction, error) {
	pr, err := svc.ResolvePreset(presetSel)
	if err != nil {
		return nil, err
	}
	destDir := svc.HomeDir()
	if !globalScope {
		destDir, err = core.CanonicalProjectDir(projectPath)
		if err != nil {
			return nil, err
		}
	}

	var actions []DryRunAction
	if len(pr.Skills) > 0 {
		allSkills, err := svc.ListSkills(a.ctx, "")
		if err != nil {
			return nil, err
		}
		byStorage := make(map[string]domain.SkillSummary, len(allSkills))
		for _, sk := range allSkills {
			byStorage[sk.Record.EffectiveStorageName()] = sk
		}
		var skills []domain.SkillSummary
		for _, storage := range pr.Skills {
			if sk, ok := byStorage[storage]; ok {
				skills = append(skills, sk)
			}
		}
		if len(skills) > 0 {
			deployActs, err := svc.InstallWithOptions(a.ctx, core.InstallSkillsRequest{
				Skills:     skills,
				ProjectDir: projectPath,
				Global:     globalScope,
				Targets:    targets,
				Mode:       mode,
				Overwrite:  overwrite,
				Force:      overwrite,
				DryRun:     true,
			})
			if err != nil {
				return nil, err
			}
			actions = append(actions, deployActionsToDryRun(deployActs)...)
		}
	}
	if content, err := svc.PresetAgentsMD(pr.ID); err == nil && strings.TrimSpace(content) != "" {
		actions = append(actions, DryRunAction{
			Op:     "write",
			Target: filepath.Join(destDir, "AGENTS.md"),
			Detail: "preset=" + pr.Name,
		})
	}
	if files, err := svc.ListPresetFiles(pr.ID); err == nil {
		for _, rel := range files {
			actions = append(actions, DryRunAction{
				Op:     "write",
				Target: filepath.Join(destDir, filepath.FromSlash(rel)),
				Detail: "preset=" + pr.Name,
			})
		}
	}
	return actions, nil
}

func (a *appCtx) planPresetSyncDryRun(
	svc *core.Service,
	presetSel, projectPath string,
	globalScope bool,
	mode domain.InstallMode,
) ([]DryRunAction, error) {
	entries, err := svc.PresetStatuses(a.ctx, presetSel, projectPath, globalScope)
	if err != nil {
		return nil, err
	}
	effMode := mode
	if effMode == "" {
		effMode = domain.NormalizeInstallMode(svc.Config().DefaultInstallMode)
	}
	var actions []DryRunAction
	for _, e := range entries {
		for _, sk := range e.Status.MissingSkills {
			actions = append(actions, DryRunAction{
				Op:     "install",
				Target: e.Project,
				Detail: fmt.Sprintf("skill=%s, preset=%s, mode=%s", sk, e.Preset, effMode),
			})
		}
		for _, sk := range e.Status.ExtraSkills {
			actions = append(actions, DryRunAction{
				Op:     "remove",
				Target: e.Project,
				Detail: fmt.Sprintf("skill=%s, preset=%s", sk, e.Preset),
			})
		}
		if e.Status.AgentsMdOutdated || e.Status.GlobalMdOutdated {
			actions = append(actions, DryRunAction{
				Op:     "sync",
				Target: filepath.Join(e.Project, "AGENTS.md"),
				Detail: "preset=" + e.Preset,
			})
		}
		for _, f := range e.Status.Files {
			if f.Removed || f.State == domain.FileStateRemoved {
				actions = append(actions, DryRunAction{
					Op:     "remove",
					Target: filepath.Join(e.Project, filepath.FromSlash(f.Path)),
					Detail: "preset=" + e.Preset,
				})
			} else if f.State == domain.FileStateOutdated || f.State == domain.FileStateModified || f.State == domain.FileStateConflict {
				actions = append(actions, DryRunAction{
					Op:     "sync",
					Target: filepath.Join(e.Project, filepath.FromSlash(f.Path)),
					Detail: fmt.Sprintf("preset=%s, state=%s", e.Preset, f.State),
				})
			}
		}
	}
	return actions, nil
}

func (a *appCtx) planPresetUninstallDryRun(
	svc *core.Service,
	presetSel, projectPath string,
	globalScope bool,
) ([]DryRunAction, error) {
	pr, err := svc.ResolvePreset(presetSel)
	if err != nil {
		return nil, err
	}
	destDir := svc.HomeDir()
	if !globalScope {
		destDir, err = core.CanonicalProjectDir(projectPath)
		if err != nil {
			return nil, err
		}
	}
	instRec, ok := svc.PresetStore().Installation(pr.ID, destDir)
	if !ok {
		return nil, fmt.Errorf("preset %q is not installed in %s: %w", pr.Name, destDir, domain.ErrNotFound)
	}
	skillSet := make(map[string]bool, len(pr.Skills))
	for _, storage := range pr.Skills {
		skillSet[storage] = true
	}
	targetSet := make(map[domain.InstallTarget]bool, len(instRec.Targets))
	for _, t := range instRec.Targets {
		targetSet[t] = true
	}

	var actions []DryRunAction
	if installed, listErr := svc.ListInstalledSkills(a.ctx, destDir); listErr == nil {
		for _, ps := range installed {
			for _, inst := range ps.Installations {
				if !inst.Managed || !skillSet[inst.SkillStorage] {
					continue
				}
				if len(targetSet) > 0 && !targetSet[inst.Target] {
					continue
				}
				actions = append(actions, DryRunAction{
					Op:     "remove",
					Target: inst.Path,
					Detail: fmt.Sprintf("%s, preset=%s", ps.Name, pr.Name),
				})
			}
		}
	}
	if content, err := svc.PresetAgentsMD(pr.ID); err == nil && strings.TrimSpace(content) != "" {
		actions = append(actions, DryRunAction{
			Op:     "remove",
			Target: filepath.Join(destDir, "AGENTS.md"),
			Detail: "preset=" + pr.Name,
		})
	}
	if files, err := svc.ListPresetFiles(pr.ID); err == nil {
		for _, rel := range files {
			actions = append(actions, DryRunAction{
				Op:     "remove",
				Target: filepath.Join(destDir, filepath.FromSlash(rel)),
				Detail: "preset=" + pr.Name,
			})
		}
	}
	return actions, nil
}
