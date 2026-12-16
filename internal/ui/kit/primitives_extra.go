package kit

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/ui/ds"
)

// IconMuted renders a built-in monochrome UI icon tinted with the theme's Muted text color.
func IconMuted(name ds.IconName, size ...float32) ui.Element {
	skin := ActiveSkin()
	return Icon(name, size...).Style(
		s.TextColor(func() s.Color { return resolveSkin(skin.Get()).Colors.Muted }),
	)
}

// CompactGhostButton renders a 24px-tall compact ghost action trigger (e.g. inline tag editor).
func CompactGhostButton(label string, icon ds.IconName, onClick func()) ui.Element {
	skin := ActiveSkin()
	btn := ui.ButtonBase().Label(label)
	if onClick != nil {
		btn.OnClick(onClick)
	}
	btn.BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(4),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
	).Style(
		s.Height(24),
		s.Padding(0, 8),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(
				s.Radius(sk.Shape.RadiusSM),
				s.FontSize(sk.Text.SM),
				s.FontWeight(s.Regular),
				s.TextColor(sk.Colors.Secondary),
				s.Hover(s.Background(sk.Colors.Hover), s.TextColor(sk.Colors.Text)),
			)
		}),
	)
	btn.Children(func() {
		if icon != "" {
			Icon(icon, 12)
		}
		ui.Text(label).BaseStyle(s.NoWrap(true))
	})
	return btn
}

// CardAddRow renders a 44px full-width "+ Add ..." action row at the bottom of a Card.
func CardAddRow(label string, onClick func()) ui.Element {
	skin := ActiveSkin()
	btn := ui.ButtonBase().Label(label).OnClick(onClick).BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Width(s.Fill),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	).Style(
		s.MinHeight(44),
		s.Padding(0, 16),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.FontSize(sk.Text.Base), s.TextColor(sk.Colors.Secondary))
		}),
	)
	btn.Children(func() {
		Icon(ds.IconPlus, 16)
		ui.Text(label).BaseStyle(s.NoWrap(true))
	})
	return btn
}

// TokenValue renders a monospace token estimate metric (default success tone).
func TokenValue[V ui.StringValue](value V) ui.Element {
	return TokenValueToned(value, ToneSuccess)
}

// TokenValueToned renders a 14px semibold monospace token metric colored by severity tone.
func TokenValueToned[V ui.StringValue](value V, tone Tone) ui.Element {
	skin := ActiveSkin()
	return ui.Text(value).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.Font(sk.Font.Mono),
			s.FontSize(sk.Text.MD),
			s.FontWeight(s.Semibold),
			s.TextColor(toneColor(sk, tone)),
		)
	}))
}

// DangerIconButton renders a 28x28 destructive icon button (16px icon, danger_soft hover).
func DangerIconButton(icon ds.IconName, label string, onClick func(), opts ...ButtonOption) ui.Element {
	cfg := buttonConfig{size: SizeSM}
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
	tip := strings.TrimSpace(cfg.tooltip)
	if tip == "" {
		tip = label
	}
	if tip != "" {
		el.Tooltip(tip)
	}
	el.BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.Disabled(s.Opacity(0.45), s.Cursor(s.CursorDefault)),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.Width(sk.Size.ControlSM),
			s.Height(sk.Size.ControlSM),
			s.Radius(sk.Shape.RadiusMD),
			s.TextColor(sk.Colors.Danger),
			s.Hover(s.Background(sk.Colors.DangerSoft)),
		)
	}))
	el.Children(func() {
		Icon(icon, 16)
	})
	return el
}

// EllipsisButton renders a 28x28 "..." icon button using official assets/icons/ellipsis.svg.
func EllipsisButton(label string, build func(closeMenu func())) ui.Element {
	open := ui.NewSignal(false)
	skin := ActiveSkin()
	trigger := ui.ButtonBase().Label(label).Tooltip(label).OnClick(func() {
		open.Set(!open.Peek())
	}).BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.Width(sk.Size.ControlSM),
			s.Height(sk.Size.ControlSM),
			s.Radius(sk.Shape.RadiusMD),
			s.TextColor(sk.Colors.Secondary),
			s.Hover(s.TextColor(sk.Colors.Text)),
		)
	}))
	trigger.Children(func() {
		Icon(ds.IconEllipsis, 16)
	})
	MenuPopover(trigger, open, func() {
		if build != nil {
			build(func() { open.Set(false) })
		}
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})
	return trigger
}

func menuRow(skin *ui.Signal[*ds.ResolvedSkin], label string, danger bool, onClick func()) ui.Element {
	return ui.ButtonBase().Label(label).OnClick(onClick).BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Width(s.Fill),
		s.MinWidth(0),
		s.Padding(0, 8),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		tc := sk.Colors.Text
		if danger {
			tc = sk.Colors.Danger
		}
		return s.Of(
			s.Height(sk.Size.ControlSM),
			s.Radius(ds.ConcentricRadius(sk.Shape.RadiusLG, 4)),
			s.FontSize(sk.Text.Base),
			s.TextColor(tc),
			s.Hover(s.Background(sk.Colors.Hover)),
		)
	}))
}

// MenuItem renders a single-line selectable menu row inside a MenuPopover.
// The label stays flush left and an optional trailing check mark renders on the right.
func MenuItem(label string, selected bool, onClick func()) ui.Element {
	skin := ActiveSkin()
	btn := menuRow(skin, label, false, onClick)
	btn.Children(func() {
		ui.Text(label).BaseStyle(s.Grow(1), s.SingleLine(true))
		if selected {
			Icon(ds.IconCheck, 14).Style(s.NoShrink(true), s.TextColor(s.Palette.Text))
		}
	})
	return btn
}

// MenuAction renders an action menu row with an optional leading icon inside a MenuPopover.
func MenuAction(label string, icon ds.IconName, danger bool, onClick func()) ui.Element {
	skin := ActiveSkin()
	btn := menuRow(skin, label, danger, onClick)
	btn.Children(func() {
		if icon != "" {
			Icon(icon, 14).Style(s.NoShrink(true), s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				ic := sk.Colors.Secondary
				if danger {
					ic = sk.Colors.Danger
				}
				return s.TextColor(ic)
			}))
		}
		ui.Text(label).BaseStyle(s.Grow(1), s.SingleLine(true))
	})
	return btn
}

// MenuSeparator renders a hairline divider between groups inside a MenuPopover.
func MenuSeparator() ui.Element {
	skin := ActiveSkin()
	return ui.Box().BaseStyle(
		s.Width(s.Fill),
		s.Margin(3, 4),
		s.NoShrink(true),
		s.Background(s.Palette.Border),
	).Style(
		s.Height(func() s.Length { return s.Px(resolveSkin(skin.Get()).Shape.Divider) }),
	)
}
