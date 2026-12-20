package presets

import (
	"fmt"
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

func renderNameDialog(store *app.Store, st *presetsState) {
	ui.DynamicOn(st.nameDialogOpen.Get, func(open bool) {
		if !open {
			return
		}
		mode := st.nameDialogMode.Peek()
		title := i18n.T("presets.new")
		confirm := i18n.T("presets.create")
		placeholder := i18n.T("presets.name_placeholder")
		switch mode {
		case "rename_preset":
			title = i18n.T("common.rename")
			confirm = i18n.T("presets.save")
		case "new_file":
			title = i18n.T("presets.new_file")
			confirm = i18n.T("presets.create")
			placeholder = "docs/guide.md"
		case "rename_file":
			title = i18n.T("common.rename")
			confirm = i18n.T("presets.save")
		}

		submit := func() {
			val := strings.TrimSpace(st.nameDialogInput.Peek())
			if val == "" {
				return
			}
			presetID := store.Presets.SelectedID.Peek()
			target := st.nameDialogTarget.Peek()
			var ch <-chan error
			switch mode {
			case "new_preset":
				ch = store.Presets.Create(val)
			case "rename_preset":
				ch = store.Presets.Rename(target, val)
			case "new_file":
				ch = store.Presets.SetFile(presetID, val, "")
			case "rename_file":
				ch = store.Presets.MoveFile(presetID, target, val)
			}
			if ch == nil {
				return
			}
			go func() {
				err := <-ch
				store.Post(func() {
					if err != nil {
						st.nameDialogErr.Set(err.Error())
						return
					}
					st.nameDialogOpen.Set(false)
					if mode == "new_file" || mode == "rename_file" {
						st.selectedDoc.Set(val)
					}
				})
			}()
		}

		kit.DialogSized(st.nameDialogOpen, 420, title, func() {
			kit.TextInput(st.nameDialogInput, kit.WithPlaceholder(placeholder), kit.WithOnSubmit(submit))
			kit.FieldError(st.nameDialogErr)
		}, func() {
			kit.GhostButton(i18n.T("common.cancel"), func() { st.nameDialogOpen.Set(false) })
			kit.PrimaryButton(confirm, submit, kit.WithDisabledFunc(func() bool {
				return strings.TrimSpace(st.nameDialogInput.Get()) == ""
			}))
		})
	})
}

// renderAddPresetSkillsDialog renders the 520px searchable Add Skill dialog matching 28_dialog_preset_add_skills.png.
func renderAddPresetSkillsDialog(store *app.Store, st *presetsState) {
	query := ui.NewSignal("")
	selected := ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil)

	ui.Watch(st.addSkillsOpen.Get, func(open, _ bool) {
		if open {
			query.Set("")
			selected.Set(map[string]bool{})
		}
	})

	ui.DynamicOn(st.addSkillsOpen.Get, func(open bool) {
		if !open {
			return
		}
		presetID := store.Presets.SelectedID.Peek()
		existing := map[string]bool{}
		for _, sn := range store.Presets.Skills.Peek() {
			existing[sn] = true
		}

		kit.DialogSized(st.addSkillsOpen, 520, i18n.T("common.add_skill"), func() {
			kit.SearchField(query, kit.WithPlaceholder(i18n.T("common.search_skills")))

			ui.ScrollView().Style(s.Width(s.Fill), s.Height(320)).Children(func() {
				ui.Dynamic(func() {
					q := strings.ToLower(strings.TrimSpace(query.Get()))
					all := store.Skills.Items.Get()
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						for _, it := range all {
							storage := it.Record.EffectiveStorageName()
							if existing[storage] {
								continue
							}
							src := presetSkillSource(it.Record)
							if q != "" && !strings.Contains(strings.ToLower(it.Record.Name+"\n"+src), q) {
								continue
							}
							sn := storage
							name := it.Record.Name
							chk := ui.NewSignal(selected.Peek()[sn])
							ui.Watch(chk.Get, func(on, _ bool) {
								m := make(map[string]bool, len(selected.Peek())+1)
								for k, v := range selected.Peek() {
									m[k] = v
								}
								if on {
									m[sn] = true
								} else {
									delete(m, sn)
								}
								selected.Set(m)
							})
							ui.Row().Style(
								s.Direction(s.Horizontal),
								s.Align(s.Center),
								s.Width(s.Fill),
								s.MinHeight(48),
								s.Padding(0, 6),
								s.Gap(10),
							).Children(func() {
								kit.Checkbox(chk, "")
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									kit.MonoLabel(name).Style(s.SingleLine(true))
									if src != "" {
										kit.MonoMuted(src).Style(s.SingleLine(true))
									}
								})
							})
						}
					})
				})
			})
		}, func() {
			kit.GhostButton(i18n.T("common.cancel"), func() { st.addSkillsOpen.Set(false) })
			ui.Dynamic(func() {
				cnt := 0
				for _, on := range selected.Get() {
					if on {
						cnt++
					}
				}
				kit.PrimaryButton(fmt.Sprintf("%s %d", i18n.T("agent_manage.add_button"), cnt), func() {
					var toAdd []string
					for sn, on := range selected.Peek() {
						if on {
							toAdd = append(toAdd, sn)
						}
					}
					st.addSkillsOpen.Set(false)
					go func() {
						for _, sn := range toAdd {
							_ = <-store.Presets.AddSkill(presetID, sn)
						}
					}()
				}, kit.WithDisabled(cnt == 0))
			})
		})
	})
}

func renderInstallPresetDialog(store *app.Store, st *presetsState) {
	targetProj := ui.NewSignal(app.GlobalProjectPath)
	useUniversal := ui.NewSignal(true)
	selectedAgents := ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil)
	installing := ui.NewSignal(false)

	ui.Watch(st.installOpen.Get, func(open, _ bool) {
		if open {
			targetProj.Set(app.GlobalProjectPath)
			useUniversal.Set(true)
			selectedAgents.Set(map[string]bool{})
			installing.Set(false)
		}
	})

	ui.DynamicOn(st.installOpen.Get, func(open bool) {
		if !open {
			return
		}
		pr := store.Presets.SelectedPreset.Peek()
		if pr == nil {
			return
		}
		presetID := pr.ID
		title := fmt.Sprintf("%s %s", i18n.T("common.install"), pr.Name)

		kit.DialogSized(st.installOpen, 560, title, func() {
			kit.Field(i18n.T("install.install_to"), func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
					ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.DynamicOn(targetProj.Get, func(cur string) {
							entries := store.Projects.Projects.Peek()
							opts := []string{app.GlobalProjectPath}
							names := map[string]string{app.GlobalProjectPath: i18n.T("common.global")}
							for _, e := range entries {
								if e.IsGlobal {
									continue
								}
								opts = append(opts, e.Path)
								names[e.Path] = e.Name
							}
							if cur != "" && names[cur] == "" {
								opts = append(opts, cur)
								names[cur] = filepath.Base(cur)
							}
							kit.SelectNamed(targetProj, opts, func(v string) string {
								if n, ok := names[v]; ok {
									return n
								}
								return filepath.Base(v)
							})
						})
					})
					kit.IconButton(ds.IconFolder, i18n.T("common.choose"), func() {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
							Title:     i18n.T("install.install_to"),
							Directory: true,
						})
						if err == nil && len(paths) > 0 && strings.TrimSpace(paths[0]) != "" {
							targetProj.Set(paths[0])
						}
					}, kit.WithVariant(kit.ButtonSecondary), kit.WithSize(kit.SizeMD))
				})
			})

			kit.Field(i18n.T("install.install_location"), func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(280)).Children(func() {
					ui.DynamicOn(targetProj.Get, func(proj string) {
						isGlobal := proj == "" || proj == app.GlobalProjectPath
						targetOpts := store.InstallTargetOptions(isGlobal)
						var uniPath string
						var universalAgents []kit.InstallTargetItem
						var specificOpts []kit.InstallTargetItem
						for _, cp := range targetOpts {
							item := kit.InstallTargetItem{
								Target:       cp.Target,
								Name:         cp.Name,
								Icon:         cp.Icon,
								RelativePath: cp.RelativePath,
							}
							if cp.Target.IsUniversal() {
								uniPath = abbreviateHome(cp.RelativePath, store.HomeDir())
							} else {
								if cp.SupportsUniversal {
									universalAgents = append(universalAgents, item)
								}
								specificOpts = append(specificOpts, item)
							}
						}

						ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
							if uniPath != "" {
								kit.UniversalTargetCard(uniPath, universalAgents, useUniversal)
							}
							if len(specificOpts) > 0 {
								kit.AgentSpecificTargetCard(specificOpts, selectedAgents)
							}
						})
					})
				})
			})
		}, func() {
			kit.GhostButton(i18n.T("common.cancel"), func() { st.installOpen.Set(false) })
			kit.PrimaryButton(i18n.T("common.install"), func() {
				var targets []domain.InstallTarget
				if useUniversal.Peek() {
					targets = append(targets, domain.UniversalTarget)
				}
				for aid, on := range selectedAgents.Peek() {
					if on {
						targets = append(targets, domain.InstallTarget(aid))
					}
				}
				if len(targets) == 0 {
					return
				}
				proj := targetProj.Peek()
				if proj == app.GlobalProjectPath {
					proj = ""
				}
				installing.Set(true)
				go func() {
					_ = <-store.Presets.Install(presetID, proj, targets)
					store.Post(func() {
						installing.Set(false)
						st.installOpen.Set(false)
					})
				}()
			}, kit.WithDisabledFunc(func() bool {
				if installing.Get() {
					return true
				}
				if useUniversal.Get() {
					return false
				}
				for _, on := range selectedAgents.Get() {
					if on {
						return false
					}
				}
				return true
			}))
		})
	})
}

func renderDeleteConfirmDialog(store *app.Store, st *presetsState) {
	ui.DynamicOn(st.deleteOpen.Get, func(open bool) {
		if !open {
			return
		}
		kind := st.deleteKind.Peek()
		id := st.deleteID.Peek()
		lbl := st.deleteLabel.Peek()
		presetID := store.Presets.SelectedID.Peek()
		kit.ConfirmDialog(st.deleteOpen, kit.ConfirmDialogOptions{
			Title:        i18n.T("install.delete_confirm", "name", lbl),
			ConfirmLabel: i18n.T("common.delete"),
			CancelLabel:  i18n.T("common.cancel"),
			Danger:       true,
			OnConfirm: func() {
				go func() {
					var ch <-chan error
					if kind == "file" {
						ch = store.Presets.RemoveFile(presetID, id)
					} else {
						ch = store.Presets.Delete(id)
					}
					if err := <-ch; err != nil {
						store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
					}
				}()
			},
		})
	})
}

// RenderConflictsDialog mounts the global preset file-conflict resolution modal
// so conflicts triggered from either the Presets page or the Projects page open cleanly.
func RenderConflictsDialog(store *app.Store) {
	openSig := ui.NewSignal(false)
	ui.Watch(store.Presets.PendingConflicts.Get, func(pc, _ *app.PendingConflict) {
		openSig.Set(pc != nil && len(pc.Paths) > 0)
	})

	ui.DynamicOn(openSig.Get, func(open bool) {
		if !open {
			return
		}
		pc := store.Presets.PendingConflicts.Peek()
		if pc == nil {
			return
		}
		kit.DialogSized(openSig, 420, i18n.T("presets.conflicts_title"), func() {
			kit.InsetBox(func() {
				for _, rel := range pc.Paths {
					kit.MonoSecondary(rel)
				}
			})
		}, func() {
			kit.GhostButton(i18n.T("presets.skip"), func() {
				openSig.Set(false)
				go func() { _ = <-store.Presets.ResolvePendingConflicts(false) }()
			})
			kit.DangerButton(i18n.T("presets.overwrite"), func() {
				openSig.Set(false)
				go func() { _ = <-store.Presets.ResolvePendingConflicts(true) }()
			})
		})
	})
}
