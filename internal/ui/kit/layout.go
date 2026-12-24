package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/ui/ds"
)

// WindowShell arranges a fixed-width MaterialSidebar beside a 1px hairline divider
// and a MaterialContent primary region.
func WindowShell(sidebar func(), content func()) ui.Element {
	skin := ActiveSkin()
	shell := ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Overflow(s.Clip),
	)
	ds.ApplySurface(shell, skin, ds.MaterialWindow)

	shell.Children(func() {
		side := ui.Column().BaseStyle(
			s.Height(s.Fill),
			s.NoShrink(true),
			s.Overflow(s.Clip),
		).Style(
			s.Width(func() s.Length { return s.Px(resolveSkin(skin.Get()).Size.SidebarW) }),
			s.TextColor(func() s.Color { return resolveSkin(skin.Get()).Colors.SidebarText }),
		)
		ds.ApplySurface(side, skin, ds.MaterialSidebar)
		side.Children(sidebar)

		VerticalDivider()

		main := ui.Column().BaseStyle(
			s.Grow(1),
			s.Height(s.Fill),
			s.Overflow(s.Clip),
		)
		ds.ApplySurface(main, skin, ds.MaterialContent)
		main.Children(func() {
			rightCaptionClearance()
			ui.Box().BaseStyle(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(content)
		})
	})
	return shell
}

// WindowShellResizable arranges a draggable split shell with sidebar + main content.
func WindowShellResizable(sidebarWidth *ui.Signal[float32], sidebar func(), content func()) *ui.SplitElement {
	skin := ActiveSkin()
	sp := SplitPane(sidebarWidth, func() {
		side := ui.Column().BaseStyle(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Overflow(s.Clip),
		).Style(
			s.TextColor(func() s.Color { return resolveSkin(skin.Get()).Colors.SidebarText }),
		)
		ds.ApplySurface(side, skin, ds.MaterialSidebar)
		side.Children(sidebar)
	}, func() {
		main := ui.Column().BaseStyle(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Overflow(s.Clip),
		)
		ds.ApplySurface(main, skin, ds.MaterialContent)
		main.Children(func() {
			rightCaptionClearance()
			ui.Box().BaseStyle(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip)).Children(content)
		})
	})
	ds.ApplySurface(sp.Element, skin, ds.MaterialWindow)
	return sp
}

// SidebarLayout renders the application sidebar with a 44px top drag clearance for
// macOS traffic lights, a primary navigation group at the top, and an optional bottom group (Settings).
func SidebarLayout(selected *ui.Signal[string], topItems func(), bottomItems ...func()) ui.Element {
	skin := ActiveSkin()
	return ui.Column().BaseStyle(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(0, 8, 8, 8),
	).Style(
		s.TextColor(func() s.Color { return resolveSkin(skin.Get()).Colors.SidebarText }),
	).Children(func() {
		sidebarTopClearance()

		prev := activeSidebarSelection
		activeSidebarSelection = selected
		defer func() { activeSidebarSelection = prev }()

		ui.Column().BaseStyle(
			s.Width(s.Fill),
			s.Gap(1),
		).Children(topItems)

		ui.Box().BaseStyle(s.Grow(1), s.Width(s.Fill)).DragWindow()

		if len(bottomItems) > 0 && bottomItems[0] != nil {
			ui.Column().BaseStyle(
				s.Width(s.Fill),
				s.MinHeight(46),
				s.Justify(s.Center),
				s.Gap(1),
				s.NoShrink(true),
			).Children(bottomItems[0])
		}
	})
}

var activeSidebarSelection *ui.Signal[string]

// Sidebar wraps primary navigation rows inside a vertical list (compatible with gallery and callers).
func Sidebar(selected *ui.Signal[string], fn func()) ui.Element {
	skin := ActiveSkin()
	prev := activeSidebarSelection
	activeSidebarSelection = selected
	defer func() { activeSidebarSelection = prev }()

	return ui.Column().BaseStyle(
		s.Width(s.Fill),
		s.Grow(1),
		s.Padding(8),
		s.Gap(2),
	).Style(
		s.TextColor(func() s.Color { return resolveSkin(skin.Get()).Colors.SidebarText }),
	).Children(fn)
}

// SidebarSection groups related SidebarItem entries under a compact section title.
func SidebarSection(title string, open *ui.Signal[bool], fn func()) ui.Element {
	return ui.Column().BaseStyle(s.Width(s.Fill), s.Gap(2)).Children(func() {
		CollapsibleGroupHeader(title, 0, func() bool {
			if open == nil {
				return true
			}
			return open.Get()
		}, func() {
			if open != nil {
				open.Set(!open.Peek())
			}
		})
		ui.Show(func() bool { return open == nil || open.Get() }, fn)
	})
}

// SidebarItem renders a restrained monochrome navigation row matching original Kitter aesthetics.
func SidebarItem(id string, icon ds.IconName, label string, trailing ...func()) ui.Element {
	skin := ActiveSkin()
	sel := activeSidebarSelection
	isSelected := func() bool {
		return sel != nil && sel.Get() == id
	}

	item := ui.ButtonBase().Label(label).OnClick(func() {
		if sel != nil {
			sel.Set(id)
		}
	}).BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Width(s.Fill),
		s.Padding(0, 8),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.FocusVisible(s.BorderWidth(1), s.BorderColor(s.Palette.Focus)),
	).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			bg := s.Transparent
			if isSelected() {
				bg = sk.Colors.Selected
			}
			return s.Of(
				s.Height(sk.Size.ControlMD),
				s.Radius(sk.Shape.RadiusMD),
				s.FontSize(sk.Text.MD),
				s.FontWeight(s.Regular),
				s.Background(bg),
				s.TextColor(sk.Colors.SidebarText),
				s.Hover(s.Background(sk.Colors.Hover)),
			)
		}),
	)
	item.Children(func() {
		if icon != "" {
			Icon(icon, 16)
		}
		ui.Text(label).BaseStyle(s.Grow(1), s.SingleLine(true))
		if len(trailing) > 0 && trailing[0] != nil {
			trailing[0]()
		}
	})
	return item
}

// SplitPane creates a horizontal resizable split container with clean hairline divider.
func SplitPane(size *ui.Signal[float32], first, second func()) *ui.SplitElement {
	sp := ui.Split(size, first, second)
	sp.Style(s.Width(s.Fill), s.Height(s.Fill))
	return sp
}

// SplitPaneVertical creates a vertical resizable split container.
func SplitPaneVertical(size *ui.Signal[float32], first, second func()) *ui.SplitElement {
	sp := ui.SplitVertical(size, first, second)
	sp.Style(s.Width(s.Fill), s.Height(s.Fill))
	return sp
}

// Pane renders a resting content pane backed by MaterialPane and a 1px solid border.
func Pane(fn func()) ui.Element {
	skin := ActiveSkin()
	el := ui.Column().BaseStyle(
		s.Overflow(s.Clip),
	).Style(
		s.Radius(func() float32 { return resolveSkin(skin.Get()).Shape.RadiusLG }),
	)
	ds.ApplySurface(el, skin, ds.MaterialPane)
	if fn != nil {
		el.Children(fn)
	}
	return el
}

// ColumnPane renders a list/file-tree column backed by MaterialColumn.
func ColumnPane(fn func()) ui.Element {
	skin := ActiveSkin()
	el := ui.Column().BaseStyle(
		s.Height(s.Fill),
		s.Overflow(s.Clip),
	)
	ds.ApplySurface(el, skin, ds.MaterialColumn)
	if fn != nil {
		el.Children(fn)
	}
	return el
}

// PaneHeader renders a compact 48px draggable top bar for a pane with a title,
// optional trailing actions, and a crisp 1px bottom hairline divider.
func PaneHeader(title string, trailing ...func()) ui.Element {
	return PaneHeaderWithCount(title, "", trailing...)
}

// PaneHeaderWithCount renders a 52px draggable pane header with title, optional muted count, and trailing actions.
func PaneHeaderWithCount[V ui.StringValue](title string, count V, trailing ...func()) ui.Element {
	skin := ActiveSkin()
	return ui.Column().BaseStyle(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
		ui.Row().BaseStyle(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Height(52),
			s.Padding(0, 12),
			s.Align(s.Center),
			s.Gap(8),
		).DragWindow().Children(func() {
			ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(title).BaseStyle(
					s.SingleLine(true),
					s.FontWeight(s.Semibold),
					s.TextColor(s.Palette.Text),
				).Style(
					s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.MD }),
				)
				ui.Text(count).Style(s.Dynamic(func() s.Attr {
					sk := resolveSkin(skin.Get())
					return s.Of(s.FontSize(sk.Text.XS), s.FontWeight(s.Medium), s.TextColor(sk.Colors.Muted), s.Padding(0, 4))
				}))
			})
			if len(trailing) > 0 && trailing[0] != nil {
				ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(trailing[0])
			}
		})
		Divider()
	})
}

// FlushCard renders a crisp 1px-bordered rounded card with zero outer padding so rows and
// edge-to-edge hairlines match the original Kitter Installs / Presets / Agents cards.
func FlushCard(fn func()) ui.Element {
	skin := ActiveSkin()
	el := ui.Column().BaseStyle(
		s.Width(s.Fill),
		s.Overflow(s.Clip),
	).Style(
		s.Radius(func() float32 { return resolveSkin(skin.Get()).Shape.RadiusXL }),
	)
	ds.ApplySurface(el, skin, ds.MaterialPane)
	if fn != nil {
		el.Children(fn)
	}
	return el
}

// FlushCardRow renders one padded row inside a FlushCard.
func FlushCardRow(leading func(), trailing ...func()) ui.Element {
	return ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(12),
		s.Padding(10, 14),
	).Children(func() {
		ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(0)).Children(leading)
		if len(trailing) > 0 && trailing[0] != nil {
			ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(trailing[0])
		}
	})
}

// Card renders a structured surface card backed by MaterialPane with concentric corner support.
func Card(fn func()) ui.Element {
	skin := ActiveSkin()
	el := ui.Column().BaseStyle(
		s.Width(s.Fill),
		s.Padding(12),
		s.Gap(8),
		s.Overflow(s.Clip),
	).Style(
		s.Radius(func() float32 { return resolveSkin(skin.Get()).Shape.RadiusXL }),
	)
	ds.ApplySurface(el, skin, ds.MaterialPane)
	if fn != nil {
		el.Children(fn)
	}
	return el
}

// CardRow renders a single aligned horizontal row inside a Card.
func CardRow(leading func(), trailing ...func()) ui.Element {
	skin := ActiveSkin()
	return ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(12),
		s.Padding(6, 4),
	).Style(
		s.MinHeight(func() s.Length { return s.Px(resolveSkin(skin.Get()).Size.RowHeight) }),
	).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(leading)
		if len(trailing) > 0 && trailing[0] != nil {
			ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(trailing[0])
		}
	})
}

// SectionHeader renders a restrained section header with optional right-aligned controls.
func SectionHeader(title string, trailing ...func()) ui.Element {
	skin := ActiveSkin()
	return ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(8),
		s.Padding(4, 2),
	).Children(func() {
		ui.Text(title).BaseStyle(
			s.Grow(1),
			s.SingleLine(true),
			s.FontWeight(s.Semibold),
			s.TextColor(s.Palette.Text),
		).Style(
			s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.Base }),
		)
		if len(trailing) > 0 && trailing[0] != nil {
			ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(trailing[0])
		}
	})
}

// EmptyState renders a centered, restrained empty view with icon, title, optional detail, and action.
func EmptyState(icon ds.IconName, title string, description string, action ...func()) ui.Element {
	skin := ActiveSkin()
	return ui.Column().BaseStyle(
		s.Width(s.Fill),
		s.Grow(1),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Padding(24),
		s.Gap(8),
	).Children(func() {
		if icon != "" {
			if title != "" {
				IconTile(icon, 48)
			} else {
				Icon(icon, 24).Style(s.TextColor(func() s.Color { return resolveSkin(skin.Get()).Colors.Muted }))
			}
		}
		if title != "" {
			ui.Text(title).BaseStyle(
				s.FontWeight(s.Medium),
				s.TextAlign(s.Center),
				s.TextColor(s.Palette.Text),
			).Style(
				s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.MD }),
			)
		}
		if description != "" {
			ui.Text(description).BaseStyle(
				s.MaxWidth(320),
				s.TextAlign(s.Center),
				s.TextColor(s.Palette.TextMuted),
			).Style(
				s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.SM }),
			)
		}
		if len(action) > 0 && action[0] != nil {
			ui.Box().Style(s.MarginTop(6)).Children(action[0])
		}
	})
}

// Divider renders a crisp 1px horizontal hairline rule.
func Divider() ui.Element {
	skin := ActiveSkin()
	return ui.Box().BaseStyle(
		s.Width(s.Fill),
		s.NoShrink(true),
		s.Background(s.Palette.Border),
	).Style(
		s.Height(func() s.Length { return s.Px(resolveSkin(skin.Get()).Shape.Divider) }),
	)
}

// VerticalDivider renders a crisp 1px vertical hairline rule.
func VerticalDivider() ui.Element {
	skin := ActiveSkin()
	return ui.Box().BaseStyle(
		s.Height(s.Fill),
		s.NoShrink(true),
		s.Background(s.Palette.Border),
	).Style(
		s.Width(func() s.Length { return s.Px(resolveSkin(skin.Get()).Shape.Divider) }),
	)
}

// WindowDragStrip renders an absolute top window-drag strip over a pane's top padding
// (matching GPUI's window_drag_strip) so borderless windows can be dragged from detail panes.
func WindowDragStrip(height float32) ui.Element {
	if height <= 0 {
		height = 24
	}
	return ui.Box().BaseStyle(
		s.Position(s.Absolute),
		s.Top(0),
		s.Left(0),
		s.Right(0),
		s.Height(height),
	).DragWindow()
}
