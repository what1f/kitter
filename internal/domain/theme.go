package domain

// ThemeMaterialKind names the 12 semantic surface materials defined in docs/themes.md.
type ThemeMaterialKind string

const (
	MaterialWindow  ThemeMaterialKind = "window"
	MaterialSidebar ThemeMaterialKind = "sidebar"
	MaterialContent ThemeMaterialKind = "content"
	MaterialColumn  ThemeMaterialKind = "column"
	MaterialPane    ThemeMaterialKind = "pane"
	MaterialPopover ThemeMaterialKind = "popover"
	MaterialDialog  ThemeMaterialKind = "dialog"
	MaterialControl ThemeMaterialKind = "control"
	MaterialState   ThemeMaterialKind = "state"
	MaterialPrimary ThemeMaterialKind = "primary"
	MaterialField   ThemeMaterialKind = "field"
	MaterialWell    ThemeMaterialKind = "well"
)

// AllMaterialKinds returns the canonical 12 surface material identifiers.
func AllMaterialKinds() []ThemeMaterialKind {
	return []ThemeMaterialKind{
		MaterialWindow, MaterialSidebar, MaterialContent, MaterialColumn,
		MaterialPane, MaterialPopover, MaterialDialog, MaterialControl,
		MaterialState, MaterialPrimary, MaterialField, MaterialWell,
	}
}

// GradientStop defines a color stop (0..1) inside a linear gradient fill.
type GradientStop struct {
	Color string  `json:"color"`
	At    float32 `json:"at"`
}

// GradientFillSpec represents a parsed linear-gradient material fill.
type GradientFillSpec struct {
	Angle float32        `json:"angle"`
	Stops []GradientStop `json:"stops"`
}

// ShadowSpec represents one box-shadow layer on a material.
type ShadowSpec struct {
	Inset  bool    `json:"inset,omitempty"`
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	Blur   float32 `json:"blur"`
	Spread float32 `json:"spread"`
	Color  string  `json:"color"`
}

// GlassSpec configures MyGO native Liquid Glass / frosted glass on a surface.
type GlassSpec struct {
	Enabled    bool    `json:"enabled"`
	Style      string  `json:"style,omitempty"` // "regular" or "clear"
	Clarity    float32 `json:"clarity,omitempty"`
	Tint       string  `json:"tint,omitempty"`
	ScrollEdge string  `json:"scroll_edge,omitempty"` // "", "soft", "hard"
}

// TextureSpec configures a tiled background image inside a theme package.
type TextureSpec struct {
	Image     string  `json:"image"`
	FilePath  string  `json:"-"`
	Size      float32 `json:"size,omitempty"`
	Opacity   float32 `json:"opacity,omitempty"`
	Pixelated bool    `json:"pixelated,omitempty"`
}

// FrameSpec configures a 9-slice border frame image inside a theme package.
type FrameSpec struct {
	Image     string     `json:"image"`
	FilePath  string     `json:"-"`
	Slice     [4]float32 `json:"slice"`
	Width     [4]float32 `json:"width"`
	Repeat    bool       `json:"repeat,omitempty"`
	Fill      bool       `json:"fill,omitempty"`
	Pixelated bool       `json:"pixelated,omitempty"`
}

// MaterialSpec is the fully resolved visual specification for one surface kind.
type MaterialSpec struct {
	FillColor    string            `json:"fill_color,omitempty"`
	FillGradient *GradientFillSpec `json:"fill_gradient,omitempty"`
	BorderColor  string            `json:"border_color,omitempty"`
	Shadows      []ShadowSpec      `json:"shadows,omitempty"`
	Glass        *GlassSpec        `json:"glass,omitempty"`
	Texture      *TextureSpec      `json:"texture,omitempty"`
	Frame        *FrameSpec        `json:"frame,omitempty"`
}

// ThemeShapeTokens defines corner radii and border stroke width.
type ThemeShapeTokens struct {
	RadiusXS float32 `json:"radius_xs"`
	RadiusSM float32 `json:"radius_sm"`
	RadiusMD float32 `json:"radius_md"`
	RadiusLG float32 `json:"radius_lg"`
	RadiusXL float32 `json:"radius_xl"`
	Border   float32 `json:"border"`
}

// ThemeTextTokens defines the typography scale.
type ThemeTextTokens struct {
	XS    float32 `json:"xs"`
	SM    float32 `json:"sm"`
	Base  float32 `json:"base"`
	MD    float32 `json:"md"`
	LG    float32 `json:"lg"`
	XL    float32 `json:"xl"`
	Title float32 `json:"title"`
}

// ThemeSizeTokens defines control heights and layout spacing density.
type ThemeSizeTokens struct {
	ControlSM float32 `json:"control_sm"`
	ControlMD float32 `json:"control_md"`
	ControlLG float32 `json:"control_lg"`
	RowHeight float32 `json:"row_height"`
	SidebarW  float32 `json:"sidebar_width"`
	Spacing   float32 `json:"spacing"`
}

// ThemeFontTokens defines primary UI and monospace font families.
type ThemeFontTokens struct {
	UI   string `json:"ui,omitempty"`
	Mono string `json:"mono,omitempty"`
}

// ThemeModePalette holds resolved hex colors and resolved materials for light or dark mode.
type ThemeModePalette struct {
	Colors    map[string]string                  `json:"colors"`
	Materials map[ThemeMaterialKind]MaterialSpec `json:"materials"`
}

// ThemeIconOverride points to a custom SVG icon inside a theme package.
type ThemeIconOverride struct {
	Name     string `json:"name"`
	FilePath string `json:"file_path"`
	Color    bool   `json:"color"`
}

// ResolvedTheme is the complete, inheritance-flattened theme ready for UI compilation.
type ResolvedTheme struct {
	ID         string                       `json:"id"`
	Name       string                       `json:"name"`
	Extends    string                       `json:"extends,omitempty"`
	Builtin    bool                         `json:"builtin"`
	SourcePath string                       `json:"source_path,omitempty"`
	Font       ThemeFontTokens              `json:"font"`
	Text       ThemeTextTokens              `json:"text"`
	Shape      ThemeShapeTokens             `json:"shape"`
	Size       ThemeSizeTokens              `json:"size"`
	Light      ThemeModePalette             `json:"light"`
	Dark       ThemeModePalette             `json:"dark"`
	Icons      map[string]ThemeIconOverride `json:"icons,omitempty"`
	FontFiles  []string                     `json:"font_files,omitempty"`
}

// ThemeListEntry is a lightweight descriptor shown in settings and CLI.
type ThemeListEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Builtin bool   `json:"builtin"`
	Path    string `json:"path,omitempty"`
}

// ThemeDiagnostic reports a validation issue from `kitter theme check`.
type ThemeDiagnostic struct {
	Severity string `json:"severity"` // "error" or "warning"
	Key      string `json:"key,omitempty"`
	Message  string `json:"message"`
}
