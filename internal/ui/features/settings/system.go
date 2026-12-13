package settings

import (
	"context"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func renderSystemSection(ctx context.Context, store *app.Store, st *settingsState) {
	renderDataSection(ctx, store, st)
	renderAboutSection(ctx, store)
}

func renderDataSection(ctx context.Context, store *app.Store, st *settingsState) {
	chooseDataDir := func() {
		if store.Settings.MovingDataDir.Peek() {
			return
		}
		current := store.Settings.DataDir.Peek()
		c := ui.Current()
		go func() {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Title:             i18n.T("settings.data_location"),
				DefaultPath:       current,
				Directory:         true,
				CreateDirectories: true,
			})
			if err != nil || len(paths) == 0 || ctx.Err() != nil {
				return
			}
			target := paths[0]
			kind, err := store.Settings.InspectDataDir(target)
			if err != nil {
				store.Notify(app.ToastError, err.Error(), "")
				return
			}
			postUI(store, c, func() {
				st.moveDirTarget.Set(target)
				st.moveDirKind.Set(kind)
				st.moveDirOpen.Set(true)
			})
		}()
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		settingsSectionHeader(i18n.T("settings.data"))

		kit.FlushCard(func() {
			kit.FlushCardRow(func() {
				settingsRowLabel(i18n.T("settings.data_location"), i18n.T("settings.data_location_hint"))
			}, func() {
				kit.Tooltip(
					kit.MonoText(store.Settings.DataDir.Get).Style(s.MaxWidth(260), s.SingleLine(true)),
					store.Settings.DataDir.Get,
				)
				kit.Button(i18n.T("common.choose"), chooseDataDir,
					kit.WithSize(kit.SizeSM),
					kit.WithIcon(ds.IconFolder),
					kit.WithDisabledFunc(store.Settings.MovingDataDir.Get),
				)
			}).Style(s.Padding(12, 16), s.MinHeight(52))

			ui.Show(store.Settings.MovingDataDir, func() {
				kit.Divider()
				kit.FlushCardRow(func() {
					kit.StatusDot(kit.ToneWarning, 7)
					kit.MutedText(i18n.T("settings.data_moving"))
				}).Style(s.Padding(10, 16))
			})
		})
	})
}

func renderAboutSection(ctx context.Context, store *app.Store) {
	isChecking := func() bool {
		return store.Settings.UpdateStatus.Get() == app.UpdateStatusChecking
	}

	updateTone := func() kit.Tone {
		switch store.Settings.UpdateStatus.Get() {
		case app.UpdateStatusAvailable:
			return kit.ToneAccent
		case app.UpdateStatusUpToDate:
			return kit.ToneSuccess
		case app.UpdateStatusChecking:
			return kit.ToneWarning
		case app.UpdateStatusError:
			return kit.ToneDanger
		default:
			return kit.ToneNeutral
		}
	}

	versionLabel := func() string {
		ver := strings.TrimSpace(store.Settings.CurrentVersion.Get())
		if ver == "" {
			ver = "0.0.0"
		}
		return i18n.T("settings.version", "version", ver)
	}

	statusDetail := func() string {
		switch store.Settings.UpdateStatus.Get() {
		case app.UpdateStatusChecking:
			return i18n.T("settings.update_checking")
		case app.UpdateStatusUpToDate:
			return i18n.T("settings.update_latest")
		case app.UpdateStatusAvailable:
			if rel := store.Settings.LatestRelease.Get(); rel != nil && rel.Version != "" {
				return i18n.T("settings.update_install", "version", rel.Version)
			}
			return i18n.T("updates.available")
		default:
			return ""
		}
	}

	checkUpdates := func() {
		ch := store.Settings.CheckAppUpdate()
		go func() {
			select {
			case <-ctx.Done():
			case <-ch:
			}
		}()
	}

	hasReleaseURL := func() bool {
		if store.Settings.UpdateStatus.Get() != app.UpdateStatusAvailable {
			return false
		}
		rel := store.Settings.LatestRelease.Get()
		return rel != nil && strings.TrimSpace(rel.HTMLURL) != ""
	}

	hasNotes := func() bool {
		return strings.TrimSpace(store.Settings.ReleaseNotes.Get()) != ""
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		settingsSectionHeader(i18n.T("settings.about"))

		kit.FlushCard(func() {
			kit.FlushCardRow(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						kit.StatusDotFunc(updateTone, 7)
						kit.Text(versionLabel).Style(s.FontWeight(s.Medium))
					})
					ui.Show(func() bool { return statusDetail() != "" }, func() {
						kit.MutedText(statusDetail)
					})
				})
			}, func() {
				ui.Show(hasReleaseURL, func() {
					kit.PrimaryButton(i18n.T("updates.available"), func() {
						rel := store.Settings.LatestRelease.Peek()
						if rel == nil || strings.TrimSpace(rel.HTMLURL) == "" {
							return
						}
						if c := ui.Current(); c != nil {
							c.OpenURL(rel.HTMLURL)
						}
					},
						kit.WithSize(kit.SizeSM),
						kit.WithIcon(ds.IconDownload),
					)
				})
				kit.Button(i18n.T("settings.update_check"), checkUpdates,
					kit.WithSize(kit.SizeSM),
					kit.WithIcon(ds.IconRotateCW),
					kit.WithDisabledFunc(isChecking),
				)
			}).Style(s.Padding(12, 16), s.MinHeight(52))

			ui.DynamicOn(store.Settings.UpdateError.Get, func(errMsg string) {
				if strings.TrimSpace(errMsg) == "" {
					return
				}
				kit.Divider()
				ui.Box().Style(s.Width(s.Fill), s.Padding(10, 16)).Children(func() {
					kit.DangerNote(i18n.T("errors.app_update_check_failed"), errMsg)
				})
			})

			ui.Show(hasNotes, func() {
				kit.Divider()
				ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(12, 16)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						kit.Subheading(i18n.T("settings.changelog")).Style(s.Grow(1))
						kit.Caption(func() string {
							if rel := store.Settings.LatestRelease.Get(); rel != nil {
								return rel.TagName
							}
							return ""
						})
					})
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(220)).Children(func() {
						kit.SecondaryText(store.Settings.ReleaseNotes.Get)
					})
				})
			})
		})
	})
}

func renderMoveDataDirDialog(store *app.Store, st *settingsState) {
	ui.DynamicOn(st.moveDirKind.Get, func(kind app.DataFolder) {
		title := i18n.T("settings.data_move_title")
		confirmLabel := i18n.T("settings.data_move")
		showUseHint := false
		if kind == app.DataFolderExisting {
			title = i18n.T("settings.data_use_title")
			confirmLabel = i18n.T("settings.data_use")
			showUseHint = true
		}

		confirmMove := func() {
			target := st.moveDirTarget.Peek()
			st.moveDirOpen.Set(false)
			if target == "" {
				return
			}
			ch := store.Settings.MoveDataDir(target)
			go func() {
				if err := <-ch; err == nil {
					if kind == app.DataFolderExisting {
						store.Notify(app.ToastSuccess, i18n.T("cli.data_switched", "path", target), "")
					} else {
						store.Notify(app.ToastSuccess, i18n.T("cli.data_moved", "path", target), "")
					}
				}
			}()
		}

		kit.Dialog(st.moveDirOpen, title, func() {
			kit.MonoText(st.moveDirTarget.Get)
			if showUseHint {
				kit.MutedText(i18n.T("settings.data_use_hint"))
			}
		}, func() {
			kit.Button(i18n.T("common.cancel"), func() { st.moveDirOpen.Set(false) })
			kit.PrimaryButton(confirmLabel, confirmMove)
		})
	})
}
