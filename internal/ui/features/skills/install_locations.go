package skills

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
)

type universalAgentItem struct {
	ID   domain.AgentID
	Name string
	Icon domain.AgentIcon
}

type specificTargetItem struct {
	Target      domain.InstallTarget
	Name        string
	Icon        domain.AgentIcon
	DisplayPath string
}

type installLocationSnapshot struct {
	UniversalPath   string
	UniversalAgents []universalAgentItem
	SpecificTargets []specificTargetItem
}

func computeInstallLocations(
	ctx context.Context,
	reg *agent.Registry,
	homeDir string,
	projectDir string,
	isGlobal bool,
) installLocationSnapshot {
	snap := installLocationSnapshot{
		UniversalPath: ".agents/skills",
	}
	if isGlobal {
		snap.UniversalPath = "~/.agents/skills"
	}
	if reg == nil {
		return snap
	}

	probeDir := strings.TrimSpace(projectDir)
	if isGlobal || probeDir == "" {
		probeDir = homeDir
	}
	univAbs := filepath.Clean(filepath.Join(probeDir, ".agents", "skills"))
	if isGlobal {
		univAbs = filepath.Clean(filepath.Join(homeDir, ".agents", "skills"))
	}

	host := agent.HostContext{
		Home:     homeDir,
		Cwd:      probeDir,
		RepoRoot: agent.FindRepoRoot(probeDir),
		IsGlobal: isGlobal,
	}

	exec := reg.Executor()
	for _, def := range reg.Agents() {
		if def == nil || def.Spec == nil {
			continue
		}
		if !isGlobal && def.Spec.GlobalOnly {
			continue
		}

		// Determine if this agent reads the universal .agents/skills root.
		if exec != nil && def.Spec.Skills != nil {
			roots, _ := exec.SkillsRoots(ctx, def, host)
			for _, r := range roots {
				cleanRoot := filepath.Clean(r.Path)
				if cleanRoot == univAbs || strings.HasSuffix(filepath.ToSlash(cleanRoot), "/.agents/skills") {
					snap.UniversalAgents = append(snap.UniversalAgents, universalAgentItem{
						ID:   def.ID,
						Name: def.Spec.Name,
						Icon: def.Spec.Icon,
					})
					break
				}
			}
		}

		// Determine agent-specific install location (skipping universal duplicates).
		if def.Spec.Install == nil {
			continue
		}
		displayPath := resolveAgentDisplayPath(ctx, exec, def, homeDir, projectDir, univAbs, isGlobal)
		if displayPath == "" {
			continue
		}
		snap.SpecificTargets = append(snap.SpecificTargets, specificTargetItem{
			Target:      domain.InstallTarget(def.ID),
			Name:        def.Spec.Name,
			Icon:        def.Spec.Icon,
			DisplayPath: displayPath,
		})
	}
	return snap
}

func resolveAgentDisplayPath(
	ctx context.Context,
	exec *agent.Executor,
	def *agent.AgentDef,
	homeDir string,
	projectDir string,
	univAbs string,
	isGlobal bool,
) string {
	if isGlobal {
		if exec == nil {
			return ""
		}
		dir, ok, _ := exec.InstallGlobal(ctx, def, homeDir)
		if !ok || strings.TrimSpace(dir) == "" {
			return ""
		}
		clean := filepath.Clean(dir)
		if clean == univAbs {
			return ""
		}
		return shortenHomePath(clean, homeDir)
	}

	pv := def.Spec.Install.Project
	if !pv.IsHook() {
		tpl := strings.TrimSpace(pv.Template)
		if tpl == "" {
			return ""
		}
		norm := filepath.ToSlash(filepath.Clean(tpl))
		if norm == ".agents/skills" {
			return ""
		}
		return norm
	}
	if exec == nil || strings.TrimSpace(projectDir) == "" {
		return ""
	}
	dir, ok, _ := exec.InstallProject(ctx, def, projectDir, homeDir)
	if !ok || strings.TrimSpace(dir) == "" {
		return ""
	}
	clean := filepath.Clean(dir)
	if clean == univAbs {
		return ""
	}
	if rel, err := filepath.Rel(projectDir, clean); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return shortenHomePath(clean, homeDir)
}

func installProjectOptions(entries []app.ProjectEntry, current string) []string {
	paths := make([]string, 0, len(entries)+2)
	for _, e := range entries {
		if e.IsGlobal || strings.TrimSpace(e.Path) == "" {
			continue
		}
		paths = append(paths, e.Path)
	}
	if cur := strings.TrimSpace(current); cur != "" && cur != app.GlobalProjectPath && !slices.Contains(paths, cur) {
		paths = append([]string{cur}, paths...)
	}
	paths = append(paths, app.GlobalProjectPath)
	return paths
}

func installProjectLabel(entries []app.ProjectEntry, path string) string {
	if path == app.GlobalProjectPath {
		return i18n.T("common.global")
	}
	return projectDisplayName(entries, path)
}

func projectDisplayName(entries []app.ProjectEntry, path string) string {
	for _, e := range entries {
		if !e.IsGlobal && e.Path == path && strings.TrimSpace(e.Name) != "" {
			return e.Name
		}
	}
	if base := filepath.Base(path); base != "" && base != "." {
		return base
	}
	return path
}
