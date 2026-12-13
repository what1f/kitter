package skills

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

func skillDetailPane(store *app.Store, state *pageState) {
	editingDesc := ui.NewSignal(false)
	descDraft := ui.NewSignal("")
	triggerIdx := ui.NewSignal(0)
	groupSel := ui.NewSignal("")
	tagPopoverOpen := ui.NewSignal(false)
	markdownSig := ui.NewSignal("")

	syncing := false
	lastStorage := ""

	ui.Watch(
		func() *app.SkillDetail { return store.Skills.SelectedDetail.Get() },
		func(d, _ *app.SkillDetail) {
			syncing = true
			if d == nil {
				lastStorage = ""
				editingDesc.Set(false)
				descDraft.Set("")
				triggerIdx.Set(0)
				groupSel.Set("")
				markdownSig.Set("")
				tagPopoverOpen.Set(false)
				syncing = false
				return
			}
			storage := d.Summary.Record.EffectiveStorageName()
			if storage != lastStorage {
				lastStorage = storage
				editingDesc.Set(false)
				tagPopoverOpen.Set(false)
			}
			if !editingDesc.Peek() {
				descDraft.Set(d.Summary.DisplayDescription())
			}
			tIdx := triggerModeToIndex(d.TriggerMode)
			if triggerIdx.Peek() != tIdx {
				triggerIdx.Set(tIdx)
			}
			gid := ""
			if d.Summary.Record.GroupID != nil {
				gid = *d.Summary.Record.GroupID
			}
			if groupSel.Peek() != gid {
				groupSel.Set(gid)
			}
			if markdownSig.Peek() != d.Markdown {
				markdownSig.Set(d.Markdown)
			}
			syncing = false
		},
	)

	ui.Watch(triggerIdx.Get, func(idx, _ int) {
		if syncing {
			return
		}
		d := store.Skills.SelectedDetail.Peek()
		if d == nil {
			return
		}
		next := indexToTriggerMode(idx)
		if d.TriggerMode == next {
			return
		}
		storage := d.Summary.Record.EffectiveStorageName()
		ch := store.Skills.SetTriggerMode(storage, next)
		go func() {
			if err := <-ch; err == nil {
				store.Notify(app.ToastSuccess, i18n.T("skills.trigger_timing_updated"), "")
			}
		}()
	})

	ui.Watch(groupSel.Get, func(gid, _ string) {
		if syncing {
			return
		}
		d := store.Skills.SelectedDetail.Peek()
		if d == nil {
			return
		}
		cur := ""
		if d.Summary.Record.GroupID != nil {
			cur = *d.Summary.Record.GroupID
		}
		if cur == gid {
			return
		}
		var ptr *string
		if gid != "" {
			v := gid
			ptr = &v
		}
		storage := d.Summary.Record.EffectiveStorageName()
		ch := store.Skills.MoveToGroup(storage, ptr)
		go func() {
			if err := <-ch; err == nil {
				store.Notify(app.ToastSuccess, i18n.T("skills.group_updated"), "")
			}
		}()
	})

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
		ui.Show(
			func() bool { return store.Skills.SelectedDetail.Get() != nil },
			func() {
				detailHeader(store, state)
				kit.Divider()

				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
					ui.Column().Style(
						s.Width(s.Fill),
						s.Padding(16),
						s.Gap(14),
					).Children(func() {
						detailDescriptionCard(store, editingDesc, descDraft)
						detailMetadataCard(store, triggerIdx, groupSel)
						detailTagsCard(store, state, tagPopoverOpen)
						detailInstallsCard(store, state)
						detailMarkdownCard(store, markdownSig)
					})
				})
			},
			func() {
				kit.EmptyState(
					ds.IconSparkle,
					i18n.T("common.skills"),
					i18n.T("skills.empty_hint"),
					func() {
						kit.PrimaryButton(
							i18n.T("common.add_skill"),
							func() { state.addOpen.Set(true) },
							kit.WithIcon(ds.IconPlus),
							kit.WithSize(kit.SizeSM),
						)
					},
				)
			},
		)
	})
}

func detailHeader(store *app.Store, state *pageState) {
	ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Height(52),
		s.Padding(0, 16),
		s.Align(s.Center),
		s.Gap(10),
		s.NoShrink(true),
	).Children(func() {
		kit.StatusDotFunc(func() kit.Tone {
			d := store.Skills.SelectedDetail.Get()
			if d == nil {
				return kit.ToneNeutral
			}
			return skillStatusTone(d.Summary)
		}, 8)

		kit.Heading(func() string {
			d := store.Skills.SelectedDetail.Get()
			if d == nil {
				return ""
			}
			return d.Summary.Record.Name
		}).Style(s.Grow(1), s.SingleLine(true))

		ui.Dynamic(func() {
			d := store.Skills.SelectedDetail.Get()
			if d == nil {
				return
			}
			if d.Summary.Version != nil && strings.TrimSpace(*d.Summary.Version) != "" {
				kit.Chip(*d.Summary.Version)
			}
		})

		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Gap(6),
			s.NoShrink(true),
		).Children(func() {
			kit.PrimaryButton(
				i18n.T("common.install"),
				func() {
					if d := store.Skills.SelectedDetail.Peek(); d != nil {
						state.openInstall(d.Summary.Record.EffectiveStorageName(), d.Summary.Record.Name)
					}
				},
				kit.WithIcon(ds.IconDownload),
				kit.WithSize(kit.SizeSM),
			)

			ui.Show(func() bool {
				d := store.Skills.SelectedDetail.Get()
				return d != nil && d.CanUpdate
			}, func() {
				kit.Button(
					i18n.T("skills.update"),
					func() {
						if d := store.Skills.SelectedDetail.Peek(); d != nil {
							ch := store.Skills.UpdateSkill(d.Summary.Record.EffectiveStorageName())
							go func() {
								if err := <-ch; err == nil {
									store.Notify(app.ToastSuccess, i18n.T("updates.skill_updated"), "")
								}
							}()
						}
					},
					kit.WithIcon(ds.IconRotateCW),
					kit.WithSize(kit.SizeSM),
					kit.WithDisabledFunc(store.Skills.Updating.Get),
				)
			})

			kit.IconButton(
				ds.IconPencil,
				i18n.T("common.rename"),
				func() {
					if d := store.Skills.SelectedDetail.Peek(); d != nil {
						state.openRenameSkill(d.Summary.Record.EffectiveStorageName(), d.Summary.Record.Name)
					}
				},
				kit.WithDisabledFunc(func() bool {
					d := store.Skills.SelectedDetail.Get()
					return d == nil || d.Summary.Record.Origin.IsBuiltin()
				}),
			)

			kit.IconButton(
				ds.IconTrash,
				i18n.T("skills.delete_skill"),
				func() {
					if d := store.Skills.SelectedDetail.Peek(); d != nil {
						state.openDeleteSkill(d.Summary.Record.EffectiveStorageName(), d.Summary.Record.Name)
					}
				},
				kit.WithDisabledFunc(func() bool {
					d := store.Skills.SelectedDetail.Get()
					return d == nil || d.Summary.Record.Origin.IsBuiltin()
				}),
			)
		})
	})
}

func detailDescriptionCard(
	store *app.Store,
	editingDesc *ui.Signal[bool],
	descDraft *ui.Signal[string],
) {
	saveDesc := func(val string) {
		d := store.Skills.SelectedDetail.Peek()
		if d == nil {
			return
		}
		storage := d.Summary.Record.EffectiveStorageName()
		ch := store.Skills.SetCustomDescription(storage, val)
		go func() {
			if err := <-ch; err == nil {
				store.Post(func() { editingDesc.Set(false) })
				store.Notify(app.ToastSuccess, i18n.T("cli.description_saved"), "")
			}
		}()
	}

	kit.Card(func() {
		kit.SectionHeader(i18n.T("install.skill"), func() {
			ui.Show(func() bool {
				d := store.Skills.SelectedDetail.Get()
				return !editingDesc.Get() && d != nil && d.Summary.Record.CustomDescription != nil &&
					strings.TrimSpace(*d.Summary.Record.CustomDescription) != ""
			}, func() {
				kit.GhostButton(i18n.T("skills.clear"), func() { saveDesc("") }, kit.WithSize(kit.SizeSM))
			})
			ui.Show(func() bool { return !editingDesc.Get() }, func() {
				kit.GhostButton(i18n.T("skills.edit"), func() {
					if d := store.Skills.SelectedDetail.Peek(); d != nil {
						descDraft.Set(d.Summary.DisplayDescription())
					}
					editingDesc.Set(true)
				}, kit.WithIcon(ds.IconPencil), kit.WithSize(kit.SizeSM))
			})
		})

		ui.Show(
			editingDesc,
			func() {
				kit.TextArea(
					descDraft,
					kit.WithPlaceholder(i18n.T("skills.description_empty")),
					kit.WithLines(2, 6),
				).Style(s.Width(s.Fill))
				ui.Row().Style(
					s.Direction(s.Horizontal),
					s.Width(s.Fill),
					s.Justify(s.End),
					s.Gap(8),
				).Children(func() {
					kit.Button(i18n.T("common.cancel"), func() {
						editingDesc.Set(false)
					}, kit.WithSize(kit.SizeSM))
					kit.PrimaryButton(i18n.T("presets.save"), func() {
						saveDesc(strings.TrimSpace(descDraft.Peek()))
					}, kit.WithSize(kit.SizeSM))
				})
			},
			func() {
				kit.SecondaryText(func() string {
					d := store.Skills.SelectedDetail.Get()
					if d == nil {
						return ""
					}
					if desc := strings.TrimSpace(d.Summary.DisplayDescription()); desc != "" {
						return desc
					}
					return i18n.T("skills.description_empty")
				})
			},
		)
	})
}

func detailMetadataCard(
	store *app.Store,
	triggerIdx *ui.Signal[int],
	groupSel *ui.Signal[string],
) {
	kit.Card(func() {
		kit.CardRow(
			func() { kit.Text(i18n.T("skills.trigger_timing")) },
			func() {
				kit.Segmented(
					triggerIdx,
					i18n.T("skills.follow_skill"),
					i18n.T("skills.manual_trigger"),
					i18n.T("skills.automatic_trigger"),
				)
			},
		)
		kit.Divider()
		kit.CardRow(
			func() { kit.Text(i18n.T("common.group")) },
			func() {
				kit.SelectNamed(
					groupSel,
					func() []string { return groupOptionIDs(store.Skills.Groups.Peek()) },
					func(id string) string { return groupOptionLabel(store.Skills.Groups.Get(), id) },
					kit.WithSelectPlaceholder(i18n.T("organize.no_group")),
					kit.WithSelectLabel(i18n.T("common.group")),
				)
			},
		)
		kit.Divider()
		kit.CardRow(
			func() { kit.Text(i18n.T("add.source")) },
			func() {
				ui.Dynamic(func() {
					d := store.Skills.SelectedDetail.Get()
					if d == nil {
						return
					}
					label := d.Summary.Record.Origin.Source().DefaultLabel()
					if label == "" {
						label = i18n.T("sources.local_skill")
					}
					kit.SecondaryText(label).Style(s.SingleLine(true))
					if d.IsLinked {
						kit.Chip(i18n.T("add.local_mode_link"))
					}
				})
			},
		)
	})
}

func groupOptionIDs(groups []domain.SkillGroup) []string {
	ids := make([]string, 0, len(groups)+1)
	ids = append(ids, "")
	for _, g := range groups {
		ids = append(ids, g.ID)
	}
	return ids
}

func groupOptionLabel(groups []domain.SkillGroup, id string) string {
	if id == "" {
		return i18n.T("organize.no_group")
	}
	idx := slices.IndexFunc(groups, func(g domain.SkillGroup) bool { return g.ID == id })
	if idx >= 0 {
		return groups[idx].Name
	}
	return id
}

func triggerModeToIndex(m domain.TriggerMode) int {
	switch m {
	case domain.TriggerManual:
		return 1
	case domain.TriggerAutomatic:
		return 2
	default:
		return 0
	}
}

func indexToTriggerMode(idx int) domain.TriggerMode {
	switch idx {
	case 1:
		return domain.TriggerManual
	case 2:
		return domain.TriggerAutomatic
	default:
		return domain.TriggerFollowSkill
	}
}
