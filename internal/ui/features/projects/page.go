package projects

import (
	"path/filepath"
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

type projectsState struct {
	splitWidth    *ui.Signal[float32]
	searchQuery   *ui.Signal[string]
	activeTab     *ui.Signal[int] // 0: Skills, 1: Plugins, 2: Presets
	selectedAgent *ui.Signal[string]
	ctxExpanded   *ui.Signal[bool]
	expandedPlugs *ui.Signal[map[string]bool]

	removeProjOpen   *ui.Signal[bool]
	removeProjPath   *ui.Signal[string]
	removeProjName   *ui.Signal[string]
	selection        *projectSelection
	batchRemoveOpen  *ui.Signal[bool]
	batchRemoveItems *ui.Signal[[]aggregatedProjectSkill]
}

func newProjectsState() *projectsState {
	return &projectsState{
		splitWidth:       ui.NewSignal[float32](280),
		searchQuery:      ui.NewSignal(""),
		activeTab:        ui.NewSignal(0),
		selectedAgent:    ui.NewSignal(""),
		ctxExpanded:      ui.NewSignal(false),
		expandedPlugs:    ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil),
		removeProjOpen:   ui.NewSignal(false),
		removeProjPath:   ui.NewSignal(""),
		removeProjName:   ui.NewSignal(""),
		selection:        newProjectSelection(),
		batchRemoveOpen:  ui.NewSignal(false),
		batchRemoveItems: ui.NewSignalFunc[[]aggregatedProjectSkill](nil, nil),
	}
}

// Page renders Projects matching 14_projects_main.png, 23_projects_plugins_tab.png, 24_projects_presets_tab.png.
func Page(store *app.Store) ui.Element {
	store.BindCurrentUI()
	st := newProjectsState()

	// Ensure effective scan runs on first visit.
	if len(store.Projects.EffectiveEstimates.Peek()) == 0 && !store.Projects.Scanning.Peek() {
		go func() { _ = <-store.Projects.RefreshEffective() }()
	}

	ui.Watch(store.Projects.SelectedProject.Get, func(_, _ string) {
		st.selection.clear()
	})
	ui.Watch(st.selectedAgent.Get, func(_, _ string) {
		st.selection.clear()
	})

	return ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.DynamicOn(store.LocaleVersion.Get, func(_ int) {
			kit.SplitPane(
				st.splitWidth,
				func() { renderProjectsSidebar(store, st) },
				func() { renderProjectsDetail(store, st) },
			).Limits(ui.SplitLimits{
				FirstMin:  220,
				FirstMax:  420,
				SecondMin: 380,
			})

			renderRemoveProjectDialog(store, st)
			renderBatchRemoveDialog(store, st)
		})
	})
}

func renderProjectsSidebar(store *app.Store, st *projectsState) {
	openPicker := func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:     i18n.T("projects.folder_picker"),
			Directory: true,
		})
		if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
			return
		}
		go func() {
			if err := <-store.Projects.AddProject(paths[0]); err != nil {
				store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
			}
		}()
	}

	kit.ColumnPane(func() {
		kit.PaneHeader(i18n.T("common.projects"), func() {
			kit.IconButton(ds.IconPlus, i18n.T("projects.open_folder"), openPicker, kit.WithSize(kit.SizeSM))
		})

		ui.Box().Style(s.Width(s.Fill), s.Padding(8, 12)).Children(func() {
			kit.SearchField(st.searchQuery, kit.WithPlaceholder(i18n.T("common.search_projects")))
		})

		// Pinned Global scope entry (mx 8, mb 6, min_h 48).
		ui.Box().Style(s.Width(s.Fill), s.Padding(0, 8, 6, 8), s.NoShrink(true)).Children(func() {
			kit.ListRow(kit.ListRowOptions{
				Height: 48,
				Selected: func() bool {
					return store.Projects.SelectedProject.Get() == app.GlobalProjectPath
				},
				OnClick: func() {
					st.selectedAgent.Set("")
					go func() { _ = <-store.Projects.SelectProject(app.GlobalProjectPath) }()
				},
				Content: func() {
					kit.IconToned(ds.IconHouse, kit.ToneNeutral, 16)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						kit.MonoLabel(i18n.T("common.global")).Style(s.SingleLine(true))
						kit.MonoMuted(func() string {
							if store.Projects.Scanning.Get() && store.Projects.SelectedProject.Get() == app.GlobalProjectPath {
								return i18n.T("projects.scanning_project")
							}
							return i18n.TN("projects.user_level_skills", countUniqueEffectiveSkills(store))
						}).Style(s.SingleLine(true))
					})
				},
			})
		})

		// Scrollable recent projects list.
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Dynamic(func() {
				q := strings.ToLower(strings.TrimSpace(st.searchQuery.Get()))
				entries := store.Projects.Projects.Get()
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, 8, 10, 8), s.Gap(2)).Children(func() {
					for _, e := range entries {
						if e.IsGlobal {
							continue
						}
						if q != "" && !strings.Contains(strings.ToLower(e.Name+"\n"+e.Path), q) {
							continue
						}
						proj := e
						row := kit.ListRow(kit.ListRowOptions{
							Height: 48,
							Selected: func() bool {
								return store.Projects.SelectedProject.Get() == proj.Path
							},
							OnClick: func() {
								st.selectedAgent.Set("")
								go func() { _ = <-store.Projects.SelectProject(proj.Path) }()
							},
							Content: func() {
								kit.IconToned(ds.IconFolder, kit.ToneNeutral, 16)
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									kit.MonoLabel(proj.Name).Style(s.SingleLine(true))
									kit.MonoMuted(abbreviateHome(proj.Path, store.HomeDir())).Style(s.SingleLine(true))
								})
							},
						})
						kit.ContextMenu(row, func() []kit.ContextMenuItem {
							return []kit.ContextMenuItem{
								{
									Label:   i18n.ShowInFileManagerLabel(),
									Icon:    ds.IconFolder,
									OnClick: func() { _ = store.OpenPath(proj.Path) },
								},
								{Separator: true},
								{
									Label:  i18n.T("projects.remove_project"),
									Icon:   ds.IconTrash,
									Danger: true,
									OnClick: func() {
										st.removeProjPath.Set(proj.Path)
										st.removeProjName.Set(proj.Name)
										st.removeProjOpen.Set(true)
									},
								},
							}
						})
					}
				})
			})
		})
	})
}

func renderProjectsDetail(store *app.Store, st *projectsState) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
		// Detail header (40px house/folder tile + mono 20px title + mono 12px path).
		ui.DynamicOn(store.Projects.SelectedProject.Get, func(sel string) {
			isGlobal := sel == "" || sel == app.GlobalProjectPath
			icon := ds.IconFolder
			title := filepath.Base(sel)
			sub := abbreviateHome(sel, store.HomeDir())
			if isGlobal {
				icon = ds.IconHouse
				title = i18n.T("common.global")
				sub = "~"
			}
			ui.Box().Style(s.Width(s.Fill), s.Padding(24, 24, 16, 24), s.NoShrink(true)).Children(func() {
				kit.DetailHeader(kit.DetailHeaderOptions{
					Icon:         icon,
					Title:        title,
					Subtitle:     sub,
					SubtitleMono: true,
				})
			})
			kit.Divider()
		})

		// Context budget grid card (px 28, pt 10, pb 12).
		renderContextBudgetCard(store, st)

		// Tabs: Skills | Plugins | Presets.
		kit.Tabs(
			st.activeTab,
			i18n.T("common.skills"),
			i18n.T("common.plugins"),
			i18n.T("presets.title"),
		)

		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Overflow(s.Clip)).Children(func() {
			kit.TabPanels(
				st.activeTab,
				func() { renderProjectSkillsTab(store, st) },
				func() { renderProjectPluginsTab(store, st) },
				func() { renderProjectPresetsTab(store, st) },
			)
		})
		kit.WindowDragStrip(24)
	})
}

func renderContextBudgetCard(store *app.Store, st *projectsState) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 28, 12, 28), s.NoShrink(true)).Children(func() {
		ui.Dynamic(func() {
			scanning := store.Projects.Scanning.Get()
			estimates := store.Projects.EffectiveEstimates.Get()
			if scanning && len(estimates) == 0 {
				kit.FlushCard(func() {
					ui.Row().Style(s.Width(s.Fill), s.Height(86), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						kit.MutedText(i18n.T("projects.scanning_project"))
					})
				})
				return
			}
			if len(estimates) == 0 {
				return
			}

			iconByAgent := buildAgentIconLookup(store)
			expanded := st.ctxExpanded.Get()
			visible := estimates
			canExpand := len(estimates) > 6
			if canExpand && !expanded {
				visible = estimates[:6]
			}

			kit.FlushCard(func() {
				ui.Box().Style(s.Width(s.Fill), s.Position(s.Relative)).Children(func() {
					// Top-right refresh button (top 7, right 7).
					ui.Box().Style(s.Position(s.Absolute), s.Top(7), s.Right(7)).Children(func() {
						kit.IconButton(ds.IconRotateCW, i18n.T("projects.refresh_context"), func() {
							go func() { _ = <-store.Projects.RefreshEffective() }()
						}, kit.WithSize(kit.SizeSM))
					})

					ui.Row().Style(
						s.Direction(s.Horizontal),
						s.Wrap(true),
						s.Width(s.Fill),
						s.Padding(8, 42, 8, 8),
						s.Gap(4),
					).Children(func() {
						for _, est := range visible {
							captured := est
							aid := string(captured.AgentID)
							autoCnt, manualCnt := countEstimateVisibilities(captured.Skills)
							kit.ContextBudgetTile(
								kit.ContextBudgetTileData{
									AgentID:        aid,
									Name:           captured.AgentName,
									Icon:           iconByAgent[captured.AgentID],
									Tokens:         captured.EstimatedTokens,
									AutomaticCount: autoCnt,
									ManualCount:    manualCnt,
								},
								func() bool { return st.selectedAgent.Get() == aid },
								func() {
									if st.selectedAgent.Peek() == aid {
										st.selectedAgent.Set("")
									} else {
										st.selectedAgent.Set(aid)
									}
								},
							)
						}
					})
				})

				if canExpand {
					ic := ds.IconChevronDown
					lbl := i18n.T("skills.more")
					if expanded {
						ic = ds.IconChevronUp
						lbl = i18n.T("skills.less")
					}
					ui.Row().Style(s.Width(s.Fill), s.Height(36), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						kit.IconButton(ic, lbl, func() {
							st.ctxExpanded.Set(!st.ctxExpanded.Peek())
						}, kit.WithSize(kit.SizeSM))
					})
				}
			})
		})
	})
	kit.Divider()
}

func renderRemoveProjectDialog(store *app.Store, st *projectsState) {
	ui.DynamicOn(st.removeProjOpen.Get, func(open bool) {
		if !open {
			return
		}
		path := st.removeProjPath.Peek()
		name := st.removeProjName.Peek()
		kit.ConfirmDialog(st.removeProjOpen, kit.ConfirmDialogOptions{
			Title:        i18n.T("projects.remove_project"),
			Message:      name + " (" + abbreviateHome(path, store.HomeDir()) + ")",
			ConfirmLabel: i18n.T("common.remove"),
			CancelLabel:  i18n.T("common.cancel"),
			Danger:       true,
			OnConfirm: func() {
				go func() {
					if err := <-store.Projects.RemoveProject(path); err != nil {
						store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
					}
				}()
			},
		})
	})
}

func buildAgentIconLookup(store *app.Store) map[domain.AgentID]domain.AgentIcon {
	out := map[domain.AgentID]domain.AgentIcon{}
	for _, a := range store.Settings.Agents.Peek() {
		out[a.ID] = a.Icon
	}
	return out
}

func countEstimateVisibilities(skills []domain.EffectiveSkill) (automatic int, manual int) {
	for _, sk := range skills {
		if sk.Visibility == domain.VisibilityManualOnly {
			manual++
		} else {
			automatic++
		}
	}
	return automatic, manual
}

func countUniqueEffectiveSkills(store *app.Store) int {
	seen := map[string]bool{}
	for _, est := range store.Projects.EffectiveEstimates.Get() {
		for _, sk := range est.Skills {
			if sk.Source == domain.EntrySourcePlugin {
				continue
			}
			seen[sk.Name+"\x00"+sk.Dir] = true
		}
	}
	if len(seen) > 0 {
		return len(seen)
	}
	return len(store.Projects.InstalledSkills.Get())
}

func abbreviateHome(p, home string) string {
	p = filepath.Clean(p)
	if home != "" && strings.HasPrefix(p, home) {
		rest := strings.TrimPrefix(p, home)
		if rest == "" {
			return "~"
		}
		if strings.HasPrefix(rest, string(filepath.Separator)) {
			return "~" + rest
		}
	}
	return p
}
