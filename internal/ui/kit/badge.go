package kit

import (
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ui/ds"
)

// Tone represents a semantic status or emphasis color role.
type Tone uint8

const (
	ToneNeutral Tone = iota
	ToneAccent
	ToneSuccess
	ToneWarning
	ToneDanger
)

func toneColor(sk *ds.ResolvedSkin, tone Tone) s.Color {
	c := sk.Colors
	switch tone {
	case ToneAccent:
		return c.Accent
	case ToneSuccess:
		return c.Success
	case ToneWarning:
		return c.Warning
	case ToneDanger:
		return c.Danger
	default:
		return c.Secondary
	}
}

// Icon renders a built-in monochrome UI icon (or a theme package's color override if provided).
func Icon(name ds.IconName, size ...float32) ui.Element {
	skin := ActiveSkin()
	px := float32(16)
	if len(size) > 0 && size[0] > 0 {
		px = size[0]
	}

	return ui.Box().BaseStyle(
		s.Width(px),
		s.Height(px),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
	).Children(func() {
		ui.Dynamic(func() {
			sk := resolveSkin(skin.Get())
			svg, isColor := ds.ResolveIcon(sk, name)
			if svg == nil {
				return
			}
			if isColor {
				ui.Image(svg).Fit(ui.Contain).Style(s.Width(px), s.Height(px))
				return
			}
			ui.Icon(svg).Style(s.Width(px), s.Height(px))
		})
	})
}

// IconToned renders a UI icon tinted with a semantic tone color.
func IconToned(name ds.IconName, tone Tone, size ...float32) ui.Element {
	skin := ActiveSkin()
	return Icon(name, size...).Style(
		s.TextColor(func() s.Color { return toneColor(resolveSkin(skin.Get()), tone) }),
	)
}

// StatusDot renders a pure circular color dot for status signaling (never accompanied
// by redundant "online"/"offline" text labels).
func StatusDot(tone Tone, size ...float32) ui.Element {
	return StatusDotFunc(func() Tone { return tone }, size...)
}

// StatusDotFunc renders a reactive circular status dot whose tone follows fn.
func StatusDotFunc(tone func() Tone, size ...float32) ui.Element {
	skin := ActiveSkin()
	d := float32(8)
	if len(size) > 0 && size[0] > 0 {
		d = size[0]
	}
	return ui.Box().BaseStyle(
		s.Width(d),
		s.Height(d),
		s.NoShrink(true),
	).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			t := ToneNeutral
			if tone != nil {
				t = tone()
			}
			return s.Of(
				s.Radius(sk.Shape.RadiusPill),
				s.Background(toneColor(sk, t)),
			)
		}),
	)
}

// ChipOption customizes a Chip.
type ChipOption func(*chipConfig)

type chipConfig struct {
	icon    ds.IconName
	dotTone *Tone
	tone    Tone
	onClick func()
}

// WithChipIcon prepends a monochrome icon to a Chip.
func WithChipIcon(name ds.IconName) ChipOption {
	return func(cfg *chipConfig) { cfg.icon = name }
}

// WithChipDot prepends a StatusDot to a Chip.
func WithChipDot(tone Tone) ChipOption {
	return func(cfg *chipConfig) { cfg.dotTone = &tone }
}

// WithChipTone sets the semantic tint of a Chip.
func WithChipTone(tone Tone) ChipOption {
	return func(cfg *chipConfig) { cfg.tone = tone }
}

// WithChipOnClick makes a Chip interactive.
func WithChipOnClick(fn func()) ChipOption {
	return func(cfg *chipConfig) { cfg.onClick = fn }
}

// Chip renders a compact, restrained label chip backed by MaterialControl.
func Chip(label string, opts ...ChipOption) ui.Element {
	var cfg chipConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	skin := ActiveSkin()

	var el ui.Element
	if cfg.onClick != nil {
		el = ui.ButtonBase().Label(label).OnClick(cfg.onClick)
	} else {
		el = ui.Row()
	}

	el.BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(5),
		s.Height(24),
		s.Padding(0, 8),
		s.NoShrink(true),
		ds.TransitionHover(),
	)
	ds.ApplySurfaceWith(el, skin, ds.MaterialControl, ds.SurfaceOptions{Interactive: cfg.onClick != nil})
	el.Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		textCol := sk.Colors.Secondary
		if cfg.tone != ToneNeutral {
			textCol = toneColor(sk, cfg.tone)
		}
		attrs := []s.Attr{
			s.Radius(sk.Shape.RadiusSM),
			s.TextColor(textCol),
			s.FontSize(sk.Text.SM),
			s.FontWeight(s.Medium),
		}
		if cfg.onClick != nil {
			attrs = append(attrs,
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
				s.Pressed(s.Background(s.Palette.SurfacePressed)),
			)
		}
		return s.Of(attrs...)
	}))

	el.Children(func() {
		if cfg.dotTone != nil {
			StatusDot(*cfg.dotTone, 6)
		}
		if cfg.icon != "" {
			Icon(cfg.icon, 12)
		}
		ui.Text(label).BaseStyle(s.NoWrap(true))
	})
	return el
}

// TagChip renders a compact tag pill with an optional remove action button.
func TagChip(label string, onRemove ...func()) ui.Element {
	skin := ActiveSkin()
	removable := len(onRemove) > 0 && onRemove[0] != nil

	row := ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(4),
		s.NoShrink(true),
	).Style(
		s.Height(24),
		s.Padding(0, 8),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(
				s.Radius(sk.Shape.RadiusSM),
				s.Background(sk.Colors.Raised),
				s.TextColor(sk.Colors.Secondary),
				s.Font(sk.Font.Mono),
				s.FontSize(sk.Text.SM),
			)
		}),
	)
	row.Children(func() {
		ui.Text(label).BaseStyle(s.NoWrap(true))
		if removable {
			ui.ButtonBase().
				Label(label).
				OnClick(onRemove[0]).
				BaseStyle(
					s.Width(14),
					s.Height(14),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Radius(3),
					s.Cursor(s.CursorPointer),
					s.TextColor(s.Palette.TextMuted),
					s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
				).
				Children(func() {
					Icon(ds.IconX, 10)
				})
		}
	})
	return row
}

// AgentMark renders an official third-party brand mark in its original colors
// with optical visual-weight normalization. It switches light/dark brand variants
// reactively and falls back to a neutral monogram when no SVG is provided.
func AgentMark(icon domain.AgentIcon, fallbackName string, size float32) ui.Element {
	skin := ActiveSkin()
	if size <= 0 {
		size = 18
	}

	return ui.Box().BaseStyle(
		s.Width(size),
		s.Height(size),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
	).Children(func() {
		ui.Dynamic(func() {
			sk := resolveSkin(skin.Get())
			brand := ds.ResolveBrandIcon(icon, sk.Dark)
			if brand.Bitmap != nil || brand.SVG != nil {
				scaled := size * brand.OpticalScale
				if scaled < 8 {
					scaled = size
				}
				// Position explicitly from center so marks optically scaled larger than
				// `size` (e.g., Claude 1.4x, Codex 1.25x) center on both axes rather than
				// clamping to top-left on the main flex axis when free space is negative.
				offset := (size - scaled) / 2
				var img *ui.ImageElement
				if brand.Bitmap != nil {
					img = ui.Image(brand.Bitmap).Fit(ui.Contain)
				} else {
					img = ui.Image(brand.SVG).Fit(ui.Contain)
				}
				attrs := []s.Attr{
					s.Position(s.Absolute),
					s.Left(offset),
					s.Top(offset + brand.OffsetY),
					s.Width(scaled),
					s.Height(scaled),
				}
				if brand.Bitmap != nil && brand.ClipRadiusRatio > 0 {
					attrs = append(attrs, s.Radius(scaled*brand.ClipRadiusRatio), s.Overflow(s.Clip))
				}
				img.Style(attrs...)
				return
			}

			letter := initialLetter(fallbackName)
			ui.Box().BaseStyle(
				s.Width(size),
				s.Height(size),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Radius(sk.Shape.RadiusXS),
				s.Background(sk.Colors.Avatar),
				s.BorderWidth(sk.Shape.Border),
				s.BorderColor(sk.Colors.Border),
			).Children(func() {
				ui.Text(letter).BaseStyle(
					s.FontSize(max(9, size*0.56)),
					s.FontWeight(s.Semibold),
					s.TextColor(sk.Colors.Secondary),
				)
			})
		})
	})
}

func initialLetter(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "?"
	}
	r, _ := utf8.DecodeRuneInString(trimmed)
	return strings.ToUpper(string(r))
}

// DangerNote renders a restrained inline warning/danger callout with optional action.
func DangerNote(title string, message string, action ...func()) ui.Element {
	skin := ActiveSkin()
	return ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Start),
		s.Gap(10),
		s.Padding(10, 12),
	).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(
				s.Radius(sk.Shape.RadiusMD),
				s.Background(sk.Colors.DangerSoft),
				s.BorderWidth(sk.Shape.Border),
				s.BorderColor(sk.Colors.Danger.Alpha(0.32)),
			)
		}),
	).Children(func() {
		IconToned(ds.IconTriangleAlert, ToneDanger, 16).Style(s.MarginTop(1))
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			if title != "" {
				ui.Text(title).BaseStyle(
					s.FontWeight(s.Medium),
					s.TextColor(s.Palette.Danger),
				).Style(
					s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.Base }),
				)
			}
			if message != "" {
				ui.Text(message).BaseStyle(
					s.TextColor(s.Palette.Text),
				).Style(
					s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.SM }),
				)
			}
		})
		if len(action) > 0 && action[0] != nil {
			ui.Box().Style(s.AlignSelf(s.Center), s.NoShrink(true)).Children(action[0])
		}
	})
}
