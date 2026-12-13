package projects

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func uninstallSkillDialog(
	store *app.Store,
	open *ui.Signal[bool],
	target *ui.Signal[*domain.ProjectSkill],
	agentsMap *ui.Memo[map[domain.AgentID]agentMeta],
	homeDir string,
) {
	selectedPaths := ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil)

	ui.Watch(func() *domain.ProjectSkill { return target.Get() }, func(sk, _ *domain.ProjectSkill) {
		next := map[string]bool{}
		if sk != nil {
			for _, inst := range sk.Installations {
				next[inst.Path] = true
			}
		}
		selectedPaths.Set(next)
	})

	kit.Dialog(open, i18n.T("install.removal_title"), func() {
		ui.Dynamic(func() {
			sk := target.Get()
			if sk == nil {
				return
			}
			isGlobal := store.Projects.SelectedProject.Get() == app.GlobalProjectPath
			confirmTitle := i18n.T("install.project_remove_confirm", "name", sk.Name)
			if isGlobal {
				confirmTitle = i18n.T("install.global_remove_confirm", "name", sk.Name)
			}
			kit.Subheading(confirmTitle)

			// Reactive safety notice tracks checkbox selections without rebuilding the checkbox list.
			ui.Dynamic(func() {
				sel := selectedPaths.Get()
				hasDirectFiles := false
				hasExternalLink := false
				for _, inst := range sk.Installations {
					if !sel[inst.Path] {
						continue
					}
					switch app.ClassifyRemoval(inst).Kind {
					case app.RemovalSourceFiles:
						hasDirectFiles = true
					case app.RemovalExternalLink:
						hasExternalLink = true
					}
				}
				if hasDirectFiles {
					warnMsg := i18n.T("install.project_delete_warning")
					if isGlobal {
						warnMsg = i18n.T("install.global_delete_warning")
					}
					kit.DangerNote("", warnMsg)
				} else if hasExternalLink {
					hint := i18n.T("install.project_source_kept")
					if isGlobal {
						hint = i18n.T("install.global_source_kept")
					}
					kit.MutedText(hint)
				} else {
					hint := i18n.T("install.project_library_kept")
					if isGlobal {
						hint = i18n.T("install.global_library_kept")
					}
					kit.MutedText(hint)
				}
			})

			lookup := agentsMap.Get()
			initialSel := selectedPaths.Peek()
			ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.MaxHeight(220), s.Overflow(s.Scroll)).Children(func() {
				for _, item := range sk.Installations {
					inst := item
					checked := ui.NewSignal(initialSel[inst.Path])
					ui.Watch(checked.Get, func(v, _ bool) {
						cur := selectedPaths.Peek()
						if cur[inst.Path] == v {
							return
						}
						next := make(map[string]bool, len(cur))
						for k, ok := range cur {
							next[k] = ok
						}
						if v {
							next[inst.Path] = true
						} else {
							delete(next, inst.Path)
						}
						selectedPaths.Set(next)
					})
					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						kit.Checkbox(checked, "")
						renderTargetMark(inst, lookup, homeDir)
						kit.Caption(shortenPath(inst.Path, homeDir)).Style(s.Grow(1), s.SingleLine(true))
					})
				}
			})
		})
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { open.Set(false) })
		kit.DangerButton(i18n.T("common.remove"), func() {
			sk := target.Peek()
			sel := selectedPaths.Peek()
			if sk != nil {
				for _, inst := range sk.Installations {
					if sel[inst.Path] {
						store.Projects.RemoveInstallation(inst)
					}
				}
			}
			open.Set(false)
		}, kit.WithDisabledFunc(func() bool {
			return len(selectedPaths.Get()) == 0
		}))
	})
}

func quickInstallDialog(store *app.Store, open *ui.Signal[bool]) {
	query := ui.NewSignal("")
	chosenStorage := ui.NewSignal("")
	selectedTargets := ui.NewSignalFunc[[]domain.InstallTarget]([]domain.InstallTarget{domain.UniversalTarget}, slices.Equal)

	ui.Watch(open.Get, func(isOpen, prev bool) {
		if isOpen && !prev {
			query.Set("")
			chosenStorage.Set("")
			selectedTargets.Set([]domain.InstallTarget{domain.UniversalTarget})
		}
	})

	filteredLibrary := ui.NewMemoFunc(func() []domain.SkillSummary {
		all := store.Skills.Items.Get()
		q := strings.ToLower(strings.TrimSpace(query.Get()))
		if q == "" {
			return all
		}
		out := make([]domain.SkillSummary, 0, len(all))
		for _, item := range all {
			name := strings.ToLower(item.Record.Name)
			desc := strings.ToLower(item.DisplayDescription())
			if strings.Contains(name, q) || strings.Contains(desc, q) {
				out = append(out, item)
			}
		}
		return out
	}, nil)

	toggleTarget := func(t domain.InstallTarget) {
		cur := selectedTargets.Peek()
		idx := slices.Index(cur, t)
		next := append([]domain.InstallTarget(nil), cur...)
		if idx >= 0 {
			next = slices.Delete(next, idx, idx+1)
		} else {
			next = append(next, t)
		}
		selectedTargets.Set(next)
	}

	kit.Dialog(open, i18n.T("skills.install_skill"), func() {
		kit.SearchField(query, kit.WithPlaceholder(i18n.T("common.search_skills"))).
			Style(s.Width(s.Fill))

		ui.Column().Style(s.Width(s.Fill), s.Height(180), s.Overflow(s.Clip)).Children(func() {
			ui.Show(func() bool { return len(filteredLibrary.Get()) == 0 }, func() {
				kit.EmptyState(ds.IconPackage, i18n.T("skills.empty_hint"), "")
			}, func() {
				kit.VirtualList(filteredLibrary, func(it domain.SkillSummary) string {
					return it.Record.EffectiveStorageName()
				}, func(it domain.SkillSummary, _ ui.ListRow) {
					storage := it.Record.EffectiveStorageName()
					kit.ListRow(kit.ListRowOptions{
						Height: 46,
						Selected: func() bool {
							return chosenStorage.Get() == storage
						},
						OnClick: func() {
							chosenStorage.Set(storage)
						},
						Content: func() {
							ui.Column().Style(s.Grow(1), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
								kit.Text(it.Record.Name).Style(s.SingleLine(true))
								if desc := it.DisplayDescription(); desc != "" {
									kit.Caption(desc).Style(s.SingleLine(true))
								}
							})
						},
					})
				}).EstimatedRowHeight(46)
			})
		})

		kit.SectionHeader(i18n.T("install.install_location"))
		ui.Dynamic(func() {
			isGlobal := store.Projects.SelectedProject.Get() == app.GlobalProjectPath
			opts := store.InstallTargetOptions(isGlobal)
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
				for _, opt := range opts {
					o := opt
					checked := ui.NewSignal(slices.Contains(selectedTargets.Peek(), o.Target))
					ui.Watch(func() bool {
						return slices.Contains(selectedTargets.Get(), o.Target)
					}, func(want, _ bool) {
						if checked.Peek() != want {
							checked.Set(want)
						}
					})
					ui.Watch(checked.Get, func(v, _ bool) {
						if slices.Contains(selectedTargets.Peek(), o.Target) != v {
							toggleTarget(o.Target)
						}
					})
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Padding(2, 4)).Children(func() {
						kit.Checkbox(checked, "")
						if o.Universal {
							kit.Icon(ds.IconLayers, 14)
							kit.Text(i18n.T("install.universal"))
						} else {
							kit.AgentMark(o.Icon, o.Name, 16)
							kit.Text(o.Name)
						}
					})
				}
			})
		})
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { open.Set(false) })
		kit.PrimaryButton(i18n.T("common.install"), func() {
			storage := chosenStorage.Peek()
			targets := selectedTargets.Peek()
			if storage == "" || len(targets) == 0 {
				return
			}
			store.Projects.InstallSkill(storage, targets)
			open.Set(false)
		}, kit.WithDisabledFunc(func() bool {
			return chosenStorage.Get() == "" || len(selectedTargets.Get()) == 0
		}))
	})
}
