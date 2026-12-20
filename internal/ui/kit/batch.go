package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/ui/ds"
)

// BatchSelectionBarOptions configures a compact selection bar above a list.
type BatchSelectionBarOptions struct {
	Count   func() string
	Actions func()
}

// BatchSelectionBar renders a restrained single-row batch selection bar with a 1px bottom hairline.
func BatchSelectionBar(opts BatchSelectionBarOptions) ui.Element {
	skin := ActiveSkin()
	bar := ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.MinHeight(34),
		s.Padding(4, 12),
		s.Gap(6),
		s.NoShrink(true),
		s.BorderColor(s.Palette.Border),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.Background(sk.Colors.Surface),
			s.BorderWidth(0, 0, sk.Shape.Divider, 0),
			s.BorderColor(sk.Colors.Border),
		)
	}))

	bar.Children(func() {
		if opts.Count != nil {
			Caption(opts.Count).Style(s.Grow(1), s.SingleLine(true))
		}
		if opts.Actions != nil {
			ui.Row().BaseStyle(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Gap(2),
				s.NoShrink(true),
			).Children(opts.Actions)
		}
	})
	return bar
}

// SelectionCheck renders a compact 16px rounded selection checkbox for multi-select rows.
func SelectionCheck(checked func() bool, onToggle func(), label string) ui.Element {
	skin := ActiveSkin()
	btn := ui.ButtonBase().BaseStyle(
		s.Width(16),
		s.Height(16),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.FocusVisible(s.BorderColor(s.Palette.Focus)),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		if checked != nil && checked() {
			return s.Of(
				s.Radius(sk.Shape.RadiusXS),
				s.Background(sk.Colors.Primary),
				s.BorderWidth(sk.Shape.Border),
				s.BorderColor(sk.Colors.Primary),
				s.TextColor(sk.Colors.OnPrimary),
			)
		}
		return s.Of(
			s.Radius(sk.Shape.RadiusXS),
			s.Background(sk.Colors.Surface),
			s.BorderWidth(sk.Shape.Border),
			s.BorderColor(sk.Colors.BorderStrong),
			s.Hover(s.BorderColor(sk.Colors.Text)),
		)
	}))
	if label != "" {
		btn.Label(label)
	}
	if onToggle != nil {
		btn.OnClick(onToggle)
	}
	btn.Children(func() {
		ui.Show(checked, func() {
			Icon(ds.IconCheck, 11)
		})
	})
	return btn
}
