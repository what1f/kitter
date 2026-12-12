package project

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

const universalSkillsRel = ".agents/skills"

// ResolveTargetRoot resolves the on-disk skill directory for target in projectDir.
// When projectDir resolves to homeDir (global scope), the agent's global install
// path is used instead of its project-relative path.
func ResolveTargetRoot(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, homeDir string,
	target domain.InstallTarget,
) (string, bool, error) {
	if projectDir == "" {
		return "", false, fmt.Errorf("projectDir is empty: %w", domain.ErrInvalidArgument)
	}
	if homeDir == "" {
		homeDir, _ = platform.UserHome()
	}

	if target.IsUniversal() {
		return filepath.Join(projectDir, filepath.FromSlash(universalSkillsRel)), true, nil
	}
	if reg == nil {
		return "", false, fmt.Errorf("agent registry is required for target %q: %w", target, domain.ErrInvalidArgument)
	}

	canonicalID, ok := reg.Resolve(string(target))
	if !ok {
		return "", false, nil
	}
	def, ok := reg.Agent(string(canonicalID))
	if !ok || def.Spec.Install == nil {
		return "", false, nil
	}

	isGlobal := homeDir != "" && platform.SamePath(projectDir, homeDir)
	if isGlobal {
		pv := def.Spec.Install.Global
		if !pv.IsHook() {
			if pv.Template == "" {
				return "", false, nil
			}
			return platform.ExpandPathTemplate(pv.Template, homeDir, homeDir), true, nil
		}
		dir, ok, diag := reg.Executor().InstallGlobal(ctx, def, homeDir)
		if diag != nil {
			return "", false, fmt.Errorf("%s: %s", def.ID, diag.Message)
		}
		return dir, ok, nil
	}

	pv := def.Spec.Install.Project
	if !pv.IsHook() {
		if pv.Template == "" {
			return "", false, nil
		}
		return platform.ExpandPathTemplate(pv.Template, homeDir, projectDir), true, nil
	}
	dir, ok, diag := reg.Executor().InstallProject(ctx, def, projectDir, homeDir)
	if diag != nil {
		return "", false, fmt.Errorf("%s: %s", def.ID, diag.Message)
	}
	return dir, ok, nil
}

// ResolveGlobalTargetRoot resolves the user-level global skill directory for target.
func ResolveGlobalTargetRoot(
	ctx context.Context,
	reg *agent.Registry,
	homeDir string,
	target domain.InstallTarget,
) (string, bool, error) {
	if homeDir == "" {
		var err error
		homeDir, err = platform.UserHome()
		if err != nil {
			return "", false, err
		}
	}
	return ResolveTargetRoot(ctx, reg, homeDir, homeDir, target)
}

func resolveInstallationRoots(
	ctx context.Context,
	reg *agent.Registry,
	projectDir string,
	targets []domain.InstallTarget,
) ([]string, error) {
	if len(targets) == 0 {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.install_location_required"), domain.ErrInvalidArgument)
	}
	homeDir, _ := platform.UserHome()
	roots := make([]string, 0, len(targets))
	for _, target := range targets {
		root, ok, err := ResolveTargetRoot(ctx, reg, projectDir, homeDir, target)
		if err != nil {
			return nil, err
		}
		if !ok || root == "" {
			agentName := string(target)
			if reg != nil {
				if def, found := reg.AgentAny(string(target)); found {
					agentName = def.Spec.Name
				}
			}
			return nil, fmt.Errorf("%s: %w", i18n.T("errors.install_target_unavailable", "agent", agentName), domain.ErrInvalidArgument)
		}
		roots = append(roots, root)
	}
	return roots, nil
}

func allInstallTargets(reg *agent.Registry) []domain.InstallTarget {
	if reg == nil {
		return []domain.InstallTarget{domain.UniversalTarget}
	}
	raw := reg.InstallTargets()
	out := make([]domain.InstallTarget, len(raw))
	for i, t := range raw {
		out[i] = domain.InstallTarget(t)
	}
	return out
}

// InstallationKey normalizes the parent directory of path without resolving
// the final skill link itself, so two paths sharing an aliased parent directory
// produce the same deduplication key.
func InstallationKey(path string) string {
	parent := filepath.Dir(path)
	normParent := platform.NormalizePath(parent)
	base := filepath.Base(path)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return normParent
	}
	return filepath.Join(normParent, base)
}

// IsSupportedInstallationPath verifies that inst.Path lies directly inside a
// valid project or global target directory for inst.Target before deletion.
func IsSupportedInstallationPath(
	ctx context.Context,
	reg *agent.Registry,
	homeDir string,
	inst domain.ProjectSkillInstallation,
) bool {
	if inst.Path == "" {
		return false
	}
	parent := filepath.Dir(inst.Path)
	if parent == "" || parent == "." {
		return false
	}
	if homeDir == "" {
		homeDir, _ = platform.UserHome()
	}

	// Check global root match.
	if homeDir != "" {
		if root, ok, err := ResolveGlobalTargetRoot(ctx, reg, homeDir, inst.Target); err == nil && ok && platform.SamePath(parent, root) {
			return true
		}
	}

	// Walk ancestors of parent to see if any ancestor produces parent as the project root.
	cur := parent
	for i := 0; i < 8; i++ {
		next := filepath.Dir(cur)
		if next == cur {
			break
		}
		cur = next
		if root, ok, err := ResolveTargetRoot(ctx, reg, cur, homeDir, inst.Target); err == nil && ok && platform.SamePath(parent, root) {
			return true
		}
	}
	return false
}
