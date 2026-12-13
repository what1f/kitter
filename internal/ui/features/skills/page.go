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
				FirstMin:  250,
				FirstMax:  460,
				SecondMin: 360,
			})

			addSkillDialog(store, state)
			installSkillDialog(store, state)
			organizeDialogs(store, state)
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

	triggerCheckUpdates := func() {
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
				if count == 0 {
					store.Notify(app.ToastInfo, i18n.T("common.updates_current"), "")
				} else {
					store.Notify(app.ToastInfo, i18n.TN("updates.available_count", count), "")
				}
			})
		}()
	}

	triggerUpdateAll := func() {
		ch := store.Skills.UpdateAll()
		go func() {
			if err := <-ch; err == nil {
				store.Notify(app.ToastSuccess, i18n.T("updates.skill_updated"), "")
			}
		}()
	}

	kit.ColumnPane(func() {
		kit.PaneHeader(i18n.T("common.skills"), func() {
			ui.Show(hasUpdates, func() {
				kit.Button(
					i18n.T("updates.update_all"),
					triggerUpdateAll,
					kit.WithSize(kit.SizeSM),
					kit.WithDisabledFunc(store.Skills.Updating.Get),
				)
			})
			kit.IconButton(
				ds.IconRotateCW,
				i18n.T("common.check_updates"),
				triggerCheckUpdates,
				kit.WithDisabledFunc(func() bool {
					return store.Skills.CheckingUpdates.Get() || store.Skills.Updating.Get()
				}),
			)
			kit.IconButton(
				ds.IconPlus,
				i18n.T("common.add_skill"),
				func() { state.addOpen.Set(true) },
			)
		})

		// Search bar + filter popover trigger.
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(6),
			s.Padding(10, 12, 6, 12),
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
					kit.StatusDot(kit.ToneAccent, 6)
				})
			})
			skillsFilterPopover(store, state, filterTrigger, hasActiveFilters)
		})

		skillsGroupBar(store, state)
		skillsProgressStrip(store)
		kit.Divider()

		// Virtualized skill list or empty state.
		ui.Show(
			func() bool { return len(store.Skills.FilteredItems.Get()) > 0 },
			func() {
				kit.VirtualList(
					store.Skills.FilteredItems,
					func(it domain.SkillSummary) string { return it.Record.EffectiveStorageName() },
					func(it domain.SkillSummary, _ ui.ListRow) {
						skillListRow(store, state, it)
					},
				).EstimatedRowHeight(52).Style(s.Padding(6, 8))
			},
			func() {
				ui.Show(
					func() bool { return len(store.Skills.Items.Get()) == 0 },
					func() {
						kit.EmptyState(
							ds.IconSparkle,
							i18n.T("cli.no_skills_found"),
							i18n.T("skills.empty_hint"),
							func() {
								kit.PrimaryButton(
									i18n.T("common.add_skill"),
									func() { state.addOpen.Set(true) },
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
			s.Padding(4, 12, 8, 12),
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

func skillListRow(store *app.Store, state *pageState, it domain.SkillSummary) {
	storage := it.Record.EffectiveStorageName()
	name := it.Record.Name
	desc := strings.TrimSpace(it.DisplayDescription())
	builtin := it.Record.Origin.IsBuiltin()

	row := kit.ListRow(kit.ListRowOptions{
		Height: 48,
		Selected: func() bool {
			return store.Skills.SelectedStorage.Get() == storage
		},
		OnClick: func() {
			store.Skills.Select(storage)
		},
		Content: func() {
			kit.StatusDot(skillStatusTone(it), 7)
			ui.Column().Style(s.Grow(1), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
					kit.Text(name).Style(s.Grow(1), s.SingleLine(true))
					if builtin {
						kit.Icon(ds.IconCrown, 12)
					}
					if it.ManualOnly {
						kit.Icon(ds.IconHand, 12)
					}
				})
				if desc != "" {
					kit.MutedText(desc).Style(s.SingleLine(true))
				}
			})
		},
		Actions: func() {
			if it.Record.UpdateAvailable {
				kit.IconButton(
					ds.IconRotateCW,
					i18n.T("skills.update"),
					func() { store.Skills.UpdateSkill(storage) },
					kit.WithDisabledFunc(store.Skills.Updating.Get),
				)
			}
			kit.IconButton(
				ds.IconDownload,
				i18n.T("skills.install_skill"),
				func() { state.openInstall(storage, name) },
			)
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

func skillStatusTone(it domain.SkillSummary) kit.Tone {
	switch {
	case it.Record.UpdateAvailable:
		return kit.ToneWarning
	case it.InstalledProjects > 0:
		return kit.ToneSuccess
	default:
		return kit.ToneNeutral
	}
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
