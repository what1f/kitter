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

// Page renders the Skills management feature page using MyGO 1.0 retained views and signals.
func Page(store *app.Store) ui.Element {
	store.BindCurrentUI()
	state := newPageState()

	return ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Dynamic(func() {
			_ = store.LocaleVersion.Get()

			kit.SplitPane(
				state.splitWidth,
				func() { skillsListPane(store, state) },
				func() { skillDetailPane(store, state) },
			).Limits(ui.SplitLimits{
				FirstMin:  240,
				FirstMax:  420,
				SecondMin: 380,
			})

			addSkillDialog(store, state)
			installSkillDialog(store, state)
			copyConflictDialog(store, state)
			organizeDialogs(store, state)
			batchDeleteSkillsDialog(store, state)
		})
	})
}

func skillsListPane(store *app.Store, state *pageState) {
	hasUpdates := ui.NewMemo(func() bool {
		for _, it := range store.Skills.Items.Get() {
			if it.Record.UpdateAvailable {
				return true
			}
		}
		return false
	})

	hasActiveFilters := ui.NewMemo(func() bool {
		return store.Skills.InstallFilter.Get() != app.InstallFilterAll ||
			len(store.Skills.TagIDs.Get()) > 0 ||
			store.Skills.UpdateOnly.Get() ||
			store.Skills.SortMode.Get() != app.SkillSortRecent
	})

	countMemo := ui.NewMemo(func() string {
		n := len(store.Skills.FilteredItems.Get())
		if n == 0 {
			return ""
		}
		return fmt.Sprintf("%d", n)
	})

	treeItems := ui.NewMemoFunc(func() []skillListItem {
		return buildSkillTreeItems(
			store.Skills.FilteredItems.Get(),
			store.Skills.Groups.Get(),
			store.Skills.CollapsedGroups.Get(),
			strings.TrimSpace(store.Skills.SearchQuery.Get()) != "",
		)
	}, nil)

	visibleOrder := ui.NewMemoFunc(func() []string {
		return visibleSkillStorages(treeItems.Get())
	}, nil)

	ui.Watch(
		func() string { return strings.Join(visibleOrder.Get(), "\x00") },
		func(_, _ string) {
			state.selection.reconcile(visibleOrder.Peek(), store.Skills.SelectedStorage.Peek())
		},
	)

	ui.Shortcut(ui.Cmd, ui.KeyA, func() {
		vis := visibleOrder.Peek()
		if len(vis) == 0 {
			return
		}
		primary := state.selection.selectAll(vis, store.Skills.SelectedStorage.Peek())
		if primary != "" {
			store.Skills.Select(primary)
		}
	})

	ui.Shortcut(0, ui.KeyEscape, func() {
		if state.selection.multiple.Peek() {
			state.selection.clear(store.Skills.SelectedStorage.Peek())
		}
	})

	hasPendingNewSkills := ui.NewMemo(func() bool {
		_, total := firstPendingTrackedSource(store, true)
		return total > 0
	})

	triggerCheckUpdates := func() {
		if store.Skills.CheckingUpdates.Peek() || store.Skills.Updating.Peek() {
			return
		}
		ch := store.Skills.CheckUpdates()
		go func() {
			if err := <-ch; err != nil {
				return
			}
			store.Post(func() {
				count := 0
				for _, it := range store.Skills.Items.Peek() {
					if it.Record.UpdateAvailable {
						count++
					}
				}
				firstNew, newCount := firstPendingTrackedSource(store, false)
				switch {
				case count == 0 && newCount == 0:
					store.Notify(app.ToastInfo, i18n.T("common.updates_current"), "")
				case newCount > 0 && count == 0:
					key := firstNew.Key
					store.NotifyAction(
						app.ToastInfo,
						i18n.TN("updates.new_skills_available", newCount),
						firstNew.Label,
						i18n.T("updates.review_new"),
						func() { state.openAddRescan(key) },
					)
				case newCount > 0 && count > 0:
					key := firstNew.Key
					store.NotifyAction(
						app.ToastInfo,
						i18n.TN("updates.available_count", count),
						i18n.TN("updates.new_skills_available", newCount),
						i18n.T("updates.review_new"),
						func() { state.openAddRescan(key) },
					)
				default:
					store.Notify(app.ToastInfo, i18n.TN("updates.available_count", count), "")
				}
			})
		}()
	}

	triggerUpdateAll := func() {
		if store.Skills.Updating.Peek() {
			return
		}
		ch := store.Skills.UpdateAll()
		go func() {
			if err := <-ch; err == nil {
				store.Notify(app.ToastSuccess, i18n.T("updates.skill_updated"), "")
			}
		}()
	}

	kit.ColumnPane(func() {
		kit.PaneHeaderWithCount(i18n.T("common.skills"), countMemo, func() {
			kit.EllipsisButton(i18n.T("common.skills"), func(closeMenu func()) {
				kit.MenuAction(i18n.T("common.check_updates"), ds.IconRotateCW, false, func() {
					closeMenu()
					triggerCheckUpdates()
				})
				ui.Show(hasUpdates, func() {
					kit.MenuAction(i18n.T("updates.update_all"), ds.IconDownload, false, func() {
						closeMenu()
						triggerUpdateAll()
					})
				})
				ui.Show(hasPendingNewSkills, func() {
					kit.MenuAction(i18n.T("updates.review_new_skills"), ds.IconPlus, false, func() {
						closeMenu()
						if ts, total := firstPendingTrackedSource(store, false); total > 0 {
							state.openAddRescan(ts.Key)
						}
					})
				})
				kit.MenuSeparator()
				kit.MenuAction(i18n.T("common.select_all"), ds.IconCheck, false, func() {
					closeMenu()
					vis := visibleOrder.Peek()
					if len(vis) == 0 {
						return
					}
					primary := state.selection.selectAll(vis, store.Skills.SelectedStorage.Peek())
					if primary != "" {
						store.Skills.Select(primary)
					}
				})
				kit.MenuAction(i18n.T("common.manage_groups"), ds.IconFolder, false, func() {
					closeMenu()
					state.groupsOpen.Set(true)
				})
				kit.MenuAction(i18n.T("common.manage_tags"), ds.IconHash, false, func() {
					closeMenu()
					state.tagsOpen.Set(true)
				})
			})
			kit.IconButton(
				ds.IconPlus,
				i18n.T("common.add_skill"),
				func() { state.openAdd() },
			)
		})

		// Compact search bar + filter popover trigger.
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(6),
			s.Padding(8, 12),
			s.NoShrink(true),
		).Children(func() {
			kit.SearchField(
				store.Skills.SearchQuery,
				kit.WithPlaceholder(i18n.T("common.search_skills")),
				kit.WithInputLabel(i18n.T("common.search_skills")),
			).Style(s.Grow(1))

			filterTrigger := ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Gap(2),
				s.NoShrink(true),
			).Children(func() {
				kit.IconButton(
					ds.IconListFilter,
					i18n.T("skills.filter"),
					func() { state.filterOpen.Set(!state.filterOpen.Peek()) },
				)
				ui.Show(hasActiveFilters, func() {
					kit.StatusDot(kit.ToneAccent, 5)
				})
			})
			skillsFilterPopover(store, state, filterTrigger, hasActiveFilters)
		})

		skillsProgressStrip(store)
		skillsBatchActionBar(store, state, visibleOrder)

		// Virtualized collapsible tree list or empty state.
		ui.Show(
			func() bool { return len(treeItems.Get()) > 0 },
			func() {
				kit.VirtualList(
					treeItems,
					func(item skillListItem) string { return item.key },
					func(item skillListItem, _ ui.ListRow) {
						if item.kind == listItemGroupHeader {
							skillGroupHeaderRow(store, state, item.group, item.count, item.hasUpdate)
							return
						}
						skillListRow(store, state, item.skill, item.indented, visibleOrder)
					},
				).EstimatedRowHeight(50).Style(s.Padding(0, 8, 8, 8))
			},
			func() {
				ui.Show(
					func() bool { return len(store.Skills.Items.Get()) == 0 },
					func() {
						kit.EmptyState(
							ds.IconPackage,
							i18n.T("cli.no_skills_found"),
							i18n.T("skills.empty_hint"),
							func() {
								kit.PrimaryButton(
									i18n.T("common.add_skill"),
									func() { state.openAdd() },
									kit.WithIcon(ds.IconPlus),
									kit.WithSize(kit.SizeSM),
								)
							},
						)
					},
					func() {
						kit.EmptyState(
							ds.IconSearch,
							i18n.T("cli.no_skills_found"),
							"",
							func() {
								kit.Button(
									i18n.T("skills.clear_filter"),
									func() { store.Skills.ClearFilters() },
									kit.WithSize(kit.SizeSM),
								)
							},
						)
					},
				)
			},
		)
	})
}

func skillsProgressStrip(store *app.Store) {
	ui.Show(func() bool {
		return store.Skills.CheckingUpdates.Get() || store.Skills.Updating.Get()
	}, func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(8),
			s.Padding(2, 12, 8, 12),
			s.NoShrink(true),
		).Children(func() {
			kit.StatusDot(kit.ToneAccent, 6)
			kit.Caption(func() string {
				if store.Skills.Updating.Get() {
					p := store.Skills.UpdateProgress.Get()
					if p.Total > 0 {
						return i18n.T("updates.batch_progress", "completed", p.Completed, "total", p.Total)
					}
					return i18n.T("updates.updating")
				}
				p := store.Skills.UpdateCheckProgress.Get()
				if p.Total > 0 {
					return i18n.T("updates.scan_progress", "scanned", p.Scanned, "total", p.Total)
				}
				return i18n.T("updates.checking_notice")
			}).Style(s.Grow(1), s.SingleLine(true))
		})
	})
}

func tr(key, en, zh string) string {
	lang := i18n.CurrentLanguage()
	if i18n.HasKey(lang, key) {
		return i18n.T(key)
	}
	if lang == domain.LanguageZhCN {
		return zh
	}
	return en
}
