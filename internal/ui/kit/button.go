package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/ui/ds"
)

// ButtonVariant selects the visual hierarchy of a Button.
type ButtonVariant uint8

const (
	ButtonSecondary ButtonVariant = iota
	ButtonPrimary
	ButtonGhost
	ButtonDanger
)

// ButtonSize selects the vertical rhythm and padding density of a Button.
type ButtonSize uint8

const (
	SizeMD ButtonSize = iota
	SizeSM
	SizeLG
)

// ButtonOption configures a Button or IconButton.
type ButtonOption func(*buttonConfig)

type buttonConfig struct {
	variant  ButtonVariant
	size     ButtonSize
	icon     ds.IconName
	disabled func() bool
	tooltip  string
}

// WithVariant sets the visual variant of a button.
func WithVariant(v ButtonVariant) ButtonOption {
	return func(c *buttonConfig) { c.variant = v }
}

// WithSize sets the size density of a button.
func WithSize(sz ButtonSize) ButtonOption {
	return func(c *buttonConfig) { c.size = sz }
}

// WithIcon places a leading monochrome icon inside a button.
func WithIcon(name ds.IconName) ButtonOption {
	return func(c *buttonConfig) { c.icon = name }
}

// WithDisabled sets a static disabled state on a button.
func WithDisabled(disabled bool) ButtonOption {
	return func(c *buttonConfig) { c.disabled = func() bool { return disabled } }
}

// WithDisabledFunc binds a reactive disabled predicate to a button.
func WithDisabledFunc(fn func() bool) ButtonOption {
	return func(c *buttonConfig) { c.disabled = fn }
}

// WithTooltip attaches a hover/focus tooltip to a button.
func WithTooltip(text string) ButtonOption {
	return func(c *buttonConfig) { c.tooltip = text }
}

// Button renders a themed push button supporting Primary, Secondary, Ghost, and Danger
// variants with declarative Hover, Pressed, FocusVisible, and Disabled states.
func Button(label string, onClick func(), opts ...ButtonOption) ui.Element {
	cfg := buttonConfig{variant: ButtonSecondary, size: SizeMD}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	skin := ActiveSkin()

	el := ui.ButtonBase().Label(label)
	if onClick != nil {
		el.OnClick(onClick)
	}
	if cfg.disabled != nil {
		el.Disabled(cfg.disabled)
	}
	if cfg.tooltip != "" {
		el.Tooltip(cfg.tooltip)
	}

	applyButtonStyle(el, skin, cfg, false)

	el.Children(func() {
		if cfg.icon != "" {
			Icon(cfg.icon, buttonIconSize(cfg.size))
		}
		if label != "" {
			ui.Text(label).BaseStyle(s.NoWrap(true))
		}
	})
	return el
}

// PrimaryButton is a shorthand for Button with ButtonPrimary.
func PrimaryButton(label string, onClick func(), opts ...ButtonOption) ui.Element {
	return Button(label, onClick, append([]ButtonOption{WithVariant(ButtonPrimary)}, opts...)...)
}

// GhostButton is a shorthand for Button with ButtonGhost.
func GhostButton(label string, onClick func(), opts ...ButtonOption) ui.Element {
	return Button(label, onClick, append([]ButtonOption{WithVariant(ButtonGhost)}, opts...)...)
}

// DangerButton is a shorthand for Button with ButtonDanger.
func DangerButton(label string, onClick func(), opts ...ButtonOption) ui.Element {
	return Button(label, onClick, append([]ButtonOption{WithVariant(ButtonDanger)}, opts...)...)
}

// IconButton renders a square icon-only button (Ghost by default) with accessible Label and Tooltip.
func IconButton(icon ds.IconName, label string, onClick func(), opts ...ButtonOption) ui.Element {
	cfg := buttonConfig{variant: ButtonGhost, size: SizeSM}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	skin := ActiveSkin()

	el := ui.ButtonBase().Label(label)
	if onClick != nil {
		el.OnClick(onClick)
	}
	if cfg.disabled != nil {
		el.Disabled(cfg.disabled)
	}
	tip := cfg.tooltip
	if tip == "" {
		tip = label
	}
	if tip != "" {
		el.Tooltip(tip)
	}

	applyButtonStyle(el, skin, cfg, true)
	el.Children(func() {
		Icon(icon, 16)
	})
	return el
}

func applyButtonStyle(el ui.Element, skin *ui.Signal[*ds.ResolvedSkin], cfg buttonConfig, iconOnly bool) {
	switch cfg.variant {
	case ButtonPrimary:
		ds.ApplySurfaceWith(el, skin, ds.MaterialPrimary, ds.SurfaceOptions{Interactive: true})
	case ButtonSecondary:
		ds.ApplySurfaceWith(el, skin, ds.MaterialControl, ds.SurfaceOptions{Interactive: true})
	}

	el.BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(6),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.FocusVisible(s.BorderColor(s.Palette.Focus)),
		s.Disabled(s.Cursor(s.CursorDefault), s.Opacity(0.45)),
	)
	el.Style(s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			h, padX, fontSz, radius := buttonMetrics(sk, cfg.size)
			weight := s.Medium
			if cfg.variant == ButtonGhost {
				weight = s.Regular
			}
			attrs := []s.Attr{
				s.Height(h),
				s.Radius(radius),
				s.FontSize(fontSz),
				s.FontWeight(weight),
			}
			if iconOnly {
				attrs = append(attrs, s.Width(h), s.Padding(0))
			} else {
				attrs = append(attrs, s.Padding(0, padX))
			}

			switch cfg.variant {
			case ButtonPrimary:
				hoverBg := sk.Colors.Primary.Mix(sk.Colors.OnPrimary, 0.12)
				pressBg := sk.Colors.Primary.Mix(sk.Colors.OnPrimary, 0.22)
				attrs = append(attrs,
					s.TextColor(sk.Colors.OnPrimary),
					s.Hover(s.Background(hoverBg)),
					s.Pressed(s.Background(pressBg)),
				)
			case ButtonSecondary:
				attrs = append(attrs,
					s.TextColor(sk.Colors.Text),
					s.Hover(s.Background(s.Palette.SurfaceHover), s.BorderColor(sk.Colors.BorderStrong)),
					s.Pressed(s.Background(s.Palette.SurfacePressed)),
				)
			case ButtonGhost:
				attrs = append(attrs,
					s.Background(s.Transparent),
					s.TextColor(sk.Colors.Secondary),
					s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(sk.Colors.Text)),
					s.Pressed(s.Background(s.Palette.SurfacePressed), s.TextColor(sk.Colors.Text)),
				)
			case ButtonDanger:
				hoverBg := sk.Colors.Danger.Mix(s.RGB(0, 0, 0), 0.1)
				pressBg := sk.Colors.Danger.Mix(s.RGB(0, 0, 0), 0.2)
				attrs = append(attrs,
					s.Background(sk.Colors.Danger),
					s.TextColor(sk.Colors.OnDanger),
					s.BorderWidth(sk.Shape.Border),
					s.BorderColor(sk.Colors.Danger),
					s.Hover(s.Background(hoverBg)),
					s.Pressed(s.Background(pressBg)),
				)
			}
			return s.Of(attrs...)
		}))
}

func buttonMetrics(sk *ds.ResolvedSkin, sz ButtonSize) (h, padX, fontSz, radius float32) {
	switch sz {
	case SizeSM:
		return sk.Size.ControlSM, 10, sk.Text.Base, sk.Shape.RadiusMD
	case SizeLG:
		return sk.Size.ControlLG, 16, sk.Text.MD, sk.Shape.RadiusMD
	default:
		return sk.Size.ControlMD, 12, sk.Text.Base, sk.Shape.RadiusMD
	}
}

func buttonIconSize(sz ButtonSize) float32 {
	switch sz {
	case SizeSM:
		return 14
	default:
		return 16
	}
}

// Segmented renders a compact segmented control inside a MaterialWell groove with
// concentric inner segment radii and declarative Checked/Hover/Pressed/FocusVisible states.
func Segmented(selected *ui.Signal[int], labels ...string) ui.Element {
	return buildSegmented(selected, false, labels...)
}

// SegmentedFill renders a full-width segmented control whose segments share width equally.
func SegmentedFill(selected *ui.Signal[int], labels ...string) ui.Element {
	return buildSegmented(selected, true, labels...)
}

func buildSegmented(selected *ui.Signal[int], fill bool, labels ...string) ui.Element {
	skin := ActiveSkin()
	parts := ui.SegmentedBase(selected)

	const groovePad float32 = 2
	const segmentH float32 = 24
	parts.Group.BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Padding(groovePad),
		s.Gap(2),
		s.NoShrink(true),
	)
	ds.ApplySurface(parts.Group, skin, ds.MaterialWell)
	parts.Group.Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		attrs := []s.Attr{
			s.Height(segmentH + groovePad*2),
			s.Radius(sk.Shape.RadiusMD),
		}
		if fill {
			attrs = append(attrs, s.Width(s.Fill))
		}
		return s.Of(attrs...)
	}))

	parts.Group.Children(func() {
		for _, label := range labels {
			seg := parts.Segment().Label(label)
			seg.BaseStyle(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Padding(0, 10),
				s.Height(s.Fill),
				s.Cursor(s.CursorPointer),
				ds.TransitionHover(),
				s.FocusVisible(s.BorderWidth(1), s.BorderColor(s.Palette.Focus)),
				s.Disabled(s.Opacity(0.45), s.Cursor(s.CursorDefault)),
			)
			seg.Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				innerRadius := ds.ConcentricRadius(sk.Shape.RadiusMD, groovePad)
				mat := sk.Material(ds.MaterialState)
				checkedAttrs := []s.Attr{
					s.Background(sk.Colors.Elevated),
					s.BorderWidth(sk.Shape.Border),
					s.BorderColor(sk.Colors.Border),
					s.FontWeight(s.Medium),
					s.TextColor(sk.Colors.Text),
				}
				if mat.HasFill {
					checkedAttrs = append(checkedAttrs, s.Background(mat.FillColor))
				}
				if len(mat.Shadows) > 0 {
					checkedAttrs = append(checkedAttrs, s.Shadow(mat.Shadows))
				}
				attrs := []s.Attr{
					s.Radius(innerRadius),
					s.FontSize(sk.Text.Base),
					s.FontWeight(s.Regular),
					s.TextColor(sk.Colors.Secondary),
					s.Hover(s.TextColor(sk.Colors.Text)),
					s.Pressed(s.Background(s.Palette.SurfacePressed)),
					s.Checked(checkedAttrs...),
				}
				if fill {
					attrs = append(attrs, s.Grow(1), s.Basis(0))
				}
				return s.Of(attrs...)
			}))
			seg.Children(func() {
				ui.Text(label).BaseStyle(s.SingleLine(true))
			})
		}
	})
	return parts.Group
}

// Tabs renders a horizontal tab bar backed by ui.TabsBase with a 1px bottom hairline
// and declarative Checked/Hover/Pressed/FocusVisible/Disabled states.
func Tabs(selected *ui.Signal[int], labels ...string) ui.Element {
	skin := ActiveSkin()
	parts := ui.TabsBase(selected)

	parts.List.BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(4),
		s.Width(s.Fill),
		s.Height(44),
		s.Padding(0, 24),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	)

	parts.List.Children(func() {
		for _, label := range labels {
			tab := parts.Tab().Label(label)
			tab.BaseStyle(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Padding(0, 10),
				s.Cursor(s.CursorPointer),
				ds.TransitionHover(),
				s.FocusVisible(s.BorderWidth(1), s.BorderColor(s.Palette.Focus)),
				s.Disabled(s.Opacity(0.45), s.Cursor(s.CursorDefault)),
			)
			tab.Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(
					s.Height(sk.Size.ControlSM),
					s.Radius(sk.Shape.RadiusMD),
					s.FontSize(sk.Text.Base),
					s.FontWeight(s.Regular),
					s.TextColor(sk.Colors.Secondary),
					s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(sk.Colors.Text)),
					s.Pressed(s.Background(s.Palette.SurfacePressed)),
					s.Checked(s.Background(sk.Colors.Selected), s.FontWeight(s.Medium), s.TextColor(sk.Colors.Text)),
				)
			}))
			tab.Children(func() {
				ui.Text(label).BaseStyle(s.NoWrap(true))
			})
		}
	})
	return parts.List
}

// TabPanels mounts only the panel matching selected, delegating to ui.TabPanels.
func TabPanels(selected *ui.Signal[int], panels ...func()) {
	ui.TabPanels(selected, panels...)
}
