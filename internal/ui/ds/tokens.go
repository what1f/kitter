package ds

import (
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/domain"
)

// MaterialKind aliases domain.ThemeMaterialKind for ergonomic UI consumption.
type MaterialKind = domain.ThemeMaterialKind

const (
	MaterialWindow  MaterialKind = domain.MaterialWindow
	MaterialSidebar MaterialKind = domain.MaterialSidebar
	MaterialContent MaterialKind = domain.MaterialContent
	MaterialColumn  MaterialKind = domain.MaterialColumn
	MaterialPane    MaterialKind = domain.MaterialPane
	MaterialPopover MaterialKind = domain.MaterialPopover
	MaterialDialog  MaterialKind = domain.MaterialDialog
	MaterialControl MaterialKind = domain.MaterialControl
	MaterialState   MaterialKind = domain.MaterialState
	MaterialPrimary MaterialKind = domain.MaterialPrimary
	MaterialField   MaterialKind = domain.MaterialField
	MaterialWell    MaterialKind = domain.MaterialWell
)

// PaletteColors holds all compiled semantic colors for one color mode (light or dark).
type PaletteColors struct {
	Window       s.Color
	WindowBorder s.Color
	Base         s.Color
	Sidebar      s.Color
	Pane         s.Color
	Surface      s.Color
	Elevated     s.Color
	Avatar       s.Color

	Raised       s.Color
	Hover        s.Color
	Selected     s.Color
	Border       s.Color
	BorderStrong s.Color

	Text        s.Color
	SidebarText s.Color
	Secondary   s.Color
	Muted       s.Color

	Accent    s.Color
	Focus     s.Color
	Primary   s.Color
	OnPrimary s.Color

	Success    s.Color
	Warning    s.Color
	Danger     s.Color
	OnDanger   s.Color
	DangerSoft s.Color

	Overlay    s.Color
	Shadow     s.Color
	ShadowDeep s.Color

	DialogBase    s.Color
	DialogPane    s.Color
	DialogSurface s.Color

	SwitchTrack s.Color
	SwitchThumb s.Color
}

// ShapeTokens holds corner radii and stroke widths for a compiled skin.
type ShapeTokens struct {
	RadiusXS    float32
	RadiusSM    float32
	RadiusMD    float32
	RadiusLG    float32
	RadiusXL    float32
	RadiusModal float32
	RadiusPill  float32
	Border      float32
	Divider     float32
}

// ConcentricRadius returns an inner corner radius matching outer - padding, clamped at 0.
func ConcentricRadius(outer, padding float32) float32 {
	if r := outer - padding; r > 0 {
		return r
	}
	return 0
}

// TextTokens holds the typography scale in DIPs.
type TextTokens struct {
	XS    float32
	SM    float32
	Base  float32
	MD    float32
	LG    float32
	XL    float32
	Title float32
}

// SizeTokens holds control heights, row density, sidebar width, and icon scales in DIPs.
type SizeTokens struct {
	ControlSM float32
	ControlMD float32
	ControlLG float32
	RowHeight float32
	SidebarW  float32
	Spacing   float32
	IconXS    float32
	IconSM    float32
	IconMD    float32
}

// FontTokens holds UI and monospace font family names.
type FontTokens struct {
	UI   string
	Mono string
}

// ResolvedGlass holds the compiled Liquid Glass / scroll-edge parameters for a surface.
type ResolvedGlass struct {
	Enabled    bool
	Style      glass.Style
	Clarity    float32
	Tint       s.Color
	ScrollEdge string // "", "soft", "hard"
}

// ResolvedTexture holds a decoded, cached bitmap for tiled background rendering.
type ResolvedTexture struct {
	Bitmap    *ui.Bitmap
	FilePath  string
	Size      float32
	Opacity   float32
	Pixelated bool
}

// ResolvedFrame holds a decoded, cached bitmap and slice metrics for 9-slice border rendering.
type ResolvedFrame struct {
	Bitmap    *ui.Bitmap
	FilePath  string
	Slice     [4]float32
	Width     [4]float32
	Repeat    bool
	Fill      bool
	Pixelated bool
}

// ResolvedMaterial holds all visual layers for one semantic surface kind.
type ResolvedMaterial struct {
	HasFill      bool
	FillColor    s.Color
	FillGradient *ui.LinearGradient
	HasBorder    bool
	BorderColor  s.Color
	Shadows      []s.BoxShadow
	Glass        *ResolvedGlass
	Texture      *ResolvedTexture
	Frame        *ResolvedFrame
}

// IconAsset represents a parsed SVG icon override from a theme package.
type IconAsset struct {
	SVG   *ui.SVG
	Color bool
}

// ResolvedSkin is the immutable, compiled theme output consumed by kit components
// and synchronized to MyGO's native *ui.Theme.
type ResolvedSkin struct {
	ID        string
	Name      string
	Dark      bool
	Theme     *ui.Theme
	Colors    PaletteColors
	Shape     ShapeTokens
	Text      TextTokens
	Size      SizeTokens
	Font      FontTokens
	Materials map[MaterialKind]ResolvedMaterial
	Icons     map[IconName]IconAsset
}

// Material returns the compiled material specification for kind.
func (sk *ResolvedSkin) Material(kind MaterialKind) ResolvedMaterial {
	if sk == nil || sk.Materials == nil {
		return ResolvedMaterial{}
	}
	return sk.Materials[kind]
}

// FallbackFill returns the default semantic background color for a surface kind
// when the material does not specify an explicit fill override.
func (sk *ResolvedSkin) FallbackFill(kind MaterialKind) s.Color {
	if sk == nil {
		return s.Color{}
	}
	c := sk.Colors
	switch kind {
	case MaterialWindow:
		return c.Window
	case MaterialSidebar:
		return c.Sidebar
	case MaterialContent:
		return c.Base
	case MaterialColumn:
		return c.Pane
	case MaterialPane:
		return c.Surface
	case MaterialPopover:
		return c.Elevated
	case MaterialDialog:
		return c.DialogSurface
	case MaterialControl:
		return c.Surface
	case MaterialState:
		return c.Selected
	case MaterialPrimary:
		return c.Primary
	case MaterialField:
		return c.Surface
	case MaterialWell:
		return c.Raised
	default:
		return c.Surface
	}
}

// FallbackBorder returns the default semantic border color for a surface kind
// when the material does not specify an explicit border color.
func (sk *ResolvedSkin) FallbackBorder(kind MaterialKind) s.Color {
	if sk == nil {
		return s.Color{}
	}
	c := sk.Colors
	switch kind {
	case MaterialPane, MaterialPopover, MaterialDialog, MaterialControl, MaterialField:
		return c.Border
	case MaterialWell:
		return c.Border
	default:
		return s.Color{}
	}
}

// HasGlass reports whether the given surface material enables native glass.
func (sk *ResolvedSkin) HasGlass(kind MaterialKind) bool {
	mat := sk.Material(kind)
	return mat.Glass != nil && mat.Glass.Enabled
}
