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
		storage := state.moveGroupStorage.Peek()
		name := state.moveGroupName.Peek()
		groups := store.Skills.Groups.Peek()

		kit.DialogSized(state.moveGroupOpen, 420, i18n.T("common.move_to_group"), func() {
			kit.MonoMuted(name)
			kit.FlushCard(func() {
				kit.ListRow(kit.ListRowOptions{
					Height: 40,
					OnClick: func() {
						state.moveGroupOpen.Set(false)
						go func() { _ = <-store.Skills.MoveToGroup(storage, nil) }()
					},
					Content: func() {
						kit.Text(i18n.T("organize.no_group")).Style(s.Grow(1))
					},
				})
				for _, g := range groups {
					gid := g.ID
					kit.Divider()
					kit.ListRow(kit.ListRowOptions{
						Height: 40,
						OnClick: func() {
							state.moveGroupOpen.Set(false)
							go func() { _ = <-store.Skills.MoveToGroup(storage, &gid) }()
						},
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
		storage := state.assignTagsStorage.Peek()
		name := state.assignTagsName.Peek()

		kit.DialogSized(state.assignTagsOpen, 420, i18n.T("common.set_tags"), func() {
			kit.MonoMuted(name)
			ui.Dynamic(func() {
				allTags := store.Skills.Tags.Get()
				assigned := map[domain.TagID]bool{}
				for _, tid := range store.Skills.TagAssignments.Get()[storage] {
					assigned[tid] = true
				}
				kit.FlushCard(func() {
					for i, t := range allTags {
						tid := t.ID
						has := assigned[tid]
						kit.ListRow(kit.ListRowOptions{
							Height: 38,
							OnClick: func() {
								go func() { _ = <-store.Skills.ToggleTag(storage, tid) }()
							},
							Content: func() {
								kit.MonoLabel("#" + formatTagPath(t, allTags)).Style(s.Grow(1), s.SingleLine(true))
								if has {
									kit.Icon(ds.IconCheck, 14)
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
