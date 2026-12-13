package skills

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func installSkillDialog(store *app.Store, state *pageState) {
	selectedProject := ui.NewSignal("") // project path or app.GlobalProjectPath
	snapshot := ui.NewSignalFunc(installLocationSnapshot{UniversalPath: ".agents/skills"}, nil)
	selectedTargets := ui.NewSignalFunc[[]domain.InstallTarget](nil, slices.Equal)
	universalChecked := ui.NewSignal(true)
	installing := ui.NewSignal(false)
	errMsg := ui.NewSignal("")

	var loadGen atomic.Uint64
	syncingUniversal := false

	setTargetSelected := func(t domain.InstallTarget, on bool) {
		cur := selectedTargets.Peek()
		has := slices.Contains(cur, t)
		if has == on {
			return
		}
		if on {
			next := append(append([]domain.InstallTarget(nil), cur...), t)
			selectedTargets.Set(next)
			return
		}
		next := make([]domain.InstallTarget, 0, len(cur))
		for _, existing := range cur {
			if existing != t {
				next = append(next, existing)
			}
		}
		selectedTargets.Set(next)
	}

	ui.Watch(
		func() bool { return slices.Contains(selectedTargets.Get(), domain.UniversalTarget) },
		func(has, _ bool) {
			syncingUniversal = true
			if universalChecked.Peek() != has {
				universalChecked.Set(has)
			}
			syncingUniversal = false
		},
	)

	ui.Watch(universalChecked.Get, func(on, _ bool) {
		if syncingUniversal {
			return
		}
		setTargetSelected(domain.UniversalTarget, on)
	})

	refreshLocations := func(proj string) {
		isGlobal := proj == app.GlobalProjectPath
		gen := loadGen.Add(1)
		reg := store.AgentRegistry()
		homeDir := store.HomeDir()
		go func() {
			snap := computeInstallLocations(context.Background(), reg, homeDir, proj, isGlobal)
			store.Post(func() {
				if loadGen.Load() != gen {
					return
				}
				snapshot.Set(snap)
				allowed := map[domain.InstallTarget]bool{domain.UniversalTarget: true}
				for _, sp := range snap.SpecificTargets {
					allowed[sp.Target] = true
				}
				cur := selectedTargets.Peek()
				kept := make([]domain.InstallTarget, 0, len(cur))
				for _, t := range cur {
					if allowed[t] {
						kept = append(kept, t)
					}
				}
				if len(kept) == 0 {
					kept = []domain.InstallTarget{domain.UniversalTarget}
				}
				selectedTargets.Set(kept)
			})
		}()
	}

	ui.Watch(state.installOpen.Get, func(open, _ bool) {
		if !open {
			installing.Set(false)
			errMsg.Set("")
			return
		}
		errMsg.Set("")
		installing.Set(false)
		if strings.TrimSpace(selectedProject.Peek()) == "" {
			chosen := app.GlobalProjectPath
			for _, p := range store.Projects.Projects.Peek() {
				if !p.IsGlobal && strings.TrimSpace(p.Path) != "" {
					chosen = p.Path
					break
				}
			}
			selectedProject.Set(chosen)
		}
		selectedTargets.Set([]domain.InstallTarget{domain.UniversalTarget})
		refreshLocations(selectedProject.Peek())
	})

	ui.Watch(selectedProject.Get, func(proj, _ string) {
		if state.installOpen.Peek() && proj != "" {
			refreshLocations(proj)
		}
	})

	chooseProjectFolder := func() {
		title := i18n.T("projects.folder_picker")
		go func() {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Title:     title,
				Directory: true,
			})
			if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
				return
			}
			chosen := paths[0]
			store.Post(func() {
				selectedProject.Set(chosen)
			})
		}()
	}

	doInstall := func() {
		storage := state.installStorage.Peek()
		if storage == "" {
			return
		}
		proj := strings.TrimSpace(selectedProject.Peek())
		isGlobal := proj == app.GlobalProjectPath
		if !isGlobal && proj == "" {
			errMsg.Set(i18n.T("add.project_required"))
			return
		}
		targets := append([]domain.InstallTarget(nil), selectedTargets.Peek()...)
		if len(targets) == 0 {
			errMsg.Set(i18n.T("errors.install_location_required"))
			return
		}

		installing.Set(true)
		errMsg.Set("")
		targetDir := proj
		if isGlobal {
			targetDir = ""
		}
		ch := store.Skills.InstallToTargets(storage, targetDir, isGlobal, targets)
		go func() {
			err := <-ch
			store.Post(func() {
				installing.Set(false)
				if err != nil {
					errMsg.Set(err.Error())
					return
				}
				state.installOpen.Set(false)
				store.Notify(app.ToastSuccess, i18n.T("install.installed_single", "count", 1), "")
			})
		}()
	}

	ui.DynamicOn(state.installSkillName.Get, func(skillName string) {
		title := i18n.T("skills.install_skill")
		if strings.TrimSpace(skillName) != "" {
			title = i18n.T("install.title", "name", skillName)
		}

		kit.Dialog(state.installOpen, title, func() {
			kit.Field(i18n.T("install.install_to"), func() {
				ui.Row().Style(
					s.Direction(s.Horizontal),
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Gap(8),
				).Children(func() {
					kit.SelectNamed(
						selectedProject,
						func() []string { return installProjectOptions(store.Projects.Projects.Peek(), selectedProject.Peek()) },
						func(p string) string { return installProjectLabel(store.Projects.Projects.Get(), p) },
						kit.WithSelectPlaceholder(i18n.T("install.project_placeholder")),
						kit.WithSelectLabel(i18n.T("install.install_to")),
					).Style(s.Grow(1))
					kit.IconButton(
						ds.IconFolder,
						i18n.T("common.choose"),
						chooseProjectFolder,
					)
				})
			})

			kit.Field(i18n.T("install.install_location"), func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(340)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
						ui.Dynamic(func() {
							snap := snapshot.Get()

							// Universal FlushCard + 3-column agent grid.
							kit.FlushCard(func() {
								kit.FlushCardRow(
									func() {
										kit.Checkbox(universalChecked, i18n.T("install.universal"))
									},
									func() {
										kit.MonoText(snap.UniversalPath).Style(s.SingleLine(true), s.Opacity(0.55))
									},
								)
								if len(snap.UniversalAgents) > 0 {
									kit.Divider()
									renderUniversalAgentGrid(snap.UniversalAgents)
								}
							})

							// Agent-specific FlushCard.
							if len(snap.SpecificTargets) > 0 {
								kit.FlushCard(func() {
									ui.Row().Style(
										s.Direction(s.Horizontal),
										s.Width(s.Fill),
										s.Align(s.Center),
										s.Padding(8, 14),
									).Children(func() {
										kit.MutedText(i18n.T("install.agent_specific"))
									})

									for _, sp := range snap.SpecificTargets {
										item := sp
										kit.Divider()
										renderSpecificTargetRow(item, selectedTargets, setTargetSelected)
									}
								})
							}
						})
					})
				})
			})

			kit.FieldError(errMsg)
		}, func() {
			kit.Button(i18n.T("common.cancel"), func() { state.installOpen.Set(false) })
			kit.PrimaryButton(
				i18n.T("common.install"),
				doInstall,
				kit.WithDisabledFunc(func() bool {
					if installing.Get() || len(selectedTargets.Get()) == 0 {
						return true
					}
					return strings.TrimSpace(selectedProject.Get()) == ""
				}),
			)
		})
	})
}

func renderUniversalAgentGrid(agents []universalAgentItem) {
	const cols = 3
	for start := 0; start < len(agents); start += cols {
		if start > 0 {
			kit.Divider()
		}
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Height(36),
			s.Align(s.Center),
		).Children(func() {
			for col := 0; col < cols; col++ {
				if col > 0 {
					kit.VerticalDivider()
				}
				idx := start + col
				ui.Row().Style(
					s.Direction(s.Horizontal),
					s.Grow(1),
					s.MinWidth(0),
					s.Height(s.Fill),
					s.Align(s.Center),
					s.Gap(6),
					s.Padding(0, 10),
					s.Overflow(s.Clip),
				).Children(func() {
					if idx < len(agents) {
						ag := agents[idx]
						kit.AgentMark(ag.Icon, ag.Name, 16)
						kit.SecondaryText(ag.Name).Style(s.SingleLine(true), s.Grow(1))
					}
				})
			}
		})
	}
}

func renderSpecificTargetRow(
	item specificTargetItem,
	selectedTargets *ui.Signal[[]domain.InstallTarget],
	setTargetSelected func(domain.InstallTarget, bool),
) {
	checked := ui.NewSignal(slices.Contains(selectedTargets.Peek(), item.Target))
	syncing := false

	ui.Watch(
		func() bool { return slices.Contains(selectedTargets.Get(), item.Target) },
		func(v, _ bool) {
			syncing = true
			if checked.Peek() != v {
				checked.Set(v)
			}
			syncing = false
		},
	)
	ui.Watch(checked.Get, func(v, _ bool) {
		if syncing {
			return
		}
		setTargetSelected(item.Target, v)
	})

	kit.FlushCardRow(
		func() {
			kit.Checkbox(checked, "")
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Gap(8),
				s.Grow(1),
				s.MinWidth(0),
				s.Cursor(s.CursorPointer),
			).OnClick(func() {
				checked.Set(!checked.Peek())
			}).Children(func() {
				kit.AgentMark(item.Icon, item.Name, 18)
				kit.Text(item.Name).Style(s.SingleLine(true), s.Grow(1))
			})
		},
		func() {
			kit.MonoText(item.DisplayPath).Style(s.SingleLine(true), s.Opacity(0.55))
		},
	)
}
