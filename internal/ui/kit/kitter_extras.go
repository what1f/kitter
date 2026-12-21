package kit

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ui/ds"
)

// UpdateDot renders the compact 5px accent blue update indicator dot matching original Kitter's 8px "●" glyph.
func UpdateDot() ui.Element {
	skin := ActiveSkin()
	return ui.Box().BaseStyle(s.NoShrink(true)).Style(
		s.Width(5),
		s.Height(5),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.Radius(sk.Shape.RadiusPill), s.Background(sk.Colors.Accent))
		}),
	)
}

// ManualBadge renders the restrained "Manual" pill with hand.svg.
func ManualBadge(label string) ui.Element {
	return Pill(label, WithPillIcon(ds.IconHand))
}

// ManagedBadge renders the restrained "Managed" pill with crown.svg.
func ManagedBadge(label string) ui.Element {
	return Pill(label, WithPillIcon(ds.IconCrown))
}

// Grip renders the 16x24 six-dot drag handle matching original Kitter's kit::grip.
func Grip() ui.Element {
	skin := ActiveSkin()
	return ui.Column().BaseStyle(
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(3),
		s.NoShrink(true),
		s.Cursor(s.CursorGrab),
	).Style(s.Width(16), s.Height(24)).Children(func() {
		for row := 0; row < 3; row++ {
			ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Gap(3)).Children(func() {
				for col := 0; col < 2; col++ {
					ui.Box().Style(
						s.Width(2),
						s.Height(2),
						s.Dynamic(func() s.Attr {
							sk := resolveSkin(skin.Get())
							return s.Of(s.Radius(sk.Shape.RadiusPill), s.Background(sk.Colors.Muted))
						}),
					)
				}
			})
		}
	})
}

// FileBar renders the 40px monospace file path header bar (kit::file_bar).
func FileBar[V ui.StringValue](path V) ui.Element {
	skin := ActiveSkin()
	return ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Width(s.Fill),
		s.NoShrink(true),
	).Style(
		s.Height(40),
		s.Padding(0, 16),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(
				s.Background(sk.Colors.Pane),
				s.BorderWidth(0, 0, sk.Shape.Divider, 0),
				s.BorderColor(sk.Colors.Border),
			)
		}),
	).Children(func() {
		MonoSecondary(path).BaseStyle(s.SingleLine(true)).Selectable()
	})
}

// SelectTriggerButton renders a dropdown trigger matching Select (MaterialField, text left + 14px chevron-down right).
func SelectTriggerButton[V ui.StringValue](label V, onClick func()) ui.Element {
	skin := ActiveSkin()
	btn := ui.ButtonBase().Label(label).OnClick(onClick)
	ds.ApplySurfaceWith(btn, skin, ds.MaterialField, ds.SurfaceOptions{
		Interactive: true,
		SkipTexture: true,
		SkipFrame:   true,
	})
	btn.BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(8),
		s.Padding(0, 8, 0, 10),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.FocusVisible(s.BorderColor(s.Palette.Focus)),
	).Style(s.Dynamic(func() s.Attr {
		sk := resolveSkin(skin.Get())
		return s.Of(
			s.Height(sk.Size.ControlMD),
			s.Radius(sk.Shape.RadiusMD),
			s.FontSize(sk.Text.Base),
			s.TextColor(sk.Colors.Text),
		)
	}))
	btn.Children(func() {
		ui.Text(label).BaseStyle(s.Grow(1), s.SingleLine(true))
		Icon(ds.IconChevronDown, 14).Style(s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
	})
	return btn
}

// InsetBox renders a rounded recessed monospace box (used for path lists in delete/move dialogs).
func InsetBox(fn func()) ui.Element {
	skin := ActiveSkin()
	return ui.Column().BaseStyle(s.Width(s.Fill), s.Gap(4)).Style(
		s.Padding(10, 12),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			return s.Of(s.Radius(sk.Shape.RadiusMD), s.Background(sk.Colors.Raised))
		}),
	).Children(fn)
}

// SettingRow renders an exact 56px min-height setting row (title + muted hint left, control right).
func SettingRow(title, hint string, trailing func()) ui.Element {
	skin := ActiveSkin()
	return ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Width(s.Fill),
		s.Gap(24),
	).Style(
		s.MinHeight(56),
		s.Padding(12, 16),
	).Children(func() {
		ui.Column().BaseStyle(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(s.FontSize(sk.Text.Base), s.FontWeight(s.Medium), s.TextColor(sk.Colors.Text))
			}))
			if hint != "" {
				MutedText(hint)
			}
		})
		if trailing != nil {
			ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(trailing)
		}
	})
}

// DetailHeaderOptions configures DetailHeader.
type DetailHeaderOptions struct {
	Icon            ds.IconName
	Title           string
	Version         string
	Badge           func()
	Subtitle        string
	SubtitleMono    bool
	OnSubtitleClick func()
	Actions         func()
}

// DetailHeader renders the standard 40px IconTile + 20px semibold mono title + subtitle + actions bar.
func DetailHeader(opts DetailHeaderOptions) ui.Element {
	skin := ActiveSkin()
	return ui.Row().BaseStyle(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Width(s.Fill),
		s.Gap(12),
	).Children(func() {
		IconTile(opts.Icon, 40)
		ui.Column().BaseStyle(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.MinWidth(0)).Children(func() {
				MonoTitle(opts.Title).BaseStyle(s.SingleLine(true)).Selectable()
				if opts.Version != "" {
					MonoMuted(opts.Version).BaseStyle(s.MaxWidth(140), s.SingleLine(true)).Selectable()
				}
				if opts.Badge != nil {
					opts.Badge()
				}
			})
			if opts.Subtitle != "" {
				renderDetailSubtitle(skin, opts)
			}
		})
		if opts.Actions != nil {
			ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(opts.Actions)
		}
	})
}

func renderDetailSubtitle(skin *ui.Signal[*ds.ResolvedSkin], opts DetailHeaderOptions) {
	if opts.OnSubtitleClick != nil {
		var box ui.Element
		box = ui.Box().BaseStyle(
			s.Cursor(s.CursorPointer),
			s.MinWidth(0),
		).Children(func() {
			ui.Text(opts.Subtitle).BaseStyle(s.SingleLine(true)).Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				attrs := []s.Attr{
					s.FontSize(sk.Text.SM),
					s.TextColor(sk.Colors.Muted),
					s.Hover(s.TextColor(sk.Colors.Secondary)),
				}
				if opts.SubtitleMono {
					attrs = append(attrs, s.Font(sk.Font.Mono))
				}
				return s.Of(attrs...)
			}))
		}).Selectable()
		box.OnClick(func() {
			if len(box.SelectedTexts()) > 0 {
				return
			}
			opts.OnSubtitleClick()
		})
		return
	}
	if opts.SubtitleMono {
		MonoMuted(opts.Subtitle).BaseStyle(s.SingleLine(true)).Selectable()
	} else {
		MutedText(opts.Subtitle).BaseStyle(s.SingleLine(true)).Selectable()
	}
}

// DescriptionBlockOptions configures DescriptionClampBlock.
type DescriptionBlockOptions struct {
	Text        string
	Placeholder string
	MoreLabel   string
	LessLabel   string
	Expanded    *ui.Signal[bool]
	Editing     *ui.Signal[bool]
	EditDraft   *ui.Signal[string]
	OnSave      func(string)
}

// DescriptionClampBlock renders a 700px-max 14px (line-height 1.5) description with
// 3-line clamp + 18px bottom linear-gradient fade overlay + text-left More/Less chevron.
// Clicking the description enters inline editing (Escape cancels, blur/Cmd+Enter saves),
// while dragging selects text cleanly without triggering edit mode.
func DescriptionClampBlock(opts DescriptionBlockOptions) ui.Element {
	skin := ActiveSkin()
	text := strings.TrimSpace(opts.Text)
	canExpand := len([]rune(text)) > 145 || strings.Count(text, "\n") >= 2
	editable := opts.Editing != nil && opts.EditDraft != nil && opts.OnSave != nil

	return ui.Column().BaseStyle(s.Width(s.Fill), s.MaxWidth(700), s.Gap(4)).Children(func() {
		ui.Dynamic(func() {
			editing := editable && opts.Editing.Get()
			if editing {
				canceled := false
				committed := false
				commit := func() {
					if canceled || committed || !opts.Editing.Peek() {
						return
					}
					committed = true
					opts.Editing.Set(false)
					next := strings.TrimSpace(opts.EditDraft.Peek())
					if next != text && opts.OnSave != nil {
						opts.OnSave(next)
					}
				}
				ta := TextArea(opts.EditDraft, WithLines(2, 6), WithPlaceholder(opts.Placeholder), WithOnSubmit(commit))
				ta.Style(s.Width(s.Fill))
				ta.AutoFocus()
				ta.OnKey(func(ev ui.KeyEvent) bool {
					if ev.Key == ui.KeyEscape {
						canceled = true
						opts.Editing.Set(false)
						return true
					}
					return false
				})
				ta.OnFocusLeave(commit)
				ta.OnPressOutside(commit)
				return
			}

			isExpanded := opts.Expanded != nil && opts.Expanded.Get()
			clamp := canExpand && !isExpanded

			wrap := ui.Box().BaseStyle(s.Width(s.Fill), s.MinWidth(0), s.Position(s.Relative))
			if editable {
				wrap.BaseStyle(
					s.Cursor(s.CursorText),
					ds.TransitionHover(),
				).Style(
					s.Margin(0, -6, 0, -6),
					s.Padding(2, 6),
					s.Dynamic(func() s.Attr {
						sk := resolveSkin(skin.Get())
						return s.Of(
							s.Radius(sk.Shape.RadiusSM),
							s.Hover(s.Background(sk.Colors.Hover)),
						)
					}),
				)
			}
			if clamp {
				maxH := float32(63)
				if editable {
					maxH = 67
				}
				wrap.Style(s.MaxHeight(maxH), s.Overflow(s.Clip))
			}

			wrap.Children(func() {
				display := text
				if display == "" {
					display = opts.Placeholder
				}
				ui.Text(display).Style(s.Dynamic(func() s.Attr {
					sk := resolveSkin(skin.Get())
					col := sk.Colors.Secondary
					if text == "" {
						col = sk.Colors.Muted
					}
					return s.Of(s.FontSize(sk.Text.MD), s.LineHeight(1.5), s.TextColor(col))
				}))
				if clamp {
					// 18px bottom linear gradient fade from transparent to Base (kit::clamp_fade).
					ui.Box().BaseStyle(
						s.Position(s.Absolute),
						s.Left(0),
						s.Right(0),
						s.Bottom(0),
					).Style(
						s.Height(18),
						s.Dynamic(func() s.Attr {
							sk := resolveSkin(skin.Get())
							return ui.GradientFill(ui.LinearGradient{
								From:  sk.Colors.Base.Alpha(0),
								To:    sk.Colors.Base,
								Angle: 180,
							})
						}),
					).PassThrough(true)
				}
			})
			if text != "" {
				wrap.Selectable()
			}
			if editable {
				wrap.OnClick(func() {
					if text != "" && len(wrap.SelectedTexts()) > 0 {
						return
					}
					opts.EditDraft.Set(text)
					opts.Editing.Set(true)
				})
			}

			if canExpand && opts.Expanded != nil {
				lbl := opts.MoreLabel
				ic := ds.IconChevronDown
				if isExpanded {
					lbl = opts.LessLabel
					ic = ds.IconChevronUp
				}
				btn := ui.ButtonBase().Label(lbl).OnClick(func() {
					opts.Expanded.Set(!opts.Expanded.Peek())
				}).BaseStyle(
					s.Direction(s.Horizontal),
					s.Align(s.Center),
					s.Gap(4),
					s.Cursor(s.CursorPointer),
					ds.TransitionHover(),
				).Style(
					s.Height(24),
					s.Padding(0, 6),
					s.Margin(0, 0, 0, -6),
					s.Dynamic(func() s.Attr {
						sk := resolveSkin(skin.Get())
						return s.Of(
							s.Radius(sk.Shape.RadiusSM),
							s.FontSize(sk.Text.SM),
							s.TextColor(sk.Colors.Secondary),
							s.Hover(s.Background(sk.Colors.Hover), s.TextColor(sk.Colors.Text)),
						)
					}),
				)
				btn.Children(func() {
					ui.Text(lbl).BaseStyle(s.NoWrap(true))
					Icon(ic, 12)
				})
			}
		})
	})
}

// ContextBudgetTileData holds metrics for one agent tile in the Projects context card.
type ContextBudgetTileData struct {
	AgentID        string
	Name           string
	Icon           domain.AgentIcon
	Tokens         int
	AutomaticCount int
	ManualCount    int
}

// ContextBudgetTile renders a 176x90 agent context card matching src/ui/components.rs:350-405.
func ContextBudgetTile(data ContextBudgetTileData, selected func() bool, onClick func()) ui.Element {
	skin := ActiveSkin()
	tone := ToneSuccess
	if data.Tokens >= 5000 || data.AutomaticCount >= 50 {
		tone = ToneDanger
	} else if data.Tokens > 2000 || data.AutomaticCount > 20 {
		tone = ToneWarning
	}

	tile := ui.ButtonBase().Label(data.Name).OnClick(onClick).BaseStyle(
		s.Direction(s.Vertical),
		s.Align(s.Start),
		s.NoShrink(true),
		s.Cursor(s.CursorPointer),
		ds.TransitionHover(),
	).Style(
		s.Width(176),
		s.Height(90),
		s.Padding(10, 12),
		s.Dynamic(func() s.Attr {
			sk := resolveSkin(skin.Get())
			bg := s.Transparent
			if selected != nil && selected() {
				bg = sk.Colors.Selected
			}
			return s.Of(
				s.Radius(sk.Shape.RadiusMD),
				s.Background(bg),
				s.Hover(s.Background(sk.Colors.Hover)),
			)
		}),
	)
	tile.Children(func() {
		// Top row: 24x24 uncircled official brand mark (18px base) + 11px agent name.
		ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
			ui.Box().BaseStyle(s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Style(s.Width(24), s.Height(24)).Children(func() {
				AgentMark(data.Icon, data.Name, 18)
			})
			ui.Text(data.Name).BaseStyle(s.SingleLine(true), s.Grow(1)).Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(s.FontSize(sk.Text.XS), s.TextColor(sk.Colors.Secondary))
			}))
		})
		// Middle row: mt 7px, mono 14px semibold severity tokens.
		TokenValueToned(fmt.Sprintf("≈ %d tokens", data.Tokens), tone).Style(s.Margin(7, 0, 0, 0))
		// Bottom row: mt 2px, 11px automatic (severity) + manual (muted).
		ui.Row().BaseStyle(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Style(s.Margin(2, 0, 0, 0)).Children(func() {
			ui.Text(fmt.Sprintf("%d automatic", data.AutomaticCount)).BaseStyle(s.NoWrap(true)).Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(s.FontSize(sk.Text.XS), s.TextColor(toneColor(sk, tone)))
			}))
			ui.Text(fmt.Sprintf("%d manual", data.ManualCount)).BaseStyle(s.NoWrap(true)).Style(s.Dynamic(func() s.Attr {
				sk := resolveSkin(skin.Get())
				return s.Of(s.FontSize(sk.Text.XS), s.TextColor(sk.Colors.Muted))
			}))
		})
	})
	return tile
}
