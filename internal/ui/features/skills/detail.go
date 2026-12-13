package skills

import (
	"os"
	"path/filepath"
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
	activeTab := ui.NewSignal(0) // 0: Installs, 1: Content
	descExpanded := ui.NewSignal(false)
	editingDesc := ui.NewSignal(false)
	descDraft := ui.NewSignal("")
	triggerIdx := ui.NewSignal(0)
	groupSel := ui.NewSignal("")
	tagPopoverOpen := ui.NewSignal(false)
	selectedFile := ui.NewSignal("SKILL.md")
	fileContentSig := ui.NewSignal("")

	syncing := false
	lastStorage := ""

	loadSkillFile := func(d *app.SkillDetail, rel string) {
		if d == nil {
			fileContentSig.Set("")
			return
		}
		if rel == "" || rel == "SKILL.md" {
			fileContentSig.Set(d.Markdown)
			return
		}
		full := filepath.Join(d.Summary.Path, filepath.FromSlash(rel))
		data, err := os.ReadFile(full)
		if err != nil {
			fileContentSig.Set(d.Markdown)
			return
		}
		fileContentSig.Set(string(data))
	}

	ui.Watch(
		func() *app.SkillDetail { return store.Skills.SelectedDetail.Get() },
		func(d, _ *app.SkillDetail) {
			syncing = true
			if d == nil {
				lastStorage = ""
				descExpanded.Set(false)
				editingDesc.Set(false)
				descDraft.Set("")
				triggerIdx.Set(0)
				groupSel.Set("")
				selectedFile.Set("SKILL.md")
				fileContentSig.Set("")
				tagPopoverOpen.Set(false)
				syncing = false
				return
			}
			storage := d.Summary.Record.EffectiveStorageName()
			if storage != lastStorage {
				lastStorage = storage
				descExpanded.Set(false)
				editingDesc.Set(false)
				tagPopoverOpen.Set(false)
				selectedFile.Set("SKILL.md")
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
			curFile := selectedFile.Peek()
			if curFile == "" || (curFile != "SKILL.md" && !slices.Contains(d.Files, curFile)) {
				curFile = "SKILL.md"
				selectedFile.Set(curFile)
			}
			loadSkillFile(d, curFile)
			syncing = false
		},
	)

	ui.Watch(selectedFile.Get, func(rel, _ string) {
		if syncing {
			return
		}
		loadSkillFile(store.Skills.SelectedDetail.Peek(), rel)
	})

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
				detailDescriptionAndTags(store, state, descExpanded, tagPopoverOpen)

				kit.Tabs(
					activeTab,
					i18n.T("skills.installs"),
					i18n.T("skills.content"),
				).Style(s.Padding(0, 24, 10, 24))

				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Overflow(s.Clip)).Children(func() {
					kit.TabPanels(
						activeTab,
						func() { detailInstallsTab(store, state) },
						func() {
							detailContentTab(
								store,
								state,
								selectedFile,
								fileContentSig,
								triggerIdx,
								groupSel,
								editingDesc,
								descDraft,
							)
						},
					)
				})
			},
			func() {
				kit.EmptyState(
					ds.IconPackage,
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
	toggleManual := func() {
		d := store.Skills.SelectedDetail.Peek()
		if d == nil {
			return
		}
		next := domain.TriggerManual
		if d.Summary.ManualOnly {
			next = domain.TriggerAutomatic
		}
		ch := store.Skills.SetTriggerMode(d.Summary.Record.EffectiveStorageName(), next)
		go func() {
			if err := <-ch; err == nil {
				store.Notify(app.ToastSuccess, i18n.T("skills.trigger_timing_updated"), "")
			}
		}()
	}

	ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Padding(20, 24, 14, 24),
		s.Align(s.Center),
		s.Gap(12),
		s.NoShrink(true),
	).DragWindow().Children(func() {
		ui.Dynamic(func() {
			d := store.Skills.SelectedDetail.Get()
			icon := ds.IconPackage
			if d != nil && d.Summary.Record.Origin.IsBuiltin() {
				icon = ds.IconCrown
			}
			kit.IconTile(icon, 36)
		})

		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Gap(8),
				s.Width(s.Fill),
			).Children(func() {
				kit.Title(func() string {
					d := store.Skills.SelectedDetail.Get()
					if d == nil {
						return ""
					}
					return d.Summary.Record.Name
				}).Style(s.FontWeight(s.Bold), s.SingleLine(true))

				ui.Dynamic(func() {
					d := store.Skills.SelectedDetail.Get()
					if d == nil || !d.Summary.ManualOnly {
						return
					}
					kit.Pill(
						i18n.T("common.manual"),
						kit.WithPillIcon(ds.IconHand),
						kit.WithPillTooltip(i18n.T("skills.trigger_timing")),
						kit.WithPillOnClick(toggleManual),
					)
				})
			})

			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Gap(6),
				s.Width(s.Fill),
			).Children(func() {
				kit.MutedText(func() string {
					d := store.Skills.SelectedDetail.Get()
					if d == nil {
						return ""
					}
					label := strings.TrimSpace(d.Summary.Record.Origin.Source().DefaultLabel())
					if label == "" {
						return i18n.T("sources.local_skill")
					}
					return label
				}).Style(s.SingleLine(true))

				ui.Dynamic(func() {
					d := store.Skills.SelectedDetail.Get()
					if d == nil || !d.IsLinked {
						return
					}
					kit.Pill(i18n.T("add.local_mode_link"))
				})
			})
		})

		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Gap(4),
			s.NoShrink(true),
		).Children(func() {
			ui.Show(func() bool {
				d := store.Skills.SelectedDetail.Get()
				return d != nil && d.CanUpdate
			}, func() {
				kit.IconButton(
					ds.IconRotateCW,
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
					kit.WithDisabledFunc(store.Skills.Updating.Get),
				)
			})

			kit.DangerIconButton(
				ds.IconTrash,
				i18n.T("skills.delete_skill"),
				func() {
					if d := store.Skills.SelectedDetail.Peek(); d != nil && !d.Summary.Record.Origin.IsBuiltin() {
						state.openDeleteSkill(d.Summary.Record.EffectiveStorageName(), d.Summary.Record.Name)
					}
				},
				kit.WithDisabledFunc(func() bool {
					d := store.Skills.SelectedDetail.Get()
					return d == nil || d.Summary.Record.Origin.IsBuiltin()
				}),
			)

			kit.IconButton(
				ds.IconDownload,
				i18n.T("skills.install_skill"),
				func() {
					if d := store.Skills.SelectedDetail.Peek(); d != nil {
						state.openInstall(d.Summary.Record.EffectiveStorageName(), d.Summary.Record.Name)
					}
				},
			)
		})
	})
}

func detailDescriptionAndTags(
	store *app.Store,
	state *pageState,
	descExpanded *ui.Signal[bool],
	tagPopoverOpen *ui.Signal[bool],
) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(0, 24, 16, 24),
		s.Gap(10),
		s.NoShrink(true),
	).Children(func() {
		ui.Dynamic(func() {
			d := store.Skills.SelectedDetail.Get()
			if d == nil {
				return
			}
			desc := strings.TrimSpace(d.Summary.DisplayDescription())
			if desc == "" {
				kit.MutedText(i18n.T("skills.description_empty"))
				return
			}
			longDesc := isLongDescription(desc)
			expanded := descExpanded.Get()
			shown := desc
			if longDesc && !expanded {
				shown = truncateDescription(desc, 180)
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				kit.SecondaryText(shown)
				if longDesc {
					label := i18n.T("skills.more")
					icon := ds.IconChevronDown
					if expanded {
						label = i18n.T("skills.less")
						icon = ds.IconChevronUp
					}
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center)).Children(func() {
						kit.GhostButton(
							label,
							func() { descExpanded.Set(!descExpanded.Peek()) },
							kit.WithIcon(icon),
							kit.WithSize(kit.SizeSM),
						)
					})
				}
			})
		})

		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Wrap(true),
			s.Align(s.Center),
			s.Gap(6),
		).Children(func() {
			ui.Dynamic(func() {
				d := store.Skills.SelectedDetail.Get()
				if d == nil || len(d.Tags) == 0 {
					return
				}
				storage := d.Summary.Record.EffectiveStorageName()
				for _, t := range d.Tags {
					tag := t
					kit.TagChip(tag.Name, func() {
						store.Skills.ToggleTag(storage, tag.ID)
					})
				}
			})

			addTrigger := kit.GhostButton(
				i18n.T("skills.add_tag"),
				func() { tagPopoverOpen.Set(!tagPopoverOpen.Peek()) },
				kit.WithIcon(ds.IconPlus),
				kit.WithSize(kit.SizeSM),
			)
			detailTagPopover(store, state, addTrigger, tagPopoverOpen)
		})
	})
}
