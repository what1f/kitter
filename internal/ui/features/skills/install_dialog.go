package skills

import (
	"path/filepath"
	"slices"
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

func installSkillDialog(store *app.Store, state *pageState) {
	scopeIdx := ui.NewSignal(0) // 0: project, 1: global
	projectDir := ui.NewSignal("")
	targetOptions := ui.NewSignalFunc[[]app.InstallTargetOption](nil, nil)
	selectedTargets := ui.NewSignalFunc[[]domain.InstallTarget](nil, slices.Equal)
	installing := ui.NewSignal(false)
	errMsg := ui.NewSignal("")

	refreshTargets := func(global bool) {
		opts := store.InstallTargetOptions(global)
		targetOptions.Set(opts)
		allowed := make(map[domain.InstallTarget]bool, len(opts))
		for _, o := range opts {
			allowed[o.Target] = true
		}
		cur := selectedTargets.Peek()
		kept := make([]domain.InstallTarget, 0, len(cur))
		for _, t := range cur {
			if allowed[t] {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 && len(opts) > 0 {
			kept = []domain.InstallTarget{opts[0].Target}
		}
		selectedTargets.Set(kept)
	}

	ui.Watch(state.installOpen.Get, func(open, _ bool) {
		if !open {
			installing.Set(false)
			errMsg.Set("")
			return
		}
		errMsg.Set("")
		installing.Set(false)
		if projectDir.Peek() == "" {
			for _, p := range store.Projects.Projects.Peek() {
				if !p.IsGlobal {
					projectDir.Set(p.Path)
					break
				}
			}
		}
		selectedTargets.Set([]domain.InstallTarget{domain.UniversalTarget})
		refreshTargets(scopeIdx.Peek() == 1)
	})

	ui.Watch(scopeIdx.Get, func(idx, _ int) {
		if state.installOpen.Peek() {
			refreshTargets(idx == 1)
		}
	})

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
				projectDir.Set(chosen)
			})
		}()
	}

	doInstall := func() {
		storage := state.installStorage.Peek()
		if storage == "" {
			return
		}
		isGlobal := scopeIdx.Peek() == 1
		proj := strings.TrimSpace(projectDir.Peek())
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
		ch := store.Skills.InstallToTargets(storage, proj, isGlobal, targets)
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

	kit.Dialog(state.installOpen, i18n.T("skills.install_skill"), func() {
		kit.Subheading(func() string {
			name := state.installSkillName.Get()
			if name == "" {
				return ""
			}
			return i18n.T("install.title", "name", name)
		})

		kit.Field(i18n.T("install.install_location"), func() {
			kit.SegmentedFill(
				scopeIdx,
				i18n.T("common.projects"),
				i18n.T("common.global"),
			)
		})

		ui.Show(func() bool { return scopeIdx.Get() == 0 }, func() {
			kit.Field(i18n.T("install.project_placeholder"), func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
					kit.SelectNamed(
						projectDir,
						func() []string { return registeredProjectPaths(store.Projects.Projects.Peek(), projectDir.Peek()) },
						func(p string) string { return projectDisplayName(store.Projects.Projects.Get(), p) },
						kit.WithSelectPlaceholder(i18n.T("install.project_placeholder")),
					).Style(s.Grow(1))
					kit.Button(i18n.T("common.choose"), chooseProjectFolder, kit.WithSize(kit.SizeSM))
				})
				ui.Show(func() bool { return strings.TrimSpace(projectDir.Get()) != "" }, func() {
					kit.Caption(projectDir).Style(s.SingleLine(true))
				})
			})
		})

		kit.Field(i18n.T("install.install_to"), func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Justify(s.End), s.Gap(6)).Children(func() {
				kit.GhostButton(i18n.T("common.select_all"), func() {
					opts := targetOptions.Peek()
					all := make([]domain.InstallTarget, 0, len(opts))
					for _, o := range opts {
						all = append(all, o.Target)
					}
					selectedTargets.Set(all)
				}, kit.WithSize(kit.SizeSM))
				kit.GhostButton(i18n.T("add.clear_all"), func() {
					selectedTargets.Set(nil)
				}, kit.WithSize(kit.SizeSM))
			})

			ui.Box().Style(s.Width(s.Fill), s.Height(200)).Children(func() {
				kit.VirtualList(
					targetOptions,
					func(opt app.InstallTargetOption) domain.InstallTarget { return opt.Target },
					func(opt app.InstallTargetOption, _ ui.ListRow) {
						item := opt
						checked := ui.NewSignal(slices.Contains(selectedTargets.Peek(), item.Target))
						ui.Watch(
							func() bool { return slices.Contains(selectedTargets.Get(), item.Target) },
							func(v, _ bool) {
								if checked.Peek() != v {
									checked.Set(v)
								}
							},
						)
						ui.Watch(checked.Get, func(v, _ bool) {
							setTargetSelected(item.Target, v)
						})

						label := item.Name
						if item.Universal {
							label = i18n.T("install.universal")
						}

						kit.ListRow(kit.ListRowOptions{
							Height: 36,
							OnClick: func() {
								checked.Set(!checked.Peek())
							},
							Content: func() {
								kit.Checkbox(checked, "")
								if item.Universal {
									kit.Icon(ds.IconLayers, 18)
								} else {
									kit.AgentMark(item.Icon, item.Name, 18)
								}
								kit.Text(label).Style(s.Grow(1), s.SingleLine(true))
							},
						})
					},
				).EstimatedRowHeight(38)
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
				return scopeIdx.Get() == 0 && strings.TrimSpace(projectDir.Get()) == ""
			}),
		)
	})
}

func registeredProjectPaths(entries []app.ProjectEntry, current string) []string {
	paths := make([]string, 0, len(entries)+1)
	for _, e := range entries {
		if e.IsGlobal {
			continue
		}
		paths = append(paths, e.Path)
	}
	if cur := strings.TrimSpace(current); cur != "" && !slices.Contains(paths, cur) {
		paths = append([]string{cur}, paths...)
	}
	return paths
}

func projectDisplayName(entries []app.ProjectEntry, path string) string {
	for _, e := range entries {
		if !e.IsGlobal && e.Path == path && strings.TrimSpace(e.Name) != "" {
			return e.Name
		}
	}
	if base := filepath.Base(path); base != "" && base != "." {
		return base
	}
	return path
}
