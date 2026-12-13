package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/ui/ds"
)

// VirtualList wraps MyGO's virtualized ui.List with theme-consistent selection colors,
// full-width growth, and default estimated row height from the active skin.
func VirtualList[T any, K comparable, V ui.ListValue[T]](
	items V,
	key func(T) K,
	row func(item T, r ui.ListRow),
) *ui.ListElement[T, K] {
	skin := ActiveSkin()
	sk := resolveSkin(skin.Peek())
	return ui.List(items, key, row).
		EstimatedRowHeight(sk.Size.RowHeight).
		SelectionColor(s.Palette.Selection).
		SelectionTextColor(s.Palette.Text).
		Style(s.Width(s.Fill), s.Grow(1))
}

// ListRowOptions configures a reusable ListRow.
type ListRowOptions struct {
	Selected func() bool
	Height   float32
	OnClick  func()
	Content  func()
	Actions  func()
}

// ListRow renders an interactive list item supporting Group + GroupHover inline actions
// and declarative Selected/Hover/FocusVisible states without manual hover signals.
func ListRow(opts ListRowOptions) ui.Element {
	skin := ActiveSkin()

	row := ui.Row().Group().BaseStyle(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(8),
		s.Padding(4, 10),
		ds.TransitionHover(),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.FocusVisible(s.BorderWidth(1), s.BorderColor(s.Palette.Focus)),
	).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			minH := opts.Height
			if minH <= 0 {
				minH = sk.Size.RowHeight
			}
			attrs := []s.Attr{
				s.MinHeight(minH),
				s.Radius(sk.Shape.RadiusMD),
			}
			if opts.OnClick != nil {
				attrs = append(attrs, s.Cursor(s.CursorPointer))
			}
			if opts.Selected != nil && opts.Selected() {
				mat := sk.Material(ds.MaterialState)
				bg := sk.Colors.Selected
				if mat.HasFill {
					bg = mat.FillColor
				}
				attrs = append(attrs,
					s.Background(bg),
					s.Hover(s.Background(bg)),
				)
				if len(mat.Shadows) > 0 {
					attrs = append(attrs, s.Shadow(mat.Shadows))
				}
			}
			return s.Of(attrs...)
		}),
	)

	if opts.OnClick != nil {
		row.OnClick(opts.OnClick)
	}

	row.Children(func() {
		if opts.Content != nil {
			ui.Row().BaseStyle(
				s.Direction(s.Horizontal),
				s.Grow(1),
				s.Align(s.Center),
				s.Gap(8),
				s.Overflow(s.Clip),
			).Children(opts.Content)
		}
		if opts.Actions != nil {
			ui.Row().BaseStyle(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Gap(4),
				s.NoShrink(true),
				s.Opacity(0),
				s.GroupHover(s.Opacity(1)),
				s.GroupFocusWithin(s.Opacity(1)),
				ds.TransitionHover(),
			).Children(opts.Actions)
		}
	})
	return row
}

// DropLine renders a 2px accent insertion guide line for drag-and-drop reordering.
func DropLine[V s.BoolValue](visible V) ui.Element {
	skin := ActiveSkin()
	return ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Height(6),
		s.Align(s.Center),
		s.NoShrink(true),
		s.Opacity(0),
		ds.TransitionHover(),
	).Style(
		s.When(visible, s.Opacity(1)),
	).IgnoreInput(true).Children(func() {
		ui.Box().BaseStyle(
			s.Width(6),
			s.Height(6),
			s.NoShrink(true),
			s.Background(s.Palette.Accent),
		).Style(
			s.Radius(func() float32 { return resolveSkin(skin.Get()).Shape.RadiusPill }),
		)
		ui.Box().BaseStyle(
			s.Grow(1),
			s.Height(2),
			s.Background(s.Palette.Accent),
			s.Radius(1),
		)
	})
}

// FileTreeRowOptions configures a FileTreeRow for skill/project file browsers.
type FileTreeRowOptions struct {
	Name     string
	Depth    int
	IsDir    bool
	Expanded func() bool
	Selected func() bool
	OnClick  func()
	Trailing func()
	Actions  func()
}

// FileTreeRow renders an indented directory or file row with animated disclosure chevron,
// monochrome folder/file icon, selected state, and GroupHover inline actions.
func FileTreeRow(opts FileTreeRowOptions) ui.Element {
	skin := ActiveSkin()
	indent := float32(max(0, opts.Depth)) * 14

	return ListRow(ListRowOptions{
		Selected: opts.Selected,
		OnClick:  opts.OnClick,
		Actions:  opts.Actions,
		Content: func() {
			ui.Row().BaseStyle(
				s.Direction(s.Horizontal),
				s.Grow(1),
				s.Align(s.Center),
				s.Gap(6),
				s.PaddingLeft(indent),
				s.Overflow(s.Clip),
			).Children(func() {
				if opts.IsDir {
					Icon(ds.IconChevronRight, 14).Style(
						s.TextColor(s.Palette.TextMuted),
						ds.TransitionSwitch(),
						s.Dynamic(func() s.Attr {
							if opts.Expanded != nil && opts.Expanded() {
								return s.Rotate(90)
							}
							return s.Rotate(0)
						}),
					)
					ui.Dynamic(func() {
						ic := ds.IconFolder
						if opts.Expanded != nil && opts.Expanded() {
							ic = ds.IconFolderOpen
						}
						Icon(ic, 16).Style(s.TextColor(s.Palette.TextMuted))
					})
				} else {
					ui.Box().BaseStyle(s.Width(14), s.Height(14), s.NoShrink(true))
					Icon(ds.IconFile, 16).Style(s.TextColor(s.Palette.TextMuted))
				}

				ui.Text(opts.Name).BaseStyle(
					s.Grow(1),
					s.SingleLine(true),
					s.TextColor(s.Palette.Text),
				).Style(s.Dynamic(func() s.Attr {
					sk := resolveSkin(skin.Get())
					return s.Of(s.Font(sk.Font.Mono), s.FontSize(sk.Text.SM))
				}))

				if opts.Trailing != nil {
					ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(opts.Trailing)
				}
			})
		},
	})
}
