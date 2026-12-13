package projects

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func projectsSidebar(
	store *app.Store,
	filtered *ui.Memo[[]app.ProjectEntry],
	searchQuery *ui.Signal[string],
	newTagOpen *ui.Signal[bool],
	newTagInput *ui.Signal[string],
	openFolderPicker func(),
	openAdoption func(),
	openTagEditor func(app.ProjectEntry),
	requestRemove func(app.ProjectEntry),
) {
	homeDir := store.HomeDir()

	kit.ColumnPane(func() {
		kit.PaneHeader(i18n.T("common.projects"), func() {
			kit.EllipsisButton(i18n.T("common.existing_installations"), func(closeMenu func()) {
				kit.MenuAction(i18n.T("common.existing_installations"), ds.IconDownload, false, func() {
					closeMenu()
					openAdoption()
				})
				kit.MenuAction(i18n.T("organize.new_tag"), ds.IconHash, false, func() {
					closeMenu()
					newTagInput.Set("")
					newTagOpen.Set(true)
				})
			})
			kit.IconButton(ds.IconPlus, i18n.T("projects.open_folder"), openFolderPicker, kit.WithSize(kit.SizeSM))
		})

		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(10, 10, 6, 10),
			s.Gap(8),
			s.NoShrink(true),
		).Children(func() {
			kit.SearchField(searchQuery, kit.WithPlaceholder(i18n.T("common.search_projects"))).
				Style(s.Width(s.Fill))

			tagFilterBar(store)
		})

		ui.Column().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Padding(2, 8, 8, 8),
			s.Overflow(s.Clip),
		).Children(func() {
			ui.Show(func() bool { return len(filtered.Get()) == 0 }, func() {
				kit.EmptyState(ds.IconFolder, i18n.T("projects.search_empty"), "")
			}, func() {
				kit.VirtualList(filtered, func(e app.ProjectEntry) string { return e.Path }, func(entry app.ProjectEntry, _ ui.ListRow) {
					projectSidebarRow(store, entry, homeDir, openTagEditor, requestRemove)
				}).EstimatedRowHeight(52)
			})
		})
	})

	newProjectTagDialog(store, newTagOpen, newTagInput)
}

func tagFilterBar(store *app.Store) {
	ui.Show(func() bool { return len(store.Projects.ProjectTags.Get()) > 0 }, func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Wrap(true),
			s.Align(s.Center),
			s.Gap(4),
		).Children(func() {
			ui.Dynamic(func() {
				tags := store.Projects.ProjectTags.Get()
				activeTag := store.Projects.FilterTagID.Get()
				allTone := kit.ToneNeutral
				if activeTag == 0 {
					allTone = kit.ToneAccent
				}
				kit.Chip(i18n.T("skills.all_tags"),
					kit.WithChipTone(allTone),
					kit.WithChipOnClick(func() { _ = store.Projects.SetFilterTag(0) }),
				)
				for _, t := range tags {
					tag := t
					tone := kit.ToneNeutral
					if activeTag == tag.ID {
						tone = kit.ToneAccent
					}
					kit.Chip(tag.Name,
						kit.WithChipTone(tone),
						kit.WithChipOnClick(func() {
							if activeTag == tag.ID {
								_ = store.Projects.SetFilterTag(0)
							} else {
								_ = store.Projects.SetFilterTag(tag.ID)
							}
						}),
					)
				}
			})
		})
	})
}

func projectSidebarRow(
	store *app.Store,
	entry app.ProjectEntry,
	homeDir string,
	openTagEditor func(app.ProjectEntry),
	requestRemove func(app.ProjectEntry),
) {
	var actions func()
	if !entry.IsGlobal {
		actions = func() {
			kit.IconButton(ds.IconHash, i18n.T("common.set_tags"), func() {
				openTagEditor(entry)
			}, kit.WithSize(kit.SizeSM))
			kit.DangerIconButton(ds.IconTrash, i18n.T("projects.remove_project"), func() {
				requestRemove(entry)
			}, kit.WithSize(kit.SizeSM))
		}
	}

	row := kit.ListRow(kit.ListRowOptions{
		Height: 50,
		Selected: func() bool {
			return store.Projects.SelectedProject.Get() == entry.Path
		},
		OnClick: func() {
			store.Projects.SelectProject(entry.Path)
		},
		Content: func() {
			icon := ds.IconFolder
			if entry.IsGlobal {
				icon = ds.IconHouse
			}
			kit.Icon(icon, 15).Style(s.Opacity(0.7))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
				kit.MonoText(projectDisplayName(entry)).Style(
					s.FontWeight(s.Medium),
					s.SingleLine(true),
				)
				if entry.IsGlobal {
					kit.MonoText(func() string {
						_ = store.LocaleVersion.Get()
						return i18n.TN("projects.user_level_skills", globalSkillCount(store))
					}).Style(s.Opacity(0.55), s.SingleLine(true))
				} else {
					kit.MonoText(shortenPath(entry.Path, homeDir)).Style(
						s.Opacity(0.55),
						s.SingleLine(true),
					)
				}
				if len(entry.Tags) > 0 {
					ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Gap(4)).Children(func() {
						for _, t := range entry.Tags {
							kit.TagChip(t.Name)
						}
					})
				}
			})
		},
		Actions: actions,
	})

	if !entry.IsGlobal {
		kit.ContextMenu(row, func() []kit.ContextMenuItem {
			return []kit.ContextMenuItem{
				{
					Label: i18n.T("common.set_tags"),
					Icon:  ds.IconHash,
					OnClick: func() {
						openTagEditor(entry)
					},
				},
				{Separator: true},
				{
					Label:  i18n.T("projects.remove_project"),
					Icon:   ds.IconTrash,
					Danger: true,
					OnClick: func() {
						requestRemove(entry)
					},
				},
			}
		})
	}
}

func newProjectTagDialog(store *app.Store, open *ui.Signal[bool], input *ui.Signal[string]) {
	submit := func() {
		name := strings.TrimSpace(input.Peek())
		if name == "" {
			return
		}
		store.Projects.CreateProjectTag(name, nil)
		input.Set("")
		open.Set(false)
	}

	kit.Dialog(open, i18n.T("organize.new_tag"), func() {
		kit.TextInput(input,
			kit.WithPlaceholder(i18n.T("common.tag_name")),
			kit.WithOnSubmit(submit),
		).Style(s.Width(s.Fill))
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { open.Set(false) })
		kit.PrimaryButton(i18n.T("agent_manage.add_button"), submit)
	})
}

func projectTagEditorDialog(store *app.Store, open *ui.Signal[bool], projectPath *ui.Signal[string]) {
	newTagName := ui.NewSignal("")
	homeDir := store.HomeDir()

	ui.Watch(open.Get, func(isOpen, prev bool) {
		if isOpen && !prev {
			newTagName.Set("")
		}
	})

	submitNew := func() {
		name := strings.TrimSpace(newTagName.Peek())
		if name == "" {
			return
		}
		store.Projects.CreateProjectTag(name, nil)
		newTagName.Set("")
	}

	kit.Dialog(open, i18n.T("common.set_tags"), func() {
		kit.MonoText(func() string {
			return shortenPath(projectPath.Get(), homeDir)
		}).Style(s.SingleLine(true))

		ui.Dynamic(func() {
			path := projectPath.Get()
			allTags := store.Projects.ProjectTags.Get()
			var current app.ProjectEntry
			for _, p := range store.Projects.Projects.Get() {
				if p.Path == path {
					current = p
					break
				}
			}
			if len(allTags) == 0 {
				kit.MutedText(i18n.T("common.no_tags_yet"))
				return
			}
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
				for _, t := range allTags {
					tag := t
					assigned := hasTag(current.Tags, tag.ID)
					tone := kit.ToneNeutral
					if assigned {
						tone = kit.ToneAccent
					}
					kit.Chip(tag.Name,
						kit.WithChipTone(tone),
						kit.WithChipOnClick(func() {
							store.Projects.ToggleProjectTag(path, tag.ID)
						}),
					)
				}
			})
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			kit.TextInput(newTagName,
				kit.WithPlaceholder(i18n.T("organize.new_tag")),
				kit.WithOnSubmit(submitNew),
			).Style(s.Grow(1))
			kit.Button(i18n.T("agent_manage.add_button"), submitNew, kit.WithSize(kit.SizeSM))
		})
	}, func() {
		kit.PrimaryButton(i18n.T("agent_manage.close"), func() { open.Set(false) })
	})
}
