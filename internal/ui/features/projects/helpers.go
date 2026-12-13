package projects

import (
	"fmt"
	"path/filepath"
	"sort"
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

type aggregatedSkillRow struct {
	Key           string
	Name          string
	SourceSummary string
	PluginName    string
	Managed       bool
	CanRemove     bool
	ProjectSkill  *domain.ProjectSkill
	Agents        []kit.AgentClusterItem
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

func formatApproxTokens(tokens int) string {
	if tokens < 0 {
		tokens = 0
	}
	return fmt.Sprintf("≈ %d tokens", tokens)
}

func cleanContextLabel(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimLeft(s, "·•| ")
	s = strings.TrimRight(s, "·•| ")
	return strings.TrimSpace(s)
}

func countSkillVisibilities(skills []domain.EffectiveSkill) (auto, manual, cond, nameOnly int) {
	for _, sk := range skills {
		switch sk.Visibility {
		case domain.VisibilityAutomatic:
			auto++
		case domain.VisibilityManualOnly:
			manual++
		case domain.VisibilityConditional:
			cond++
		case domain.VisibilityNameOnly:
			nameOnly++
		default:
			auto++
		}
	}
	return auto, manual, cond, nameOnly
}

func instTone(inst domain.ProjectSkillInstallation) kit.Tone {
	if inst.Managed {
		return kit.ToneSuccess
	}
	return kit.ToneWarning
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

func globalSkillCount(store *app.Store) int {
	count := len(store.Skills.GlobalInstalled.Get())
	if store.Projects.SelectedProject.Get() == app.GlobalProjectPath {
		if n := len(store.Projects.InstalledSkills.Get()); n > count {
			count = n
		}
	}
	return count
}

func formatSkillContainerPath(dir, file, projectDir, homeDir string) string {
	var container string
	switch {
	case dir != "":
		container = filepath.Dir(filepath.Clean(dir))
	case file != "":
		parent := filepath.Dir(filepath.Clean(file))
		container = filepath.Dir(parent)
	default:
		return ""
	}
	if projectDir != "" && projectDir != app.GlobalProjectPath {
		cleanProj := filepath.Clean(projectDir)
		prefix := cleanProj + string(filepath.Separator)
		if strings.HasPrefix(container, prefix) {
			if rel, err := filepath.Rel(cleanProj, container); err == nil && rel != "" && !strings.HasPrefix(rel, "..") {
				return filepath.ToSlash(rel)
			}
		}
	}
	return filepath.ToSlash(shortenPath(container, homeDir))
}

func aggregateEffectiveSkills(
	estimates []domain.AgentContextEstimate,
	installed []domain.ProjectSkill,
	lookup map[domain.AgentID]agentMeta,
	filterAgent domain.AgentID,
	selectedProject string,
	homeDir string,
	pluginsOnly bool,
) []aggregatedSkillRow {
	type bucket struct {
		name       string
		pluginName string
		managed    bool
		sources    []string
		sourceSet  map[string]bool
		agents     []kit.AgentClusterItem
		agentSet   map[domain.AgentID]bool
		projSkill  *domain.ProjectSkill
	}

	installedByKey := make(map[string]domain.ProjectSkill, len(installed))
	for _, ps := range installed {
		installedByKey[strings.ToLower(ps.Name)] = ps
	}

	buckets := make(map[string]*bucket)
	addSource := func(b *bucket, src string) {
		src = strings.TrimSpace(src)
		if src == "" || b.sourceSet[src] {
			return
		}
		b.sourceSet[src] = true
		b.sources = append(b.sources, src)
	}
	addAgent := func(b *bucket, id domain.AgentID, name string, icon domain.AgentIcon) {
		if b.agentSet[id] {
			return
		}
		b.agentSet[id] = true
		b.agents = append(b.agents, kit.AgentClusterItem{Name: name, Icon: icon})
	}
	ensureBucket := func(name string) *bucket {
		key := strings.ToLower(strings.TrimSpace(name))
		if b, ok := buckets[key]; ok {
			return b
		}
		b := &bucket{
			name:      name,
			sourceSet: make(map[string]bool),
			agentSet:  make(map[domain.AgentID]bool),
		}
		if ps, ok := installedByKey[key]; ok {
			cp := ps
			b.projSkill = &cp
			for _, inst := range ps.Installations {
				if inst.Managed {
					b.managed = true
				}
			}
		}
		buckets[key] = b
		return b
	}

	for _, est := range estimates {
		if filterAgent != "" && est.AgentID != filterAgent {
			continue
		}
		meta := lookup[est.AgentID]
		agentName := est.AgentName
		if agentName == "" {
			agentName = meta.Name
		}
		if agentName == "" {
			agentName = string(est.AgentID)
		}
		for _, sk := range est.Skills {
			isPlugin := sk.Source == domain.EntrySourcePlugin
			if pluginsOnly != isPlugin {
				continue
			}
			displayName := sk.Name
			if displayName == "" {
				displayName = sk.ID
			}
			b := ensureBucket(displayName)
			if sk.Managed {
				b.managed = true
			}
			if isPlugin && sk.Plugin != nil && sk.Plugin.DisplayName != "" && b.pluginName == "" {
				b.pluginName = sk.Plugin.DisplayName
			}
			switch sk.Source {
			case domain.EntrySourceBuiltin:
				addSource(b, i18n.T("projects.built_in"))
			default:
				src := formatSkillContainerPath(sk.Dir, sk.File, selectedProject, homeDir)
				if src == "" && isPlugin && sk.Plugin != nil {
					src = sk.Plugin.ID
				}
				addSource(b, src)
			}
			addAgent(b, est.AgentID, agentName, meta.Icon)
		}
	}

	// Merge installed skills into the Skills tab when no agent filter is active so
	// managed skills appear immediately even before an effective scan completes.
	if !pluginsOnly && filterAgent == "" {
		for _, ps := range installed {
			b := ensureBucket(ps.Name)
			for _, inst := range ps.Installations {
				if inst.Managed {
					b.managed = true
				}
				if inst.Path != "" {
					addSource(b, formatSkillContainerPath(inst.Path, "", selectedProject, homeDir))
				}
				if inst.Target != domain.UniversalTarget {
					aid := domain.AgentID(inst.Target)
					if meta, ok := lookup[aid]; ok {
						addAgent(b, aid, meta.Name, meta.Icon)
					}
				}
			}
		}
	}

	rows := make([]aggregatedSkillRow, 0, len(buckets))
	scopePrefix := "skills::"
	if pluginsOnly {
		scopePrefix = "plugins::"
	}
	for key, b := range buckets {
		canRemove := b.projSkill != nil && len(b.projSkill.Installations) > 0 && b.managed
		rows = append(rows, aggregatedSkillRow{
			Key:           scopePrefix + selectedProject + "::" + key,
			Name:          b.name,
			SourceSummary: strings.Join(b.sources, "  "),
			PluginName:    b.pluginName,
			Managed:       b.managed,
			CanRemove:     canRemove,
			ProjectSkill:  b.projSkill,
			Agents:        b.agents,
		})
	}

	sort.Slice(rows, func(i, j int) bool {
		return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name)
	})
	return rows
}
