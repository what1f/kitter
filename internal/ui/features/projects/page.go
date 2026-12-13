package projects

import (
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

// Page constructs the Projects & Adoption feature page using MyGO 1.0 retained tree + signals.
func Page(store *app.Store) ui.Element {
	store.BindCurrentUI()

	ui.OnCleanup(func() {
		store.Projects.CancelEffectiveScan()
		store.Adoption.CancelScan()
	})

	if len(store.Projects.EffectiveEstimates.Peek()) == 0 && !store.Projects.Scanning.Peek() {
		store.Projects.RefreshEffective()
	}

	splitWidth := ui.NewSignal[float32](272)
	activeTab := ui.NewSignal(0)
	searchQuery := ui.NewSignal("")
	adoptionOpen := ui.NewSignal(false)
	quickInstallOpen := ui.NewSignal(false)
	removeProjOpen := ui.NewSignal(false)
	removeProjTarget := ui.NewSignal("")
	removeProjName := ui.NewSignal("")
	tagEditorOpen := ui.NewSignal(false)
	tagEditorPath := ui.NewSignal("")
	selectedAgentID := ui.NewSignal(domain.AgentID(""))
	newTagOpen := ui.NewSignal(false)
	newTagInput := ui.NewSignal("")

	ui.Watch(store.Projects.SelectedProject.Get, func(cur, prev string) {
		if prev != "" && cur != prev {
			selectedAgentID.Set("")
		}
	})

	filteredProjects := ui.NewMemoFunc(func() []app.ProjectEntry {
		_ = store.LocaleVersion.Get()
		all := store.Projects.Projects.Get()
		q := strings.ToLower(strings.TrimSpace(searchQuery.Get()))
		if q == "" {
			return all
		}
		out := make([]app.ProjectEntry, 0, len(all))
		for _, entry := range all {
			name := strings.ToLower(projectDisplayName(entry))
			path := strings.ToLower(entry.Path)
			if strings.Contains(name, q) || (!entry.IsGlobal && strings.Contains(path, q)) {
				out = append(out, entry)
			}
		}
		return out
	}, nil)

	selectedEntry := ui.NewMemoFunc(func() app.ProjectEntry {
		sel := store.Projects.SelectedProject.Get()
		for _, entry := range store.Projects.Projects.Get() {
			if entry.Path == sel {
				return entry
			}
		}
		return app.ProjectEntry{
			Path:     app.GlobalProjectPath,
			IsGlobal: true,
		}
	}, nil)

	openFolderPicker := func() {
		title := i18n.T("projects.folder_picker")
		go func() {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Title:     title,
				Directory: true,
			})
			if err == nil && len(paths) > 0 && strings.TrimSpace(paths[0]) != "" {
				store.Projects.AddProject(paths[0])
			}
		}()
	}

	openAdoption := func() {
		adoptionOpen.Set(true)
		store.Adoption.StartScan()
	}

	requestRemoveProject := func(entry app.ProjectEntry) {
		if entry.IsGlobal {
			return
		}
		removeProjTarget.Set(entry.Path)
		removeProjName.Set(projectDisplayName(entry))
		removeProjOpen.Set(true)
	}

	openTagEditor := func(entry app.ProjectEntry) {
		if entry.IsGlobal {
			return
		}
		tagEditorPath.Set(entry.Path)
		tagEditorOpen.Set(true)
	}

	root := ui.Box().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Overflow(s.Clip),
	)

	root.Children(func() {
		ui.Dynamic(func() {
			_ = store.LocaleVersion.Get()

			kit.SplitPane(splitWidth, func() {
				projectsSidebar(
					store,
					filteredProjects,
					searchQuery,
					newTagOpen,
					newTagInput,
					openFolderPicker,
					openAdoption,
					openTagEditor,
					requestRemoveProject,
				)
			}, func() {
				projectWorkspace(
					store,
					selectedEntry,
					activeTab,
					selectedAgentID,
					quickInstallOpen,
				)
			}).Limits(ui.SplitLimits{
				FirstMin:  220,
				FirstMax:  380,
				SecondMin: 420,
			})

			adoptionDialog(store, adoptionOpen)
			quickInstallDialog(store, quickInstallOpen)
			projectTagEditorDialog(store, tagEditorOpen, tagEditorPath)

			kit.Dialog(removeProjOpen, i18n.T("projects.remove_project"), func() {
				kit.SecondaryText(removeProjName)
			}, func() {
				kit.Button(i18n.T("common.cancel"), func() { removeProjOpen.Set(false) })
				kit.DangerButton(i18n.T("common.remove"), func() {
					removeProjOpen.Set(false)
					if target := removeProjTarget.Peek(); target != "" {
						store.Projects.RemoveProject(target)
					}
				})
			})
		})
	})

	return root
}

func projectWorkspace(
	store *app.Store,
	selectedEntry *ui.Memo[app.ProjectEntry],
	activeTab *ui.Signal[int],
	selectedAgentID *ui.Signal[domain.AgentID],
	quickInstallOpen *ui.Signal[bool],
) {
	homeDir := store.HomeDir()

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Padding(12, 16),
			s.Align(s.Center),
			s.Gap(12),
			s.NoShrink(true),
		).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
				kit.Title(func() string {
					return projectDisplayName(selectedEntry.Get())
				}).Style(s.SingleLine(true))
				ui.Show(func() bool { return !selectedEntry.Get().IsGlobal }, func() {
					kit.MonoText(func() string {
						return shortenPath(selectedEntry.Get().Path, homeDir)
					}).Style(s.SingleLine(true))
				})
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				kit.PrimaryButton(i18n.T("skills.install_skill"), func() {
					quickInstallOpen.Set(true)
				}, kit.WithIcon(ds.IconPlus), kit.WithSize(kit.SizeSM))
				kit.IconButton(ds.IconRotateCW, i18n.T("projects.refresh_context"), func() {
					_ = store.Projects.Refresh()
					store.Projects.RefreshEffective()
				}, kit.WithSize(kit.SizeSM))
			})
		})

		brokenLinksNotice(store)

		ui.Box().Style(s.Width(s.Fill), s.Padding(0, 14), s.NoShrink(true)).Children(func() {
			kit.Tabs(activeTab, i18n.T("common.installed"), effectiveTabLabel())
		})

		ui.Column().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Overflow(s.Clip),
		).Children(func() {
			kit.TabPanels(activeTab, func() {
				installedPanel(store, quickInstallOpen)
			}, func() {
				effectivePanel(store, selectedAgentID)
			})
		})
	})
}

func brokenLinksNotice(store *app.Store) {
	ui.Show(func() bool { return len(store.Projects.BrokenLinks.Get()) > 0 }, func() {
		ui.Box().Style(s.Width(s.Fill), s.Padding(0, 16, 10, 16), s.NoShrink(true)).Children(func() {
			ui.Dynamic(func() {
				broken := store.Projects.BrokenLinks.Get()
				if len(broken) == 0 {
					return
				}
				names := make([]string, 0, len(broken))
				for _, b := range broken {
					if b.Name != "" {
						names = append(names, b.Name)
					} else {
						names = append(names, b.Path)
					}
				}
				kit.DangerNote(
					i18n.T("cli.data_stale_links"),
					strings.Join(names, ", "),
					func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
							kit.Button(i18n.T("presets.sync"), func() {
								store.Projects.RepairBrokenLinks(false)
							}, kit.WithIcon(ds.IconRotateCW), kit.WithSize(kit.SizeSM))
							kit.DangerButton(i18n.T("common.remove"), func() {
								store.Projects.CleanBrokenLinks()
							}, kit.WithSize(kit.SizeSM))
						})
					},
				)
			})
		})
	})
}
