package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Form arranges Fields vertically with restrained spacing.
func Form(fn func()) ui.Element {
	return ui.Column().BaseStyle(
		s.Width(s.Fill),
		s.Gap(16),
	).Children(fn)
}

// FieldOption configures a Field.
type FieldOption func(*fieldConfig)

type fieldConfig struct {
	description string
	errMsg      func() string
	required    bool
}

// WithDescription displays helper copy beneath a field's control.
func WithDescription(text string) FieldOption {
	return func(c *fieldConfig) { c.description = text }
}

// WithFieldError binds a reactive validation error string to a field.
func WithFieldError(fn func() string) FieldOption {
	return func(c *fieldConfig) { c.errMsg = fn }
}

// WithFieldErrorSignal binds a *ui.Signal[string] validation error to a field.
func WithFieldErrorSignal(sig *ui.Signal[string]) FieldOption {
	return func(c *fieldConfig) {
		if sig != nil {
			c.errMsg = sig.Get
		}
	}
}

// WithRequired marks a field with a subtle required indicator.
func WithRequired(on bool) FieldOption {
	return func(c *fieldConfig) { c.required = on }
}

// Field pairs an accessible label, control body, optional helper copy, and validation error.
func Field(label string, control func(), opts ...FieldOption) ui.Element {
	var cfg fieldConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	skin := ActiveSkin()

	f := ui.Field(label, control).Style(
		s.Width(s.Fill),
		s.Gap(6),
	)
	if cfg.description != "" {
		f.Description(cfg.description)
	}
	if cfg.errMsg != nil {
		f.Error(cfg.errMsg)
	}
	if cfg.required {
		f.Style(s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.FontSize(sk.Text.Base)
		}))
	}
	return f.Element
}

// FieldError renders a standalone reactive validation error message in Danger color,
// collapsed cleanly when empty.
func FieldError[V ui.StringValue](msg V) ui.Element {
	skin := ActiveSkin()
	isEmpty := func() bool { return readStringVal(msg) == "" }
	return ui.Text(msg).BaseStyle(
		s.TextColor(s.Palette.Danger),
	).Style(
		s.Collapse(isEmpty),
		s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.SM }),
	)
}

func readStringVal[V ui.StringValue](v V) string {
	switch x := any(v).(type) {
	case string:
		return x
	case func() string:
		if x != nil {
			return x()
		}
	case *ui.Signal[string]:
		if x != nil {
			return x.Get()
		}
	case *ui.Memo[string]:
		if x != nil {
			return x.Get()
		}
	case *ui.Async[string]:
		if x != nil {
			return x.Get()
		}
	}
	return ""
}

// FormFooter renders a top 1px hairline divider above a right-aligned action bar.
func FormFooter(actions func()) ui.Element {
	return ui.Column().BaseStyle(
		s.Width(s.Fill),
		s.Gap(12),
		s.MarginTop(4),
	).Children(func() {
		Divider()
		ui.Row().BaseStyle(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Justify(s.End),
			s.Align(s.Center),
			s.Gap(8),
		).Children(actions)
	})
}
