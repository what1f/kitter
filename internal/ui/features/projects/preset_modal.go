package projects

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/kit"
)

func renderProjectPresetInstallModal(
	store *app.Store,
	openSig *ui.Signal[bool],
	presetSig *ui.Signal[*domain.Preset],
) {
	useUniversal := ui.NewSignal(true)
	selectedAgents := ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil)
	installing := ui.NewSignal(false)

	ui.Watch(openSig.Get, func(open, _ bool) {
		if open {
			useUniversal.Set(true)
			selectedAgents.Set(map[string]bool{})
			installing.Set(false)
		}
	})

	ui.DynamicOn(openSig.Get, func(open bool) {
		if !open {
			return
		}
		pr := presetSig.Peek()
		if pr == nil {
			return
		}
		presetID := pr.ID
		proj := store.Projects.SelectedProject.Peek()
		isGlobal := proj == "" || proj == app.GlobalProjectPath
		targetDir := proj
		if isGlobal {
			targetDir = ""
		}

		title := fmt.Sprintf("%s %s", i18n.T("common.install"), pr.Name)
		kit.DialogSized(openSig, 560, title, func() {
			kit.Field(i18n.T("install.install_location"), func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(280)).Children(func() {
					targetOpts := store.InstallTargetOptions(proj)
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
							if cp.CanInstall {
								specificOpts = append(specificOpts, item)
							}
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
		}, func() {
			kit.GhostButton(i18n.T("common.cancel"), func() { openSig.Set(false) })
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
				installing.Set(true)
				go func() {
					_ = <-store.Presets.Install(presetID, targetDir, targets)
					store.Post(func() {
						installing.Set(false)
						openSig.Set(false)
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
