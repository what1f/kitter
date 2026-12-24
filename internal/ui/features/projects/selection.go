package projects

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type projectSelection struct {
	keys     *ui.Signal[map[string]bool]
	anchor   *ui.Signal[string]
	multiple *ui.Signal[bool]
}

func newProjectSelection() *projectSelection {
	return &projectSelection{
		keys:     ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil),
		anchor:   ui.NewSignal(""),
		multiple: ui.NewSignal(false),
	}
}

func (sel *projectSelection) cloneKeys() map[string]bool {
	src := sel.keys.Peek()
	out := make(map[string]bool, len(src))
	for k, v := range src {
		if v {
			out[k] = true
		}
	}
	return out
}

func (sel *projectSelection) contains(key string) bool {
	return sel.keys.Get()[key]
}

func (sel *projectSelection) count() int {
	return len(sel.keys.Get())
}

func (sel *projectSelection) toggle(key string) {
	next := sel.cloneKeys()
	if next[key] {
		delete(next, key)
	} else {
		next[key] = true
	}
	sel.keys.Set(next)
	sel.anchor.Set(key)
	sel.multiple.Set(len(next) > 0)
}

func (sel *projectSelection) selectRange(key string, order []string) {
	anchorKey := sel.anchor.Peek()
	anchorIdx := slices.Index(order, anchorKey)
	targetIdx := slices.Index(order, key)
	if anchorIdx < 0 || targetIdx < 0 {
		sel.toggle(key)
		return
	}
	start, end := anchorIdx, targetIdx
	if start > end {
		start, end = end, start
	}
	next := make(map[string]bool, end-start+1)
	for _, k := range order[start : end+1] {
		next[k] = true
	}
	sel.keys.Set(next)
	sel.multiple.Set(len(next) > 0)
}

func (sel *projectSelection) selectAll(order []string) {
	if len(order) == 0 {
		sel.clear()
		return
	}
	next := make(map[string]bool, len(order))
	for _, k := range order {
		next[k] = true
	}
	sel.keys.Set(next)
	sel.anchor.Set(order[0])
	sel.multiple.Set(true)
}

func (sel *projectSelection) clear() {
	sel.multiple.Set(false)
	sel.keys.Set(map[string]bool{})
	sel.anchor.Set("")
}

func (sel *projectSelection) reconcile(validOrder []string) {
	if !sel.multiple.Peek() {
		return
	}
	valid := make(map[string]bool, len(validOrder))
	for _, k := range validOrder {
		valid[k] = true
	}
	cur := sel.keys.Peek()
	next := make(map[string]bool, len(cur))
	changed := false
	for k, on := range cur {
		if on && valid[k] {
			next[k] = true
		} else {
			changed = true
		}
	}
	if len(next) == 0 {
		sel.clear()
		return
	}
	if changed {
		sel.keys.Set(next)
	}
	if a := sel.anchor.Peek(); a != "" && !valid[a] {
		sel.anchor.Set("")
	}
}

func removableRowsAndKeys(rows []aggregatedProjectSkill) ([]aggregatedProjectSkill, []string) {
	var rem []aggregatedProjectSkill
	var keys []string
	for _, r := range rows {
		if r.removable && r.storage != "" && len(r.targets) > 0 {
			rem = append(rem, r)
			keys = append(keys, r.key)
		}
	}
	return rem, keys
}

func projectsBatchBar(store *app.Store, st *projectsState, rowsMemo *ui.Memo[[]aggregatedProjectSkill]) {
	ui.Show(func() bool {
		return st.selection.multiple.Get() && st.selection.count() > 0
	}, func() {
		kit.BatchSelectionBar(kit.BatchSelectionBarOptions{
			Count: func() string {
				return i18n.TN("skills.selection_count", st.selection.count())
			},
			Actions: func() {
				kit.GhostButton(i18n.T("skills.select_all_short"), func() {
					_, keys := removableRowsAndKeys(rowsMemo.Peek())
					st.selection.selectAll(keys)
				}, kit.WithSize(kit.SizeSM))
				kit.GhostButton(i18n.T("skills.clear"), func() {
					st.selection.clear()
				}, kit.WithSize(kit.SizeSM))
				kit.DangerButton(i18n.T("common.remove"), func() {
					selected := st.selection.keys.Peek()
					rem, _ := removableRowsAndKeys(rowsMemo.Peek())
					var chosen []aggregatedProjectSkill
					for _, r := range rem {
						if selected[r.key] {
							chosen = append(chosen, r)
						}
					}
					if len(chosen) == 0 {
						return
					}
					st.batchRemoveItems.Set(chosen)
					st.batchRemoveOpen.Set(true)
				}, kit.WithSize(kit.SizeSM))
			},
		})
	})
}

func renderBatchRemoveDialog(store *app.Store, st *projectsState) {
	ui.DynamicOn(st.batchRemoveOpen.Get, func(open bool) {
		if !open {
			return
		}
		items := append([]aggregatedProjectSkill(nil), st.batchRemoveItems.Peek()...)
		if len(items) == 0 {
			return
		}
		selProj := store.Projects.SelectedProject.Peek()
		isGlobal := selProj == "" || selProj == app.GlobalProjectPath

		title := i18n.T("install.project_batch_remove_confirm")
		hint := i18n.T("install.project_library_kept")
		doneMsg := i18n.T("install.project_removed")
		if isGlobal {
			title = i18n.T("install.global_batch_remove_confirm")
			hint = i18n.T("install.global_library_kept")
			doneMsg = i18n.T("install.global_removed")
		}

		kit.DialogSized(st.batchRemoveOpen, 420, title, func() {
			kit.SecondaryText(hint)
			const previewMax = 6
			kit.InsetBox(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					for i, it := range items {
						if i >= previewMax {
							break
						}
						kit.MonoSecondary(it.name).Style(s.SingleLine(true))
					}
					if len(items) > previewMax {
						kit.MutedText(i18n.T("skills.and_more", "count", len(items)-previewMax))
					}
				})
			})
		}, func() {
			kit.GhostButton(i18n.T("common.cancel"), func() { st.batchRemoveOpen.Set(false) })
			kit.DangerButton(i18n.T("common.remove"), func() {
				removals := make([]app.ProjectSkillRemoval, 0, len(items))
				for _, it := range items {
					removals = append(removals, app.ProjectSkillRemoval{
						Storage: it.storage,
						Targets: append([]domain.InstallTarget(nil), it.targets...),
					})
				}
				ch := store.Projects.BatchUninstallSkills(removals)
				store.Go(func() {
					res := <-ch
					store.Post(func() {
						st.batchRemoveOpen.Set(false)
						st.selection.clear()
						switch {
						case res.Failed == 0:
							store.Notify(app.ToastSuccess, doneMsg, "")
						case res.Succeeded == 0:
							kit.NotifyError(i18n.TN("install.removal_failed", res.Failed), "")
						default:
							kit.NotifyError(i18n.TN("install.removal_partial", res.Succeeded, "failed", res.Failed), "")
						}
					})
				})
			})
		})
	})
}

func renderProjectSkillRow(
	store *app.Store,
	st *projectsState,
	row aggregatedProjectSkill,
	removableKeysMemo *ui.Memo[[]string],
) {
	selectedFn := func() bool { return st.selection.contains(row.key) }

	var onClick func()
	if row.removable && row.storage != "" {
		onClick = func() {
			mods := ui.Current().Modifiers()
			order := removableKeysMemo.Peek()
			switch {
			case mods&ui.Shift != 0:
				st.selection.selectRange(row.key, order)
			case mods&ui.Cmd != 0:
				st.selection.toggle(row.key)
			default:
				if st.selection.multiple.Peek() {
					st.selection.toggle(row.key)
				}
			}
		}
	}

	kit.FlushRow(kit.FlushRowOptions{
		Height:    60,
		Selected:  func() bool { return row.removable && selectedFn() },
		Clickable: func() bool { return st.selection.multiple.Get() },
		OnClick:   onClick,
		Children: func() {
			if row.removable && row.storage != "" {
				ui.Box().BaseStyle(
					s.Position(s.Absolute),
					s.Left(8),
					s.Top(0),
					s.Bottom(0),
					s.Width(16),
					s.Align(s.Center),
					s.Justify(s.Center),
					ds.TransitionHover(),
				).Style(s.Dynamic(func() s.Attr {
					if st.selection.multiple.Get() || selectedFn() {
						return s.Opacity(1)
					}
					return s.Of(s.Opacity(0), s.GroupHover(s.Opacity(1)))
				})).Children(func() {
					kit.SelectionCheck(selectedFn, func() {
						if ui.Current().Modifiers()&ui.Shift != 0 {
							st.selection.selectRange(row.key, removableKeysMemo.Peek())
							return
						}
						st.selection.toggle(row.key)
					}, "")
				})
			}

			kit.IconToned(ds.IconPackage, kit.ToneNeutral, 16)

			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.MinWidth(0)).Children(func() {
					kit.MonoLabel(row.name).Style(s.SingleLine(true))
					if row.manualOnly {
						kit.ManualBadge(i18n.T("common.manual"))
					}
					if row.managed {
						kit.ManagedBadge(i18n.T("common.managed"))
					}
				})
				kit.MonoMuted(strings.Join(row.roots, "  ")).Style(s.SingleLine(true))
			})
			kit.AgentIconCluster(row.agents, 5)
			if row.removable && row.storage != "" {
				ui.Show(
					func() bool { return !st.selection.multiple.Get() },
					func() {
						kit.DangerIconButton(ds.IconTrash, i18n.T("common.remove"), func() {
							go func() {
								if err := <-store.Projects.UninstallSkill(row.storage, row.targets); err != nil {
									store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
								}
							}()
						})
					},
					func() {
						ui.Box().Style(s.Width(28), s.Height(28), s.NoShrink(true))
					},
				)
			} else {
				ui.Box().Style(s.Width(28), s.Height(28), s.NoShrink(true))
			}
		},
	})
}
