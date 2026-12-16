package shell

import (
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ui/ds"
)

type themeSyncKey struct {
	mode     domain.ThemeMode
	resolved *domain.ResolvedTheme
	sysDark  bool
}

type compiledThemePair struct {
	resolved *domain.ResolvedTheme
	light    *ds.ResolvedSkin
	dark     *ds.ResolvedSkin

	hasPrefs  bool
	prefs     ui.Preferences
	lightPref *ui.Theme
	darkPref  *ui.Theme
}

func (p *compiledThemePair) forResolved(resolved *domain.ResolvedTheme) {
	if p.light != nil && p.dark != nil && p.resolved == resolved {
		return
	}
	p.resolved = resolved
	p.light = ds.Compile(resolved, false)
	p.dark = ds.Compile(resolved, true)
	p.hasPrefs = false
	p.lightPref = nil
	p.darkPref = nil
}

func (p *compiledThemePair) skin(resolved *domain.ResolvedTheme, dark bool) *ds.ResolvedSkin {
	p.forResolved(resolved)
	if dark {
		return p.dark
	}
	return p.light
}

func (p *compiledThemePair) uiThemes(resolved *domain.ResolvedTheme, prefs ui.Preferences) (light, dark *ui.Theme) {
	p.forResolved(resolved)
	if !p.hasPrefs || p.prefs != prefs {
		p.prefs = prefs
		p.hasPrefs = true
		p.lightPref = p.light.Theme.WithPreferences(prefs)
		p.darkPref = p.dark.Theme.WithPreferences(prefs)
	}
	return p.lightPref, p.darkPref
}

func newSkinPairAndSignal(store *app.Store) (*compiledThemePair, *ui.Signal[*ds.ResolvedSkin]) {
	pair := &compiledThemePair{}
	mode := store.ThemeMode.Peek()
	resolved := store.ResolvedTheme.Peek()
	dark := resolveInitialDark(ui.Current(), mode)
	return pair, ui.NewSignal(pair.skin(resolved, dark))
}

func resolveInitialDark(c *ui.Context, mode domain.ThemeMode) bool {
	switch mode {
	case domain.ThemeModeDark:
		return true
	case domain.ThemeModeLight:
		return false
	default:
		if c == nil {
			return false
		}
		return ui.Untrack(func() bool {
			if t := c.Theme(); t != nil {
				return t.Dark
			}
			return false
		})
	}
}

// bindThemeSync subscribes to Store.ThemeMode, Store.ResolvedTheme, and the window's
// system dark appearance / accessibility preferences so theme and light/dark switches
// take effect immediately without restarting the application.
func bindThemeSync(store *app.Store, pair *compiledThemePair, skinSignal *ui.Signal[*ds.ResolvedSkin]) {
	c := ui.Current()

	ui.Watch(func() themeSyncKey {
		mode := store.ThemeMode.Get()
		resolved := store.ResolvedTheme.Get()
		sysDark := false
		if c != nil {
			if t := c.Theme(); t != nil && mode == domain.ThemeModeSystem {
				sysDark = t.Dark
			}
		}
		return themeSyncKey{
			mode:     mode,
			resolved: resolved,
			sysDark:  sysDark,
		}
	}, func(cur, _ themeSyncKey) {
		dark := cur.mode == domain.ThemeModeDark ||
			(cur.mode == domain.ThemeModeSystem && cur.sysDark)
		nextSkin := pair.skin(cur.resolved, dark)
		if skinSignal.Peek() != nextSkin {
			skinSignal.Set(nextSkin)
		}
	})

	if c != nil {
		ui.Effect(func() {
			sk := skinSignal.Get()
			mode := store.ThemeMode.Get()
			resolved := store.ResolvedTheme.Get()
			prefs := c.Preferences()

			lightTheme, darkTheme := pair.uiThemes(resolved, prefs)
			if mode == domain.ThemeModeSystem {
				c.SetThemes(lightTheme, darkTheme)
				return
			}
			if mode == domain.ThemeModeDark || (sk != nil && sk.Dark) {
				c.SetTheme(darkTheme)
			} else {
				c.SetTheme(lightTheme)
			}
		})
	}
}
