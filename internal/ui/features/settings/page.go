package settings

import (
	"context"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type settingsState struct {
	addOpen        *ui.Signal[bool]
	addSourceTab   *ui.Signal[int] // 0=GitHub, 1=Local
	addInput       *ui.Signal[string]
	addFetching    *ui.Signal[bool]
	addInstalling  *ui.Signal[bool]
	addError       *ui.Signal[string]
	addCandidates  *ui.Signal[[]app.AgentCandidate]
	addSelectedIDs *ui.Signal[map[string]bool]

	sourceModalOpen *ui.Signal[bool]
	sourceAgent     *ui.Signal[*app.AgentListItem]

	removeOpen    *ui.Signal[bool]
	removeAgentID *ui.Signal[string]
	removeName    *ui.Signal[string]

	moveOpen    *ui.Signal[bool]
	moveTarget  *ui.Signal[string]
	moveHasData *ui.Signal[bool]

	mu           sync.Mutex
	fetchSession *app.AgentFetchSession

	sources *sourceUIState
	sync    *syncUIState
}

func newSettingsState(store *app.Store) *settingsState {
	return &settingsState{
		addOpen: ui.NewSignal(false), addSourceTab: ui.NewSignal(0), addInput: ui.NewSignal(""),
		addFetching: ui.NewSignal(false), addInstalling: ui.NewSignal(false), addError: ui.NewSignal(""),
		addCandidates:   ui.NewSignalFunc[[]app.AgentCandidate](nil, nil),
		addSelectedIDs:  ui.NewSignalFunc[map[string]bool](nil, nil),
		sourceModalOpen: ui.NewSignal(false), sourceAgent: ui.NewSignal[*app.AgentListItem](nil),
		removeOpen: ui.NewSignal(false), removeAgentID: ui.NewSignal(""), removeName: ui.NewSignal(""),
		moveOpen: ui.NewSignal(false), moveTarget: ui.NewSignal(""), moveHasData: ui.NewSignal(false),
		sources: newSourceUIState(), sync: newSyncUIState(store),
	}
}

func (st *settingsState) setFetchSession(sess *app.AgentFetchSession) {
	st.mu.Lock()
	prev := st.fetchSession
	st.fetchSession = sess
	st.mu.Unlock()
	if prev != nil && prev != sess {
		_ = prev.Close()
	}
}

func (st *settingsState) getFetchSession() *app.AgentFetchSession {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.fetchSession
}

func (st *settingsState) close() {
	st.setFetchSession(nil)
	if st.sync != nil {
		st.sync.stopPoll()
	}
}

// Page renders Settings in order:
// Preferences -> Appearance -> Data -> Sync -> Sources -> Agents -> About.
func Page(store *app.Store) ui.Element {
	store.BindCurrentUI()
	ctx, cancel := context.WithCancel(context.Background())
	st := newSettingsState(store)
	ui.OnCleanup(func() {
		cancel()
		st.close()
	})

	return ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
		ui.DynamicOn(store.LocaleVersion.Get, func(_ int) {
			// Top 20px window drag strip matching settings_page.rs.
			ui.Box().BaseStyle(s.Width(s.Fill), s.Height(20), s.NoShrink(true)).DragWindow()

			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Padding(0, 20, 60, 20),
				).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.MaxWidth(768)).Children(func() {
						renderPreferencesSection(store)
						renderAppearanceSection(store)
						renderDataSection(store, st)
						renderSyncSection(store, st)
						renderSourcesSection(store, st)
						renderAgentsSection(store, st)
						renderAboutSection(store)
					})
				})
			})

			renderAddAgentDialog(ctx, store, st)
			renderAgentSourceDialog(store, st)
			renderRemoveAgentDialog(store, st)
			renderMoveDataDialog(store, st)
			renderAddSourceDialog(store, st)
			renderRemoveSourceDialog(store, st)
			renderSyncConnectDialog(ctx, store, st)
			renderSyncConflictDialog(store, st)
			renderAddSyncPluginDialog(store, st)
			renderRemoveSyncPluginDialog(store, st)
		})
	})
}

func renderSectionTitle(title string, first bool, trailing ...func()) {
	mt := float32(32)
	if first {
		mt = 0
	}
	ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Width(s.Fill),
		s.Margin(mt, 0, 8, 2),
	).Children(func() {
		kit.Text(title).Style(s.Grow(1), s.FontWeight(s.Semibold))
		if len(trailing) > 0 && trailing[0] != nil {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(trailing[0])
		}
	})
}

func renderPreferencesSection(store *app.Store) {
	renderSectionTitle(i18n.T("settings.preferences"), true)
	langOptions := []string{string(domain.LanguageSystem), string(domain.LanguageZhCN), string(domain.LanguageEn)}
	langSig := ui.NewSignal(string(store.Language.Peek()))
	ui.Watch(func() string { return string(store.Language.Get()) }, func(v, _ string) {
		if langSig.Peek() != v {
			langSig.Set(v)
		}
	})
	ui.Watch(langSig.Get, func(v, _ string) {
		if string(store.Language.Peek()) == v {
			return
		}
		if err := store.SetLanguage(domain.Language(v)); err != nil {
			kit.NotifyError(i18n.T("errors.generic"), err.Error())
		}
	})
	installModeSig := ui.NewSignal(installModeToIndex(store.Settings.DefaultInstallMode.Peek()))
	ui.Watch(func() int { return installModeToIndex(store.Settings.DefaultInstallMode.Get()) }, func(idx, _ int) {
		if installModeSig.Peek() != idx {
			installModeSig.Set(idx)
		}
	})
	ui.Watch(installModeSig.Get, func(idx, _ int) {
		want := domain.InstallModeSymlink
		if idx == 1 {
			want = domain.InstallModeCopy
		}
		if store.Settings.DefaultInstallMode.Peek() == want {
			return
		}
		if err := store.Settings.SetDefaultInstallMode(want); err != nil {
			installModeSig.Set(installModeToIndex(store.Settings.DefaultInstallMode.Peek()))
			kit.NotifyError(i18n.T("errors.generic"), err.Error())
		}
	})

	kit.FlushCard(func() {
		kit.SettingRow(i18n.T("settings.language"), i18n.T("settings.language_hint"), func() {
			ui.Box().Style(s.Width(180)).Children(func() {
				kit.SelectNamed(langSig, langOptions, func(val string) string {
					switch domain.Language(val) {
					case domain.LanguageZhCN:
						return i18n.T("settings.simplified_chinese")
					case domain.LanguageEn:
						return i18n.T("settings.english")
					default:
						return i18n.T("settings.system")
					}
				}, kit.WithSelectLabel(i18n.T("settings.language")))
			})
		})

		kit.Divider()

		kit.SettingRow(i18n.T("settings.default_install_mode"), i18n.T("settings.default_install_mode_hint"), func() {
			ui.Box().Style(s.Width(180)).Children(func() {
				kit.SegmentedFill(installModeSig, i18n.T("install.mode_symlink"), i18n.T("install.mode_copy"))
			})
		})
		kit.Divider()
		renderNetworkProxy(store)

	})
}

func installModeToIndex(m domain.InstallMode) int {
	if domain.NormalizeInstallMode(m) == domain.InstallModeCopy {
		return 1
	}
	return 0
}

func renderAppearanceSection(store *app.Store) {
	renderSectionTitle(i18n.T("settings.appearance"), false)

	styleOpen := ui.NewSignal(false)
	modeSig := ui.NewSignal(themeModeToIndex(store.ThemeMode.Peek()))
	ui.Watch(func() int { return themeModeToIndex(store.ThemeMode.Get()) }, func(idx, _ int) {
		if modeSig.Peek() != idx {
			modeSig.Set(idx)
		}
	})
	ui.Watch(modeSig.Get, func(idx, _ int) {
		want := indexToThemeMode(idx)
		if store.ThemeMode.Peek() == want {
			return
		}
		if err := store.Settings.SelectThemeMode(want); err != nil {
			kit.NotifyError(i18n.T("errors.generic"), err.Error())
		}
	})

	kit.FlushCard(func() {
		// Row 1: Style dropdown (+ Open Themes Folder inside popover)
		kit.SettingRow(i18n.T("settings.style"), i18n.T("settings.style_hint"), func() {
			ui.DynamicOn(func() string { return store.ThemeStyle.Get() }, func(activeID string) {
				label := themeDisplayName(store, activeID)
				trigger := kit.SelectTriggerButton(label, func() {
					styleOpen.Set(!styleOpen.Peek())
				}).Style(s.Width(180))
				kit.MenuPopover(trigger, styleOpen, func() {
					themes := store.Themes.Get()
					ui.Column().Style(s.Width(192), s.Gap(2)).Children(func() {
						for _, th := range themes {
							id := th.ID
							name := themeDisplayName(store, id)
							kit.MenuItem(name, id == activeID, func() {
								styleOpen.Set(false)
								if err := store.Settings.SelectThemeStyle(id); err != nil {
									kit.NotifyError(i18n.T("errors.generic"), err.Error())
								}
							})
						}
						kit.MenuSeparator()
						kit.MenuAction(i18n.T("settings.style_open_folder"), ds.IconFolder, false, func() {
							styleOpen.Set(false)
							if _, err := store.Settings.OpenThemesDir(); err != nil {
								kit.NotifyError(i18n.T("errors.generic"), err.Error())
							}
						})
					})
				}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})
			})
		})

		kit.Divider()

		// Row 2: Color mode (System | Light | Dark)
		kit.SettingRow(i18n.T("settings.theme"), i18n.T("settings.appearance_hint"), func() {
			kit.Segmented(modeSig, i18n.T("settings.system"), i18n.T("settings.light"), i18n.T("settings.dark"))
		})
	})
}

func renderDataSection(store *app.Store, st *settingsState) {
	renderSectionTitle(i18n.T("settings.data"), false)
	kit.FlushCard(func() {
		kit.SettingRow(i18n.T("settings.data_location"), i18n.T("settings.data_location_hint"), func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(320), s.Justify(s.End)).Children(func() {
				kit.MonoSecondary(func() string {
					return abbreviateHome(store.Settings.DataDir.Get(), store.HomeDir())
				}).Style(s.SingleLine(true), s.MinWidth(0), s.Grow(1)).Selectable()
				kit.IconButton(ds.IconFolder, i18n.T("common.choose"), func() {
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
						Title:     i18n.T("settings.data_location"),
						Directory: true,
					})
					if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
						return
					}
					dir := paths[0]
					folder, err := store.Settings.InspectDataDir(dir)
					if err != nil {
						kit.NotifyError(i18n.T("errors.generic"), err.Error())
						return
					}
					st.moveTarget.Set(dir)
					st.moveHasData.Set(string(folder) == "existing")
					st.moveOpen.Set(true)
				}, kit.WithVariant(kit.ButtonSecondary), kit.WithSize(kit.SizeMD))
			})
		})
	})
}

func renderAboutSection(store *app.Store) {
	renderSectionTitle(i18n.T("settings.about"), false)
	kit.FlushCard(func() {
		ver := strings.TrimSpace(store.Settings.CurrentVersion.Peek())
		if ver == "" {
			ver = "2.0.0"
		}
		kit.SettingRow("Kitter", i18n.T("settings.version", map[string]any{"version": ver}), func() {
			kit.GhostButton(i18n.T("settings.changelog"), func() {
				url := "https://kitter.shens.dev/changelog/"
				if i18n.LocaleFor(i18n.CurrentLanguage()) == "zh-CN" {
					url = "https://kitter.shens.dev/zh/changelog/"
				}
				_ = store.OpenPath(url)
			})
			ui.DynamicOn(store.Settings.UpdateStatus.Get, func(status app.AppUpdateStatus) {
				switch status {
				case app.UpdateStatusChecking:
					kit.Button(i18n.T("settings.update_checking"), nil, kit.WithDisabled(true))
				case app.UpdateStatusDownloading:
					ui.DynamicOn(store.Settings.UpdateProgress.Get, func(pct int) {
						kit.Button(i18n.T("settings.update_downloading", map[string]any{"percent": pct}), nil, kit.WithDisabled(true))
					})
				case app.UpdateStatusInstalling:
					kit.Button(i18n.T("settings.update_installing"), nil, kit.WithDisabled(true))
				case app.UpdateStatusReadyToRestart:
					kit.PrimaryButton(i18n.T("settings.update_restart"), func() {
						store.Settings.RelaunchApp()
					})
				case app.UpdateStatusUpToDate:
					kit.MutedText(i18n.T("settings.update_latest"))
				case app.UpdateStatusAvailable:
					rel := store.Settings.LatestRelease.Peek()
					tag := ""
					if rel != nil {
						tag = rel.TagName
					}
					kit.PrimaryButton(i18n.T("settings.update_install", map[string]any{"version": tag}), func() {
						if store.Settings.CanInstallAppUpdate() {
							go func() {
								if err := <-store.Settings.InstallAppUpdate(); err != nil {
									store.Post(func() { kit.NotifyError(i18n.T("errors.app_update_download_failed"), "") })
								}
							}()
							return
						}
						if rel != nil && rel.HTMLURL != "" {
							_ = store.OpenPath(rel.HTMLURL)
						}
					})
				default:
					kit.Button(i18n.T("settings.update_check"), func() {
						go func() {
							if err := <-store.Settings.CheckAppUpdate(); err != nil {
								store.Post(func() { kit.NotifyError(i18n.T("errors.app_update_check_failed"), "") })
							}
						}()
					})
				}
			})
		})
	})
}

func renderMoveDataDialog(store *app.Store, st *settingsState) {
	ui.DynamicOn(st.moveOpen.Get, func(open bool) {
		if !open {
			return
		}
		hasData := st.moveHasData.Peek()
		target := st.moveTarget.Peek()
		title := i18n.T("settings.data_move_title")
		confirmLabel := i18n.T("settings.data_move")
		if hasData {
			title = i18n.T("settings.data_use_title")
			confirmLabel = i18n.T("settings.data_use")
		}
		kit.DialogSized(st.moveOpen, 420, title, func() {
			kit.InsetBox(func() {
				kit.MonoSecondary(abbreviateHome(target, store.HomeDir()))
			})
			if hasData {
				kit.MutedText(i18n.T("settings.data_use_hint"))
			}
		}, func() {
			kit.GhostButton(i18n.T("common.cancel"), func() { st.moveOpen.Set(false) })
			kit.PrimaryButton(confirmLabel, func() {
				go func() {
					err := <-store.Settings.MoveDataDir(target)
					store.Post(func() {
						if err != nil {
							kit.NotifyError(i18n.T("errors.generic"), err.Error())
							return
						}
						st.moveOpen.Set(false)
					})
				}()
			}, kit.WithDisabledFunc(store.Settings.MovingDataDir.Get))
		})
	})
}

func themeDisplayName(store *app.Store, id string) string {
	switch id {
	case "", "standard":
		return i18n.T("settings.style_standard")
	case "solid_glass":
		return i18n.T("settings.style_solid_glass")
	}
	for _, th := range store.Themes.Peek() {
		if th.ID == id && th.Name != "" {
			return th.Name
		}
	}
	return id
}

func themeModeToIndex(m domain.ThemeMode) int {
	switch m {
	case domain.ThemeModeLight:
		return 1
	case domain.ThemeModeDark:
		return 2
	default:
		return 0
	}
}

func indexToThemeMode(idx int) domain.ThemeMode {
	switch idx {
	case 1:
		return domain.ThemeModeLight
	case 2:
		return domain.ThemeModeDark
	default:
		return domain.ThemeModeSystem
	}
}

func abbreviateHome(p, home string) string {
	p = filepath.Clean(p)
	if home != "" && strings.HasPrefix(p, home) {
		rest := strings.TrimPrefix(p, home)
		if rest == "" {
			return "~"
		}
		if strings.HasPrefix(rest, string(filepath.Separator)) {
			return "~" + rest
		}
	}
	return p
}
