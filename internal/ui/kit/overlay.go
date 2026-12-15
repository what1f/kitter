package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/ui/ds"
)

// Dialog presents a modal panel backed by MaterialDialog over a themed backdrop scrim.
func Dialog(open *ui.Signal[bool], title string, body func(), footer ...func()) {
	DialogSized(open, 420, title, body, footer...)
}

// DialogSized presents a modal panel with exact width (420 / 520 / 600) matching original Kitter.
func DialogSized(open *ui.Signal[bool], width float32, title string, body func(), footer ...func()) {
	if width <= 0 {
		width = 420
	}
	skin := ActiveSkin()
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.BaseStyle(
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Padding(24),
		).Style(
			s.Background(func() s.Color { return resolveSkin(skin.Get()).Colors.Overlay }),
		)

		ds.ApplySurface(panel, skin, ds.MaterialDialog)
		panel.Label(title).BaseStyle(
			s.Direction(s.Vertical),
			s.Width(width),
			s.MaxHeight(680),
			s.Overflow(s.Clip),
			ds.TransitionPanel(),
			s.Enter(s.Opacity(0), s.Scale(0.97), s.Y(6)),
			s.Exit(s.Opacity(0), s.Scale(0.97), s.Y(6)),
		).Style(
			s.Radius(func() float32 { return resolveSkin(skin.Get()).Shape.RadiusModal }),
		)

		// Modal header (min_h 52, pl 20, pr 16, pt 16)
		ui.Row().BaseStyle(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.MinHeight(52),
			s.Padding(16, 16, 0, 20),
			s.Align(s.Center),
			s.Gap(8),
			s.NoShrink(true),
		).Children(func() {
			Heading(title).Style(s.Grow(1), s.SingleLine(true))
			IconButton(ds.IconX, "Close", func() { open.Set(false) }, WithSize(SizeSM))
		})

		if body != nil {
			ui.Column().BaseStyle(
				s.Width(s.Fill),
				s.Padding(16, 20, 20, 20),
				s.Gap(12),
			).Children(body)
		}

		if len(footer) > 0 && footer[0] != nil {
			ui.Row().BaseStyle(
				s.Direction(s.Horizontal),
				s.Width(s.Fill),
				s.Padding(12, 16),
				s.Justify(s.End),
				s.Align(s.Center),
				s.Gap(8),
				s.BorderWidth(1, 0, 0, 0),
				s.BorderColor(s.Palette.Border),
				s.NoShrink(true),
			).Children(footer[0])
		}
	})
}

// ConfirmDialogOptions configures ConfirmDialog.
type ConfirmDialogOptions struct {
	Title        string
	Message      string
	ConfirmLabel string
	CancelLabel  string
	Danger       bool
	OnConfirm    func()
	OnCancel     func()
}

// ConfirmDialog presents a focused confirmation dialog with Cancel and Confirm actions.
func ConfirmDialog(open *ui.Signal[bool], opts ConfirmDialogOptions) {
	cancelLabel := opts.CancelLabel
	if cancelLabel == "" {
		cancelLabel = "Cancel"
	}
	confirmLabel := opts.ConfirmLabel
	if confirmLabel == "" {
		confirmLabel = "Confirm"
	}
	variant := ButtonPrimary
	if opts.Danger {
		variant = ButtonDanger
	}

	Dialog(open, opts.Title, func() {
		if opts.Message != "" {
			SecondaryText(opts.Message)
		}
	}, func() {
		GhostButton(cancelLabel, func() {
			open.Set(false)
			if opts.OnCancel != nil {
				opts.OnCancel()
			}
		})
		Button(confirmLabel, func() {
			open.Set(false)
			if opts.OnConfirm != nil {
				opts.OnConfirm()
			}
		}, WithVariant(variant))
	})
}

// Popover attaches a themed floating panel backed by MaterialPopover to anchor.
func Popover(anchor ui.Element, open *ui.Signal[bool], content func(), place ...ui.Placement) {
	skin := ActiveSkin()
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		ds.ApplySurface(panel, skin, ds.MaterialPopover)
		panel.BaseStyle(
			s.Direction(s.Vertical),
			s.Padding(12),
			s.Gap(8),
			s.MinWidth(180),
			s.Overflow(s.Clip),
			ds.TransitionPanel(),
			s.Enter(s.Opacity(0), s.Y(-4)),
			s.Exit(s.Opacity(0), s.Y(-4)),
		).Style(
			s.Radius(func() float32 { return resolveSkin(skin.Get()).Shape.RadiusLG }),
		)
		if content != nil {
			content()
		}
	}, place...)
}

// MenuPopover attaches a compact themed dropdown menu panel backed by MaterialPopover.
// Matches kit.Select and kit.ContextMenu (4px outer padding, 2px row gap, concentric inner radius).
func MenuPopover(anchor ui.Element, open *ui.Signal[bool], content func(), place ...ui.Placement) {
	skin := ActiveSkin()
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		ds.ApplySurface(panel, skin, ds.MaterialPopover)
		panel.BaseStyle(
			s.Direction(s.Vertical),
			s.Padding(4),
			s.Gap(2),
			s.MinWidth(180),
			s.Overflow(s.Clip),
			ds.TransitionPanel(),
			s.Enter(s.Opacity(0), s.Y(-4)),
			s.Exit(s.Opacity(0), s.Y(-4)),
		).Style(
			s.Radius(func() float32 { return resolveSkin(skin.Get()).Shape.RadiusLG }),
		)
		if content != nil {
			content()
		}
	}, place...)
}

// ContextMenuItem describes a single entry in a kit.ContextMenu.
type ContextMenuItem struct {
	Label     string
	Icon      ds.IconName
	Danger    bool
	Disabled  bool
	Checked   bool
	Separator bool
	OnClick   func()
}

// ContextMenu attaches a skin-styled popover context menu (backed by MaterialPopover)
// to target. The build function runs each time the menu opens.
func ContextMenu(target ui.Element, build func() []ContextMenuItem) ui.Element {
	skin := ActiveSkin()
	open := ui.NewSignal(false)
	menu := ui.ContextMenuBase(target, open)

	menu.Popup(func(panel ui.Element) {
		ds.ApplySurface(panel, skin, ds.MaterialPopover)
		panel.BaseStyle(
			s.Direction(s.Vertical),
			s.Padding(4),
			s.Gap(2),
			s.MinWidth(168),
			s.MaxWidth(280),
			s.Overflow(s.Clip),
			ds.TransitionPanel(),
			s.Enter(s.Opacity(0), s.Scale(0.98)),
			s.Exit(s.Opacity(0), s.Scale(0.98)),
		).Style(
			s.Radius(func() float32 { return resolveSkin(skin.Get()).Shape.RadiusLG }),
		)
		if build == nil {
			return
		}
		for _, entry := range build() {
			if entry.Separator {
				menu.Separator().BaseStyle(
					s.Width(s.Fill),
					s.Height(1),
					s.Margin(3, 6),
					s.Background(s.Palette.Border),
				)
				continue
			}
			it := entry
			row := menu.Item().Label(it.Label).Disabled(it.Disabled)
			if it.OnClick != nil {
				row.OnClick(func() {
					menu.Close()
					it.OnClick()
				})
			}
			row.BaseStyle(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Gap(8),
				s.Padding(0, 8),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
				s.Focused(s.Background(s.Palette.SurfaceHover)),
				s.Disabled(s.Opacity(0.45), s.Cursor(s.CursorDefault)),
			).Style(
				s.Dynamic(func() s.Attr {
					sk := resolveSkin(skin.Get())
					col := sk.Colors.Text
					if it.Danger {
						col = sk.Colors.Danger
					}
					return s.Of(
						s.MinHeight(sk.Size.ControlSM),
						s.Radius(ds.ConcentricRadius(sk.Shape.RadiusLG, 4)),
						s.FontSize(sk.Text.Base),
						s.TextColor(col),
						s.Hover(s.Background(sk.Colors.Hover)),
					)
				}),
			).Children(func() {
				if it.Icon != "" {
					Icon(it.Icon, 14).Style(s.NoShrink(true), s.Dynamic(func() s.Attr {
						sk := resolveSkin(skin.Get())
						ic := sk.Colors.Secondary
						if it.Danger {
							ic = sk.Colors.Danger
						}
						return s.TextColor(ic)
					}))
				}
				ui.Text(it.Label).BaseStyle(s.Grow(1), s.SingleLine(true))
				if it.Checked {
					Icon(ds.IconCheck, 14).Style(s.NoShrink(true), s.TextColor(s.Palette.Text))
				}
			})
		}
	})
	return target
}

// ContextMenuNative attaches a standard MyGO menu to target when native system menus are preferred.
func ContextMenuNative(target ui.Element, build func(m *ui.Menu)) ui.Element {
	return target.PopoverMenu(build)
}

// ToastHost mounts a skin-styled toast viewport in the bottom-right corner of the window.
// Call once near the root of the window view.
func ToastHost() {
	skin := ActiveSkin()
	ui.ToastViewportBase(func(v ui.Element) {
		v.BaseStyle(
			s.Position(s.Absolute),
			s.Right(16),
			s.Bottom(16),
			s.Gap(8),
			s.Align(s.End),
		)
	}, func(t ui.ToastParts) {
		ds.ApplySurface(t.Root, skin, ds.MaterialPopover)
		t.Root.BaseStyle(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Gap(10),
			s.Padding(10, 12),
			s.MinWidth(220),
			s.MaxWidth(380),
			ds.TransitionPanel(),
			s.Enter(s.Opacity(0), s.Y(8)),
			s.Exit(s.Opacity(0), s.Y(8)),
		).Style(
			s.Radius(func() float32 { return resolveSkin(skin.Get()).Shape.RadiusLG }),
		)

		tone := ToneAccent
		if t.Type == "error" {
			tone = ToneDanger
		} else if t.Type == "success" {
			tone = ToneSuccess
		} else if t.Type == "warning" {
			tone = ToneWarning
		}
		StatusDot(tone, 8)

		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			if t.Title != "" {
				Text(t.Title).Style(s.FontWeight(s.Medium))
			}
			if t.Description != "" {
				MutedText(t.Description)
			}
		})

		if t.Action != "" {
			t.ActionButton().BaseStyle(
				s.Padding(4, 8),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
			).Style(
				s.Dynamic(func() s.Attr {
					sk := resolveSkin(skin.Get())
					return s.Of(
						s.Radius(sk.Shape.RadiusSM),
						s.TextColor(sk.Colors.Accent),
						s.FontSize(sk.Text.SM),
						s.FontWeight(s.Medium),
					)
				}),
			).Children(func() {
				ui.Text(t.Action).BaseStyle(s.NoWrap(true))
			})
		}

		t.CloseButton().Label("Dismiss").BaseStyle(
			s.Width(22),
			s.Height(22),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Radius(4),
			s.Cursor(s.CursorPointer),
			s.TextColor(s.Palette.TextMuted),
			s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
		).Children(func() {
			Icon(ds.IconX, 12)
		})
	})
}

// Notify displays a brief informational toast on the active window.
func Notify(title string) {
	if c := ui.Current(); c != nil {
		c.AddToast(ui.Toast{Title: title})
	}
}

// NotifyError displays an error-toned toast on the active window.
func NotifyError(title, description string) {
	if c := ui.Current(); c != nil {
		c.AddToast(ui.Toast{Title: title, Description: description, Type: "error"})
	}
}

// NotifyAction displays a toast with an interactive action button.
func NotifyAction(title, action string, onAction func()) {
	if c := ui.Current(); c != nil {
		c.ToastAction(title, action, onAction)
	}
}

// Tooltip attaches a themed tooltip to el and returns el for fluent chaining.
func Tooltip[V ui.StringValue](el ui.Element, text V) ui.Element {
	return el.Tooltip(text)
}
