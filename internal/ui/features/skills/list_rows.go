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
			items := []kit.ContextMenuItem{
				{
					Label:   i18n.T("common.rename"),
					Icon:    ds.IconPencil,
					OnClick: func() { state.openRenameGroup(grp) },
				},
			}
			if ts, ok := singleTrackedSourceForGroup(store, grp.ID); ok {
				key := ts.Key
				items = append(items, kit.ContextMenuItem{
					Label:   i18n.T("skills.rescan_source"),
					Icon:    ds.IconRotateCW,
					OnClick: func() { state.openAddRescan(key) },
				})
			}
			items = append(items,
				kit.ContextMenuItem{Separator: true},
				kit.ContextMenuItem{
					Label:   i18n.T("skills.delete_group"),
					Icon:    ds.IconTrash,
					Danger:  true,
					OnClick: func() { state.openDeleteGroup(store, grp) },
				},
			)
			return items
		})
	})
}

func skillListRow(store *app.Store, state *pageState, it domain.SkillSummary, indented bool, visibleOrder *ui.Memo[[]string]) {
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

	leftPad := float32(0)
	if indented {
		leftPad = 12
	}

	var row ui.Element
	ui.Column().Style(s.Width(s.Fill), s.Padding(1, 0, 1, leftPad)).Children(func() {
		row = kit.ListRow(kit.ListRowOptions{
			Height: 48,
			Selected: func() bool {
				if state.selection.multiple.Get() {
					return state.selection.contains(storage)
				}
				return store.Skills.SelectedStorage.Get() == storage
			},
			OnClick: func() {
				mods := ui.Current().Modifiers()
				vis := visibleOrder.Peek()
				cur := store.Skills.SelectedStorage.Peek()
				switch {
				case mods&ui.Shift != 0:
					if primary := state.selection.selectRange(storage, vis, cur); primary != "" {
						store.Skills.Select(primary)
					}
				case mods&ui.Cmd != 0:
					if primary := state.selection.toggle(storage, vis, cur); primary != "" {
						store.Skills.Select(primary)
					}
				default:
					state.selection.selectOne(storage)
					store.Skills.Select(storage)
				}
			},
			Content: func() {
				ui.Show(
					state.selection.multiple.Get,
					func() {
						kit.SelectionCheck(
							func() bool { return state.selection.contains(storage) },
							func() {
								vis := visibleOrder.Peek()
								cur := store.Skills.SelectedStorage.Peek()
								var primary string
								if ui.Current().Modifiers()&ui.Shift != 0 {
									primary = state.selection.selectRange(storage, vis, cur)
								} else {
									primary = state.selection.toggle(storage, vis, cur)
								}
								if primary != "" {
									store.Skills.Select(primary)
								}
							},
							"",
						)
					},
					func() {
						kit.IconToned(icon, kit.ToneNeutral, 16)
					},
				)
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7), s.MinWidth(0)).Children(func() {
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
		kit.DropLine(dropOver.Get)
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

	kit.ContextMenu(row, func() []kit.ContextMenuItem {
		state.selection.selectForContext(storage)
		selectedKeys := state.selection.selectedIn(visibleOrder.Peek(), false)
		if state.selection.multiple.Peek() && len(selectedKeys) > 1 {
			summaries := selectedSkillSummaries(store, selectedKeys, false)
			var movable, deletable, updatable []string
			for _, sm := range summaries {
				st := sm.Record.EffectiveStorageName()
				if !sm.Record.Origin.IsBuiltin() {
					movable = append(movable, st)
					deletable = append(deletable, st)
				}
				if sm.Record.UpdateAvailable {
					updatable = append(updatable, st)
				}
			}
			items := []kit.ContextMenuItem{
				{
					Label:   i18n.T("skills.install_selection_count", "count", len(selectedKeys)),
					Icon:    ds.IconDownload,
					OnClick: func() { state.openBatchInstall(selectedKeys) },
				},
				{
					Label:    i18n.T("skills.update"),
					Icon:     ds.IconRotateCW,
					Disabled: len(updatable) == 0,
					OnClick: func() {
						targets := append([]string(nil), updatable...)
						ch := store.Skills.UpdateAll(targets...)
						go func() {
							if err := <-ch; err == nil {
								store.Notify(app.ToastSuccess, i18n.T("updates.skill_updated"), "")
							}
						}()
					},
				},
				{
					Label:   i18n.T("skills.set_tags", "count", len(selectedKeys)),
					Icon:    ds.IconHash,
					OnClick: func() { state.openBatchAssignTags(selectedKeys) },
				},
			}
			if len(movable) > 0 {
				items = append(items, kit.ContextMenuItem{
					Label:   i18n.T("skills.move_skills_to_group", "count", len(movable)),
					Icon:    ds.IconFolder,
					OnClick: func() { state.openBatchMoveGroup(movable) },
				})
			}
			if len(deletable) > 0 {
				items = append(items,
					kit.ContextMenuItem{Separator: true},
					kit.ContextMenuItem{
						Label:   i18n.T("skills.delete_skills", "count", len(deletable)),
						Icon:    ds.IconTrash,
						Danger:  true,
						OnClick: func() { state.openBatchDelete(deletable) },
					},
				)
			}
			return items
		}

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
					runSkillUpdate(store, state, storage)
				},
			},
			{
				Label: i18n.ShowInFileManagerLabel(),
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
