package settings

import (
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type agentDragPayload struct {
	ID string
}

func renderAgentsSection(store *app.Store, st *settingsState) {
	renderSectionTitle(i18n.T("settings.agents"), false, func() {
		kit.IconButton(ds.IconFolder, i18n.T("common.show_in_folder"), func() {
			if _, err := store.Settings.OpenAgentsDir(); err != nil {
				kit.NotifyError(i18n.T("errors.generic"), err.Error())
			}
		}, kit.WithVariant(kit.ButtonSecondary), kit.WithSize(kit.SizeSM))

		kit.IconButton(ds.IconPlus, i18n.T("agent_manage.add"), func() {
			openAddAgentDialog(st)
		}, kit.WithVariant(kit.ButtonSecondary), kit.WithSize(kit.SizeSM))
	})

	ui.Dynamic(func() {
		agents := store.Settings.Agents.Get()
		diags := store.Settings.AgentDiagnostics.Get()

		kit.FlushCard(func() {
			for i, item := range agents {
				renderAgentRow(store, st, item, i == len(agents)-1 && len(diags) == 0)
			}
			for i, d := range diags {
				renderDiagnosticRow(d, i == len(diags)-1)
			}
		})
	})
}

func renderAgentRow(store *app.Store, st *settingsState, item app.AgentListItem, isLast bool) {
	id := string(item.ID)
	dragOver := ui.NewSignal(false)
	enabledSig := ui.NewSignal(item.Enabled)

	ui.Watch(enabledSig.Get, func(on, _ bool) {
		if on == item.Enabled {
			return
		}
		item.Enabled = on
		go func() {
			if err := <-store.Settings.ToggleAgent(id, on); err != nil {
				store.Post(func() {
					enabledSig.Set(!on)
					kit.NotifyError(i18n.T("errors.generic"), err.Error())
				})
			}
		}()
	})

	wrap := ui.Column().Style(s.Width(s.Fill))
	wrap.Drag(agentDragPayload{ID: id}).
		OnDragOver(func(v agentDragPayload, over bool) {
			if v.ID != id {
				dragOver.Set(over)
			}
		}).
		OnDrop(func(v agentDragPayload, _ ui.Point) {
			dragOver.Set(false)
			if v.ID == "" || v.ID == id {
				return
			}
			go func() {
				if err := <-store.Settings.MoveAgent(v.ID, id, false); err != nil {
					store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
				}
			}()
		})

	wrap.Children(func() {
		kit.DropLine(dragOver.Get)
		row := ui.Row().Group().Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Width(s.Fill),
			s.MinHeight(48),
			s.Padding(0, 16),
			s.Gap(12),
		)
		row.Children(func() {
			kit.Grip().Style(s.Opacity(0), s.GroupHover(s.Opacity(1)))
			kit.AgentAvatar(item.Icon, item.Name, 24)
			kit.Text(item.Name).Style(s.Grow(1), s.SingleLine(true))

			if item.Builtin {
				kit.Pill(i18n.T("projects.built_in"))
			}

			if item.UpdateAvailable {
				kit.IconButton(ds.IconRotateCW, i18n.T("skills.update"), func() {
					go func() {
						if err := <-store.Settings.UpdateAgent(id); err != nil {
							store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
						}
					}()
				}, kit.WithSize(kit.SizeSM))
			}

			kit.Switch(enabledSig, "")

			if item.Source != nil || !item.Builtin {
				captured := item
				kit.EllipsisButton(i18n.T("agent_manage.more"), func(closeMenu func()) {
					if captured.Source != nil {
						kit.MenuAction(i18n.T("agent_manage.source"), ds.IconGitHub, false, func() {
							closeMenu()
							cp := captured
							st.sourceAgent.Set(&cp)
							st.sourceModalOpen.Set(true)
						})
						kit.MenuAction(i18n.T("agent_manage.reload"), ds.IconRotateCW, false, func() {
							closeMenu()
							go func() {
								if err := <-store.Settings.ReloadAgents(); err != nil {
									store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
								}
							}()
						})
						kit.MenuSeparator()
						kit.MenuAction(i18n.T("common.remove"), ds.IconTrash, true, func() {
							closeMenu()
							st.removeAgentID.Set(string(captured.ID))
							st.removeName.Set(captured.Name)
							st.removeOpen.Set(true)
						})
					} else {
						kit.MenuAction(i18n.T("common.show_in_folder"), ds.IconFolder, false, func() {
							closeMenu()
							_, _ = store.Settings.OpenAgentsDir()
						})
					}
				})
			} else {
				// 28px spacer so built-in switches align vertically with custom rows (agents_settings.rs:409).
				ui.Box().Style(s.Width(28), s.Height(28), s.NoShrink(true))
			}
		})
		if !isLast {
			kit.Divider()
		}
	})
}

func renderDiagnosticRow(d domain.PluginDiagnostic, isLast bool) {
	name := strings.TrimSpace(d.AgentID)
	if name == "" && d.File != "" {
		name = filepath.Base(d.File)
	}
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Width(s.Fill),
			s.MinHeight(48),
			s.Padding(0, 16),
			s.Gap(12),
		).Children(func() {
			ui.Box().Style(s.Width(16), s.NoShrink(true))
			kit.AgentAvatar(domain.AgentIcon{}, name, 24)
			kit.Text(name).Style(s.Grow(1), s.SingleLine(true))
			kit.IconToned(ds.IconTriangleAlert, kit.ToneDanger, 14).Tooltip(d.Message)
			ui.Box().Style(s.Width(28), s.NoShrink(true))
		})
		if !isLast {
			kit.Divider()
		}
	})
}

func renderAgentSourceDialog(store *app.Store, st *settingsState) {
	ui.DynamicOn(st.sourceModalOpen.Get, func(open bool) {
		if !open {
			return
		}
		item := st.sourceAgent.Peek()
		if item == nil || item.Source == nil {
			return
		}
		src := item.Source
		kit.DialogSized(st.sourceModalOpen, 420, i18n.T("agent_manage.source"), func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
				kit.AgentAvatar(item.Icon, item.Name, 24)
				kit.Text(item.Name).Style(s.FontWeight(s.Medium))
			})
			kit.InsetBox(func() {
				if src.Kind == "github" {
					renderSourceKV("Repository", src.Repo)
					if src.Branch != "" {
						renderSourceKV("Branch", src.Branch)
					}
					if src.Commit != "" {
						short := src.Commit
						if len(short) > 7 {
							short = short[:7]
						}
						renderSourceKV("Commit", short)
					}
					if src.Path != "" {
						renderSourceKV("Path", src.Path)
					}
				} else {
					renderSourceKV("Path", abbreviateHome(src.Path, store.HomeDir()))
				}
			})
		}, func() {
			kit.GhostButton(i18n.T("agent_manage.close"), func() { st.sourceModalOpen.Set(false) })
		})
	})
}

func renderSourceKV(k, v string) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Width(s.Fill), s.Gap(12)).Children(func() {
		kit.MutedText(k).Style(s.Width(80), s.NoShrink(true))
		kit.MonoSecondary(v).Style(s.Grow(1), s.SingleLine(true))
	})
}

func renderRemoveAgentDialog(store *app.Store, st *settingsState) {
	ui.DynamicOn(st.removeOpen.Get, func(open bool) {
		if !open {
			return
		}
		id := st.removeAgentID.Peek()
		name := st.removeName.Peek()
		kit.ConfirmDialog(st.removeOpen, kit.ConfirmDialogOptions{
			Title:        fmt.Sprintf("Remove %s?", name),
			Message:      i18n.T("presets.uninstall_hint"),
			ConfirmLabel: i18n.T("common.remove"),
			CancelLabel:  i18n.T("common.cancel"),
			Danger:       true,
			OnConfirm: func() {
				go func() {
					if err := <-store.Settings.RemoveAgent(id); err != nil {
						store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
					}
				}()
			},
		})
	})
}
