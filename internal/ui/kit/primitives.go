package kit

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ui/ds"
)

// IconTile renders a compact rounded square surface holding a monochrome UI icon
// (used in Skills, Projects, and Presets detail headers).
func IconTile(icon ds.IconName, size float32) ui.Element {
	if size <= 0 {
		size = 36
	}
	iconSize := size * 0.5
	skin := ActiveSkin()
	tile := ui.Box().BaseStyle(
		s.Width(size),
		s.Height(size),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.Radius(sk.Shape.RadiusMD),
			s.Background(sk.Colors.Avatar),
			s.TextColor(sk.Colors.Secondary),
		)
	}))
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
func WithPillIcon(icon ds.IconName) PillOption {
	return func(c *pillConfig) { c.icon = icon }
}

// WithPillOnClick makes Pill interactive.
func WithPillOnClick(fn func()) PillOption {
	return func(c *pillConfig) { c.onClick = fn }
}

// WithPillTooltip sets a hover tooltip on Pill.
func WithPillTooltip(text string) PillOption {
	return func(c *pillConfig) { c.tooltip = text }
}

// Pill renders a restrained 20px-tall neutral pill (e.g. Manual, Managed, Built-in).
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
		s.Padding(0, 7),
		s.Height(20),
		s.NoShrink(true),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		attrs := []s.Attr{
			s.Radius(sk.Shape.RadiusSM),
			s.Background(sk.Colors.Raised),
			s.FontSize(sk.Text.XS),
			s.FontWeight(s.Medium),
			s.TextColor(sk.Colors.Secondary),
		}
		if cfg.onClick != nil {
			attrs = append(attrs,
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(sk.Colors.Hover), s.TextColor(sk.Colors.Text)),
			)
		}
		return s.Of(attrs...)
	}))
	el.Children(func() {
		if cfg.icon != "" {
			Icon(cfg.icon, 11)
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

// AgentIconCluster renders a compact horizontal strip of official full-color agent marks
// with a neutral "+N" overflow badge matching the original Kitter installs/effective rows.
func AgentIconCluster(items []AgentClusterItem, maxVisible int) ui.Element {
	if maxVisible <= 0 {
		maxVisible = 5
	}
	skin := ActiveSkin()
	return ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(2),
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
			wrap := ui.Box().BaseStyle(
				s.Width(20),
				s.Height(20),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.NoShrink(true),
			).Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(
					s.Radius(sk.Shape.RadiusPill),
					s.Background(sk.Colors.Avatar),
				)
			}))
			if item.Name != "" {
				wrap.Tooltip(item.Name)
			}
			wrap.Children(func() {
				AgentMark(item.Icon, item.Name, 14)
			})
		}
		if overflow > 0 {
			more := ui.Box().BaseStyle(
				s.Height(20),
				s.MinWidth(22),
				s.Padding(0, 5),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.NoShrink(true),
			).Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(
					s.Radius(sk.Shape.RadiusPill),
					s.Background(sk.Colors.Raised),
					s.FontSize(sk.Text.XS),
					s.FontWeight(s.Medium),
					s.TextColor(sk.Colors.Secondary),
				)
			}))
			more.Children(func() {
				ui.Text(fmt.Sprintf("+%d", overflow)).BaseStyle(s.NoWrap(true))
			})
		}
	})
}

// CollapsibleGroupHeader renders a compact collapsible group header ("v self   11") inside list panes.
func CollapsibleGroupHeader(title string, count int, expanded func() bool, onToggle func()) ui.Element {
	skin := ActiveSkin()
	btn := ui.ButtonBase().Label(title).OnClick(onToggle).BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(5),
		s.Width(s.Fill),
		s.Height(28),
		s.Padding(0, 10),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.Radius(sk.Shape.RadiusSM),
			s.FontSize(sk.Text.SM),
			s.TextColor(sk.Colors.Secondary),
		)
	}))
	btn.Children(func() {
		ui.DynamicOn(func() bool {
			if expanded == nil {
				return true
			}
			return expanded()
		}, func(open bool) {
			if open {
				Icon(ds.IconChevronDown, 12).Style(s.TextColor(s.Palette.TextMuted))
			} else {
				Icon(ds.IconChevronRight, 12).Style(s.TextColor(s.Palette.TextMuted))
			}
		})
		ui.Text(title).BaseStyle(s.Grow(1), s.SingleLine(true))
		if count > 0 {
			ui.Text(fmt.Sprintf("%d", count)).Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(s.FontSize(sk.Text.XS), s.TextColor(sk.Colors.Muted))
			}))
		}
	})
	return btn
}

// CardAddRow renders a full-width subtle "+ Add ..." action row at the bottom of a Card.
func CardAddRow(label string, onClick func()) ui.Element {
	skin := ActiveSkin()
	btn := ui.ButtonBase().Label(label).OnClick(onClick).BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Width(s.Fill),
		s.MinHeight(40),
		s.Padding(0, 14),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.FontSize(sk.Text.Base),
			s.TextColor(sk.Colors.Secondary),
		)
	}))
	btn.Children(func() {
		Icon(ds.IconPlus, 14)
		ui.Text(label).BaseStyle(s.NoWrap(true))
	})
	return btn
}

// TokenValue renders a green monospace token estimate metric (e.g. "≈ 1011 tokens").
func TokenValue[V ui.StringValue](value V) ui.Element {
	skin := ActiveSkin()
	return ui.Text(value).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.Font(sk.Font.Mono),
			s.FontSize(sk.Text.Base),
			s.FontWeight(s.Semibold),
			s.TextColor(sk.Colors.Success),
		)
	}))
}

// DangerIconButton renders a restrained icon-only destructive button (red icon, transparent rest state).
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
			s.Radius(sk.Shape.RadiusSM),
			s.TextColor(sk.Colors.Danger),
			s.Hover(s.Background(sk.Colors.DangerSoft)),
		)
	}))
	el.Children(func() {
		Icon(icon, 14)
	})
	return el
}

// EllipsisButton renders a compact "..." trigger button that opens a themed Popover menu.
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
			s.Radius(sk.Shape.RadiusSM),
			s.FontSize(sk.Text.MD),
			s.FontWeight(s.Bold),
			s.TextColor(sk.Colors.Secondary),
		)
	}))
	trigger.Children(func() {
		ui.Text("···").BaseStyle(s.NoWrap(true))
	})
	Popover(trigger, open, func() {
		if build != nil {
			build(func() { open.Set(false) })
		}
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})
	return trigger
}

// MenuAction renders a single compact action item inside a Popover menu.
func MenuAction(label string, icon ds.IconName, danger bool, onClick func()) ui.Element {
	skin := ActiveSkin()
	btn := ui.ButtonBase().Label(label).OnClick(onClick).BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(8),
		s.Width(s.Fill),
		s.MinWidth(160),
		s.Height(28),
		s.Padding(0, 8),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		tc := sk.Colors.Text
		if danger {
			tc = sk.Colors.Danger
		}
		return s.Of(
			s.Radius(sk.Shape.RadiusSM),
			s.FontSize(sk.Text.Base),
			s.TextColor(tc),
		)
	}))
	btn.Children(func() {
		if icon != "" {
			Icon(icon, 13)
		}
		ui.Text(label).BaseStyle(s.NoWrap(true))
	})
	return btn
}
