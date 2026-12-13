package presets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func renderSyncDialogs(st *presetsState) {
	renderInstallDialog(st)
	renderUninstallDialog(st)
	renderConflictDialog(st)
}

func renderInstallDialog(st *presetsState) {
	kit.Dialog(st.installOpen, i18n.T("presets.install"), func() {
		kit.Form(func() {
			kit.Field(i18n.T("install.install_to"), func() {
				kit.SelectNamed(
					st.installProject,
					st.installProjectOptions,
					st.projectDisplayName,
					kit.WithSelectPlaceholder(i18n.T("install.project_placeholder")),
					kit.WithSelectLabel(i18n.T("install.install_to")),
				).Style(s.Width(s.Fill))
			})

			kit.Field(i18n.T("install.install_location"), func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(210), s.Overflow(s.Clip)).Children(func() {
					kit.VirtualList(st.installTargetOpts, func(opt app.InstallTargetOption) domain.InstallTarget {
						return opt.Target
					}, func(opt app.InstallTargetOption, _ ui.ListRow) {
						targetOpt := opt
						label := targetOpt.Name
						if targetOpt.Universal {
							label = i18n.T("install.universal")
						}
						kit.ListRow(kit.ListRowOptions{
							Height:   36,
							Selected: func() bool { return st.isInstallTargetSelected(targetOpt.Target) },
							OnClick:  func() { st.toggleInstallTarget(targetOpt.Target) },
							Content: func() {
								ui.Show(func() bool { return st.isInstallTargetSelected(targetOpt.Target) }, func() {
									kit.IconToned(ds.IconCheck, kit.ToneAccent, 14)
								}, func() {
									ui.Box().Style(s.Width(14), s.Height(14), s.NoShrink(true))
								})
								if targetOpt.Universal {
									kit.Icon(ds.IconLayers, 16)
								} else {
									kit.AgentMark(targetOpt.Icon, targetOpt.Name, 18)
								}
								kit.Text(label).Style(s.Grow(1), s.SingleLine(true))
							},
						})
					}).Label(i18n.T("install.install_location"))
				})
			}, kit.WithFieldErrorSignal(st.installErr))
		})
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { st.installOpen.Set(false) })
		kit.PrimaryButton(
			i18n.T("common.install"),
			st.submitInstall,
			kit.WithDisabledFunc(st.store.Presets.Syncing.Get),
		)
	})
}

func renderUninstallDialog(st *presetsState) {
	kit.Dialog(st.uninstallOpen, i18n.T("common.remove"), func() {
		kit.SecondaryText(i18n.T("presets.uninstall_hint"))
		kit.MonoText(func() string {
			return st.projectDisplayName(st.uninstallProject.Get())
		})
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { st.uninstallOpen.Set(false) })
		kit.DangerButton(i18n.T("common.remove"), st.submitUninstall)
	})
}

func renderConflictDialog(st *presetsState) {
	kit.Dialog(st.conflictOpen, i18n.T("presets.conflicts_title"), func() {
		kit.SecondaryText(func() string {
			pc := st.store.Presets.PendingConflicts.Get()
			if pc != nil && !pc.IsInstall {
				return i18n.T("presets.overwrite_hint")
			}
			return i18n.T("presets.conflicts_hint")
		})

		kit.Caption(func() string {
			if pc := st.store.Presets.PendingConflicts.Get(); pc != nil {
				return st.projectDisplayName(pc.Project)
			}
			return ""
		}).Style(s.SingleLine(true))

		ui.Box().Style(s.Width(s.Fill), s.Height(220), s.Overflow(s.Clip)).Children(func() {
			kit.VirtualList(st.conflictPaths, func(rel string) string {
				return rel
			}, func(rel string, _ ui.ListRow) {
				filePath := rel
				kit.ListRow(kit.ListRowOptions{
					Height: 40,
					Content: func() {
						kit.Icon(ds.IconFile, 14)
						kit.MonoText(filePath).Style(s.Grow(1), s.SingleLine(true))
						ui.Dynamic(func() {
							dec := st.normalizedConflictDecision(filePath)
							skipVariant := kit.ButtonSecondary
							overwriteVariant := kit.ButtonSecondary
							if dec == domain.FileDecisionSkip {
								skipVariant = kit.ButtonPrimary
							} else {
								overwriteVariant = kit.ButtonDanger
							}
							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
								kit.Button(
									i18n.T("presets.skip"),
									func() { st.setConflictDecision(filePath, domain.FileDecisionSkip) },
									kit.WithVariant(skipVariant),
									kit.WithSize(kit.SizeSM),
								)
								kit.Button(
									i18n.T("presets.overwrite"),
									func() { st.setConflictDecision(filePath, domain.FileDecisionOverwrite) },
									kit.WithVariant(overwriteVariant),
									kit.WithSize(kit.SizeSM),
								)
							})
						})
					},
				})
			}).Label(i18n.T("presets.conflicts_title"))
		})
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() {
			st.conflictOpen.Set(false)
			st.store.Presets.ClearPendingConflicts()
		})
		kit.PrimaryButton(
			i18n.T("presets.sync"),
			st.submitConflictDecisions,
			kit.WithDisabledFunc(st.store.Presets.Syncing.Get),
		)
	})
}

func (st *presetsState) openInstallDialog() {
	opts := st.installProjectOptions()
	selectedProj := app.GlobalProjectPath
	if len(opts) > 0 {
		selectedProj = opts[0]
		for _, p := range opts {
			if p != app.GlobalProjectPath {
				selectedProj = p
				break
			}
		}
	}
	st.installProject.Set(selectedProj)
	st.installTargets.Set(map[domain.InstallTarget]bool{domain.UniversalTarget: true})
	st.installErr.Set("")
	st.installOpen.Set(true)
}

func (st *presetsState) installProjectOptions() []string {
	entries := st.store.Projects.Projects.Peek()
	out := make([]string, 0, len(entries)+1)
	seenGlobal := false
	for _, entry := range entries {
		if entry.IsGlobal || entry.Path == app.GlobalProjectPath {
			if !seenGlobal {
				out = append(out, app.GlobalProjectPath)
				seenGlobal = true
			}
			continue
		}
		if entry.Path != "" {
			out = append(out, entry.Path)
		}
	}
	if !seenGlobal {
		out = append([]string{app.GlobalProjectPath}, out...)
	}
	return out
}

func (st *presetsState) submitInstall() {
	presetID := st.store.Presets.SelectedID.Peek()
	if presetID == "" {
		return
	}
	proj := st.installProject.Peek()
	if proj == "" {
		st.installErr.Set(i18n.T("add.project_required"))
		return
	}
	selected := st.installTargets.Peek()
	available := st.installTargetOpts.Peek()
	var targets []domain.InstallTarget
	for _, opt := range available {
		if selected[opt.Target] {
			targets = append(targets, opt.Target)
		}
	}
	if len(targets) == 0 {
		st.installErr.Set(i18n.T("errors.install_location_required"))
		return
	}
	st.installErr.Set("")
	ch := st.store.Presets.Install(presetID, proj, targets)
	go func() {
		err := <-ch
		st.store.Post(func() {
			if err != nil {
				if st.store.Presets.PendingConflicts.Peek() != nil {
					st.installOpen.Set(false)
					return
				}
				st.installErr.Set(err.Error())
				return
			}
			st.installOpen.Set(false)
		})
	}()
}

func (st *presetsState) openUninstallDialog(presetID, projectDir string) {
	st.uninstallPresetID.Set(presetID)
	st.uninstallProject.Set(projectDir)
	st.uninstallOpen.Set(true)
}

func (st *presetsState) submitUninstall() {
	presetID := st.uninstallPresetID.Peek()
	proj := st.uninstallProject.Peek()
	if presetID == "" {
		return
	}
	st.uninstallOpen.Set(false)
	st.store.Presets.Uninstall(presetID, proj)
}

func (st *presetsState) submitConflictDecisions() {
	pc := st.store.Presets.PendingConflicts.Peek()
	if pc == nil {
		st.conflictOpen.Set(false)
		return
	}
	current := st.conflictDecisions.Peek()
	decisions := make(app.FileDecisions, len(pc.Paths))
	for _, rel := range pc.Paths {
		dec := current[rel]
		if dec != domain.FileDecisionOverwrite && dec != domain.FileDecisionSkip {
			dec = domain.FileDecisionSkip
		}
		decisions[rel] = dec
	}
	st.store.Presets.SyncWithDecisions(pc.PresetID, pc.Project, decisions)
}
