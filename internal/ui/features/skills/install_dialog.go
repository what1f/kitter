package skills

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

// installSkillDialog renders the 600px Install modal matching 10_dialog_install_skill.png:
// Install to dropdown + folder picker, Install mode (Link / Copy), Universal card with 3-col agent grid, Agent-specific card.
func installSkillDialog(store *app.Store, state *pageState) {
	selectedProject := ui.NewSignal(app.GlobalProjectPath)
	installModeIdx := ui.NewSignal(0) // 0=symlink, 1=copy
	useUniversal := ui.NewSignal(true)
	selectedAgents := ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil)
	installing := ui.NewSignal(false)

	ui.Watch(state.installOpen.Get, func(open, _ bool) {
		if open {
			selectedProject.Set(app.GlobalProjectPath)
			if store.Settings.DefaultInstallMode.Peek() == domain.InstallModeCopy {
				installModeIdx.Set(1)
			} else {
				installModeIdx.Set(0)
			}
			useUniversal.Set(true)
			selectedAgents.Set(map[string]bool{})
			installing.Set(false)
		}
	})

	ui.DynamicOn(state.installOpen.Get, func(open bool) {
		if !open {
			return
		}
		storages := append([]string(nil), state.installStorages.Peek()...)
		if len(storages) == 0 {
			if st := state.installStorage.Peek(); st != "" {
				storages = []string{st}
			}
		}
		isBatch := len(storages) > 1
		name := state.installSkillName.Peek()
		title := fmt.Sprintf("%s %s", i18n.T("common.install"), name)
		if isBatch {
			title = i18n.T("skills.install_selection_count", "count", len(storages))
		}

		kit.DialogSized(state.installOpen, 600, title, func() {
			// Install to: Global / recent projects + browse folder button
			kit.Field(i18n.T("install.install_to"), func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
					ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.DynamicOn(selectedProject.Get, func(cur string) {
							projEntries := store.Projects.Projects.Peek()
							opts := make([]string, 0, len(projEntries)+2)
							names := map[string]string{app.GlobalProjectPath: i18n.T("common.global")}
							opts = append(opts, app.GlobalProjectPath)
							for _, pe := range projEntries {
								if pe.IsGlobal {
									continue
								}
								opts = append(opts, pe.Path)
								names[pe.Path] = pe.Name
							}
							if cur != "" && names[cur] == "" {
								opts = append(opts, cur)
								names[cur] = filepath.Base(cur)
							}
							kit.SelectNamed(selectedProject, opts, func(v string) string {
								if lbl, ok := names[v]; ok {
									return lbl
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
							selectedProject.Set(paths[0])
						}
					}, kit.WithVariant(kit.ButtonSecondary), kit.WithSize(kit.SizeMD))
				})
			})

			// Install mode: Symlink / Copy segmented control + dynamic hint
			kit.Field(i18n.T("install.mode"), func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					kit.SegmentedFill(installModeIdx, i18n.T("install.mode_symlink"), i18n.T("install.mode_copy"))
					kit.MutedText(func() string {
						if installModeIdx.Get() == 1 {
							return i18n.T("install.mode_copy_hint")
						}
						return i18n.T("install.mode_symlink_hint")
					})
				})
			})

			// Install location: Universal card (3-col agent grid) + Agent-specific card
			kit.Field(i18n.T("install.install_location"), func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(280)).Children(func() {
					ui.DynamicOn(selectedProject.Get, func(proj string) {
						isGlobal := proj == app.GlobalProjectPath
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
			kit.GhostButton(i18n.T("common.cancel"), func() { state.installOpen.Set(false) })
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
				proj := selectedProject.Peek()
				mode := domain.InstallModeSymlink
				if installModeIdx.Peek() == 1 {
					mode = domain.InstallModeCopy
				}
				installing.Set(true)
				runInstall := func(force bool) <-chan error {
					if isBatch {
						return store.Skills.BatchInstallWithMode(storages, proj, targets, mode, force)
					}
					return store.Skills.InstallWithMode(storages[0], proj, targets, mode, force)
				}
				installCh := runInstall(false)
				store.Go(func() {
					err := <-installCh
					store.Post(func() {
						installing.Set(false)
						if err != nil {
							if handleLocalModConflict(err, state, func() <-chan error {
								ch := make(chan error, 1)
								retryCh := runInstall(true)
								store.Go(func() {
									retryErr := <-retryCh
									if retryErr == nil {
										store.Post(func() { state.installOpen.Set(false) })
									}
									ch <- retryErr
									close(ch)
								})
								return ch
							}) {
								return
							}
							kit.NotifyError(i18n.T("errors.generic"), err.Error())
							return
						}
						state.installOpen.Set(false)
					})
				})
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

// deleteSkillDialog renders the 420px Delete modal with InsetBox path matching 11_dialog_delete_skill.png.
func deleteSkillDialog(store *app.Store, state *pageState) {
	ui.DynamicOn(state.deleteSkillOpen.Get, func(open bool) {
		if !open {
			return
		}
		storage := state.deleteSkillStorage.Peek()
		name := state.deleteSkillName.Peek()
		dir := abbreviateHome(store.Skills.SkillDir(storage), store.HomeDir())

		kit.DialogSized(state.deleteSkillOpen, 420, i18n.T("install.delete_confirm", "name", name), func() {
			kit.SecondaryText(i18n.T("skills.delete_warning"))
			if dir != "" {
				kit.InsetBox(func() {
					kit.MonoSecondary(dir)
				})
			}
		}, func() {
			kit.GhostButton(i18n.T("common.cancel"), func() { state.deleteSkillOpen.Set(false) })
			kit.DangerButton(i18n.T("common.delete"), func() {
				removeCh := store.Skills.Remove(storage)
				store.Go(func() {
					err := <-removeCh
					store.Post(func() {
						if err != nil {
							kit.NotifyError(i18n.T("errors.generic"), err.Error())
							return
						}
						state.deleteSkillOpen.Set(false)
					})
				})
			})
		})
	})
}
