package skills

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/kit"
)

func addSkillDialog(store *app.Store, state *pageState) {
	sourceTab := ui.NewSignal(0) // 0: local folder, 1: remote (Git/GitHub/skills.sh/Claude)
	localPath := ui.NewSignal("")
	localModeIdx := ui.NewSignal(0) // 0: link, 1: copy
	remoteInput := ui.NewSignal("")
	groupName := ui.NewSignal("")

	scanning := ui.NewSignal(false)
	importing := ui.NewSignal(false)
	errMsg := ui.NewSignal("")
	scanned := ui.NewSignalFunc[[]app.ScannedSkill](nil, nil)
	selectedNames := ui.NewSignalFunc[[]string](nil, slices.Equal)

	var (
		scanMu     sync.Mutex
		scanCancel context.CancelFunc
		session    *app.SkillScanSession
		scanSeq    uint64
	)

	closeSession := func() {
		scanMu.Lock()
		if scanCancel != nil {
			scanCancel()
			scanCancel = nil
		}
		cur := session
		session = nil
		scanSeq++
		scanMu.Unlock()
		if cur != nil {
			_ = cur.Close()
		}
	}

	resetDialog := func() {
		closeSession()
		scanning.Set(false)
		importing.Set(false)
		errMsg.Set("")
		scanned.Set(nil)
		selectedNames.Set(nil)
		groupName.Set("")
	}

	ui.OnCleanup(closeSession)

	ui.Watch(state.addOpen.Get, func(open, _ bool) {
		if !open {
			resetDialog()
		}
	})

	ui.Watch(sourceTab.Get, func(_, prev int) {
		if state.addOpen.Peek() {
			closeSession()
			scanning.Set(false)
			errMsg.Set("")
			scanned.Set(nil)
			selectedNames.Set(nil)
			groupName.Set("")
		}
		_ = prev
	})

	applyScanResult := func(seq uint64, sess *app.SkillScanSession, err error) {
		scanMu.Lock()
		stale := seq != scanSeq
		if !stale && err == nil {
			if session != nil {
				_ = session.Close()
			}
			session = sess
		}
		scanMu.Unlock()
		if stale {
			if sess != nil {
				_ = sess.Close()
			}
			return
		}
		store.Post(func() {
			scanning.Set(false)
			if err != nil {
				errMsg.Set(err.Error())
				scanned.Set(nil)
				selectedNames.Set(nil)
				return
			}
			items := sess.Skills()
			all := make([]string, 0, len(items))
			for _, it := range items {
				all = append(all, it.Name)
			}
			errMsg.Set("")
			scanned.Set(items)
			selectedNames.Set(all)
			if strings.TrimSpace(groupName.Peek()) == "" {
				groupName.Set(sess.DefaultGroupName())
			}
		})
	}

	runLocalScan := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}
		closeSession()
		scanMu.Lock()
		seq := scanSeq
		scanMu.Unlock()
		scanning.Set(true)
		errMsg.Set("")
		scanned.Set(nil)
		selectedNames.Set(nil)
		groupName.Set("")

		go func() {
			sess, err := store.Skills.ScanLocal(dir)
			applyScanResult(seq, sess, err)
		}()
	}

	runRemoteScan := func() {
		input := strings.TrimSpace(remoteInput.Peek())
		if input == "" {
			return
		}
		closeSession()
		ctx, cancel := context.WithCancel(context.Background())
		scanMu.Lock()
		scanCancel = cancel
		seq := scanSeq
		scanMu.Unlock()

		scanning.Set(true)
		errMsg.Set("")
		scanned.Set(nil)
		selectedNames.Set(nil)
		groupName.Set("")

		go func() {
			sess, err := store.Skills.ScanRemote(ctx, input)
			applyScanResult(seq, sess, err)
		}()
	}

	chooseLocalFolder := func() {
		title := i18n.T("add.choose_skill_folder")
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
				localPath.Set(chosen)
				runLocalScan(chosen)
			})
		}()
	}

	setSkillSelected := func(name string, on bool) {
		cur := selectedNames.Peek()
		has := slices.Contains(cur, name)
		if has == on {
			return
		}
		if on {
			next := append(append([]string(nil), cur...), name)
			selectedNames.Set(next)
			return
		}
		next := make([]string, 0, len(cur))
		for _, n := range cur {
			if n != name {
				next = append(next, n)
			}
		}
		selectedNames.Set(next)
	}

	doImport := func() {
		sel := append([]string(nil), selectedNames.Peek()...)
		if len(sel) == 0 {
			return
		}
		scanMu.Lock()
		sess := session
		scanMu.Unlock()
		if sess == nil {
			return
		}
		mode := domain.LocalInstallCopy
		if sourceTab.Peek() == 0 && localModeIdx.Peek() == 0 {
			mode = domain.LocalInstallLink
		}
		grp := strings.TrimSpace(groupName.Peek())
		importing.Set(true)
		errMsg.Set("")

		ch := sess.Import(sel, grp, mode)
		go func() {
			err := <-ch
			store.Post(func() {
				importing.Set(false)
				if err != nil {
					errMsg.Set(err.Error())
					return
				}
				state.addOpen.Set(false)
				store.Notify(app.ToastSuccess, i18n.TN("add.added_skills", len(sel)), "")
			})
		}()
	}

	kit.Dialog(state.addOpen, i18n.T("common.add_skill"), func() {
		kit.SegmentedFill(
			sourceTab,
			i18n.T("common.local_folder"),
			i18n.T("add.source"),
		)

		ui.Show(
			func() bool { return sourceTab.Get() == 0 },
			func() {
				kit.Field(i18n.T("common.local_folder"), func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						kit.TextInput(
							localPath,
							kit.WithPlaceholder(i18n.T("add.choose_skill_folder")),
							kit.WithOnSubmit(func() { runLocalScan(localPath.Peek()) }),
						).Style(s.Grow(1))
						kit.Button(i18n.T("common.choose"), chooseLocalFolder, kit.WithSize(kit.SizeSM))
						kit.Button(
							i18n.T("add.scan"),
							func() { runLocalScan(localPath.Peek()) },
							kit.WithSize(kit.SizeSM),
							kit.WithDisabledFunc(func() bool {
								return scanning.Get() || strings.TrimSpace(localPath.Get()) == ""
							}),
						)
					})
				})

				kit.Field(i18n.T("add.local_mode"), func() {
					kit.SegmentedFill(
						localModeIdx,
						i18n.T("add.local_mode_link"),
						i18n.T("add.local_mode_copy"),
					)
				})
			},
			func() {
				kit.Field(i18n.T("add.address"), func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						kit.TextInput(
							remoteInput,
							kit.WithPlaceholder(i18n.T("add.source_placeholder")),
							kit.WithOnSubmit(runRemoteScan),
						).Style(s.Grow(1))
						kit.Button(
							i18n.T("add.scan"),
							runRemoteScan,
							kit.WithSize(kit.SizeSM),
							kit.WithDisabledFunc(func() bool {
								return scanning.Get() || strings.TrimSpace(remoteInput.Get()) == ""
							}),
						)
					})
				}, kit.WithDescription(i18n.T("add.plugin_placeholder")))
			},
		)

		ui.Show(scanning, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
				kit.StatusDot(kit.ToneAccent, 7)
				kit.SecondaryText(func() string {
					if sourceTab.Get() == 0 {
						return i18n.T("add.scanning_skills")
					}
					return i18n.T("add.fetching_skills")
				})
			})
		})

		kit.FieldError(errMsg)

		ui.Show(func() bool { return len(scanned.Get()) > 0 }, func() {
			kit.Field(i18n.T("common.group_name"), func() {
				kit.TextInput(
					groupName,
					kit.WithPlaceholder(i18n.T("organize.no_group")),
				).Style(s.Width(s.Fill))
			})

			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				kit.SecondaryText(func() string {
					return i18n.TN("add.found_skills", len(scanned.Get()))
				}).Style(s.Grow(1))
				kit.GhostButton(i18n.T("common.select_all"), func() {
					items := scanned.Peek()
					all := make([]string, 0, len(items))
					for _, it := range items {
						all = append(all, it.Name)
					}
					selectedNames.Set(all)
				}, kit.WithSize(kit.SizeSM))
				kit.GhostButton(i18n.T("add.clear_all"), func() {
					selectedNames.Set(nil)
				}, kit.WithSize(kit.SizeSM))
			})

			ui.Box().Style(s.Width(s.Fill), s.Height(180)).Children(func() {
				kit.VirtualList(
					scanned,
					func(it app.ScannedSkill) string { return it.Name },
					func(it app.ScannedSkill, _ ui.ListRow) {
						item := it
						checked := ui.NewSignal(slices.Contains(selectedNames.Peek(), item.Name))
						ui.Watch(
							func() bool { return slices.Contains(selectedNames.Get(), item.Name) },
							func(v, _ bool) {
								if checked.Peek() != v {
									checked.Set(v)
								}
							},
						)
						ui.Watch(checked.Get, func(v, _ bool) {
							setSkillSelected(item.Name, v)
						})

						kit.ListRow(kit.ListRowOptions{
							Height: 40,
							OnClick: func() {
								checked.Set(!checked.Peek())
							},
							Content: func() {
								kit.Checkbox(checked, "")
								ui.Column().Style(s.Grow(1), s.Gap(1), s.Overflow(s.Clip)).Children(func() {
									kit.Text(item.Name).Style(s.SingleLine(true))
									if strings.TrimSpace(item.Description) != "" {
										kit.Caption(item.Description).Style(s.SingleLine(true))
									}
								})
							},
						})
					},
				).EstimatedRowHeight(42)
			})
		})
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { state.addOpen.Set(false) })
		ui.Dynamic(func() {
			n := len(selectedNames.Get())
			busy := importing.Get()
			label := i18n.T("common.add_count", "count", n)
			if busy {
				label = i18n.T("add.adding")
			}
			kit.PrimaryButton(
				label,
				doImport,
				kit.WithDisabled(n == 0 || busy || scanning.Get()),
			)
		})
	})
}
