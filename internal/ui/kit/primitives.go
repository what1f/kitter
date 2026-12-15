package kit

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ui/ds"
)

// IconTile renders a 40x40 rounded square icon tile (r_lg=10px, bg=raised, 20px icon)
// matching original Kitter's kit::icon_tile in detail headers.
func IconTile(icon ds.IconName, size float32) ui.Element {
	if size <= 0 {
		size = 40
	}
	iconSize := size * 0.5
	skin := ActiveSkin()
	tile := ui.Box().BaseStyle(
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
	).Style(
		s.Width(size),
		s.Height(size),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			r := sk.Shape.RadiusLG
			if size >= 48 {
				r = sk.Shape.RadiusXL
			}
			return s.Of(
				s.Radius(r),
				s.Background(sk.Colors.Raised),
				s.TextColor(sk.Colors.Secondary),
			)
		}),
	)
	tile.Children(func() {
		Icon(icon, iconSize)
	})
	return tile
}

// PillOption configures a compact neutral Pill badge.
type PillOption func(*pillConfig)

type pillConfig struct {
	icon    ds.IconName
	onClick func()
	tooltip string
}

// WithPillIcon adds a leading 12px monochrome icon to Pill.
func WithPillIcon(icon ds.IconName) PillOption { return func(c *pillConfig) { c.icon = icon } }

// WithPillOnClick makes Pill interactive.
func WithPillOnClick(fn func()) PillOption { return func(c *pillConfig) { c.onClick = fn } }

// WithPillTooltip sets a hover tooltip on Pill.
func WithPillTooltip(text string) PillOption { return func(c *pillConfig) { c.tooltip = text } }

// Pill renders a 20px-tall neutral badge (Manual, Managed, Built-in) matching kit::badge.
func Pill(label string, opts ...PillOption) ui.Element {
	var cfg pillConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	skin := ActiveSkin()
	var el ui.Element
	if cfg.onClick != nil {
		el = ui.ButtonBase().Label(label).OnClick(cfg.onClick)
	} else {
		el = ui.Row()
	}
	if cfg.tooltip != "" {
		el.Tooltip(cfg.tooltip)
	}
	el.BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(4),
		s.NoShrink(true),
	).Style(
		s.Height(20),
		s.Padding(0, 6),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			attrs := []s.Attr{
				s.Radius(sk.Shape.RadiusSM),
				s.Background(sk.Colors.Raised),
				s.FontSize(sk.Text.XS),
				s.FontWeight(s.Regular),
				s.TextColor(sk.Colors.Muted),
			}
			if cfg.onClick != nil {
				attrs = append(attrs,
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(sk.Colors.Hover), s.TextColor(sk.Colors.Text)),
				)
			}
			return s.Of(attrs...)
		}),
	)
	el.Children(func() {
		if cfg.icon != "" {
			Icon(cfg.icon, 12)
		}
		ui.Text(label).BaseStyle(s.NoWrap(true))
	})
	return el
}

// AgentClusterItem describes one agent icon shown in an AgentIconCluster.
type AgentClusterItem struct {
	Name string
	Icon domain.AgentIcon
}

// AgentAvatar renders a 24x24 circular agent avatar with full-color optical-scaled SVG.
func AgentAvatar(icon domain.AgentIcon, name string, size float32) ui.Element {
	if size <= 0 {
		size = 24
	}
	skin := ActiveSkin()
	box := ui.Box().BaseStyle(
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		s.Overflow(s.Clip),
	).Style(
		s.Width(size),
		s.Height(size),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(
				s.Radius(sk.Shape.RadiusPill),
				s.Background(sk.Colors.Avatar),
			)
		}),
	)
	if name != "" {
		box.Tooltip(name)
	}
	box.Children(func() {
		AgentMark(icon, name, size*(16.0/24.0))
	})
	return box
}

// AgentIconCluster renders up to 5 overlapping 24x24 circular full-color agent avatars (-6px offset,
// 1px pane ring) plus a clickable "+N" mono pill opening a 180x246px popover with every agent.
func AgentIconCluster(items []AgentClusterItem, maxVisible int) ui.Element {
	if maxVisible <= 0 {
		maxVisible = 5
	}
	skin := ActiveSkin()
	return ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.NoShrink(true),
	).Children(func() {
		visible := len(items)
		overflow := 0
		if visible > maxVisible {
			overflow = visible - maxVisible
			visible = maxVisible
		}
		for i := 0; i < visible; i++ {
			item := items[i]
			ml := float32(0)
			if i > 0 {
				ml = -6
			}
			wrap := ui.Box().BaseStyle(
				s.Align(s.Center),
				s.Justify(s.Center),
				s.NoShrink(true),
				s.Overflow(s.Clip),
			).Style(
				s.Width(24),
				s.Height(24),
				s.Margin(0, 0, 0, ml),
				s.Dynamic(func() s.Attr {
					sk := resolveSkin(skin.Get())
					return s.Of(
						s.Radius(sk.Shape.RadiusPill),
						s.Background(sk.Colors.Avatar),
						s.BorderWidth(1),
						s.BorderColor(sk.Colors.Pane),
					)
				}),
			)
			if item.Name != "" {
				wrap.Tooltip(item.Name)
			}
			wrap.Children(func() {
				AgentMark(item.Icon, item.Name, 16)
			})
		}
		if overflow > 0 {
			open := ui.NewSignal(false)
			more := ui.ButtonBase().Label(fmt.Sprintf("+%d agents", overflow)).OnClick(func() {
				open.Set(!open.Peek())
			}).BaseStyle(
				s.Align(s.Center),
				s.Justify(s.Center),
				s.NoShrink(true),
				s.Cursor(s.CursorPointer),
				ds.TransitionHover(),
			).Style(
				s.Width(24),
				s.Height(24),
				s.Margin(0, 0, 0, -6),
				s.Dynamic(func() s.Attr {
					sk := resolveSkin(skin.Get())
					return s.Of(
						s.Radius(sk.Shape.RadiusPill),
						s.Background(sk.Colors.Avatar),
						s.BorderWidth(1),
						s.BorderColor(sk.Colors.Pane),
						s.Font(sk.Font.Mono),
						s.FontSize(10),
						s.TextColor(sk.Colors.Secondary),
						s.Hover(s.TextColor(sk.Colors.Text)),
					)
				}),
			)
			more.Children(func() {
				ui.Text(fmt.Sprintf("+%d", overflow)).BaseStyle(s.NoWrap(true))
			})
			allItems := append([]AgentClusterItem(nil), items...)
			MenuPopover(more, open, func() {
				ui.ScrollView().BaseStyle(s.Width(172), s.MaxHeight(238)).Children(func() {
					ui.Column().BaseStyle(s.Width(s.Fill), s.Gap(1)).Children(func() {
						for _, it := range allItems {
							ui.Row().BaseStyle(
								s.Direction(s.Horizontal),
								s.Align(s.Center),
								s.Gap(8),
								s.Width(s.Fill),
								s.Height(32),
								s.Padding(0, 8),
							).Children(func() {
								AgentAvatar(it.Icon, it.Name, 22)
								Text(it.Name).BaseStyle(s.Grow(1), s.SingleLine(true))
							})
						}
					})
				})
			}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})
		}
	})
}

// CollapsibleGroupHeader renders a 32px monospace group header ("v self   11") matching skills_page.rs.
func CollapsibleGroupHeader(title string, count int, expanded func() bool, onToggle func(), hasUpdate ...bool) ui.Element {
	skin := ActiveSkin()
	showDot := len(hasUpdate) > 0 && hasUpdate[0]
	btn := ui.ButtonBase().Label(title).OnClick(onToggle).BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Width(s.Fill),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	).Style(
		s.Height(32),
		s.Padding(0, 8),
		s.Margin(4, 0, 0, 0),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(
				s.Radius(sk.Shape.RadiusMD),
				s.TextColor(sk.Colors.Secondary),
			)
		}),
	)
	btn.Children(func() {
		ui.DynamicOn(func() bool {
			if expanded == nil {
				return true
			}
			return expanded()
		}, func(open bool) {
			if open {
				Icon(ds.IconChevronDown, 14).Style(s.TextColor(s.Palette.TextMuted))
			} else {
				Icon(ds.IconChevronRight, 14).Style(s.TextColor(s.Palette.TextMuted))
			}
		})
		ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(title).BaseStyle(s.SingleLine(true), s.FontWeight(s.Regular)).Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(s.Font(sk.Font.Mono), s.FontSize(sk.Text.Base), s.TextColor(sk.Colors.Secondary))
			}))
			if showDot {
				UpdateDot()
			}
		})
		if count > 0 {
			SkillCount(fmt.Sprintf("%d", count))
		}
	})
	return btn
}
