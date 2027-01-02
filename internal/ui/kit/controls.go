package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/ui/ds"
)

// SelectOption configures Select or SelectNamed.
type SelectOption func(*selectConfig)

type selectConfig struct {
	label       string
	placeholder string
	disabled    func() bool
}

// WithSelectLabel sets the accessible label on a Select.
func WithSelectLabel(label string) SelectOption {
	return func(c *selectConfig) { c.label = label }
}

// WithSelectPlaceholder sets the fallback label when no option is selected.
func WithSelectPlaceholder(text string) SelectOption {
	return func(c *selectConfig) { c.placeholder = text }
}

// WithSelectDisabled binds a reactive disabled predicate to a Select.
func WithSelectDisabled(fn func() bool) SelectOption {
	return func(c *selectConfig) { c.disabled = fn }
}

// Select renders a dropdown selector backed by MaterialField (trigger) and MaterialPopover (menu).
func Select[V ui.ListValue[string]](selected *ui.Signal[string], options V, opts ...SelectOption) ui.Element {
	return SelectNamed(selected, options, nil, opts...)
}

// SelectNamed renders a dropdown selector showing localized display labels for raw option values.
func SelectNamed[V ui.ListValue[string]](selected *ui.Signal[string], options V, name func(string) string, opts ...SelectOption) ui.Element {
	var cfg selectConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	skin := ActiveSkin()
	display := func(v string) string {
		if v == "" && cfg.placeholder != "" {
			return cfg.placeholder
		}
		if name != nil {
			return name(v)
		}
		return v
	}

	sel := ui.SelectBase(selected)
	if cfg.label != "" {
		sel.Trigger.Label(cfg.label)
	}
	if cfg.disabled != nil {
		sel.Trigger.Disabled(cfg.disabled)
	}

	ds.ApplySurfaceWith(sel.Trigger, skin, ds.MaterialField, ds.SurfaceOptions{
		Interactive: true,
		SkipTexture: true,
		SkipFrame:   true,
	})
	sel.Trigger.BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Padding(0, 10),
		s.MinWidth(120),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.FocusVisible(s.BorderColor(s.Palette.Focus)),
		s.Disabled(s.Opacity(0.48), s.Cursor(s.CursorDefault)),
	)
	sel.Trigger.Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.Height(sk.Size.ControlMD),
			s.Radius(sk.Shape.RadiusMD),
			s.FontSize(sk.Text.Base),
			s.TextColor(sk.Colors.Text),
		)
	})).Children(func() {
		ui.Text(func() string { return display(selected.Get()) }).BaseStyle(
			s.Grow(1),
			s.SingleLine(true),
		)
		Icon(ds.IconChevronDown, 14).Style(s.TextColor(s.Palette.TextMuted))
	})

	sel.Popup(func(panel ui.Element) {
		ds.ApplySurface(panel, skin, ds.MaterialPopover)
		panel.BaseStyle(
			s.Direction(s.Vertical),
			s.Padding(4),
			s.Gap(2),
			s.MinWidth(140),
			s.MaxHeight(280),
			s.Overflow(s.Scroll),
			ds.TransitionPanel(),
			s.Enter(s.Opacity(0), s.Y(-4)),
			s.Exit(s.Opacity(0), s.Y(-4)),
		)
		panel.Style(s.Radius(func() float32 { return resolveSkin(skin.Get()).Shape.RadiusLG }))
		for _, opt := range readStringList(options) {
			v := opt
			label := display(v)
			item := sel.Item(v).Label(label)
			item.BaseStyle(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Gap(8),
				s.Padding(0, 8),
				s.Cursor(s.CursorPointer),
				s.Focused(s.Background(s.Palette.SurfaceHover)),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
				s.Checked(s.Background(s.Palette.Selection)),
			)
			item.Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(
					s.MinHeight(sk.Size.ControlSM),
					s.Radius(ds.ConcentricRadius(sk.Shape.RadiusLG, 4)),
					s.FontSize(sk.Text.Base),
					s.TextColor(sk.Colors.Text),
					s.Hover(s.Background(sk.Colors.Hover)),
				)
			})).Children(func() {
				ui.Text(label).BaseStyle(s.Grow(1), s.SingleLine(true))
				ui.Show(func() bool { return selected.Get() == v }, func() {
					Icon(ds.IconCheck, 14).Style(s.NoShrink(true), s.TextColor(s.Palette.Text))
				})
			})
		}
	})

	return sel.Trigger
}

func readStringList[V ui.ListValue[string]](v V) []string {
	switch x := any(v).(type) {
	case []string:
		return x
	case func() []string:
		if x != nil {
			return x()
		}
	case *ui.Signal[[]string]:
		if x != nil {
			return x.Peek()
		}
	case *ui.Memo[[]string]:
		if x != nil {
			return x.Peek()
		}
	case *ui.Async[[]string]:
		if x != nil {
			return x.Peek()
		}
	}
	return nil
}

// Checkbox renders a themed checkbox toggling checked, with an optional inline label.
func Checkbox(checked *ui.Signal[bool], label string) ui.Element {
	return renderCheckbox(checked, label, false)
}

// CheckboxDisabled renders a themed checkbox that can be locked in a disabled state.
func CheckboxDisabled(checked *ui.Signal[bool], label string, disabled bool) ui.Element {
	return renderCheckbox(checked, label, disabled)
}

func renderCheckbox(checked *ui.Signal[bool], label string, disabled bool) ui.Element {
	skin := ActiveSkin()
	cursor := s.CursorPointer
	if disabled {
		cursor = s.CursorDefault
	}
	row := ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Cursor(cursor),
	)
	row.Children(func() {
		box := ui.CheckboxBase(checked).BaseStyle(
			s.Width(16),
			s.Height(16),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.NoShrink(true),
			s.Cursor(cursor),
			ds.TransitionHover(),
			s.FocusVisible(s.BorderColor(s.Palette.Focus)),
			s.Disabled(s.Opacity(0.45), s.Cursor(s.CursorDefault)),
		).Style(
			s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(
					s.Radius(sk.Shape.RadiusXS),
					s.Background(sk.Colors.Surface),
					s.BorderWidth(sk.Shape.Border),
					s.BorderColor(sk.Colors.BorderStrong),
					s.Hover(s.BorderColor(sk.Colors.Text)),
					s.Checked(
						s.Background(sk.Colors.Primary),
						s.BorderColor(sk.Colors.Primary),
						s.TextColor(sk.Colors.OnPrimary),
					),
				)
			}),
		)
		if disabled {
			box.Disabled(true)
		}
		if label != "" {
			box.Label(label)
		}
		box.Children(func() {
			ui.Show(checked, func() {
				Icon(ds.IconCheck, 11)
			})
		})
		if label != "" {
			txt := ui.Text(label).BaseStyle(
				s.TextColor(s.Palette.Text),
			).Style(
				s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.Base }),
			)
			box.LabelledBy(txt)
		}
	})
	return row
}

// Switch renders a compact toggle switch with animated thumb glide and optional inline label.
func Switch(on *ui.Signal[bool], label string) ui.Element {
	skin := ActiveSkin()
	row := ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Cursor(s.CursorPointer),
	)
	row.Children(func() {
		track := ui.SwitchBase(on).BaseStyle(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.NoShrink(true),
			s.Cursor(s.CursorPointer),
			ds.TransitionSwitch(),
			s.FocusVisible(s.BorderWidth(1), s.BorderColor(s.Palette.Focus)),
			s.Disabled(s.Opacity(0.45), s.Cursor(s.CursorDefault)),
		).Style(
			s.Width(30),
			s.Height(16),
			s.Padding(2),
			s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(
					s.Radius(sk.Shape.RadiusPill),
					s.Background(sk.Colors.SwitchTrack),
					s.Checked(s.Background(sk.Colors.Primary)),
				)
			}),
		)
		if label != "" {
			track.Label(label)
		}
		track.Children(func() {
			ui.Box().BaseStyle(
				s.NoShrink(true),
				ds.TransitionSwitch(),
			).Style(
				s.Width(12),
				s.Height(12),
				s.Dynamic(func() s.Attr {
					sk := resolveSkin(skin.Get())
					tx := float32(0)
					thumb := sk.Colors.SwitchThumb
					if on.Get() {
						tx = 14
						thumb = sk.Colors.OnPrimary
					}
					return s.Of(
						s.Radius(sk.Shape.RadiusPill),
						s.Background(thumb),
						s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: sk.Colors.Shadow}),
						s.X(tx),
					)
				}),
			)
		})
		if label != "" {
			txt := ui.Text(label).BaseStyle(
				s.TextColor(s.Palette.Text),
			).Style(
				s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.Base }),
			)
			track.LabelledBy(txt)
		}
	})
	return row
}
