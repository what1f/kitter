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

func skillsFilterPopover(
	store *app.Store,
	state *pageState,
	anchor ui.Element,
	hasActiveFilters *ui.Memo[bool],
) {
	installIdx := ui.NewSignal(installFilterToIndex(store.Skills.InstallFilter.Peek()))
	sortIdx := ui.NewSignal(sortModeToIndex(store.Skills.SortMode.Peek()))
	syncing := false

	ui.Watch(store.Skills.InstallFilter.Get, func(v, _ app.SkillInstallFilter) {
		syncing = true
		idx := installFilterToIndex(v)
		if installIdx.Peek() != idx {
			installIdx.Set(idx)
		}
		syncing = false
	})
	ui.Watch(installIdx.Get, func(idx, _ int) {
		if syncing {
			return
		}
		next := indexToInstallFilter(idx)
		if store.Skills.InstallFilter.Peek() != next {
			store.Skills.SetInstallFilter(next)
		}
	})

	ui.Watch(store.Skills.SortMode.Get, func(v, _ app.SkillSortMode) {
		syncing = true
		idx := sortModeToIndex(v)
		if sortIdx.Peek() != idx {
			sortIdx.Set(idx)
		}
		syncing = false
	})
	ui.Watch(sortIdx.Get, func(idx, _ int) {
		if syncing {
			return
		}
		next := indexToSortMode(idx)
		if store.Skills.SortMode.Peek() != next {
			store.Skills.SetSortMode(next)
		}
	})

	kit.Popover(anchor, state.filterOpen, func() {
		ui.Column().Style(s.Width(276), s.Gap(12)).Children(func() {
			kit.Field(i18n.T("skills.install_status"), func() {
				kit.SegmentedFill(
					installIdx,
					i18n.T("skills.filter_all_status"),
					i18n.T("common.installed"),
					i18n.T("skills.uninstalled"),
				)
			})

			kit.Field(tr("skills.sort", "Sort", "排序"), func() {
				kit.SegmentedFill(
					sortIdx,
					tr("skills.sort_recent", "Recent", "最近"),
					tr("skills.sort_name", "Name", "名称"),
					i18n.T("common.installed"),
				)
			})

			kit.Switch(store.Skills.UpdateOnly, i18n.T("updates.available"))

			kit.SectionHeader(i18n.T("common.tags"), func() {
				kit.GhostButton(
					i18n.T("common.manage_tags"),
					func() {
						state.filterOpen.Set(false)
						state.tagsOpen.Set(true)
					},
					kit.WithSize(kit.SizeSM),
				)
			})

			ui.Show(
				func() bool { return len(store.Skills.Tags.Get()) > 0 },
				func() {
					ui.Row().Style(
						s.Direction(s.Horizontal),
						s.Width(s.Fill),
						s.Wrap(true),
						s.Gap(6),
					).Children(func() {
						ui.For(
							store.Skills.Tags,
							func(t domain.Tag) domain.TagID { return t.ID },
							func(t domain.Tag) {
								tag := t
								ui.Dynamic(func() {
									active := slices.Contains(store.Skills.TagIDs.Get(), tag.ID)
									tone := kit.ToneNeutral
									if active {
										tone = kit.ToneAccent
									}
									kit.Chip(
										tag.Name,
										kit.WithChipIcon(ds.IconHash),
										kit.WithChipTone(tone),
										kit.WithChipOnClick(func() { store.Skills.ToggleFilterTag(tag.ID) }),
									)
								})
							},
						)
					})
				},
				func() {
					kit.MutedText(i18n.T("common.no_tags_yet"))
				},
			)

			ui.Show(hasActiveFilters, func() {
				kit.Divider()
				ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Justify(s.End)).Children(func() {
					kit.GhostButton(
						i18n.T("skills.clear_filter"),
						func() {
							store.Skills.ClearFilters()
							store.Skills.SetSortMode(app.SkillSortRecent)
						},
						kit.WithSize(kit.SizeSM),
					)
				})
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
}

func skillsGroupBar(store *app.Store, state *pageState) {
	ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Wrap(true),
		s.Gap(6),
		s.Padding(2, 12, 8, 12),
		s.NoShrink(true),
	).Children(func() {
		ui.Dynamic(func() {
			cur := store.Skills.GroupID.Get()
			groupChip(i18n.T("common.all_skills"), cur == "", func() { store.Skills.SetGroupID("") })
			groupChip(i18n.T("organize.no_group"), cur == app.UngroupedGroupID, func() {
				store.Skills.SetGroupID(app.UngroupedGroupID)
			})
		})

		ui.For(
			store.Skills.Groups,
			func(g domain.SkillGroup) string { return g.ID },
			func(g domain.SkillGroup) {
				grp := g
				ui.Dynamic(func() {
					active := store.Skills.GroupID.Get() == grp.ID
					el := groupChip(grp.Name, active, func() { store.Skills.SetGroupID(grp.ID) })
					kit.ContextMenu(el, func() []kit.ContextMenuItem {
						return []kit.ContextMenuItem{
							{
								Label:   i18n.T("common.rename"),
								Icon:    ds.IconPencil,
								OnClick: func() { state.openRenameGroup(grp) },
							},
							{
								Label:   i18n.T("skills.delete_group"),
								Icon:    ds.IconTrash,
								Danger:  true,
								OnClick: func() { state.openDeleteGroup(store, grp) },
							},
						}
					})
				})
			},
		)

		kit.IconButton(
			ds.IconFolder,
			i18n.T("common.manage_groups"),
			func() { state.groupsOpen.Set(true) },
		)
		kit.IconButton(
			ds.IconHash,
			i18n.T("common.manage_tags"),
			func() { state.tagsOpen.Set(true) },
		)
	})
}

func groupChip(label string, active bool, onClick func()) ui.Element {
	tone := kit.ToneNeutral
	if active {
		tone = kit.ToneAccent
	}
	return kit.Chip(label, kit.WithChipTone(tone), kit.WithChipOnClick(onClick))
}

func installFilterToIndex(f app.SkillInstallFilter) int {
	switch f {
	case app.InstallFilterInstalled:
		return 1
	case app.InstallFilterNotInstalled:
		return 2
	default:
		return 0
	}
}

func indexToInstallFilter(idx int) app.SkillInstallFilter {
	switch idx {
	case 1:
		return app.InstallFilterInstalled
	case 2:
		return app.InstallFilterNotInstalled
	default:
		return app.InstallFilterAll
	}
}

func sortModeToIndex(m app.SkillSortMode) int {
	switch m {
	case app.SkillSortName:
		return 1
	case app.SkillSortInstalled:
		return 2
	default:
		return 0
	}
}

func indexToSortMode(idx int) app.SkillSortMode {
	switch idx {
	case 1:
		return app.SkillSortName
	case 2:
		return app.SkillSortInstalled
	default:
		return app.SkillSortRecent
	}
}
