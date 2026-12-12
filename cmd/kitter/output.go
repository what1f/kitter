package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

func (a *appCtx) writeJSON(v any) error {
	enc := json.NewEncoder(a.stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// skillOutput matches the CLI JSON contract for `list` and `show`.
type skillOutput struct {
	ID                  string             `json:"id"`
	Name                string             `json:"name"`
	Description         string             `json:"description"`
	OriginalDescription string             `json:"original_description"`
	CustomDescription   *string            `json:"custom_description"`
	Origin              domain.SkillOrigin `json:"origin"`
	Path                string             `json:"path"`
	Group               *string            `json:"group"`
	Tags                []string           `json:"tags"`
	InstalledProjects   int                `json:"installed_projects"`
	ManualOnly          bool               `json:"manual_only"`
	UpdateAvailable     bool               `json:"update_available"`
}

func buildSkillOutput(lib *library.Library, tagSet *tags.TagSet, s domain.SkillSummary) skillOutput {
	groupName := groupNameByID(lib.Groups(), s.Record.GroupID)
	tagPaths := []string{}
	if tagSet != nil {
		for _, t := range tagSet.AssignedTags(s.Record.EffectiveStorageName()) {
			if p, ok := tagSet.Path(t.ID); ok {
				tagPaths = append(tagPaths, p)
			} else {
				tagPaths = append(tagPaths, t.Name)
			}
		}
	}
	return skillOutput{
		ID:                  s.Record.EffectiveStorageName(),
		Name:                s.Record.Name,
		Description:         s.DisplayDescription(),
		OriginalDescription: s.OriginalDescription,
		CustomDescription:   s.Record.CustomDescription,
		Origin:              s.Record.Origin,
		Path:                s.Path,
		Group:               groupName,
		Tags:                tagPaths,
		InstalledProjects:   s.InstalledProjects,
		ManualOnly:          s.ManualOnly,
		UpdateAvailable:     s.Record.UpdateAvailable,
	}
}

func groupNameByID(groups []domain.SkillGroup, id *string) *string {
	if id == nil || *id == "" {
		return nil
	}
	for _, g := range groups {
		if g.ID == *id {
			name := g.Name
			return &name
		}
	}
	return nil
}

func resolveSkills(ctx context.Context, lib *library.Library, selectors []string) ([]domain.SkillSummary, error) {
	seen := map[string]bool{}
	out := make([]domain.SkillSummary, 0, len(selectors))
	for _, sel := range selectors {
		s, err := lib.Resolve(ctx, sel)
		if err != nil {
			return nil, err
		}
		key := s.Record.EffectiveStorageName()
		if !seen[key] {
			seen[key] = true
			out = append(out, s)
		}
	}
	return out, nil
}

func parseTarget(reg *agent.Registry, input string) (domain.InstallTarget, error) {
	v := strings.TrimSpace(input)
	if v == string(domain.UniversalTarget) {
		return domain.UniversalTarget, nil
	}
	if reg != nil {
		if id, ok := reg.Resolve(v); ok {
			if def, found := reg.Agent(string(id)); found && def.Spec != nil && def.Spec.Install != nil {
				return domain.InstallTarget(id), nil
			}
		}
		return "", fmt.Errorf("%s", i18n.T(
			"errors.target_invalid",
			"target", input,
			"values", strings.Join(reg.InstallTargets(), ", "),
		))
	}
	return "", fmt.Errorf("invalid target %q", input)
}

func parseTargets(reg *agent.Registry, raw []string) ([]domain.InstallTarget, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("%s", i18n.T("errors.install_location_required"))
	}
	seen := map[domain.InstallTarget]bool{}
	out := make([]domain.InstallTarget, 0, len(raw))
	for _, item := range raw {
		t, err := parseTarget(reg, item)
		if err != nil {
			return nil, err
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out, nil
}

func parseAgentID(reg *agent.Registry, input string) (domain.AgentID, error) {
	if id, ok := reg.Resolve(strings.TrimSpace(input)); ok {
		return id, nil
	}
	defs := reg.Agents()
	names := make([]string, 0, len(defs))
	for _, d := range defs {
		names = append(names, string(d.ID))
	}
	return "", fmt.Errorf("%s", i18n.T(
		"errors.agent_invalid",
		"agent", input,
		"values", strings.Join(names, ", "),
	))
}

func canonicalProject(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("%s", i18n.T("errors.project_missing", "path", path))
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s", i18n.T("errors.project_missing", "path", path))
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved), nil
	}
	return filepath.Clean(abs), nil
}

func originName(kind agent.PluginOriginKind) string {
	switch kind {
	case agent.OriginBuiltin:
		return "builtin"
	case agent.OriginUser:
		return "user"
	case agent.OriginOverride:
		return "override"
	default:
		return string(kind)
	}
}

func skillOriginSummary(o domain.SkillOrigin) string {
	switch o.Type {
	case domain.OriginBuiltin:
		return "builtin"
	case domain.OriginNpx:
		return "npx:" + o.Repository
	case domain.OriginClaudeMarketplace:
		return "claude:" + o.Plugin
	case domain.OriginGit:
		if o.Subdir != nil && *o.Subdir != "" {
			return fmt.Sprintf("git:%s (%s)", o.Repository, *o.Subdir)
		}
		return "git:" + o.Repository
	case domain.OriginLocal:
		if o.Path != "" {
			return o.Path
		}
		return o.SourceRoot
	default:
		return "unknown"
	}
}

func finishBatch(stdout, stderr io.Writer, key string, succeeded int, failures []string) error {
	msg := i18n.TN(key, succeeded)
	if len(failures) == 0 {
		fmt.Fprintln(stdout, msg)
		return nil
	}
	if succeeded > 0 {
		fmt.Fprintln(stderr, msg)
	}
	return fmt.Errorf("%s", i18n.TN(
		"cli.operations_failed",
		len(failures),
		"failures", strings.Join(failures, "; "),
	))
}

// cliSkillLinker bridges preset.Store to internal/core/project installation primitives.
type cliSkillLinker struct {
	reg  *agent.Registry
	home string
}

func (l *cliSkillLinker) InstallToProject(ctx context.Context, projectDir string, skill domain.SkillSummary, targets []domain.InstallTarget) error {
	return project.InstallFromPath(ctx, l.reg, projectDir, skill.Path, skill.Record.Name, targets)
}

func (l *cliSkillLinker) RemoveFromProject(ctx context.Context, projectDir string, skill domain.SkillSummary, targets []domain.InstallTarget) error {
	return project.UninstallFromPath(ctx, l.reg, projectDir, skill.Path, skill.Record.Name, targets)
}

func (l *cliSkillLinker) HasSkill(ctx context.Context, projectDir string, skill domain.SkillSummary, target domain.InstallTarget) bool {
	root, ok, err := project.ResolveTargetRoot(ctx, l.reg, projectDir, l.home, target)
	if err != nil || !ok || root == "" {
		return false
	}
	return platform.SamePath(filepath.Join(root, skill.Record.Name), skill.Path)
}
