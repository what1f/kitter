package ds

import (
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/domain"
)

var (
	defaultLightOnce sync.Once
	defaultLightSkin *ResolvedSkin

	defaultDarkOnce sync.Once
	defaultDarkSkin *ResolvedSkin
)

// DefaultLightSkin returns the built-in default light skin compiled purely from DefaultTheme().
func DefaultLightSkin() *ResolvedSkin {
	defaultLightOnce.Do(func() {
		defaultLightSkin = Compile(DefaultTheme(), false)
	})
	return defaultLightSkin
}

// DefaultDarkSkin returns the built-in default dark skin compiled purely from DefaultTheme().
func DefaultDarkSkin() *ResolvedSkin {
	defaultDarkOnce.Do(func() {
		defaultDarkSkin = Compile(DefaultTheme(), true)
	})
	return defaultDarkSkin
}

// Compile transforms a resolved theme into both a standard *ui.Theme (for MyGO native
// focus rings, scrollbars, and preferences) and a *ResolvedSkin (for kit surfaces,
// cached textures/frames, and icon overrides). It never branches on theme IDs.
func Compile(t *domain.ResolvedTheme, dark bool) *ResolvedSkin {
	EnsureBundledFonts()
	if t == nil {
		t = DefaultTheme()
	}

	registerThemeFonts(t.FontFiles)

	mode := t.Light
	if dark {
		mode = t.Dark
	}

	colors := compilePalette(mode.Colors, dark)
	shape := compileShape(t.Shape)
	text := compileText(t.Text)
	size := compileSize(t.Size)
	font := compileFont(t.Font)

	materials := make(map[MaterialKind]ResolvedMaterial, len(domain.AllMaterialKinds()))
	for _, kind := range domain.AllMaterialKinds() {
		if spec, ok := mode.Materials[kind]; ok {
			materials[kind] = compileMaterial(spec)
		}
	}

	icons := compileIconOverrides(t.Icons)
	uiTheme := buildUITheme(colors, shape, text, size, font, dark)

	return &ResolvedSkin{
		ID:        t.ID,
		Name:      t.Name,
		Dark:      dark,
		Theme:     uiTheme,
		Colors:    colors,
		Shape:     shape,
		Text:      text,
		Size:      size,
		Font:      font,
		Materials: materials,
		Icons:     icons,
	}
}

func compilePalette(raw map[string]string, dark bool) PaletteColors {
	def := defaultLightHex()
	if dark {
		def = defaultDarkHex()
	}
	get := func(key string) s.Color {
		if raw != nil {
			if v, ok := raw[key]; ok {
				if c, err := s.ParseHex(strings.TrimSpace(v)); err == nil {
					return c
				}
			}
		}
		if fb, ok := def[key]; ok {
			if c, err := s.ParseHex(fb); err == nil {
				return c
			}
		}
		return s.Color{}
	}
	getOr := func(key string, fallback s.Color) s.Color {
		if raw != nil {
			if v, ok := raw[key]; ok {
				if c, err := s.ParseHex(strings.TrimSpace(v)); err == nil {
					return c
				}
			}
		}
		return fallback
	}

	base := get("base")
	pane := get("pane")
	surface := get("surface")
	borderStrong := get("border_strong")

	return PaletteColors{
		Window:        get("window"),
		WindowBorder:  get("window_border"),
		Base:          base,
		Sidebar:       get("sidebar"),
		Pane:          pane,
		Surface:       surface,
		Elevated:      get("elevated"),
		Avatar:        get("avatar"),
		Raised:        get("raised"),
		Hover:         get("hover"),
		Selected:      get("selected"),
		Border:        get("border"),
		BorderStrong:  borderStrong,
		Text:          get("text"),
		SidebarText:   getOr("sidebar_text", get("text")),
		Secondary:     get("secondary"),
		Muted:         get("muted"),
		Accent:        get("accent"),
		Focus:         getOr("focus", get("accent")),
		Primary:       get("primary"),
		OnPrimary:     get("on_primary"),
		Success:       get("success"),
		Warning:       get("warning"),
		Danger:        get("danger"),
		OnDanger:      getOr("on_danger", s.RGB(255, 255, 255)),
		DangerSoft:    get("danger_soft"),
		Overlay:       get("overlay"),
		Shadow:        get("shadow"),
		ShadowDeep:    get("shadow_deep"),
		DialogBase:    getOr("dialog_base", base),
		DialogPane:    getOr("dialog_pane", pane),
		DialogSurface: getOr("dialog_surface", surface),
		SwitchTrack:   getOr("switch_track", borderStrong),
		SwitchThumb:   getOr("switch_thumb", s.RGB(255, 255, 255)),
	}
}

func compileShape(in domain.ThemeShapeTokens) ShapeTokens {
	return ShapeTokens{
		RadiusXS:    posOr(in.RadiusXS, 4),
		RadiusSM:    posOr(in.RadiusSM, 6),
		RadiusMD:    posOr(in.RadiusMD, 8),
		RadiusLG:    posOr(in.RadiusLG, 10),
		RadiusXL:    posOr(in.RadiusXL, 12),
		RadiusModal: posOr(in.RadiusXL+4, 16),
		RadiusPill:  999,
		Border:      posOr(in.Border, 1),
		Divider:     1,
	}
}

func compileText(in domain.ThemeTextTokens) TextTokens {
	return TextTokens{
		XS:    posOr(in.XS, 11),
		SM:    posOr(in.SM, 12),
		Base:  posOr(in.Base, 13),
		MD:    posOr(in.MD, 14),
		LG:    posOr(in.LG, 16),
		XL:    posOr(in.XL, 18),
		Title: posOr(in.Title, 20),
	}
}

func compileSize(in domain.ThemeSizeTokens) SizeTokens {
	return SizeTokens{
		ControlSM: posOr(in.ControlSM, 28),
		ControlMD: posOr(in.ControlMD, 32),
		ControlLG: posOr(in.ControlLG, 38),
		RowHeight: posOr(in.RowHeight, 32),
		SidebarW:  posOr(in.SidebarW, 220),
		Spacing:   posOr(in.Spacing, 4),
		IconXS:    12,
		IconSM:    14,
		IconMD:    16,
	}
}

func compileFont(in domain.ThemeFontTokens) FontTokens {
	uiFont := strings.TrimSpace(in.UI)
	if uiFont == ".SystemUIFont" {
		uiFont = ""
	}
	mono := strings.TrimSpace(in.Mono)
	if mono == "" {
		mono = "JetBrains Mono"
	}
	return FontTokens{UI: uiFont, Mono: mono}
}

func compileMaterial(spec domain.MaterialSpec) ResolvedMaterial {
	var out ResolvedMaterial
	if spec.FillColor != "" {
		if c, err := s.ParseHex(strings.TrimSpace(spec.FillColor)); err == nil {
			out.HasFill = true
			out.FillColor = c
		}
	}
	if spec.FillGradient != nil && len(spec.FillGradient.Stops) >= 2 {
		stops := make([]ui.GradientStop, 0, len(spec.FillGradient.Stops))
		for _, st := range spec.FillGradient.Stops {
			if c, err := s.ParseHex(strings.TrimSpace(st.Color)); err == nil {
				stops = append(stops, ui.GradientStop{Color: c, At: st.At})
			}
		}
		if len(stops) >= 2 {
			angle := spec.FillGradient.Angle
			if angle == 0 {
				angle = 180
			}
			out.FillGradient = &ui.LinearGradient{Angle: angle, Stops: stops, Oklab: true}
		}
	}
	if spec.BorderColor != "" {
		if c, err := s.ParseHex(strings.TrimSpace(spec.BorderColor)); err == nil {
			out.HasBorder = true
			out.BorderColor = c
		}
	}
	if len(spec.Shadows) > 0 {
		out.Shadows = make([]s.BoxShadow, 0, len(spec.Shadows))
		for _, sh := range spec.Shadows {
			if c, err := s.ParseHex(strings.TrimSpace(sh.Color)); err == nil {
				out.Shadows = append(out.Shadows, s.BoxShadow{
					X: sh.X, Y: sh.Y, Blur: sh.Blur, Spread: sh.Spread, Color: c, Inset: sh.Inset,
				})
			}
		}
	}
	if spec.Glass != nil && spec.Glass.Enabled {
		styleVal := glass.Regular
		if strings.EqualFold(strings.TrimSpace(spec.Glass.Style), "clear") {
			styleVal = glass.Clear
		}
		var tint s.Color
		if spec.Glass.Tint != "" {
			if c, err := s.ParseHex(strings.TrimSpace(spec.Glass.Tint)); err == nil {
				tint = c
			}
		}
		out.Glass = &ResolvedGlass{
			Enabled:    true,
			Style:      styleVal,
			Clarity:    clamp01(spec.Glass.Clarity),
			Tint:       tint,
			ScrollEdge: strings.ToLower(strings.TrimSpace(spec.Glass.ScrollEdge)),
		}
	}
	if spec.Texture != nil && spec.Texture.FilePath != "" {
		if bmp := loadCachedBitmap(spec.Texture.FilePath, spec.Texture.Pixelated); bmp != nil {
			opacity := spec.Texture.Opacity
			if opacity <= 0 || opacity > 1 {
				opacity = 1
			}
			out.Texture = &ResolvedTexture{
				Bitmap: bmp, FilePath: spec.Texture.FilePath,
				Size: spec.Texture.Size, Opacity: opacity, Pixelated: spec.Texture.Pixelated,
			}
		}
	}
	if spec.Frame != nil && spec.Frame.FilePath != "" {
		if bmp := loadCachedBitmap(spec.Frame.FilePath, spec.Frame.Pixelated); bmp != nil {
			width := spec.Frame.Width
			if width == ([4]float32{}) {
				width = spec.Frame.Slice
			}
			out.Frame = &ResolvedFrame{
				Bitmap: bmp, FilePath: spec.Frame.FilePath,
				Slice: spec.Frame.Slice, Width: width,
				Repeat: spec.Frame.Repeat, Fill: spec.Frame.Fill, Pixelated: spec.Frame.Pixelated,
			}
		}
	}
	return out
}

func buildUITheme(c PaletteColors, sh ShapeTokens, tx TextTokens, sz SizeTokens, fn FontTokens, dark bool) *ui.Theme {
	var base ui.Theme
	if dark {
		base = *ui.DarkTheme()
	} else {
		base = *ui.LightTheme()
	}

	accentHover := c.Accent.Mix(s.RGB(0, 0, 0), 0.1)
	accentPressed := c.Accent.Mix(s.RGB(0, 0, 0), 0.18)
	if dark {
		accentHover = c.Accent.Mix(s.RGB(255, 255, 255), 0.12)
		accentPressed = c.Accent.Mix(s.RGB(255, 255, 255), 0.2)
	}

	scrollThumb := c.Text.Alpha(0.18)
	base.Dark = dark
	base.Background = c.Base
	base.Surface = c.Surface
	base.SurfaceHover = c.Hover.Over(c.Surface)
	base.SurfacePressed = c.Selected.Over(c.Surface)
	base.Border = c.Border
	base.BorderStrong = c.BorderStrong
	base.Text = c.Text
	base.TextMuted = c.Muted
	base.Accent = c.Accent
	base.AccentHover = accentHover
	base.AccentPressed = accentPressed
	base.AccentText = s.RGB(255, 255, 255)
	base.InactiveAccent = c.Muted.Alpha(0.35)
	base.Danger = c.Danger
	base.Warning = c.Warning
	base.Success = c.Success
	base.Selection = c.Selected
	base.Focus = c.Focus
	base.FocusRingWidth = 2
	base.FocusRingOffset = 1
	base.Scrollbar = scrollThumb
	base.ScrollbarWidth = 6
	base.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: 10, ThumbWidth: 6, Radius: 3, MinLength: 28,
		Thumb: scrollThumb, Hover: c.Text.Alpha(0.32), Active: c.Text.Alpha(0.46),
	}
	base.Inverse = c.Primary
	base.InverseText = c.OnPrimary
	base.Radius = sh.RadiusMD
	base.FontSize = tx.Base
	base.Font = fn.UI
	base.Spacing = sz.Spacing
	base.DisabledOpacity = 0.48
	base.TooltipDelay = 450 * time.Millisecond
	return &base
}

func compileIconOverrides(overrides map[string]domain.ThemeIconOverride) map[IconName]IconAsset {
	if len(overrides) == 0 {
		return nil
	}
	out := make(map[IconName]IconAsset, len(overrides))
	for name, ov := range overrides {
		if ov.FilePath == "" {
			continue
		}
		if svg := loadCachedSVGFile(ov.FilePath); svg != nil {
			out[IconName(name)] = IconAsset{SVG: svg, Color: ov.Color}
		}
	}
	return out
}

func posOr(v, fallback float32) float32 {
	if v > 0 {
		return v
	}
	return fallback
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
