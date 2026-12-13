package skills

import (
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
	kind      skillListItemKind
	key       string
	group     domain.SkillGroup
	count     int
	hasUpdate bool
	skill     domain.SkillSummary
	indented  bool
}

type skillDragPayload struct {
	Storage string
	Name    string
}

type groupDragPayload struct {
	ID string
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
		isCollapsed := !searching && collapsed[g.ID]
		groupUpdate := false
		if isCollapsed {
			for _, m := range members {
				if m.Record.UpdateAvailable {
					groupUpdate = true
					break
				}
			}
		}
		out = append(out, skillListItem{
			kind:      listItemGroupHeader,
			key:       "group:" + g.ID,
			group:     g,
			count:     len(members),
			hasUpdate: groupUpdate,
		})
		if !isCollapsed {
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

func skillGroupHeaderRow(store *app.Store, state *pageState, grp domain.SkillGroup, count int, hasUpdate bool) {
	skillOver := ui.NewSignal(false)
	groupOver := ui.NewSignal(false)

	wrap := ui.Column().Style(s.Width(s.Fill))
	wrap.Children(func() {
		kit.DropLine(groupOver.Get)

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
			hasUpdate,
		)

		// Support dragging a skill onto a group header to move it into that group,
		// and dragging a group header onto another group header to reorder groups.
		header.Drag(groupDragPayload{ID: grp.ID}).
			OnDragOver(func(_ skillDragPayload, over bool) {
				skillOver.Set(over)
			}).
			OnDrop(func(v skillDragPayload, _ ui.Point) {
				skillOver.Set(false)
				if v.Storage == "" {
					return
				}
				gid := grp.ID
				go func() {
					if err := <-store.Skills.MoveToGroup(v.Storage, &gid); err != nil {
						store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
					}
				}()
			}).
			OnDragOver(func(v groupDragPayload, over bool) {
				if v.ID != grp.ID {
					groupOver.Set(over)
				}
			}).
			OnDrop(func(v groupDragPayload, _ ui.Point) {
				groupOver.Set(false)
				if v.ID == "" || v.ID == grp.ID {
					return
				}
				go func() {
					if err := <-store.Skills.MoveGroup(v.ID, grp.ID, false); err != nil {
						store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
					}
				}()
			})

		ui.Show(skillOver.Get, func() {
			kit.DropLine(true)
		})

		kit.ContextMenu(header, func() []kit.ContextMenuItem {
			return []kit.ContextMenuItem{
				{
					Label:   i18n.T("common.rename"),
					Icon:    ds.IconPencil,
					OnClick: func() { state.openRenameGroup(grp) },
				},
				{Separator: true},
				{
					Label:   i18n.T("skills.delete_group"),
					Icon:    ds.IconTrash,
					Danger:  true,
					OnClick: func() { state.openDeleteGroup(store, grp) },
				},
			}
		})
	})
}

func skillListRow(store *app.Store, state *pageState, it domain.SkillSummary, indented bool) {
	storage := it.Record.EffectiveStorageName()
	name := it.Record.Name
	builtin := it.Record.Origin.IsBuiltin()
	projectCount := it.InstalledProjects
	var rowGroupID *string
	if it.Record.GroupID != nil {
		v := *it.Record.GroupID
		rowGroupID = &v
	}

	icon := ds.IconPackage
	if builtin {
		icon = ds.IconCrown
	}

	dropOver := ui.NewSignal(false)

	row := kit.ListRow(kit.ListRowOptions{
		Height: 48,
		Selected: func() bool {
			return store.Skills.SelectedStorage.Get() == storage
		},
		OnClick: func() {
			store.Skills.Select(storage)
		},
		Content: func() {
			if indented {
				ui.Box().Style(s.Width(12), s.NoShrink(true))
			}
			kit.IconToned(icon, kit.ToneNeutral, 16)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.MinWidth(0)).Children(func() {
					kit.MonoLabel(name).Style(s.SingleLine(true))
					if it.Record.UpdateAvailable {
						kit.UpdateDot()
					}
				})
				kit.MutedText(func() string {
					isGlobal := store.Skills.GlobalInstalled.Get()[storage]
					return skillInstallSubtitle(isGlobal, projectCount)
				}).Style(s.SingleLine(true))
			})
			if it.ManualOnly {
				kit.ManualBadge(i18n.T("common.manual"))
			}
		},
	})

	// Non-builtin skills can be dragged to groups or to ungrouped rows.
	if !builtin {
		row.Drag(skillDragPayload{Storage: storage, Name: name})
	}
	// Dropping a skill onto a grouped skill moves it into that group;
	// dropping onto an ungrouped non-builtin skill moves it to ungrouped.
	if !builtin {
		row.OnDragOver(func(v skillDragPayload, over bool) {
			if v.Storage != storage {
				dropOver.Set(over)
			}
		}).OnDrop(func(v skillDragPayload, _ ui.Point) {
			dropOver.Set(false)
			if v.Storage == "" || v.Storage == storage {
				return
			}
			go func() {
				if err := <-store.Skills.MoveToGroup(v.Storage, rowGroupID); err != nil {
					store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
				}
			}()
		})
	}

	ui.Show(dropOver.Get, func() {
		kit.DropLine(true)
	})

	kit.ContextMenu(row, func() []kit.ContextMenuItem {
		items := []kit.ContextMenuItem{
			{
				Label:   i18n.T("skills.install_skill"),
				Icon:    ds.IconDownload,
				OnClick: func() { state.openInstall(storage, name) },
			},
			{
				Label:    i18n.T("skills.update"),
				Icon:     ds.IconRotateCW,
				Disabled: !it.Record.UpdateAvailable,
				OnClick: func() {
					go func() {
						if err := <-store.Skills.UpdateSkill(storage); err != nil {
							store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
						}
					}()
				},
			},
			{
				Label: i18n.T("common.show_in_finder"),
				Icon:  ds.IconFolderOpen,
				OnClick: func() {
					if dir := store.Skills.SkillDir(storage); dir != "" {
						_ = store.OpenPath(dir)
					}
				},
			},
			{
				Label:   i18n.T("common.set_tags"),
				Icon:    ds.IconHash,
				OnClick: func() { state.openAssignTags(storage, name) },
			},
			{
				Label: i18n.T("skills.manual_trigger"),
				Icon:  ds.IconClock,
				OnClick: func() {
					next := domain.TriggerManual
					if it.ManualOnly {
						next = domain.TriggerAutomatic
					}
					go func() {
						if err := <-store.Skills.SetTriggerMode(storage, next); err != nil {
							store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
						}
					}()
				},
			},
		}
		if !builtin {
			items = append(items,
				kit.ContextMenuItem{
					Label:   i18n.T("common.move_to_group"),
					Icon:    ds.IconFolder,
					OnClick: func() { state.openMoveGroup(storage, name) },
				},
				kit.ContextMenuItem{Separator: true},
				kit.ContextMenuItem{
					Label:   i18n.T("skills.delete_skill"),
					Icon:    ds.IconTrash,
					Danger:  true,
					OnClick: func() { state.openDeleteSkill(storage, name) },
				},
			)
		}
		return items
	})
}

func skillInstallSubtitle(isGlobal bool, projectCount int) string {
	switch {
	case isGlobal && projectCount <= 1:
		return i18n.T("skills.installed_globally")
	case isGlobal && projectCount > 1:
		return i18n.TN("skills.global_projects", projectCount-1)
	case projectCount == 0:
		return i18n.T("skills.uninstalled")
	default:
		return i18n.TN("skills.project_count", projectCount)
	}
}
