package skills

import (
	"context"
	"fmt"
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

const (
	addSourceNpx    = "npx"
	addSourceClaude = "claude"
	addSourceLocal  = "local"
)

// addSkillDialog renders the 520px Add Skill dialog matching original Kitter (06_dialog_add_skill_local.png):
// Source dropdown -> Address input (or Local Link/Copy + folder picker) -> scanned skills -> Group selector.
func addSkillDialog(store *app.Store, state *pageState) {
	sourceKind := ui.NewSignal(addSourceNpx)
	address := ui.NewSignal("")
	localModeIdx := ui.NewSignal(0) // 0=Link, 1=Copy
	localPath := ui.NewSignal("")
	scanning := ui.NewSignal(false)
	importing := ui.NewSignal(false)
	errMsg := ui.NewSignal("")
	scanned := ui.NewSignalFunc[[]app.ScannedSkill](nil, nil)
	selected := ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil)
	groupName := ui.NewSignal("")

	var activeSession *app.SkillScanSession
	closeSession := func() {
		if activeSession != nil {
			_ = activeSession.Close()
			activeSession = nil
		}
	}
	resetScan := func() {
		closeSession()
		scanned.Set(nil)
		selected.Set(map[string]bool{})
		groupName.Set("")
		errMsg.Set("")
	}

	ui.Watch(state.addOpen.Get, func(open, _ bool) {
		if !open {
			resetScan()
			address.Set("")
			localPath.Set("")
			sourceKind.Set(addSourceNpx)
		}
	})
	ui.Watch(sourceKind.Get, func(_, _ string) { resetScan() })

	runScan := func() {
		if scanning.Peek() {
			return
		}
		kind := sourceKind.Peek()
		var target string
		if kind == addSourceLocal {
			target = strings.TrimSpace(localPath.Peek())
		} else {
			target = strings.TrimSpace(address.Peek())
		}
		if target == "" {
			return
		}
		resetScan()
		scanning.Set(true)
		go func() {
			var sess *app.SkillScanSession
			var err error
			if kind == addSourceLocal {
				sess, err = store.Skills.ScanLocal(target)
			} else {
				sess, err = store.Skills.ScanRemote(context.Background(), target)
			}
			store.Post(func() {
				scanning.Set(false)
				if err != nil {
					errMsg.Set(err.Error())
					return
				}
				activeSession = sess
				list := sess.Skills()
				sel := make(map[string]bool, len(list))
				for _, sk := range list {
					sel[sk.Name] = true
				}
				selected.Set(sel)
				groupName.Set(sess.DefaultGroupName())
				scanned.Set(list)
			})
		}()
	}

	runImport := func() {
		if activeSession == nil || importing.Peek() {
			return
		}
		selMap := selected.Peek()
		var ids []string
		for _, sk := range scanned.Peek() {
			if selMap[sk.Name] {
				ids = append(ids, sk.Name)
			}
		}
		if len(ids) == 0 {
			return
		}
		mode := domain.LocalInstallLink
		if localModeIdx.Peek() == 1 {
			mode = domain.LocalInstallCopy
		}
		importing.Set(true)
		ch := activeSession.Import(ids, strings.TrimSpace(groupName.Peek()), mode)
		go func() {
			err := <-ch
			store.Post(func() {
				importing.Set(false)
				if err != nil {
					errMsg.Set(err.Error())
					return
				}
				closeSession()
				state.addOpen.Set(false)
			})
		}()
	}

	sourceOptions := []string{addSourceNpx, addSourceClaude, addSourceLocal}

	kit.DialogSized(state.addOpen, 520, i18n.T("common.add_skill"), func() {
		kit.Field(i18n.T("add.source"), func() {
			kit.SelectNamed(sourceKind, sourceOptions, func(v string) string {
				switch v {
				case addSourceClaude:
					return i18n.T("common.claude_plugin")
				case addSourceLocal:
					return i18n.T("common.local_folder")
				default:
					return "skills.sh / github"
				}
			})
		})

		ui.DynamicOn(sourceKind.Get, func(kind string) {
			if kind == addSourceLocal {
				kit.Field(i18n.T("add.local_mode"), func() {
					kit.SegmentedFill(localModeIdx, i18n.T("add.local_mode_link"), i18n.T("add.local_mode_copy"))
				})
				kit.Field(i18n.T("common.local_folder"), func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
						kit.Button(i18n.T("add.choose_skill_folder"), func() {
							paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
								Title:     i18n.T("add.choose_skill_folder"),
								Directory: true,
							})
							if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
								return
							}
							localPath.Set(paths[0])
							runScan()
						}, kit.WithIcon(ds.IconFolder))
						kit.MonoMuted(func() string {
							if p := strings.TrimSpace(localPath.Get()); p != "" {
								return abbreviateHome(p, store.HomeDir())
							}
							return ""
						}).Style(s.Grow(1), s.SingleLine(true))
					})
				})
			} else {
				ph := i18n.T("add.source_placeholder")
				if kind == addSourceClaude {
					ph = i18n.T("add.plugin_placeholder")
				}
				kit.Field(i18n.T("add.address"), func() {
					kit.TextInput(address, kit.WithPlaceholder(ph), kit.WithOnSubmit(runScan))
				})
			}
		})

		kit.FieldError(errMsg)

		ui.Dynamic(func() {
			list := scanned.Get()
			if len(list) == 0 {
				return
			}
			kit.FlushCard(func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(220)).Children(func() {
					for i, sk := range list {
						item := sk
						chk := ui.NewSignal(selected.Peek()[item.Name])
						ui.Watch(chk.Get, func(on, _ bool) {
							m := make(map[string]bool, len(selected.Peek())+1)
							for k, v := range selected.Peek() {
								m[k] = v
							}
							if on {
								m[item.Name] = true
							} else {
								delete(m, item.Name)
							}
							selected.Set(m)
						})
						ui.Row().Style(
							s.Direction(s.Horizontal),
							s.Align(s.Center),
							s.Width(s.Fill),
							s.MinHeight(40),
							s.Padding(0, 12),
							s.Gap(10),
						).Children(func() {
							kit.Checkbox(chk, "")
							kit.MonoLabel(item.Name).Style(s.Grow(1), s.SingleLine(true))
						})
						if i < len(list)-1 {
							kit.Divider()
						}
					}
				})
			})

			kit.Field(i18n.T("common.group"), func() {
				kit.TextInput(groupName, kit.WithPlaceholder(i18n.T("organize.no_group")))
			})
		})
	}, func() {
		kit.GhostButton(i18n.T("common.cancel"), func() { state.addOpen.Set(false) })
		ui.Dynamic(func() {
			n := len(scanned.Get())
			if n == 0 {
				if sourceKind.Get() == addSourceLocal {
					return
				}
				kit.PrimaryButton(i18n.T("add.scan"), runScan, kit.WithDisabledFunc(func() bool {
					return scanning.Get() || strings.TrimSpace(address.Get()) == ""
				}))
				return
			}
			cnt := 0
			for _, on := range selected.Get() {
				if on {
					cnt++
				}
			}
			kit.PrimaryButton(fmt.Sprintf("%s (%d)", i18n.T("agent_manage.add_button"), cnt), runImport, kit.WithDisabledFunc(func() bool {
				return importing.Get() || cnt == 0
			}))
		})
	})
}
