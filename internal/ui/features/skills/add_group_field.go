package skills

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func renderAddGroupField(
	store *app.Store,
	groupName *ui.Signal[string],
	suggestedGroup *ui.Signal[string],
	groupMenuOpen *ui.Signal[bool],
	creatingGroup *ui.Signal[bool],
	newGroupDraft *ui.Signal[string],
	newGroupErr *ui.Signal[string],
	importing *ui.Signal[bool],
) {
	kit.Field(i18n.T("common.group"), func() {
		ui.DynamicOn(creatingGroup.Get, func(creating bool) {
			if creating {
				commitCreate := func() {
					name := strings.TrimSpace(newGroupDraft.Peek())
					if name == "" {
						newGroupErr.Set(i18n.T("errors.group_name_required"))
						return
					}
					for _, g := range store.Skills.Groups.Peek() {
						if strings.EqualFold(g.Name, name) {
							groupName.Set(g.Name)
							creatingGroup.Set(false)
							newGroupDraft.Set("")
							newGroupErr.Set("")
							return
						}
					}
					newGroupErr.Set("")
					ch := store.Skills.CreateGroup(name)
					store.Go(func() {
						err := <-ch
						store.Post(func() {
							if err != nil {
								newGroupErr.Set(err.Error())
								return
							}
							groupName.Set(name)
							creatingGroup.Set(false)
							newGroupDraft.Set("")
						})
					})
				}
				cancelCreate := func() {
					creatingGroup.Set(false)
					newGroupDraft.Set("")
					newGroupErr.Set("")
				}

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						inp := kit.TextInput(
							newGroupDraft,
							kit.WithPlaceholder(i18n.T("organize.new_group")),
							kit.WithOnSubmit(commitCreate),
						)
						inp.Style(s.Grow(1))
						inp.AutoFocus()
						inp.OnKey(func(ev ui.KeyEvent) bool {
							if ev.Key == ui.KeyEscape {
								cancelCreate()
								return true
							}
							return false
						})
						kit.PrimaryButton(
							i18n.T("presets.create"),
							commitCreate,
							kit.WithSize(kit.SizeSM),
							kit.WithDisabledFunc(func() bool { return strings.TrimSpace(newGroupDraft.Get()) == "" }),
						)
						kit.GhostButton(i18n.T("common.cancel"), cancelCreate, kit.WithSize(kit.SizeSM))
					})
					kit.FieldError(newGroupErr)
				})
				return
			}

			trigger := kit.SelectTriggerButton(func() string {
				if cur := strings.TrimSpace(groupName.Get()); cur != "" {
					return cur
				}
				return i18n.T("organize.no_group")
			}, func() {
				if importing.Peek() {
					return
				}
				groupMenuOpen.Set(!groupMenuOpen.Peek())
			})
			trigger.Disabled(importing.Get).Style(s.Width(s.Fill))

			kit.MenuPopover(trigger, groupMenuOpen, func() {
				ui.Column().Style(s.Width(464), s.MaxHeight(240), s.Overflow(s.Scroll), s.Gap(2)).Children(func() {
					ui.Dynamic(func() {
						cur := strings.TrimSpace(groupName.Get())
						options := make([]string, 0, len(store.Skills.Groups.Get())+2)
						appendUnique := func(name string) {
							trimmed := strings.TrimSpace(name)
							if trimmed == "" {
								return
							}
							for _, existing := range options {
								if strings.EqualFold(existing, trimmed) {
									return
								}
							}
							options = append(options, trimmed)
						}
						for _, g := range store.Skills.Groups.Get() {
							appendUnique(g.Name)
						}
						appendUnique(suggestedGroup.Get())
						appendUnique(cur)

						kit.MenuItem(i18n.T("organize.no_group"), cur == "", func() {
							groupName.Set("")
							groupMenuOpen.Set(false)
						})
						for _, opt := range options {
							name := opt
							kit.MenuItem(name, strings.EqualFold(cur, name), func() {
								groupName.Set(name)
								groupMenuOpen.Set(false)
							})
						}
						kit.MenuSeparator()
						kit.MenuAction(i18n.T("organize.new_group"), ds.IconPlus, false, func() {
							groupMenuOpen.Set(false)
							newGroupDraft.Set("")
							newGroupErr.Set("")
							creatingGroup.Set(true)
						})
					})
				})
			}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 4})
		})
	})
}
