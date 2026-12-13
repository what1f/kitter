package app

import (
	"context"

	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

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
