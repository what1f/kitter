package skills

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type flatTag struct {
	Tag   domain.Tag
	Depth int
}

func manageTagsDialog(store *app.Store, state *pageState) {
	newName := ui.NewSignal("")
	parentSel := ui.NewSignal("")
	errMsg := ui.NewSignal("")

	flatTags := ui.NewMemoFunc(func() []flatTag {
		return flattenTags(store.Skills.Tags.Get())
	}, nil)

	ui.Watch(state.tagsOpen.Get, func(open, _ bool) {
		if open {
			newName.Set("")
			parentSel.Set("")
			errMsg.Set("")
		}
	})

	createTag := func() {
		name := strings.TrimSpace(newName.Peek())
		if name == "" {
			return
		}
		var parent *domain.TagID
		if raw := parentSel.Peek(); raw != "" {
			if parsed, err := strconv.ParseUint(raw, 10, 64); err == nil && parsed > 0 {
				id := domain.TagID(parsed)
				parent = &id
			}
		}
		errMsg.Set("")
		ch := store.Skills.CreateTag(name, parent)
		go func() {
			err := <-ch
			store.Post(func() {
				if err != nil {
					errMsg.Set(err.Error())
					return
				}
				newName.Set("")
				parentSel.Set("")
			})
		}()
	}

	kit.Dialog(state.tagsOpen, i18n.T("common.manage_tags"), func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				kit.TextInput(
					newName,
					kit.WithPlaceholder(i18n.T("organize.new_tag")),
					kit.WithOnSubmit(createTag),
				).Style(s.Grow(1))
				kit.PrimaryButton(
					i18n.T("presets.create"),
					createTag,
					kit.WithSize(kit.SizeSM),
					kit.WithDisabledFunc(func() bool { return strings.TrimSpace(newName.Get()) == "" }),
				)
			})
			ui.Show(func() bool { return len(store.Skills.Tags.Get()) > 0 }, func() {
				kit.SelectNamed(
					parentSel,
					func() []string { return parentTagOptionIDs(store.Skills.Tags.Peek()) },
					func(id string) string { return parentTagOptionLabel(store.Skills.Tags.Get(), id) },
					kit.WithSelectPlaceholder(tr("tags.no_parent", "No parent tag", "无父标签")),
				).Style(s.Width(s.Fill))
			})
		})

		kit.FieldError(errMsg)

		ui.Show(
			func() bool { return len(flatTags.Get()) > 0 },
			func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(220)).Children(func() {
					kit.VirtualList(
						flatTags,
						func(ft flatTag) domain.TagID { return ft.Tag.ID },
						func(ft flatTag, _ ui.ListRow) {
							tag := ft.Tag
							indent := float32(ft.Depth) * 18
							over := ui.NewSignal(false)
							kit.DropLine(over.Get)
							row := kit.ListRow(kit.ListRowOptions{
								Height: 34,
								Content: func() {
									ui.Row().Style(
										s.Direction(s.Horizontal),
										s.Grow(1),
										s.Align(s.Center),
										s.Gap(6),
										s.PaddingLeft(indent),
									).Children(func() {
										kit.Grip()
										kit.MonoLabel("#" + tag.Name).Style(s.Grow(1), s.SingleLine(true))
									})
								},
								Actions: func() {
									kit.IconButton(
										ds.IconPencil,
										i18n.T("common.rename"),
										func() { state.openRenameTag(tag) },
									)
									kit.DangerIconButton(
										ds.IconTrash,
										i18n.T("common.delete"),
										func() { state.openDeleteTag(store, tag) },
									)
								},
							})
							row.Drag(tag.ID).
								OnDragOver(func(v domain.TagID, isOver bool) {
									if v != tag.ID {
										over.Set(isOver)
									}
								}).
								OnDrop(func(v domain.TagID, _ ui.Point) {
									over.Set(false)
									if v == 0 || v == tag.ID {
										return
									}
									go func() {
										if err := <-store.Skills.MoveTag(v, tag.ID, false); err != nil {
											store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
										}
									}()
								})
						},
					).EstimatedRowHeight(36)
				})
			},
			func() {
				kit.EmptyState(ds.IconHash, i18n.T("common.no_tags_yet"), "")
			},
		)
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { state.tagsOpen.Set(false) })
	})
}

func renameTagDialog(store *app.Store, state *pageState) {
	errMsg := ui.NewSignal("")

	ui.Watch(state.renameTagOpen.Get, func(open, _ bool) {
		if open {
			errMsg.Set("")
		}
	})

	submit := func() {
		id := state.renameTagID.Peek()
		name := strings.TrimSpace(state.renameTagName.Peek())
		if name == "" {
			return
		}
		errMsg.Set("")
		ch := store.Skills.RenameTag(id, name)
		go func() {
			err := <-ch
			store.Post(func() {
				if err != nil {
					errMsg.Set(err.Error())
					return
				}
				state.renameTagOpen.Set(false)
			})
		}()
	}

	kit.Dialog(state.renameTagOpen, i18n.T("common.rename"), func() {
		kit.Field(i18n.T("common.tag_name"), func() {
			kit.TextInput(
				state.renameTagName,
				kit.WithPlaceholder(i18n.T("common.tag_name")),
				kit.WithOnSubmit(submit),
			).Style(s.Width(s.Fill))
		})
		kit.FieldError(errMsg)
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { state.renameTagOpen.Set(false) })
		kit.PrimaryButton(i18n.T("presets.save"), submit, kit.WithDisabledFunc(func() bool {
			return strings.TrimSpace(state.renameTagName.Get()) == ""
		}))
	})
}

func deleteTagDialog(store *app.Store, state *pageState) {
	kit.Dialog(state.deleteTagOpen, i18n.T("common.delete"), func() {
		kit.SecondaryText(state.deleteTagMsg)
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { state.deleteTagOpen.Set(false) })
		kit.DangerButton(i18n.T("common.delete"), func() {
			id := state.deleteTagID.Peek()
			state.deleteTagOpen.Set(false)
			store.Skills.DeleteTag(id)
		})
	})
}

func flattenTags(tags []domain.Tag) []flatTag {
	out := make([]flatTag, 0, len(tags))
	byParent := map[domain.TagID][]domain.Tag{}
	var roots []domain.Tag
	for _, t := range tags {
		if t.Parent == nil {
			roots = append(roots, t)
		} else {
			byParent[*t.Parent] = append(byParent[*t.Parent], t)
		}
	}
	var walk func(list []domain.Tag, depth int)
	walk = func(list []domain.Tag, depth int) {
		for _, t := range list {
			out = append(out, flatTag{Tag: t, Depth: depth})
			if children := byParent[t.ID]; len(children) > 0 && depth < 4 {
				walk(children, depth+1)
			}
		}
	}
	walk(roots, 0)
	return out
}

func parentTagOptionIDs(tags []domain.Tag) []string {
	ids := []string{""}
	for _, t := range tags {
		if t.Parent == nil {
			ids = append(ids, strconv.FormatUint(uint64(t.ID), 10))
		}
	}
	return ids
}

func parentTagOptionLabel(tags []domain.Tag, raw string) string {
	if raw == "" {
		return tr("tags.no_parent", "No parent tag", "无父标签")
	}
	for _, t := range tags {
		if strconv.FormatUint(uint64(t.ID), 10) == raw {
			return t.Name
		}
	}
	return raw
}
