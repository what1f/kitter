package skills

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

// listSelection owns Skill-list multi-selection independently from row rendering.
// Single primary detail selection still lives on store.Skills.SelectedStorage.
type listSelection struct {
	keys     *ui.Signal[map[string]bool]
	anchor   *ui.Signal[string]
	multiple *ui.Signal[bool]
}

func newListSelection() *listSelection {
	return &listSelection{
		keys:     ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil),
		anchor:   ui.NewSignal(""),
		multiple: ui.NewSignal(false),
	}
}

func cloneKeySet(src map[string]bool) map[string]bool {
	out := make(map[string]bool, len(src))
	for k, v := range src {
		if v {
			out[k] = true
		}
	}
	return out
}

func (sel *listSelection) isMultiActive() bool {
	return sel.multiple.Get() && len(sel.keys.Get()) > 1
}

func (sel *listSelection) contains(key string) bool {
	return sel.keys.Get()[key]
}

func (sel *listSelection) containsPeek(key string) bool {
	return sel.keys.Peek()[key]
}

func (sel *listSelection) count() int {
	return len(sel.keys.Get())
}

func (sel *listSelection) selectedIn(order []string, tracked bool) []string {
	var keys map[string]bool
	if tracked {
		keys = sel.keys.Get()
	} else {
		keys = sel.keys.Peek()
	}
	out := make([]string, 0, len(keys))
	for _, k := range order {
		if keys[k] {
			out = append(out, k)
		}
	}
	return out
}

func (sel *listSelection) selectOne(key string) {
	sel.multiple.Set(false)
	next := map[string]bool{}
	if key != "" {
		next[key] = true
	}
	sel.keys.Set(next)
	sel.anchor.Set(key)
}

func (sel *listSelection) toggle(key string, order []string, currentPrimary string) string {
	sel.multiple.Set(true)
	next := cloneKeySet(sel.keys.Peek())
	// Preserve the currently displayed single skill when transitioning into multi-select.
	if len(next) == 0 && currentPrimary != "" && slices.Contains(order, currentPrimary) {
		next[currentPrimary] = true
	}
	if next[key] {
		delete(next, key)
	} else {
		next[key] = true
	}
	sel.keys.Set(next)
	sel.anchor.Set(key)
	if currentPrimary != "" && next[currentPrimary] {
		return currentPrimary
	}
	for _, k := range order {
		if next[k] {
			return k
		}
	}
	return ""
}

func (sel *listSelection) selectRange(key string, visible []string, currentPrimary string) string {
	anchorKey := sel.anchor.Peek()
	if anchorKey == "" {
		anchorKey = currentPrimary
	}
	anchorIdx := slices.Index(visible, anchorKey)
	targetIdx := slices.Index(visible, key)
	if anchorIdx < 0 || targetIdx < 0 {
		sel.selectOne(key)
		return key
	}
	start, end := anchorIdx, targetIdx
	if start > end {
		start, end = end, start
	}
	next := make(map[string]bool, end-start+1)
	for _, k := range visible[start : end+1] {
		next[k] = true
	}
	sel.multiple.Set(true)
	sel.keys.Set(next)
	return key
}

func (sel *listSelection) selectAll(visible []string, currentPrimary string) string {
	next := make(map[string]bool, len(visible))
	for _, k := range visible {
		next[k] = true
	}
	sel.multiple.Set(len(visible) > 0)
	sel.keys.Set(next)
	if currentPrimary != "" && next[currentPrimary] {
		sel.anchor.Set(currentPrimary)
		return currentPrimary
	}
	if len(visible) > 0 {
		sel.anchor.Set(visible[0])
		return visible[0]
	}
	sel.anchor.Set("")
	return ""
}

func (sel *listSelection) selectForContext(key string) {
	if sel.containsPeek(key) && len(sel.keys.Peek()) > 1 {
		return
	}
	sel.selectOne(key)
}

func (sel *listSelection) clear(fallbackPrimary string) {
	sel.multiple.Set(false)
	next := map[string]bool{}
	if fallbackPrimary != "" {
		next[fallbackPrimary] = true
	}
	sel.keys.Set(next)
	sel.anchor.Set(fallbackPrimary)
}

func (sel *listSelection) reconcile(order []string, currentPrimary string) {
	if !sel.multiple.Peek() {
		return
	}
	valid := make(map[string]bool, len(order))
	for _, k := range order {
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
	if len(next) == 0 && len(order) > 0 {
		sel.multiple.Set(false)
		pick := currentPrimary
		if !valid[pick] {
			pick = order[0]
		}
		sel.keys.Set(map[string]bool{pick: true})
		sel.anchor.Set(pick)
		return
	}
	if changed {
		sel.keys.Set(next)
	}
	if a := sel.anchor.Peek(); a != "" && !valid[a] {
		sel.anchor.Set("")
	}
}

func selectedSkillSummaries(store *app.Store, storages []string, tracked bool) []domain.SkillSummary {
	var items []domain.SkillSummary
	if tracked {
		items = store.Skills.Items.Get()
	} else {
		items = store.Skills.Items.Peek()
	}
	set := make(map[string]bool, len(storages))
	for _, st := range storages {
		set[st] = true
	}
	out := make([]domain.SkillSummary, 0, len(storages))
	for _, it := range items {
		if set[it.Record.EffectiveStorageName()] {
			out = append(out, it)
		}
	}
	return out
}

func visibleSkillStorages(items []skillListItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it.kind == listItemSkill {
			out = append(out, it.skill.Record.EffectiveStorageName())
		}
	}
	return out
}

func skillsBatchActionBar(store *app.Store, state *pageState, visibleOrder *ui.Memo[[]string]) {
	ui.Show(state.selection.multiple.Get, func() {
		kit.BatchSelectionBar(kit.BatchSelectionBarOptions{
			Count: func() string {
				return i18n.TN("skills.selection_count", state.selection.count())
			},
			Actions: func() {
				kit.GhostButton(i18n.T("skills.select_all_short"), func() {
					vis := visibleOrder.Peek()
					primary := state.selection.selectAll(vis, store.Skills.SelectedStorage.Peek())
					if primary != "" {
						store.Skills.Select(primary)
					}
				}, kit.WithSize(kit.SizeSM))
				kit.GhostButton(i18n.T("skills.clear"), func() {
					state.selection.clear(store.Skills.SelectedStorage.Peek())
				}, kit.WithSize(kit.SizeSM))
			},
		})
	})
}

func skillMultiDetailPane(store *app.Store, state *pageState) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24, 24), s.Gap(20), s.Overflow(s.Clip)).Children(func() {
		ui.Dynamic(func() {
			allItems := store.Skills.Items.Get()
			selMap := state.selection.keys.Get()
			selected := make([]domain.SkillSummary, 0, len(selMap))
			var allStorages []string
			var movableStorages []string
			var deletableStorages []string
			var updatableStorages []string
			for _, it := range allItems {
				st := it.Record.EffectiveStorageName()
				if !selMap[st] {
					continue
				}
				selected = append(selected, it)
				allStorages = append(allStorages, st)
				if !it.Record.Origin.IsBuiltin() {
					movableStorages = append(movableStorages, st)
					deletableStorages = append(deletableStorages, st)
				}
				if it.Record.UpdateAvailable {
					updatableStorages = append(updatableStorages, st)
				}
			}
			count := len(selected)
			if count == 0 {
				return
			}

			kit.DetailHeader(kit.DetailHeaderOptions{
				Icon:     ds.IconPackage,
				Title:    i18n.TN("skills.selection_count", count),
				Subtitle: i18n.T("skills.selection_hint"),
				Actions: func() {
					kit.PrimaryButton(
						i18n.T("skills.install_selection"),
						func() { state.openBatchInstall(allStorages) },
						kit.WithIcon(ds.IconDownload),
						kit.WithSize(kit.SizeSM),
					)
				},
			})

			ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
				kit.Button(
					i18n.T("common.move_to_group"),
					func() { state.openBatchMoveGroup(movableStorages) },
					kit.WithIcon(ds.IconFolder),
					kit.WithSize(kit.SizeSM),
					kit.WithDisabled(len(movableStorages) == 0),
				)
				kit.Button(
					i18n.T("common.set_tags"),
					func() { state.openBatchAssignTags(allStorages) },
					kit.WithIcon(ds.IconHash),
					kit.WithSize(kit.SizeSM),
				)
				if len(updatableStorages) > 0 {
					kit.Button(
						i18n.T("skills.update"),
						func() {
							targets := append([]string(nil), updatableStorages...)
							ch := store.Skills.UpdateAll(targets...)
							go func() {
								if err := <-ch; err == nil {
									store.Notify(app.ToastSuccess, i18n.T("updates.skill_updated"), "")
								}
							}()
						},
						kit.WithIcon(ds.IconRotateCW),
						kit.WithSize(kit.SizeSM),
						kit.WithDisabledFunc(func() bool { return store.Skills.Updating.Get() }),
					)
				}
				kit.DangerButton(
					i18n.T("common.delete"),
					func() { state.openBatchDelete(deletableStorages) },
					kit.WithIcon(ds.IconTrash),
					kit.WithSize(kit.SizeSM),
					kit.WithDisabled(len(deletableStorages) == 0),
				)
			})

			const previewMax = 6
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				for i, it := range selected {
					if i >= previewMax {
						break
					}
					item := it
					kit.InsetBox(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
							ic := ds.IconPackage
							if item.Record.Origin.IsBuiltin() {
								ic = ds.IconCrown
							}
							kit.IconToned(ic, kit.ToneNeutral, 14)
							kit.MonoLabel(item.Record.Name).Style(s.Grow(1), s.SingleLine(true))
							if item.Record.UpdateAvailable {
								kit.UpdateDot()
							}
						})
					})
				}
				if count > previewMax {
					kit.MutedText(i18n.T("skills.and_more", "count", count-previewMax)).Style(s.PaddingTop(4))
				}
			})
		})
	})
}

func batchDeleteSkillsDialog(store *app.Store, state *pageState) {
	ui.DynamicOn(state.batchDeleteOpen.Get, func(open bool) {
		if !open {
			return
		}
		storages := append([]string(nil), state.batchDeleteStorages.Peek()...)
		summaries := selectedSkillSummaries(store, storages, false)
		count := len(storages)
		if count == 0 {
			return
		}

		kit.DialogSized(state.batchDeleteOpen, 420, i18n.T("install.delete_batch_confirm", "count", count), func() {
			kit.SecondaryText(i18n.T("skills.delete_warning"))
			const previewMax = 6
			kit.InsetBox(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					for i, it := range summaries {
						if i >= previewMax {
							break
						}
						kit.MonoSecondary(it.Record.Name).Style(s.SingleLine(true))
					}
					if len(summaries) > previewMax {
						kit.MutedText(i18n.T("skills.and_more", "count", len(summaries)-previewMax))
					}
				})
			})
		}, func() {
			kit.GhostButton(i18n.T("common.cancel"), func() { state.batchDeleteOpen.Set(false) })
			kit.DangerButton(i18n.T("common.delete"), func() {
				ch := store.Skills.BatchRemove(storages)
				store.Go(func() {
					res := <-ch
					store.Post(func() {
						state.batchDeleteOpen.Set(false)
						state.selection.clear(store.Skills.SelectedStorage.Peek())
						if res.Failed > 0 {
							kit.NotifyError(
								i18n.T("install.deleted_failed", "count", res.Succeeded, "failed", res.Failed),
								"",
							)
						}
					})
				})
			})
		})
	})
}
