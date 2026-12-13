package skills

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type skillListItemKind uint8

const (
	listItemGroupHeader skillListItemKind = iota
	listItemSkill
)

type skillListItem struct {
	kind     skillListItemKind
	key      string
	group    domain.SkillGroup
	count    int
	skill    domain.SkillSummary
	indented bool
}

func buildSkillTreeItems(
	filtered []domain.SkillSummary,
	groups []domain.SkillGroup,
	collapsed map[string]bool,
	searching bool,
) []skillListItem {
	if len(filtered) == 0 {
		return nil
	}

	groupExists := make(map[string]bool, len(groups))
	for _, g := range groups {
		groupExists[g.ID] = true
	}

	var builtins []domain.SkillSummary
	byGroup := make(map[string][]domain.SkillSummary, len(groups))
	var ungrouped []domain.SkillSummary

	for _, it := range filtered {
		if it.Record.Origin.IsBuiltin() {
			builtins = append(builtins, it)
			continue
		}
		if it.Record.GroupID != nil && groupExists[*it.Record.GroupID] {
			gid := *it.Record.GroupID
			byGroup[gid] = append(byGroup[gid], it)
			continue
		}
		ungrouped = append(ungrouped, it)
	}

	out := make([]skillListItem, 0, len(filtered)+len(groups))

	for _, it := range builtins {
		storage := it.Record.EffectiveStorageName()
		out = append(out, skillListItem{
			kind:  listItemSkill,
			key:   "skill:" + storage,
			skill: it,
		})
	}

	for _, g := range groups {
		members := byGroup[g.ID]
		if len(members) == 0 {
			continue
		}
		out = append(out, skillListItem{
			kind:  listItemGroupHeader,
			key:   "group:" + g.ID,
			group: g,
			count: len(members),
		})
		if searching || !collapsed[g.ID] {
			for _, m := range members {
				storage := m.Record.EffectiveStorageName()
				out = append(out, skillListItem{
					kind:     listItemSkill,
					key:      "skill:" + storage,
					skill:    m,
					indented: true,
				})
			}
		}
	}

	for _, it := range ungrouped {
		storage := it.Record.EffectiveStorageName()
		out = append(out, skillListItem{
			kind:  listItemSkill,
			key:   "skill:" + storage,
			skill: it,
		})
	}

	return out
}

func skillGroupHeaderRow(store *app.Store, state *pageState, grp domain.SkillGroup, count int) {
	header := kit.CollapsibleGroupHeader(
		grp.Name,
		count,
		func() bool {
			if strings.TrimSpace(store.Skills.SearchQuery.Get()) != "" {
				return true
			}
			return !store.Skills.CollapsedGroups.Get()[grp.ID]
		},
		func() {
			store.Skills.ToggleGroupCollapsed(grp.ID)
		},
	)
	kit.ContextMenu(header, func() []kit.ContextMenuItem {
		return []kit.ContextMenuItem{
			{
				Label:   i18n.T("common.rename"),
				Icon:    ds.IconPencil,
				OnClick: func() { state.openRenameGroup(grp) },
			},
			{
				Label:   i18n.T("skills.delete_group"),
				Icon:    ds.IconTrash,
				Danger:  true,
				OnClick: func() { state.openDeleteGroup(store, grp) },
			},
		}
	})
}

func skillListRow(store *app.Store, state *pageState, it domain.SkillSummary, indented bool) {
	storage := it.Record.EffectiveStorageName()
	name := it.Record.Name
	builtin := it.Record.Origin.IsBuiltin()
	projectCount := it.InstalledProjects

	icon := ds.IconPackage
	if builtin {
		icon = ds.IconCrown
	}

	row := kit.ListRow(kit.ListRowOptions{
		Height: 50,
		Selected: func() bool {
			return store.Skills.SelectedStorage.Get() == storage
		},
		OnClick: func() {
			store.Skills.Select(storage)
		},
		Content: func() {
			if indented {
				ui.Box().Style(s.Width(10), s.NoShrink(true))
			}
			kit.IconToned(icon, kit.ToneNeutral, 15)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
				kit.MonoText(name).Style(s.FontWeight(s.Semibold), s.SingleLine(true))
				kit.Caption(func() string {
					isGlobal := store.Skills.GlobalInstalled.Get()[storage]
					return skillInstallSubtitle(isGlobal, projectCount)
				}).Style(s.SingleLine(true))
			})
			if it.ManualOnly {
				kit.Pill(i18n.T("common.manual"), kit.WithPillIcon(ds.IconHand))
			}
			if it.Record.UpdateAvailable {
				kit.StatusDot(kit.ToneAccent, 6)
			}
		},
	})

	kit.ContextMenu(row, func() []kit.ContextMenuItem {
		items := []kit.ContextMenuItem{
			{
				Label:   i18n.T("skills.install_skill"),
				Icon:    ds.IconDownload,
				OnClick: func() { state.openInstall(storage, name) },
			},
		}
		if it.Record.UpdateAvailable {
			items = append(items, kit.ContextMenuItem{
				Label:    i18n.T("skills.update"),
				Icon:     ds.IconRotateCW,
				Disabled: store.Skills.Updating.Peek(),
				OnClick:  func() { store.Skills.UpdateSkill(storage) },
			})
		}
		items = append(items, kit.ContextMenuItem{Separator: true})
		items = append(items,
			kit.ContextMenuItem{
				Label:    i18n.T("common.rename"),
				Icon:     ds.IconPencil,
				Disabled: builtin,
				OnClick:  func() { state.openRenameSkill(storage, name) },
			},
			kit.ContextMenuItem{
				Label:    i18n.T("common.delete"),
				Icon:     ds.IconTrash,
				Danger:   true,
				Disabled: builtin,
				OnClick:  func() { state.openDeleteSkill(storage, name) },
			},
		)
		return items
	})
}

func skillInstallSubtitle(isGlobal bool, projectCount int) string {
	switch {
	case isGlobal && projectCount > 0:
		if i18n.CurrentLanguage() == domain.LanguageZhCN {
			return fmt.Sprintf("%s，%d 个项目", i18n.T("common.global"), projectCount)
		}
		if projectCount == 1 {
			return fmt.Sprintf("%s, 1 project", i18n.T("common.global"))
		}
		return fmt.Sprintf("%s, %d projects", i18n.T("common.global"), projectCount)
	case isGlobal:
		return i18n.T("skills.installed_globally")
	case projectCount > 0:
		return i18n.TN("skills.project_count", projectCount)
	default:
		return i18n.T("skills.uninstalled")
	}
}
