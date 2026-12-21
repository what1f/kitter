package skills

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func organizeDialogs(store *app.Store, state *pageState) {
	manageGroupsDialog(store, state)
	renameGroupDialog(store, state)
	deleteGroupDialog(store, state)
	manageTagsDialog(store, state)
	renameTagDialog(store, state)
	deleteTagDialog(store, state)
	renameSkillDialog(store, state)
	deleteSkillDialog(store, state)
	moveGroupDialog(store, state)
	assignTagsDialog(store, state)
}

func manageGroupsDialog(store *app.Store, state *pageState) {
	newName := ui.NewSignal("")
	errMsg := ui.NewSignal("")

	ui.Watch(state.groupsOpen.Get, func(open, _ bool) {
		if open {
			newName.Set("")
			errMsg.Set("")
		}
	})

	createGroup := func() {
		name := strings.TrimSpace(newName.Peek())
		if name == "" {
			errMsg.Set(i18n.T("errors.group_name_required"))
			return
		}
		errMsg.Set("")
		ch := store.Skills.CreateGroup(name)
		go func() {
			err := <-ch
			store.Post(func() {
				if err != nil {
					errMsg.Set(err.Error())
					return
				}
				newName.Set("")
			})
		}()
	}

	kit.Dialog(state.groupsOpen, i18n.T("common.manage_groups"), func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			kit.TextInput(
				newName,
				kit.WithPlaceholder(i18n.T("organize.new_group")),
				kit.WithOnSubmit(createGroup),
			).Style(s.Grow(1))
			kit.PrimaryButton(
				i18n.T("presets.create"),
				createGroup,
				kit.WithSize(kit.SizeSM),
				kit.WithDisabledFunc(func() bool { return strings.TrimSpace(newName.Get()) == "" }),
			)
		})

		kit.FieldError(errMsg)

		ui.Show(
			func() bool { return len(store.Skills.Groups.Get()) > 0 },
			func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(220)).Children(func() {
					kit.VirtualList(
						store.Skills.Groups,
						func(g domain.SkillGroup) string { return g.ID },
						func(g domain.SkillGroup, _ ui.ListRow) {
							grp := g
							over := ui.NewSignal(false)
							kit.DropLine(over.Get)
							row := kit.ListRow(kit.ListRowOptions{
								Height: 36,
								Content: func() {
									kit.Grip()
									kit.Icon(ds.IconFolder, 14)
									kit.MonoLabel(grp.Name).Style(s.Grow(1), s.SingleLine(true))
								},
								Actions: func() {
									kit.IconButton(
										ds.IconPencil,
										i18n.T("common.rename"),
										func() { state.openRenameGroup(grp) },
									)
									kit.DangerIconButton(
										ds.IconTrash,
										i18n.T("skills.delete_group"),
										func() { state.openDeleteGroup(store, grp) },
									)
								},
							})
							row.Drag(groupDragPayload{ID: grp.ID}).
								OnDragOver(func(v groupDragPayload, isOver bool) {
									if v.ID != grp.ID {
										over.Set(isOver)
									}
								}).
								OnDrop(func(v groupDragPayload, _ ui.Point) {
									over.Set(false)
									if v.ID == "" || v.ID == grp.ID {
										return
									}
									go func() {
										if err := <-store.Skills.MoveGroup(v.ID, grp.ID, false); err != nil {
											store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
										}
									}()
								})
						},
					).EstimatedRowHeight(38)
				})
			},
			func() {
				kit.EmptyState(ds.IconFolder, i18n.T("skills.no_groups_yet"), "")
			},
		)
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { state.groupsOpen.Set(false) })
	})
}

func renameGroupDialog(store *app.Store, state *pageState) {
	errMsg := ui.NewSignal("")

	ui.Watch(state.renameGroupOpen.Get, func(open, _ bool) {
		if open {
			errMsg.Set("")
		}
	})

	submit := func() {
		id := state.renameGroupID.Peek()
		name := strings.TrimSpace(state.renameGroupName.Peek())
		if name == "" {
			errMsg.Set(i18n.T("errors.group_name_required"))
			return
		}
		errMsg.Set("")
		ch := store.Skills.RenameGroup(id, name)
		go func() {
			err := <-ch
			store.Post(func() {
				if err != nil {
					errMsg.Set(err.Error())
					return
				}
				state.renameGroupOpen.Set(false)
			})
		}()
	}

	kit.Dialog(state.renameGroupOpen, i18n.T("common.rename"), func() {
		kit.Field(i18n.T("common.group_name"), func() {
			kit.TextInput(
				state.renameGroupName,
				kit.WithPlaceholder(i18n.T("common.group_name")),
				kit.WithOnSubmit(submit),
			).Style(s.Width(s.Fill))
		})
		kit.FieldError(errMsg)
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { state.renameGroupOpen.Set(false) })
		kit.PrimaryButton(i18n.T("presets.save"), submit, kit.WithDisabledFunc(func() bool {
			return strings.TrimSpace(state.renameGroupName.Get()) == ""
		}))
	})
}

func deleteGroupDialog(store *app.Store, state *pageState) {
	confirm := func() {
		id := state.deleteGroupID.Peek()
		withSkills := state.deleteGroupWithSkills.Peek()
		state.deleteGroupOpen.Set(false)
		ch := store.Skills.DeleteGroup(id, withSkills)
		go func() {
			if err := <-ch; err == nil {
				msgKey := "skills.group_deleted"
				if withSkills {
					msgKey = "skills.group_skills_deleted"
				}
				store.Notify(app.ToastSuccess, i18n.T(msgKey), "")
			}
		}()
	}

	kit.Dialog(state.deleteGroupOpen, i18n.T("skills.delete_group"), func() {
		kit.Subheading(func() string {
			return i18n.T("skills.delete_group_confirm", "name", state.deleteGroupName.Get())
		})
		kit.SecondaryText(i18n.T("skills.delete_group_hint"))
		ui.Show(func() bool { return state.deleteGroupCount.Get() > 0 }, func() {
			ui.Dynamic(func() {
				count := state.deleteGroupCount.Get()
				kit.Checkbox(state.deleteGroupWithSkills, i18n.TN("skills.delete_group_skills", count))
			})
		})
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { state.deleteGroupOpen.Set(false) })
		ui.Dynamic(func() {
			label := i18n.T("skills.delete_group")
			if state.deleteGroupWithSkills.Get() {
				label = i18n.T("skills.delete_group_and_skills")
			}
			kit.DangerButton(label, confirm)
		})
	})
}

func renameSkillDialog(store *app.Store, state *pageState) {
	errMsg := ui.NewSignal("")

	ui.Watch(state.renameSkillOpen.Get, func(open, _ bool) {
		if open {
			errMsg.Set("")
		}
	})

	submit := func() {
		storage := state.renameSkillStorage.Peek()
		name := strings.TrimSpace(state.renameSkillName.Peek())
		if name == "" {
			errMsg.Set(i18n.T("errors.skill_name_empty"))
			return
		}
		errMsg.Set("")
		ch := store.Skills.Rename(storage, name)
		go func() {
			err := <-ch
			store.Post(func() {
				if err != nil {
					errMsg.Set(err.Error())
					return
				}
				state.renameSkillOpen.Set(false)
			})
		}()
	}

	kit.Dialog(state.renameSkillOpen, i18n.T("common.rename"), func() {
		kit.Field(i18n.T("install.skill"), func() {
			kit.TextInput(
				state.renameSkillName,
				kit.WithOnSubmit(submit),
			).Style(s.Width(s.Fill))
		})
		kit.FieldError(errMsg)
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { state.renameSkillOpen.Set(false) })
		kit.PrimaryButton(i18n.T("presets.save"), submit, kit.WithDisabledFunc(func() bool {
			return strings.TrimSpace(state.renameSkillName.Get()) == ""
		}))
	})
}

func moveGroupDialog(store *app.Store, state *pageState) {
	ui.DynamicOn(state.moveGroupOpen.Get, func(open bool) {
		if !open {
			return
		}
		storages := append([]string(nil), state.moveGroupStorages.Peek()...)
		if len(storages) == 0 {
			if st := state.moveGroupStorage.Peek(); st != "" {
				storages = []string{st}
			}
		}
		isBatch := len(storages) > 1
		name := state.moveGroupName.Peek()
		groups := store.Skills.Groups.Peek()
		title := i18n.T("common.move_to_group")
		subtitle := name
		if isBatch {
			title = i18n.T("skills.move_skills_to_group", "count", len(storages))
			subtitle = i18n.TN("skills.selection_count", len(storages))
		}
		moveTo := func(gid *string) {
			state.moveGroupOpen.Set(false)
			if isBatch {
				ch := store.Skills.BatchMoveToGroup(storages, gid)
				store.Go(func() {
					res := <-ch
					if res.Failed > 0 && res.FirstErr != nil {
						store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), res.FirstErr.Error()) })
					}
				})
				return
			}
			go func() { _ = <-store.Skills.MoveToGroup(storages[0], gid) }()
		}

		kit.DialogSized(state.moveGroupOpen, 420, title, func() {
			kit.MonoMuted(subtitle)
			kit.FlushCard(func() {
				kit.ListRow(kit.ListRowOptions{
					Height:  40,
					OnClick: func() { moveTo(nil) },
					Content: func() {
						kit.Text(i18n.T("organize.no_group")).Style(s.Grow(1))
					},
				})
				for _, g := range groups {
					gid := g.ID
					kit.Divider()
					kit.ListRow(kit.ListRowOptions{
						Height:  40,
						OnClick: func() { moveTo(&gid) },
						Content: func() {
							kit.Icon(ds.IconFolder, 14)
							kit.MonoLabel(g.Name).Style(s.Grow(1), s.SingleLine(true))
						},
					})
				}
			})
		})
	})
}

func assignTagsDialog(store *app.Store, state *pageState) {
	ui.DynamicOn(state.assignTagsOpen.Get, func(open bool) {
		if !open {
			return
		}
		storages := append([]string(nil), state.assignTagsStorages.Peek()...)
		if len(storages) == 0 {
			if st := state.assignTagsStorage.Peek(); st != "" {
				storages = []string{st}
			}
		}
		isBatch := len(storages) > 1
		name := state.assignTagsName.Peek()
		title := i18n.T("common.set_tags")
		subtitle := name
		if isBatch {
			title = i18n.T("skills.set_tags", "count", len(storages))
			subtitle = i18n.TN("skills.selection_count", len(storages))
		}

		kit.DialogSized(state.assignTagsOpen, 420, title, func() {
			kit.MonoMuted(subtitle)
			ui.Dynamic(func() {
				allTags := store.Skills.Tags.Get()
				assignments := store.Skills.TagAssignments.Get()
				tagCounts := make(map[domain.TagID]int, len(allTags))
				for _, st := range storages {
					for _, tid := range assignments[st] {
						tagCounts[tid]++
					}
				}
				kit.FlushCard(func() {
					for i, t := range allTags {
						tid := t.ID
						cnt := tagCounts[tid]
						allHave := cnt > 0 && cnt == len(storages)
						someHave := cnt > 0 && cnt < len(storages)
						kit.ListRow(kit.ListRowOptions{
							Height: 38,
							OnClick: func() {
								if isBatch {
									if allHave {
										ch := store.Skills.BatchAssignTags(storages, nil, []domain.TagID{tid})
										go func() { _ = <-ch }()
									} else {
										ch := store.Skills.BatchAssignTags(storages, []domain.TagID{tid}, nil)
										go func() { _ = <-ch }()
									}
									return
								}
								ch := store.Skills.ToggleTag(storages[0], tid)
								go func() { _ = <-ch }()
							},
							Content: func() {
								kit.MonoLabel("#" + formatTagPath(t, allTags)).Style(s.Grow(1), s.SingleLine(true))
								if allHave {
									kit.Icon(ds.IconCheck, 14)
								} else if someHave {
									kit.StatusDot(kit.ToneNeutral, 5)
								}
							},
						})
						if i < len(allTags)-1 {
							kit.Divider()
						}
					}
					kit.Divider()
					kit.CardAddRow(i18n.T("organize.new_tag"), func() {
						state.assignTagsOpen.Set(false)
						state.tagsOpen.Set(true)
					})
				})
			})
		})
	})
}
