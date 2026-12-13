package projects

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/kit"
)

type agentMeta struct {
	Name string
	Icon domain.AgentIcon
}

func agentLookupMap(agents []app.AgentListItem) map[domain.AgentID]agentMeta {
	out := make(map[domain.AgentID]agentMeta, len(agents))
	for _, a := range agents {
		name := a.Name
		if name == "" {
			name = string(a.ID)
		}
		out[a.ID] = agentMeta{
			Name: name,
			Icon: a.Icon,
		}
	}
	return out
}

func shortenPath(p, homeDir string) string {
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	if homeDir != "" {
		cleanHome := filepath.Clean(homeDir)
		if clean == cleanHome {
			return "~"
		}
		prefix := cleanHome + string(filepath.Separator)
		if strings.HasPrefix(clean, prefix) {
			return "~" + string(filepath.Separator) + strings.TrimPrefix(clean, prefix)
		}
	}
	return clean
}

func formatTokens(tokens int) string {
	if tokens <= 0 {
		return "0"
	}
	if tokens >= 1000 {
		return fmt.Sprintf("~%.1fk", float64(tokens)/1000.0)
	}
	return fmt.Sprintf("~%d", tokens)
}

func tokenTone(tokens int) kit.Tone {
	switch {
	case tokens >= 12000:
		return kit.ToneDanger
	case tokens >= 5000:
		return kit.ToneWarning
	case tokens > 0:
		return kit.ToneSuccess
	default:
		return kit.ToneNeutral
	}
}

func trimColonLabel(raw string) string {
	trimmed := strings.TrimSpace(raw)
	return strings.TrimSpace(strings.TrimRight(trimmed, ":："))
}

func effectiveTabLabel() string {
	label := trimColonLabel(i18n.T("cli.effective_skills", "count", ""))
	if label == "" {
		return i18n.T("common.all_skills")
	}
	return label
}

func projectScopeLabel() string {
	label := trimColonLabel(i18n.T("cli.project", "path", ""))
	if label == "" {
		return i18n.T("common.projects")
	}
	return label
}

func scopeViewToIndex(v app.ScopeView) int {
	switch v {
	case app.ScopeViewProject:
		return 1
	case app.ScopeViewGlobal:
		return 2
	default:
		return 0
	}
}

func indexToScopeView(idx int) app.ScopeView {
	switch idx {
	case 1:
		return app.ScopeViewProject
	case 2:
		return app.ScopeViewGlobal
	default:
		return app.ScopeViewAll
	}
}

func sourceFilterToIndex(f app.SourceFilter) int {
	switch f {
	case app.SourceFilterSkills:
		return 1
	case app.SourceFilterPlugins:
		return 2
	default:
		return 0
	}
}

func indexToSourceFilter(idx int) app.SourceFilter {
	switch idx {
	case 1:
		return app.SourceFilterSkills
	case 2:
		return app.SourceFilterPlugins
	default:
		return app.SourceFilterAll
	}
}

func instTone(inst domain.ProjectSkillInstallation) kit.Tone {
	if inst.Managed {
		return kit.ToneSuccess
	}
	return kit.ToneWarning
}

func projectSkillTone(sk domain.ProjectSkill) kit.Tone {
	if len(sk.Installations) == 0 {
		return kit.ToneNeutral
	}
	managedCount := 0
	for _, inst := range sk.Installations {
		if inst.Managed {
			managedCount++
		}
	}
	switch {
	case managedCount == len(sk.Installations):
		return kit.ToneSuccess
	case managedCount > 0:
		return kit.ToneWarning
	default:
		return kit.ToneNeutral
	}
}

func visibilityTone(vis domain.SkillVisibility) kit.Tone {
	switch vis {
	case domain.VisibilityAutomatic:
		return kit.ToneSuccess
	case domain.VisibilityConditional:
		return kit.ToneAccent
	case domain.VisibilityNameOnly:
		return kit.ToneWarning
	case domain.VisibilityManualOnly:
		return kit.ToneNeutral
	default:
		return kit.ToneNeutral
	}
}

func visibilityLabel(vis domain.SkillVisibility) string {
	switch vis {
	case domain.VisibilityAutomatic:
		return i18n.T("skills.automatic_trigger")
	case domain.VisibilityManualOnly:
		return i18n.T("common.manual")
	case domain.VisibilityConditional:
		return i18n.T("projects.filter")
	case domain.VisibilityNameOnly:
		return i18n.T("install.skill")
	default:
		return ""
	}
}

func rootScopeLabel(scope domain.RootScope) string {
	switch scope {
	case domain.ScopeUser, domain.ScopeSystem:
		return i18n.T("common.global")
	case domain.ScopeLocal, domain.ScopeRepository:
		return projectScopeLabel()
	default:
		return ""
	}
}

func refKindLabel(kind domain.ReferenceKind) string {
	switch kind {
	case domain.ReferenceLink:
		return i18n.T("add.local_mode_link")
	case domain.ReferenceDirect:
		return i18n.T("add.local_mode_copy")
	case domain.ReferencePlugin:
		return i18n.T("common.plugins")
	case domain.ReferenceAlias:
		return i18n.T("cli.external")
	default:
		return ""
	}
}

func projectDisplayName(entry app.ProjectEntry) string {
	if entry.IsGlobal {
		return i18n.T("projects.global")
	}
	if entry.Name != "" {
		return entry.Name
	}
	return filepath.Base(entry.Path)
}

func hasTag(tags []domain.Tag, id domain.TagID) bool {
	for _, t := range tags {
		if t.ID == id {
			return true
		}
	}
	return false
}
