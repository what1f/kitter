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
		main.Children(content)
	})
	return shell
}

// WindowShellResizable arranges a draggable split shell with sidebar + main content.
func WindowShellResizable(sidebarWidth *ui.Signal[float32], sidebar func(), content func()) *ui.SplitElement {
	skin := ActiveSkin()
	return SplitPane(sidebarWidth, func() {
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
		main.Children(content)
	})
}

// Sidebar wraps MyGO's keyboard-navigable source list styled with MaterialSidebar.
func Sidebar(selected *ui.Signal[string], fn func()) ui.Element {
	skin := ActiveSkin()
	el := ui.Sidebar(selected, fn).Style(
		s.Width(s.Fill),
		s.Grow(1),
		s.Padding(8),
		s.Gap(2),
		s.TextColor(func() s.Color { return resolveSkin(skin.Get()).Colors.SidebarText }),
	)
	return el
}

// SidebarSection groups related SidebarItem entries under a compact section title.
func SidebarSection(title string, open *ui.Signal[bool], fn func()) ui.Element {
	return ui.SidebarSection(title, open, fn)
}

// SidebarItem renders a navigation row inside Sidebar with an optional icon and trailing slot.
func SidebarItem(id string, icon ds.IconName, label string, trailing ...func()) ui.Element {
	skin := ActiveSkin()
	var svg *ui.SVG
	if icon != "" {
		svg, _ = ds.ResolveIcon(resolveSkin(skin.Peek()), icon)
	}
	item := ui.SidebarItem(id, svg, label).Style(
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(
				s.MinHeight(sk.Size.ControlMD),
				s.Radius(sk.Shape.RadiusMD),
				s.FontSize(sk.Text.Base),
			)
		}),
	)
	if len(trailing) > 0 && trailing[0] != nil {
		item.Children(trailing[0])
	}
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

// PaneHeader renders a compact top bar for a pane with a title, optional trailing actions,
// and a crisp 1px bottom hairline divider.
func PaneHeader(title string, trailing ...func()) ui.Element {
	skin := ActiveSkin()
	return ui.Column().BaseStyle(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
		ui.Row().BaseStyle(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Height(48),
			s.Padding(0, 16),
			s.Align(s.Center),
			s.Gap(10),
		).Children(func() {
			ui.Text(title).BaseStyle(
				s.Grow(1),
				s.SingleLine(true),
				s.FontWeight(s.Semibold),
				s.TextColor(s.Palette.Text),
			).Style(
				s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.MD }),
			)
			if len(trailing) > 0 && trailing[0] != nil {
				ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(trailing[0])
			}
		})
		Divider()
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
			s.TextColor(s.Palette.TextMuted),
		).Style(
			s.FontSize(func() float32 { return resolveSkin(skin.Get()).Text.SM }),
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
			ui.Box().BaseStyle(
				s.Width(36),
				s.Height(36),
				s.Align(s.Center),
				s.Justify(s.Center),
			).Style(
				s.Dynamic(func() s.Attr {
					sk := resolveSkin(skin.Get())
					return s.Of(
						s.Radius(sk.Shape.RadiusLG),
						s.Background(sk.Colors.Raised),
						s.TextColor(sk.Colors.Muted),
					)
				}),
			).Children(func() {
				Icon(icon, 18)
			})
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
