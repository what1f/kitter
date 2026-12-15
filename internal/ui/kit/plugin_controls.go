package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
)

// StatusDotKind selects the semantic color of a state indicator dot.
// Note: kit.StatusDot(tone Tone, size ...float32) already exists in badge.go;
// StateDot / StateDotFunc provide the dedicated OK/Warn/Error/Idle mapping
// using Success/Warning/Danger/Muted without text status labels.
type StatusDotKind uint8

const (
	DotOK StatusDotKind = iota
	DotWarn
	DotError
	DotIdle
)

func statusDotKindColor(sk *ds.ResolvedSkin, kind StatusDotKind) s.Color {
	switch kind {
	case DotOK:
		return sk.Colors.Success
	case DotWarn:
		return sk.Colors.Warning
	case DotError:
		return sk.Colors.Danger
	default:
		return sk.Colors.Muted
	}
}

// StateDot renders an 8px (default) status dot colored by StatusDotKind.
func StateDot(kind StatusDotKind, size ...float32) ui.Element {
	return StateDotFunc(func() StatusDotKind { return kind }, size...)
}

// StateDotFunc renders a reactive 8px (default) status dot whose color tracks fn.
func StateDotFunc(fn func() StatusDotKind, size ...float32) ui.Element {
	skin := ActiveSkin()
	d := float32(8)
	if len(size) > 0 && size[0] > 0 {
		d = size[0]
	}
	return ui.Box().BaseStyle(
		s.Width(d),
		s.Height(d),
		s.NoShrink(true),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		kind := DotIdle
		if fn != nil {
			kind = fn()
		}
		return s.Of(
			s.Radius(sk.Shape.RadiusPill),
			s.Background(statusDotKindColor(sk, kind)),
		)
	}))
}

// DeviceCodeOption customizes DeviceCodeBox button labels.
type DeviceCodeOption func(*deviceCodeConfig)

type deviceCodeConfig struct {
	copyLabel string
	openLabel string
}

// WithDeviceCodeLabels overrides the default Copy and Open button labels on DeviceCodeBox.
func WithDeviceCodeLabels(copyLabel, openLabel string) DeviceCodeOption {
	return func(c *deviceCodeConfig) {
		c.copyLabel = copyLabel
		c.openLabel = openLabel
	}
}

// DeviceCodeBox renders a crisp monospace OAuth device code display box with Copy and Open actions.
func DeviceCodeBox(code string, onCopy, onOpen func(), opts ...DeviceCodeOption) ui.Element {
	cfg := deviceCodeConfig{
		copyLabel: i18n.T("sync.copy_code"),
		openLabel: i18n.T("sync.open_auth"),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	skin := ActiveSkin()
	box := ui.Column()
	ds.ApplySurfaceWith(box, skin, ds.MaterialWell, ds.SurfaceOptions{SkipTexture: true, SkipFrame: true})
	box.BaseStyle(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(14)).Style(
		s.Padding(18, 16),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.Radius(sk.Shape.RadiusLG), s.BorderWidth(sk.Shape.Border), s.BorderColor(sk.Colors.Border))
		}),
	)
	box.Children(func() {
		ui.Text(code).BaseStyle(s.NoWrap(true)).Style(s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.Font(sk.Font.Mono), s.FontSize(sk.Text.Title), s.FontWeight(s.Semibold), s.TextColor(sk.Colors.Text))
		}))
		ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
			Button(cfg.copyLabel, onCopy, WithIcon(ds.IconCopy), WithSize(SizeSM), WithDisabled(onCopy == nil))
			PrimaryButton(cfg.openLabel, onOpen, WithIcon(ds.IconExternalLink), WithSize(SizeSM), WithDisabled(onOpen == nil))
		})
	})
	return box
}

// DropAreaCard renders a restrained 1px solid bordered picker card for file/folder Source plugins.
func DropAreaCard(title, subtitle, buttonLabel string, icon ds.IconName, onPick func()) ui.Element {
	skin := ActiveSkin()
	card := ui.Column()
	ds.ApplySurface(card, skin, ds.MaterialPane)
	card.BaseStyle(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Style(
		s.Padding(20, 16),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.Radius(sk.Shape.RadiusLG), s.BorderWidth(sk.Shape.Border), s.BorderColor(sk.Colors.Border))
		}),
	)
	card.Children(func() {
		if icon != "" {
			IconTile(icon, 40)
		}
		ui.Column().BaseStyle(s.Align(s.Center), s.Gap(4), s.Width(s.Fill)).Children(func() {
			if title != "" {
				ui.Text(title).Style(s.Dynamic(func() s.Attr {
					sk := resolveSkin(skin.Get())
					return s.Of(s.FontSize(sk.Text.Base), s.FontWeight(s.Medium), s.TextColor(sk.Colors.Text))
				}))
			}
			if subtitle != "" {
				ui.Text(subtitle).Style(s.Dynamic(func() s.Attr {
					sk := resolveSkin(skin.Get())
					return s.Of(s.FontSize(sk.Text.SM), s.TextColor(sk.Colors.Muted))
				}))
			}
		})
		if buttonLabel != "" {
			Button(buttonLabel, onPick, WithSize(SizeSM), WithDisabled(onPick == nil))
		}
	})
	return card
}

// ChoiceOption describes one selectable option in ConflictChoiceRow.
type ChoiceOption struct {
	Value string
	Label string
}

// ConflictChoiceRow renders a crisp multi-way choice bar (e.g. Keep local / Use remote / Keep both).
func ConflictChoiceRow(selected *ui.Signal[string], opts []ChoiceOption) ui.Element {
	skin := ActiveSkin()
	groove := ui.Row()
	ds.ApplySurfaceWith(groove, skin, ds.MaterialWell, ds.SurfaceOptions{
		SkipTexture: true,
		SkipFrame:   true,
	})
	groove.BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Width(s.Fill),
		s.Gap(2),
		s.Padding(3),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.Radius(sk.Shape.RadiusMD),
			s.BorderWidth(sk.Shape.Border),
			s.BorderColor(sk.Colors.Border),
		)
	}))
	groove.Children(func() {
		for _, opt := range opts {
			choice := opt
			btn := ui.ButtonBase().Label(choice.Label).OnClick(func() {
				if selected != nil {
					selected.Set(choice.Value)
				}
			}).BaseStyle(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Grow(1),
				s.MinWidth(0),
				s.Padding(0, 10),
				s.Cursor(s.CursorPointer),
				ds.TransitionHover(),
				s.FocusVisible(s.BorderWidth(1), s.BorderColor(s.Palette.Focus)),
			).Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				active := selected != nil && selected.Get() == choice.Value
				innerR := ds.ConcentricRadius(sk.Shape.RadiusMD, 3)
				h := sk.Size.ControlSM
				if active {
					return s.Of(
						s.Height(h),
						s.Radius(innerR),
						s.Background(sk.Colors.Raised),
						s.BorderWidth(sk.Shape.Border),
						s.BorderColor(sk.Colors.Border),
						s.FontSize(sk.Text.SM),
						s.FontWeight(s.Medium),
						s.TextColor(sk.Colors.Text),
					)
				}
				return s.Of(
					s.Height(h),
					s.Radius(innerR),
					s.Background(s.Transparent),
					s.BorderWidth(sk.Shape.Border),
					s.BorderColor(s.Transparent),
					s.FontSize(sk.Text.SM),
					s.FontWeight(s.Regular),
					s.TextColor(sk.Colors.Secondary),
					s.Hover(s.Background(sk.Colors.Hover), s.TextColor(sk.Colors.Text)),
				)
			}))
			btn.Children(func() {
				ui.Text(choice.Label).BaseStyle(s.SingleLine(true))
			})
		}
	})
	return groove
}

// SidebarSyncRow renders a minimal sidebar footer sync row with status dot, relative time,
// and a trailing refresh icon.
func SidebarSyncRow(dot func() StatusDotKind, label func() string, onClick func()) ui.Element {
	skin := ActiveSkin()
	a11yLabel := i18n.T("sync.sync_now")
	row := ui.ButtonBase().Label(a11yLabel).Tooltip(a11yLabel)
	if onClick != nil {
		row.OnClick(onClick)
	}
	row.BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Width(s.Fill),
		s.Gap(8),
		s.Padding(0, 8),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.FocusVisible(s.BorderWidth(1), s.BorderColor(s.Palette.Focus)),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.Height(sk.Size.ControlMD),
			s.Radius(sk.Shape.RadiusMD),
			s.Background(s.Transparent),
			s.TextColor(sk.Colors.Secondary),
			s.Hover(s.Background(sk.Colors.Hover), s.TextColor(sk.Colors.Text)),
		)
	}))
	row.Children(func() {
		StateDotFunc(dot, 8)
		textFn := label
		if textFn == nil {
			textFn = func() string { return "" }
		}
		ui.Text(textFn).BaseStyle(s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Style(s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(
				s.FontSize(sk.Text.SM),
				s.FontWeight(s.Regular),
				s.TextColor(sk.Colors.Secondary),
			)
		}))
		Icon(ds.IconRotateCW, 14).Style(s.NoShrink(true))
	})
	return row
}

// WarningHeader renders a subtle danger-tinted icon tile alongside a semibold title
// for overwrite/local-modification confirmation dialogs.
func WarningHeader(icon ds.IconName, title string) ui.Element {
	if icon == "" {
		icon = ds.IconTriangleAlert
	}
	skin := ActiveSkin()
	return ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Width(s.Fill),
		s.Gap(12),
	).Children(func() {
		ui.Box().BaseStyle(
			s.NoShrink(true),
			s.Align(s.Center),
			s.Justify(s.Center),
		).Style(
			s.Width(36),
			s.Height(36),
			s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(
					s.Radius(sk.Shape.RadiusMD),
					s.Background(sk.Colors.DangerSoft),
					s.TextColor(sk.Colors.Danger),
				)
			}),
		).Children(func() {
			Icon(icon, 18)
		})
		ui.Text(title).BaseStyle(s.Grow(1), s.MinWidth(0)).Style(s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(
				s.FontSize(sk.Text.MD),
				s.FontWeight(s.Semibold),
				s.TextColor(sk.Colors.Text),
			)
		}))
	})
}
