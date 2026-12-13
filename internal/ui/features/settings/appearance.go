package settings

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func renderAppearanceSection(ctx context.Context, store *app.Store) {
	langOptions := []string{
		string(domain.LanguageSystem),
		string(domain.LanguageZhCN),
		string(domain.LanguageEn),
	}
	langSel := ui.NewSignal(string(store.Language.Peek()))
	modeIdx := ui.NewSignal(themeModeToIndex(store.ThemeMode.Peek()))
	styleSel := ui.NewSignal(store.ThemeStyle.Peek())

	ui.Watch(store.Language.Get, func(v, _ domain.Language) {
		if langSel.Peek() != string(v) {
			langSel.Set(string(v))
		}
	})
	ui.Watch(langSel.Get, func(v, prev string) {
		if prev == "" || v == "" || domain.Language(v) == store.Language.Peek() {
			return
		}
		target := domain.Language(v)
		c := ui.Current()
		go func() {
			if ctx.Err() != nil {
				return
			}
			if err := store.SetLanguage(target); err != nil {
				store.Notify(app.ToastError, err.Error(), "")
				postUI(store, c, func() {
					langSel.Set(string(store.Language.Peek()))
				})
			}
		}()
	})

	ui.Watch(store.ThemeMode.Get, func(v, _ domain.ThemeMode) {
		idx := themeModeToIndex(v)
		if modeIdx.Peek() != idx {
			modeIdx.Set(idx)
		}
	})
	ui.Watch(modeIdx.Get, func(idx, _ int) {
		target := indexToThemeMode(idx)
		if target == store.ThemeMode.Peek() {
			return
		}
		c := ui.Current()
		go func() {
			if ctx.Err() != nil {
				return
			}
			if err := store.Settings.SelectThemeMode(target); err != nil {
				store.Notify(app.ToastError, err.Error(), "")
				postUI(store, c, func() {
					modeIdx.Set(themeModeToIndex(store.ThemeMode.Peek()))
				})
			}
		}()
	})

	ui.Watch(store.ThemeStyle.Get, func(v, _ string) {
		if styleSel.Peek() != v {
			styleSel.Set(v)
		}
	})
	ui.Watch(styleSel.Get, func(v, prev string) {
		if prev == "" || v == "" || v == store.ThemeStyle.Peek() {
			return
		}
		target := v
		c := ui.Current()
		go func() {
			if ctx.Err() != nil {
				return
			}
			if err := store.Settings.SelectThemeStyle(target); err != nil {
				store.Notify(app.ToastError, err.Error(), "")
				postUI(store, c, func() {
					styleSel.Set(store.ThemeStyle.Peek())
				})
			}
		}()
	})

	reloadThemes := func() {
		go func() {
			if ctx.Err() != nil {
				return
			}
			if err := store.Settings.ReloadThemes(); err != nil {
				store.Notify(app.ToastError, err.Error(), "")
			}
		}()
	}

	openThemesDir := func() {
		go func() {
			if ctx.Err() != nil {
				return
			}
			if _, err := store.Settings.OpenThemesDir(); err != nil {
				store.Notify(app.ToastError, err.Error(), "")
			}
		}()
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		settingsSectionHeader(i18n.T("settings.appearance"))

		kit.FlushCard(func() {
			kit.FlushCardRow(func() {
				settingsRowLabel(i18n.T("settings.language"), i18n.T("settings.language_hint"))
			}, func() {
				kit.SelectNamed(langSel, langOptions, languageLabel,
					kit.WithSelectLabel(i18n.T("settings.language")),
				).Style(s.MinWidth(160))
			}).Style(s.Padding(12, 16), s.MinHeight(52))

			kit.Divider()

			kit.FlushCardRow(func() {
				settingsRowLabel(i18n.T("settings.theme"), i18n.T("settings.appearance_hint"))
			}, func() {
				kit.Segmented(modeIdx,
					i18n.T("settings.system"),
					i18n.T("settings.light"),
					i18n.T("settings.dark"),
				)
			}).Style(s.Padding(12, 16), s.MinHeight(52))

			kit.Divider()

			kit.FlushCardRow(func() {
				settingsRowLabel(i18n.T("settings.style"), i18n.T("settings.style_hint"))
			}, func() {
				ui.Dynamic(func() {
					entries := store.Themes.Get()
					ids := make([]string, 0, len(entries))
					names := make(map[string]string, len(entries))
					for _, e := range entries {
						ids = append(ids, e.ID)
						if e.Name != "" {
							names[e.ID] = e.Name
						}
					}
					if len(ids) == 0 {
						if cur := store.ThemeStyle.Peek(); cur != "" {
							ids = append(ids, cur)
						}
					}
					themeName := func(id string) string {
						if name, ok := names[id]; ok {
							return name
						}
						return id
					}
					kit.SelectNamed(styleSel, ids, themeName,
						kit.WithSelectLabel(i18n.T("settings.style")),
					).Style(s.MinWidth(160))
				})
				kit.IconButton(ds.IconRotateCW, i18n.T("agent_manage.reload"), reloadThemes,
					kit.WithVariant(kit.ButtonSecondary),
					kit.WithSize(kit.SizeSM),
				)
				kit.IconButton(ds.IconFolder, i18n.T("settings.style_open_folder"), openThemesDir,
					kit.WithVariant(kit.ButtonSecondary),
					kit.WithSize(kit.SizeSM),
				)
			}).Style(s.Padding(12, 16), s.MinHeight(52))

			kit.Divider()

			renderThemePreview(store)
		})
	})
}

func renderThemePreview(store *app.Store) {
	ui.Dynamic(func() {
		resolved := store.ResolvedTheme.Get()
		if resolved == nil {
			resolved = ds.DefaultTheme()
		}
		mode := store.ThemeMode.Get()
		activeDark := false
		if sk := kit.ActiveSkin().Get(); sk != nil {
			activeDark = sk.Dark
		}
		switch mode {
		case domain.ThemeModeLight:
			activeDark = false
		case domain.ThemeModeDark:
			activeDark = true
		}

		themeTitle := resolved.Name
		if themeTitle == "" {
			themeTitle = resolved.ID
		}

		ui.Row().Style(
			s.Width(s.Fill),
			s.Gap(12),
			s.Padding(12, 16),
		).Children(func() {
			renderSingleThemePreview(resolved, themeTitle, false, !activeDark)
			renderSingleThemePreview(resolved, themeTitle, true, activeDark)
		})
	})
}

func renderSingleThemePreview(resolved *domain.ResolvedTheme, themeTitle string, dark bool, active bool) {
	compiled := ds.Compile(resolved, dark)
	modeLabel := i18n.T("settings.light")
	if dark {
		modeLabel = i18n.T("settings.dark")
	}
	dotTone := kit.ToneNeutral
	if active {
		dotTone = kit.ToneAccent
	}

	kit.ThemedSkin(compiled, func() {
		kit.Pane(func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(10, 12),
				s.Gap(8),
			).Children(func() {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Gap(6),
				).Children(func() {
					kit.StatusDot(dotTone, 7)
					kit.Text(modeLabel).Style(
						s.FontWeight(s.Medium),
						s.Grow(1),
						s.SingleLine(true),
					)
					kit.Caption(themeTitle).Style(s.SingleLine(true))
				})

				ui.Row().Style(
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Gap(6),
					s.Wrap(true),
				).Children(func() {
					kit.PrimaryButton(i18n.T("common.install"), nil, kit.WithSize(kit.SizeSM))
					kit.Button(i18n.T("common.cancel"), nil, kit.WithSize(kit.SizeSM))
					kit.Pill(i18n.T("common.installed"))
				})
			})
		}).Style(s.Width(s.Fill))
	}).Style(s.Grow(1), s.Basis(0))
}

func languageLabel(raw string) string {
	switch domain.Language(raw) {
	case domain.LanguageZhCN:
		return i18n.T("settings.simplified_chinese")
	case domain.LanguageEn:
		return i18n.T("settings.english")
	default:
		return i18n.T("settings.system")
	}
}

func themeModeToIndex(mode domain.ThemeMode) int {
	switch mode {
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
