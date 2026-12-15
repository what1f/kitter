package kit

import (
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/ui/ds"
)

var (
	skinRegistryMu sync.RWMutex
	ctxRootSkins   = map[*ui.Context]*ui.Signal[*ds.ResolvedSkin]{}
	themedSkins    = map[*ui.Theme]*ui.Signal[*ds.ResolvedSkin]{}

	// skinStack is only mutated on MyGO's single UI thread during synchronous view construction.
	skinStack []*ui.Signal[*ds.ResolvedSkin]

	fallbackSkinOnce sync.Once
	fallbackSkinSig  *ui.Signal[*ds.ResolvedSkin]
)

func defaultSkinSignal() *ui.Signal[*ds.ResolvedSkin] {
	fallbackSkinOnce.Do(func() {
		fallbackSkinSig = ui.NewSignal(ds.DefaultLightSkin())
	})
	return fallbackSkinSig
}

// ProvideSkin binds a reactive root *ds.ResolvedSkin signal to the current window context,
// synchronizes MyGO's native *ui.Theme (and system accessibility preferences) on every
// change, and renders fn inside a window-surface root container.
func ProvideSkin(skin *ui.Signal[*ds.ResolvedSkin], fn func()) ui.Element {
	if skin == nil {
		skin = defaultSkinSignal()
	}

	if c := ui.Current(); c != nil {
		skinRegistryMu.Lock()
		ctxRootSkins[c] = skin
		skinRegistryMu.Unlock()

		ui.OnCleanup(func() {
			skinRegistryMu.Lock()
			if ctxRootSkins[c] == skin {
				delete(ctxRootSkins, c)
			}
			skinRegistryMu.Unlock()
		})

		ui.Effect(func() {
			sk := resolveSkin(skin.Get())
			prefs := c.Preferences()
			if sk.Theme != nil {
				c.SetTheme(sk.Theme.WithPreferences(prefs))
			}
			c.SetTooltipStyle(s.Of(
				s.Radius(sk.Shape.RadiusSM),
				s.Padding(4, 8),
				s.FontSize(sk.Text.SM),
				s.Background(sk.Colors.Primary),
				s.TextColor(sk.Colors.OnPrimary),
			))
		})
	}

	root := ui.Box().BaseStyle(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.TextColor(s.Palette.Text),
	).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(
				s.Font(sk.Font.UI),
				s.FontSize(sk.Text.Base),
			)
		}),
	)
	ds.ApplySurface(root, skin, ds.MaterialWindow)

	withSkinScope(skin, func() {
		root.Children(fn)
	})
	return root
}

// ThemedSkin renders a localized subtree preview under a fixed *ds.ResolvedSkin,
// compatible with MyGO's ui.Themed so native focus rings, scrollbars, popovers,
// and s.Palette colors all resolve inside the preview theme.
func ThemedSkin(skin *ds.ResolvedSkin, fn func()) ui.Element {
	return ThemedSkinSignal(ui.NewSignal(resolveSkin(skin)), fn)
}

// ThemedSkinSignal renders a localized subtree preview driven by a reactive skin signal.
func ThemedSkinSignal(skin *ui.Signal[*ds.ResolvedSkin], fn func()) ui.Element {
	if skin == nil {
		skin = ActiveSkin()
	}

	var registeredTheme *ui.Theme
	syncRegistration := func(t *ui.Theme) {
		if t == registeredTheme {
			return
		}
		skinRegistryMu.Lock()
		if registeredTheme != nil {
			delete(themedSkins, registeredTheme)
		}
		if t != nil {
			themedSkins[t] = skin
		}
		registeredTheme = t
		skinRegistryMu.Unlock()
	}

	syncRegistration(resolveSkin(skin.Peek()).Theme)
	ui.OnCleanup(func() {
		syncRegistration(nil)
	})

	el := ui.Themed(func() *ui.Theme {
		t := resolveSkin(skin.Get()).Theme
		syncRegistration(t)
		return t
	}).Style(
		s.TextColor(s.Palette.Text),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.Font(sk.Font.UI), s.FontSize(sk.Text.Base))
		}),
	)

	withSkinScope(skin, func() {
		el.Children(fn)
	})
	return el
}

// ActiveSkin returns the *ui.Signal[*ds.ResolvedSkin] active for the current view scope,
// respecting nested ThemedSkin previews, window-root ProvideSkin, and lazy Show/For branches.
func ActiveSkin() *ui.Signal[*ds.ResolvedSkin] {
	if n := len(skinStack); n > 0 {
		return skinStack[n-1]
	}
	if c := ui.Current(); c != nil {
		t := ui.Untrack(c.Theme)
		skinRegistryMu.RLock()
		if local, ok := themedSkins[t]; ok && local != nil {
			skinRegistryMu.RUnlock()
			return local
		}
		if root, ok := ctxRootSkins[c]; ok && root != nil {
			skinRegistryMu.RUnlock()
			return root
		}
		skinRegistryMu.RUnlock()
	}
	return defaultSkinSignal()
}

func withSkinScope(skin *ui.Signal[*ds.ResolvedSkin], fn func()) {
	skinStack = append(skinStack, skin)
	defer func() {
		skinStack = skinStack[:len(skinStack)-1]
	}()
	if fn != nil {
		fn()
	}
}

func resolveSkin(sk *ds.ResolvedSkin) *ds.ResolvedSkin {
	if sk != nil {
		return sk
	}
	return ds.DefaultLightSkin()
}

// Text renders body text in the active skin's primary text color and base font size.
func Text[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).BaseStyle(
		s.TextColor(s.Palette.Text),
	).Style(
		s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.Base }),
	)
}

// Title renders a page title in the active skin's title size and semibold weight.
func Title[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).BaseStyle(
		s.TextColor(s.Palette.Text),
		s.FontWeight(s.Semibold),
	).Style(
		s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.Title }),
	)
}

// Heading renders a section or pane heading in the active skin's LG size and semibold weight.
func Heading[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).BaseStyle(
		s.TextColor(s.Palette.Text),
		s.FontWeight(s.Semibold),
	).Style(
		s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.LG }),
	)
}

// Subheading renders a medium emphasized label.
func Subheading[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).BaseStyle(
		s.TextColor(s.Palette.Text),
		s.FontWeight(s.Medium),
	).Style(
		s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.MD }),
	)
}

// SecondaryText renders subdued secondary copy.
func SecondaryText[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.TextColor(sk.Colors.Secondary), s.FontSize(sk.Text.Base))
		}),
	)
}

// MutedText renders muted helper or metadata copy.
func MutedText[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).BaseStyle(
		s.TextColor(s.Palette.TextMuted),
	).Style(
		s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.SM }),
	)
}

// Caption renders compact XS caption text.
func Caption[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).BaseStyle(
		s.TextColor(s.Palette.TextMuted),
	).Style(
		s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.XS }),
	)
}

// MonoText renders paths, skill IDs, or code snippets in the active monospace font.
func MonoText[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).BaseStyle(
		s.TextColor(s.Palette.Text),
	).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.Font(sk.Font.Mono), s.FontSize(sk.Text.Base))
		}),
	)
}

// MonoTitle renders a 20px semibold monospace detail header title matching original Kitter.
func MonoTitle[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).BaseStyle(
		s.TextColor(s.Palette.Text),
		s.FontWeight(s.Semibold),
		s.LineHeight(1.2),
	).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.Font(sk.Font.Mono), s.FontSize(sk.Text.Title))
		}),
	)
}

// MonoLabel renders a 13px regular monospace identifier (skill/group/project/preset row titles),
// matching GPUI's rendered weight with Regular + Bold bundled JetBrains Mono.
func MonoLabel[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).BaseStyle(
		s.TextColor(s.Palette.Text),
		s.FontWeight(s.Regular),
	).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.Font(sk.Font.Mono), s.FontSize(sk.Text.Base))
		}),
	)
}

// MonoMuted renders a 12px muted monospace path, version, or source subtitle.
func MonoMuted[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.Font(sk.Font.Mono), s.FontSize(sk.Text.SM), s.TextColor(sk.Colors.Muted))
		}),
	)
}

// MonoSecondary renders a 12px secondary monospace path (file bars, data location).
func MonoSecondary[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.Font(sk.Font.Mono), s.FontSize(sk.Text.SM), s.TextColor(sk.Colors.Secondary))
		}),
	)
}

// SkillCount renders a 11px medium UI-font count badge matching original Kitter's skill_count().
func SkillCount[V ui.StringValue](v V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(v).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.FontSize(sk.Text.XS), s.FontWeight(s.Medium), s.TextColor(sk.Colors.Muted))
		}),
	)
}
