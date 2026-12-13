package skills

import (
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func detailTagsCard(store *app.Store, state *pageState, popoverOpen *ui.Signal[bool]) {
	kit.Card(func() {
		kit.SectionHeader(i18n.T("common.tags"), func() {
			addTrigger := kit.IconButton(
				ds.IconPlus,
				i18n.T("skills.add_tag"),
				func() { popoverOpen.Set(!popoverOpen.Peek()) },
			)
			kit.Popover(addTrigger, popoverOpen, func() {
				ui.Column().Style(s.Width(220), s.Gap(8)).Children(func() {
					kit.SectionHeader(i18n.T("organize.skill_tags"), func() {
						kit.GhostButton(i18n.T("common.manage_tags"), func() {
							popoverOpen.Set(false)
							state.tagsOpen.Set(true)
						}, kit.WithSize(kit.SizeSM))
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
											d := store.Skills.SelectedDetail.Get()
											assigned := false
											if d != nil {
												for _, at := range d.Tags {
													if at.ID == tag.ID {
														assigned = true
														break
													}
												}
											}
											tone := kit.ToneNeutral
											if assigned {
												tone = kit.ToneAccent
											}
											kit.Chip(
												tag.Name,
												kit.WithChipIcon(ds.IconHash),
												kit.WithChipTone(tone),
												kit.WithChipOnClick(func() {
													if cur := store.Skills.SelectedDetail.Peek(); cur != nil {
														store.Skills.ToggleTag(cur.Summary.Record.EffectiveStorageName(), tag.ID)
													}
												}),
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
				})
			}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
		})

		ui.Dynamic(func() {
			d := store.Skills.SelectedDetail.Get()
			if d == nil || len(d.Tags) == 0 {
				kit.MutedText(i18n.T("common.no_tags_yet"))
				return
			}
			storage := d.Summary.Record.EffectiveStorageName()
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Width(s.Fill),
				s.Wrap(true),
				s.Gap(6),
			).Children(func() {
				for _, t := range d.Tags {
					tag := t
					kit.TagChip(tag.Name, func() {
						store.Skills.ToggleTag(storage, tag.ID)
					})
				}
			})
		})
	})
}

func detailInstallsCard(store *app.Store, state *pageState) {
	homeDir := store.HomeDir()
	kit.Card(func() {
		kit.SectionHeader(i18n.T("skills.installs"), func() {
			kit.GhostButton(
				i18n.T("common.install"),
				func() {
					if d := store.Skills.SelectedDetail.Peek(); d != nil {
						state.openInstall(d.Summary.Record.EffectiveStorageName(), d.Summary.Record.Name)
					}
				},
				kit.WithIcon(ds.IconPlus),
				kit.WithSize(kit.SizeSM),
			)
		})

		ui.Dynamic(func() {
			d := store.Skills.SelectedDetail.Get()
			if d == nil || len(d.InstalledProjects) == 0 {
				kit.MutedText(i18n.T("skills.installation_empty"))
				return
			}
			storage := d.Summary.Record.EffectiveStorageName()
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				for _, projPath := range d.InstalledProjects {
					p := projPath
					isGlobal := p == homeDir || p == app.GlobalProjectPath
					icon := ds.IconFolder
					title := filepath.Base(p)
					subtitle := p
					if isGlobal {
						icon = ds.IconHouse
						title = i18n.T("common.global")
						subtitle = ""
					}
					kit.CardRow(
						func() {
							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
								kit.Icon(icon, 15)
								ui.Column().Style(s.Grow(1), s.Gap(1), s.Overflow(s.Clip)).Children(func() {
									kit.Text(title).Style(s.SingleLine(true))
									if subtitle != "" {
										kit.Caption(subtitle).Style(s.SingleLine(true))
									}
								})
							})
						},
						func() {
							kit.IconButton(
								ds.IconTrash,
								i18n.T("common.remove"),
								func() {
									ch := store.Skills.UninstallFromProject(storage, p, isGlobal, nil)
									go func() {
										if err := <-ch; err == nil {
											msgKey := "install.project_removed"
											if isGlobal {
												msgKey = "install.global_removed"
											}
											store.Notify(app.ToastSuccess, i18n.T(msgKey), "")
										}
									}()
								},
							)
						},
					)
				}
			})
		})
	})
}

func detailMarkdownCard(store *app.Store, markdownSig *ui.Signal[string]) {
	kit.Card(func() {
		kit.SectionHeader(i18n.T("skills.content"))

		ui.Dynamic(func() {
			d := store.Skills.SelectedDetail.Get()
			if d == nil || len(d.Files) <= 1 {
				return
			}
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Width(s.Fill),
				s.Wrap(true),
				s.Gap(6),
			).Children(func() {
				for _, f := range d.Files {
					kit.Chip(f, kit.WithChipIcon(ds.IconFile))
				}
			})
		})

		kit.TextArea(
			markdownSig,
			kit.WithReadOnly(true),
			kit.WithMono(),
			kit.WithLines(8, 22),
		).Style(s.Width(s.Fill))
	})
}
