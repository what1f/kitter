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
			kit.IconButton(ds.IconPlus, i18n.T("projects.open_folder"), openFolderPicker, kit.WithSize(kit.SizeSM))
			kit.IconButton(ds.IconDownload, i18n.T("common.existing_installations"), openAdoption, kit.WithSize(kit.SizeSM))
		})

		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(10, 10, 6, 10),
			s.Gap(8),
			s.NoShrink(true),
		).Children(func() {
			kit.SearchField(searchQuery, kit.WithPlaceholder(i18n.T("common.search_projects"))).
				Style(s.Width(s.Fill))

			tagFilterBar(store, newTagOpen, newTagInput)
		})

		ui.Column().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Padding(4, 6),
			s.Overflow(s.Clip),
		).Children(func() {
			ui.Show(func() bool { return len(filtered.Get()) == 0 }, func() {
				kit.EmptyState(ds.IconFolder, i18n.T("projects.search_empty"), "")
			}, func() {
				kit.VirtualList(filtered, func(e app.ProjectEntry) string { return e.Path }, func(entry app.ProjectEntry, _ ui.ListRow) {
					projectSidebarRow(store, entry, homeDir, openTagEditor, requestRemove)
				}).EstimatedRowHeight(50)
			})
		})

		kit.Divider()
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Padding(8, 10),
			s.Gap(6),
			s.Align(s.Center),
			s.NoShrink(true),
		).Children(func() {
			kit.Button(i18n.T("projects.open_folder"), openFolderPicker,
				kit.WithIcon(ds.IconPlus),
				kit.WithSize(kit.SizeSM),
			).Style(s.Grow(1))
			kit.IconButton(ds.IconDownload, i18n.T("common.existing_installations"), openAdoption, kit.WithSize(kit.SizeSM))
		})
	})
}

func tagFilterBar(store *app.Store, newTagOpen *ui.Signal[bool], newTagInput *ui.Signal[string]) {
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
			if len(tags) > 0 {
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
			}
		})

		addBtn := kit.IconButton(ds.IconHash, i18n.T("organize.new_tag"), func() {
			newTagInput.Set("")
			newTagOpen.Set(!newTagOpen.Peek())
		}, kit.WithSize(kit.SizeSM))

		kit.Popover(addBtn, newTagOpen, func() {
			submitTag := func() {
				name := strings.TrimSpace(newTagInput.Peek())
				if name == "" {
					return
				}
				store.Projects.CreateProjectTag(name, nil)
				newTagInput.Set("")
				newTagOpen.Set(false)
			}
			kit.TextInput(newTagInput,
				kit.WithPlaceholder(i18n.T("common.tag_name")),
				kit.WithOnSubmit(submitTag),
			).Style(s.Width(180))
			ui.Row().Style(s.Direction(s.Horizontal), s.Justify(s.End), s.Gap(6)).Children(func() {
				kit.GhostButton(i18n.T("common.cancel"), func() { newTagOpen.Set(false) }, kit.WithSize(kit.SizeSM))
				kit.PrimaryButton(i18n.T("agent_manage.add_button"), submitTag, kit.WithSize(kit.SizeSM))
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
			kit.IconButton(ds.IconTrash, i18n.T("projects.remove_project"), func() {
				requestRemove(entry)
			}, kit.WithSize(kit.SizeSM))
		}
	}

	row := kit.ListRow(kit.ListRowOptions{
		Height: 46,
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
			kit.Icon(icon, 15)
			ui.Column().Style(s.Grow(1), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
				kit.Text(projectDisplayName(entry)).Style(s.SingleLine(true))
				if !entry.IsGlobal {
					kit.Caption(shortenPath(entry.Path, homeDir)).Style(s.SingleLine(true))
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
