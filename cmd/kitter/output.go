package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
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
		ID:                  "id:" + s.Record.EffectiveStorageName(),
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
	resolved, err := core.CanonicalProjectDir(path)
	if err != nil {
		return "", fmt.Errorf("%s", i18n.T("errors.project_missing", "path", path))
	}
	return resolved, nil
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
	case domain.OriginPlugin:
		if o.SourceID == "git" {
			repo := o.Meta["repo_url"]
			if repo == "" {
				repo = o.Locator
			}
			summary := "git:" + repo
			if ref := strings.TrimSpace(o.Meta["ref"]); ref != "" {
				summary += "@" + ref
			}
			if sub := strings.Trim(o.Meta["subpath"], "/"); sub != "" {
				return fmt.Sprintf("%s (%s)", summary, sub)
			}
			return summary
		}
		if o.Locator != "" {
			if o.SourceID != "" {
				return "plugin:" + o.SourceID + ":" + o.Locator
			}
			return "plugin:" + o.Locator
		}
		if o.SourceID != "" {
			return "plugin:" + o.SourceID
		}
		return "plugin"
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

// effectiveSkillOutput aligns CLI JSON output with the stable Kitter JSON schema.
type effectiveSkillOutput struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	WhenToUse   *string             `json:"when_to_use"`
	Path        string              `json:"path"`
	RootPath    *string             `json:"root_path"`
	PromptPath  *string             `json:"prompt_path"`
	Scope       domain.RootScope    `json:"scope"`
	Visibility  string              `json:"visibility"`
	Source      effectiveSourceJSON `json:"source"`
}

type effectiveSourceJSON struct {
	Type        string `json:"type"`
	ID          string `json:"id,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
}

// agentEstimateOutput aligns CLI JSON output for `project --json` and `agents check --json`.
type agentEstimateOutput struct {
	Agent             domain.AgentID         `json:"agent"`
	DiscoveredCount   int                    `json:"discovered_count"`
	ModelVisibleCount int                    `json:"model_visible_count"`
	ManualOnlyCount   int                    `json:"manual_only_count"`
	ConditionalCount  int                    `json:"conditional_count"`
	NameOnlyCount     int                    `json:"name_only_count"`
	EstimatedTokens   int                    `json:"estimated_tokens"`
	Skills            []effectiveSkillOutput `json:"skills"`
}

func formatVisibilityJSON(v domain.SkillVisibility) string {
	switch v {
	case domain.VisibilityManualOnly:
		return "manual_only"
	case domain.VisibilityNameOnly:
		return "name_only"
	case domain.VisibilityConditional:
		return "conditional"
	default:
		return "automatic"
	}
}

func formatSourceJSON(src domain.SkillEntrySource, plugin *domain.PluginBadge) effectiveSourceJSON {
	if src == domain.EntrySourcePlugin && plugin != nil {
		return effectiveSourceJSON{
			Type:        "plugin",
			ID:          plugin.ID,
			DisplayName: plugin.DisplayName,
		}
	}
	if src == "" {
		return effectiveSourceJSON{Type: "filesystem"}
	}
	return effectiveSourceJSON{Type: string(src)}
}

func toAgentEstimateOutputs(estimates []domain.AgentContextEstimate) []agentEstimateOutput {
	out := make([]agentEstimateOutput, 0, len(estimates))
	for _, est := range estimates {
		skills := make([]effectiveSkillOutput, 0, len(est.Skills))
		var modelVisible, manualOnly, conditional, nameOnly int
		for _, sk := range est.Skills {
			switch sk.Visibility {
			case domain.VisibilityManualOnly:
				manualOnly++
			case domain.VisibilityConditional:
				conditional++
			case domain.VisibilityNameOnly:
				nameOnly++
				modelVisible++
			default:
				modelVisible++
			}
			var whenPtr *string
			if sk.WhenToUse != "" {
				v := sk.WhenToUse
				whenPtr = &v
			}
			var promptPtr *string
			if sk.PromptPath != "" {
				v := sk.PromptPath
				promptPtr = &v
			}
			var rootPtr *string
			if sk.RootPath != "" {
				v := sk.RootPath
				rootPtr = &v
			} else if sk.Dir != "" {
				v := filepath.Dir(sk.Dir)
				rootPtr = &v
			}
			skills = append(skills, effectiveSkillOutput{
				ID:          sk.ID,
				Name:        sk.Name,
				Description: sk.Description,
				WhenToUse:   whenPtr,
				Path:        sk.File,
				RootPath:    rootPtr,
				PromptPath:  promptPtr,
				Scope:       sk.Scope,
				Visibility:  formatVisibilityJSON(sk.Visibility),
				Source:      formatSourceJSON(sk.Source, sk.Plugin),
			})
		}
		out = append(out, agentEstimateOutput{
			Agent:             est.AgentID,
			DiscoveredCount:   len(est.Skills),
			ModelVisibleCount: modelVisible,
			ManualOnlyCount:   manualOnly,
			ConditionalCount:  conditional,
			NameOnlyCount:     nameOnly,
			EstimatedTokens:   est.EstimatedTokens,
			Skills:            skills,
		})
	}
	return out
}
