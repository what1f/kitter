package preset

import (
	"context"
	"fmt"

	"github.com/what1f/kitter/internal/domain"
)

// Status computes drift between a preset definition and its installation in project.
func (s *Store) Status(
	ctx context.Context,
	id, project string,
	skills []domain.SkillSummary,
) (domain.PresetStatus, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	projKey := projectKey(project)
	p, err := s.findPreset(id)
	if err != nil {
		return domain.PresetStatus{}, err
	}
	idx := s.installationIndex(id, projKey)
	if idx < 0 {
		return domain.PresetStatus{}, fmt.Errorf("preset %q is not installed in %s: %w", id, projKey, domain.ErrNotFound)
	}
	inst := &s.doc.Installations[idx]

	st := domain.PresetStatus{
		MissingSkills: []string{},
		ExtraSkills:   []string{},
		Files:         []domain.FileStatus{},
	}

	for _, storage := range p.Skills {
		skill, ok := findSkillSummary(skills, storage)
		if !ok {
			continue
		}
		allLinked := true
		for _, target := range inst.Targets {
			if !s.targetSupported(ctx, projKey, target) {
				continue
			}
			if s.linker == nil || !s.linker.HasSkill(ctx, projKey, skill, target) {
				allLinked = false
				break
			}
		}
		if !allLinked {
			st.MissingSkills = append(st.MissingSkills, storage)
		}
	}

	for _, link := range inst.Owned {
		if !containsString(p.Skills, link.Skill) && !containsString(st.ExtraSkills, link.Skill) {
			st.ExtraSkills = append(st.ExtraSkills, link.Skill)
		}
	}

	projOutdated, projModified, globalOutdated, err := s.agentsMDStatus(ctx, id, inst)
	if err != nil {
		return domain.PresetStatus{}, err
	}
	st.AgentsMdOutdated = projOutdated
	st.AgentsMdModified = projModified
	st.GlobalMdOutdated = globalOutdated

	files, err := s.fileStatus(id, projKey)
	if err != nil {
		return domain.PresetStatus{}, err
	}
	st.Files = files

	hasFileChanges := false
	for _, f := range files {
		if f.State != domain.FileStateCurrent {
			hasFileChanges = true
			break
		}
	}
	st.HasPendingChanges = len(st.MissingSkills) > 0 ||
		len(st.ExtraSkills) > 0 ||
		st.AgentsMdOutdated ||
		st.AgentsMdModified ||
		st.GlobalMdOutdated ||
		hasFileChanges

	return st, nil
}

func (s *Store) releaseLinks(
	ctx context.Context,
	projKey, id string,
	links []domain.OwnedLink,
	skills []domain.SkillSummary,
	report *SyncReport,
) {
	removedSkills := make(map[string]bool)
	for _, link := range links {
		if s.releaseLink(ctx, projKey, id, link, skills, report) {
			removedSkills[link.Skill] = true
		}
	}
	report.Removed += len(removedSkills)
}

func (s *Store) releaseLink(
	ctx context.Context,
	projKey, id string,
	link domain.OwnedLink,
	skills []domain.SkillSummary,
	report *SyncReport,
) bool {
	// If another preset in the same project still wants this skill+target, hand over ownership.
	for i := range s.doc.Installations {
		other := &s.doc.Installations[i]
		if other.Project != projKey || other.Preset == id || !containsTarget(other.Targets, link.Target) {
			continue
		}
		if otherPreset, err := s.findPreset(other.Preset); err == nil && containsString(otherPreset.Skills, link.Skill) {
			if !containsOwnedLink(other.Owned, link) {
				other.Owned = append(other.Owned, link)
			}
			return false
		}
	}

	skill, ok := findSkillSummary(skills, link.Skill)
	if !ok || s.linker == nil {
		return false
	}
	if err := s.linker.RemoveFromProject(ctx, projKey, skill, []domain.InstallTarget{link.Target}); err != nil {
		report.Failures = append(report.Failures, SkillFailure{
			Skill: skill.Record.Name,
			Error: err.Error(),
		})
		return false
	}
	return true
}

func (s *Store) targetSupported(ctx context.Context, project string, target domain.InstallTarget) bool {
	if target.IsUniversal() {
		return true
	}
	if s.agents == nil {
		return true
	}
	def, ok := s.agents.Agent(string(target))
	if !ok {
		def, ok = s.agents.AgentAny(string(target))
	}
	if !ok {
		return false
	}
	home, err := s.resolveHome()
	if err != nil {
		return false
	}
	if s.isHome(project) {
		p, ok, diag := s.agents.Executor().InstallGlobal(ctx, def, home)
		return diag == nil && ok && p != ""
	}
	if def.Spec.GlobalOnly {
		return false
	}
	p, ok, diag := s.agents.Executor().InstallProject(ctx, def, project, home)
	return diag == nil && ok && p != ""
}

func findSkillSummary(skills []domain.SkillSummary, storageName string) (domain.SkillSummary, bool) {
	for _, sk := range skills {
		if sk.Record.EffectiveStorageName() == storageName {
			return sk, true
		}
	}
	return domain.SkillSummary{}, false
}

func containsTarget(targets []domain.InstallTarget, target domain.InstallTarget) bool {
	for _, t := range targets {
		if t == target {
			return true
		}
	}
	return false
}

func containsOwnedLink(links []domain.OwnedLink, target domain.OwnedLink) bool {
	for _, l := range links {
		if l == target {
			return true
		}
	}
	return false
}

func clonePersistedInstallation(src persistedInstallation) persistedInstallation {
	cp := src
	cp.Targets = append([]domain.InstallTarget(nil), src.Targets...)
	cp.Owned = append([]domain.OwnedLink(nil), src.Owned...)
	cp.GlobalAgentsMd = append([]domain.OwnedAgentsMd(nil), src.GlobalAgentsMd...)
	cp.Files = append([]domain.OwnedFile(nil), src.Files...)
	cp.CreatedDirs = append([]string(nil), src.CreatedDirs...)
	cp.SkippedFiles = append([]string(nil), src.SkippedFiles...)
	if src.AgentsMdHash != nil {
		h := *src.AgentsMdHash
		cp.AgentsMdHash = &h
	}
	return cp
}
