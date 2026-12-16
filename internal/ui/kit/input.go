package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/ui/ds"
)

// InputOption configures TextInput, SearchField, or TextArea.
type InputOption func(*inputConfig)

type inputConfig struct {
	placeholder string
	label       string
	onSubmit    func()
	onChange    func()
	mono        bool
	password    bool
	readOnly    bool
	disabled    func() bool
	minLines    int
	maxLines    int
}

// WithPlaceholder sets the placeholder text on an input.
func WithPlaceholder(text string) InputOption {
	return func(c *inputConfig) { c.placeholder = text }
}

// WithInputLabel sets the accessible label on an input.
func WithInputLabel(label string) InputOption {
	return func(c *inputConfig) { c.label = label }
}

// WithOnSubmit sets the Enter / Cmd+Enter submit callback on an input.
func WithOnSubmit(fn func()) InputOption {
	return func(c *inputConfig) { c.onSubmit = fn }
}

// WithOnChange sets the user-edit callback on an input.
func WithOnChange(fn func()) InputOption {
	return func(c *inputConfig) { c.onChange = fn }
}

// WithMono switches the input to the active skin's monospace font.
func WithMono() InputOption {
	return func(c *inputConfig) { c.mono = true }
}

// WithPassword masks input text when true.
func WithPassword(on bool) InputOption {
	return func(c *inputConfig) { c.password = on }
}

// WithReadOnly marks an input read-only while preserving selection and copy.
func WithReadOnly(on bool) InputOption {
	return func(c *inputConfig) { c.readOnly = on }
}

// WithInputDisabled binds a reactive disabled predicate to an input.
func WithInputDisabled(fn func() bool) InputOption {
	return func(c *inputConfig) { c.disabled = fn }
}

// WithLines sets auto-sizing min/max line bounds on a TextArea.
func WithLines(minLines, maxLines int) InputOption {
	return func(c *inputConfig) { c.minLines, c.maxLines = minLines, maxLines }
}

func fieldBaseStyle(skin *ui.Signal[*ds.ResolvedSkin], mono bool, multiLine bool) s.Attr {
	return s.Of(
		s.TextColor(s.Palette.Text),
		s.PlaceholderColor(s.Palette.TextMuted),
		ds.TransitionHover(),
		s.Focused(s.BorderColor(s.Palette.Focus)),
		s.FocusWithin(s.BorderColor(s.Palette.Focus)),
		s.Invalid(s.BorderColor(s.Palette.Danger)),
		s.Disabled(s.Opacity(0.48)),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			attrs := []s.Attr{
				s.Radius(sk.Shape.RadiusMD),
				s.FontSize(sk.Text.Base),
			}
			if !multiLine {
				attrs = append(attrs, s.MinHeight(sk.Size.ControlMD), s.Padding(0, 10))
			} else {
				attrs = append(attrs, s.Padding(8, 10))
			}
			if mono {
				attrs = append(attrs, s.Font(sk.Font.Mono), s.FontSize(sk.Text.SM))
			}
			return s.Of(attrs...)
		}),
	)
}

// TextInput renders a single-line text input backed by MaterialField.
func TextInput(value *ui.Signal[string], opts ...InputOption) *ui.TextInputElement {
	var cfg inputConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	skin := ActiveSkin()
	el := ui.TextInput(value)
	if cfg.placeholder != "" {
		el.Placeholder(cfg.placeholder)
	}
	if cfg.label != "" {
		el.Label(cfg.label)
	}
	if cfg.onSubmit != nil {
		el.OnSubmit(cfg.onSubmit)
	}
	if cfg.onChange != nil {
		el.OnChange(cfg.onChange)
	}
	if cfg.password {
		el.Password(true)
	}
	if cfg.readOnly {
		el.ReadOnly(true)
	}
	if cfg.disabled != nil {
		el.Disabled(cfg.disabled)
	}

	ds.ApplySurfaceWith(el.Element, skin, ds.MaterialField, ds.SurfaceOptions{
		SkipTexture: true,
		SkipFrame:   true,
	})
	el.Style(fieldBaseStyle(skin, cfg.mono, false))
	return el
}

// SearchField renders a 32px single-line search box with a 16px muted icon and clear control
// matching original Kitter's kit::search_input.
func SearchField(query *ui.Signal[string], opts ...InputOption) ui.Element {
	var cfg inputConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	skin := ActiveSkin()
	box := ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Width(s.Fill),
		s.Padding(0, 10),
		ds.TransitionHover(),
		s.FocusWithin(s.BorderColor(s.Palette.Focus)),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.Height(sk.Size.ControlMD),
			s.Radius(sk.Shape.RadiusMD),
		)
	}))
	ds.ApplySurfaceWith(box, skin, ds.MaterialField, ds.SurfaceOptions{
		SkipTexture: true,
		SkipFrame:   true,
	})

	box.Children(func() {
		Icon(ds.IconSearch, 16).Style(s.TextColor(s.Palette.TextMuted))
		el := ui.TextInput(query)
		if cfg.placeholder != "" {
			el.Placeholder(cfg.placeholder)
		}
		if cfg.label != "" {
			el.Label(cfg.label)
		}
		if cfg.onSubmit != nil {
			el.OnSubmit(cfg.onSubmit)
		}
		if cfg.onChange != nil {
			el.OnChange(cfg.onChange)
		}
		if cfg.disabled != nil {
			el.Disabled(cfg.disabled)
		}
		el.Style(
			s.Grow(1),
			s.MinWidth(0),
			s.Height(s.Fill),
			s.Padding(0),
			s.Background(s.Transparent),
			s.BorderWidth(0),
			s.TextColor(s.Palette.Text),
			s.PlaceholderColor(s.Palette.TextMuted),
			s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.Base }),
		)
		ui.Show(func() bool { return query != nil && query.Get() != "" }, func() {
			clearBtn := ui.ButtonBase().Label("Clear").OnClick(func() {
				if query != nil {
					query.Set("")
				}
				if cfg.onChange != nil {
					cfg.onChange()
				}
			}).BaseStyle(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Width(18),
				s.Height(18),
				s.Radius(999),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
			)
			clearBtn.Children(func() {
				Icon(ds.IconX, 11).Style(s.TextColor(s.Palette.TextMuted))
			})
		})
	})
	return box
}

// TextArea renders a multi-line text input backed by MaterialField.
func TextArea(value *ui.Signal[string], opts ...InputOption) *ui.TextAreaElement {
	var cfg inputConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	skin := ActiveSkin()
	el := ui.TextArea(value)
	if cfg.placeholder != "" {
		el.Placeholder(cfg.placeholder)
	}
	if cfg.label != "" {
		el.Label(cfg.label)
	}
	if cfg.onSubmit != nil {
		el.OnSubmit(cfg.onSubmit)
	}
	if cfg.onChange != nil {
		el.OnChange(cfg.onChange)
	}
	if cfg.readOnly {
		el.ReadOnly(true)
	}
	if cfg.disabled != nil {
		el.Disabled(cfg.disabled)
	}
	if cfg.minLines > 0 || cfg.maxLines > 0 {
		el.Lines(cfg.minLines, cfg.maxLines)
	}

	ds.ApplySurfaceWith(el.Element, skin, ds.MaterialField, ds.SurfaceOptions{
		SkipTexture: true,
		SkipFrame:   true,
	})
	el.Style(fieldBaseStyle(skin, cfg.mono, true))
	return el
}
