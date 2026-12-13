package settings

import (
	"context"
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

type agentRowModel struct {
	id              domain.AgentID
	name            string
	icon            domain.AgentIcon
	enabled         bool
	builtin         bool
	overridden      bool
	hasSource       bool
	sourceDetail    string
	updateAvailable bool
	prevID          string
	nextID          string
	isFirst         bool
}

func renderAgentsSection(ctx context.Context, store *app.Store, st *settingsState) {
	rows := ui.NewMemoFunc(func() []agentRowModel {
		list := store.Settings.Agents.Get()
		out := make([]agentRowModel, 0, len(list))
		for i, item := range list {
			row := agentRowModel{
				id:              item.ID,
				name:            item.Name,
				icon:            item.Icon,
				enabled:         item.Enabled,
				builtin:         item.Builtin,
				overridden:      item.Overridden,
				updateAvailable: item.UpdateAvailable,
				isFirst:         i == 0,
			}
			if row.name == "" {
				row.name = string(item.ID)
			}
			if i > 0 {
				row.prevID = string(list[i-1].ID)
			}
			if i+1 < len(list) {
				row.nextID = string(list[i+1].ID)
			}
			if item.Source != nil {
				row.hasSource = true
				row.sourceDetail = formatAgentSource(item.Source)
			}
			out = append(out, row)
		}
		return out
	}, slices.Equal)

	hasManaged := func() bool {
		for _, item := range store.Settings.Agents.Get() {
			if item.Source != nil {
				return true
			}
		}
		return false
	}

	reloadAgents := func() {
		ch := store.Settings.ReloadAgents()
		go func() {
			select {
			case <-ctx.Done():
			case <-ch:
			}
		}()
	}

	checkAgentUpdates := func() {
		c := ui.Current()
		ch := store.Settings.CheckAgentUpdates()
		go func() {
			select {
			case <-ctx.Done():
				return
			case err := <-ch:
				if err != nil {
					return
				}
				postUI(store, c, func() {
					anyUpdate := false
					for _, item := range store.Settings.Agents.Peek() {
						if item.UpdateAvailable {
							anyUpdate = true
							break
						}
					}
					if !anyUpdate {
						store.Notify(app.ToastInfo, i18n.T("agent_manage.up_to_date"), "")
					}
				})
			}
		}()
	}

	openAdd := func() {
		st.addAgent.reset()
		st.addAgent.open.Set(true)
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		kit.SectionHeader(i18n.T("settings.agents"), func() {
			kit.IconButton(ds.IconRotateCW, i18n.T("agent_manage.reload"), reloadAgents,
				kit.WithDisabledFunc(store.Settings.AgentUpdating.Get),
			)
			ui.Show(hasManaged, func() {
				kit.Button(i18n.T("common.check_updates"), checkAgentUpdates,
					kit.WithSize(kit.SizeSM),
					kit.WithDisabledFunc(store.Settings.AgentUpdating.Get),
				)
			})
			kit.PrimaryButton(i18n.T("agent_manage.add"), openAdd,
				kit.WithSize(kit.SizeSM),
				kit.WithIcon(ds.IconPlus),
			)
		})

		ui.Show(func() bool { return len(store.Settings.AgentDiagnostics.Get()) > 0 }, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.For(store.Settings.AgentDiagnostics, diagnosticKey, func(diag domain.PluginDiagnostic) {
					title := strings.TrimSpace(diag.AgentID)
					if title == "" {
						title = strings.TrimSpace(diag.File)
					}
					if title == "" {
						title = i18n.T("settings.agents")
					}
					kit.DangerNote(title, diag.Message)
				})
			})
		})

		kit.Card(func() {
			ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
				kit.EmptyState(ds.IconPuzzle, i18n.T("agent_manage.no_candidates"), "")
			}, func() {
				ui.For(rows, func(r agentRowModel) domain.AgentID { return r.id }, func(row agentRowModel) {
					renderAgentRow(ctx, store, st, row)
				})
			})
		})
	})
}

func renderAgentRow(ctx context.Context, store *app.Store, st *settingsState, row agentRowModel) {
	enabledSig := ui.NewSignal(row.enabled)
	lastDesired := row.enabled

	ui.Watch(enabledSig.Get, func(on, _ bool) {
		if on == lastDesired {
			return
		}
		lastDesired = on
		c := ui.Current()
		ch := store.Settings.ToggleAgent(string(row.id), on)
		go func() {
			select {
			case <-ctx.Done():
				return
			case err := <-ch:
				if err != nil {
					postUI(store, c, func() {
						lastDesired = row.enabled
						enabledSig.Set(row.enabled)
					})
				}
			}
		}()
	})

	moveUp := func() {
		if row.prevID == "" {
			return
		}
		ch := store.Settings.MoveAgent(string(row.id), row.prevID, false)
		go func() {
			select {
			case <-ctx.Done():
			case <-ch:
			}
		}()
	}

	moveDown := func() {
		if row.nextID == "" {
			return
		}
		ch := store.Settings.MoveAgent(string(row.id), row.nextID, true)
		go func() {
			select {
			case <-ctx.Done():
			case <-ch:
			}
		}()
	}

	updateAgent := func() {
		ch := store.Settings.UpdateAgent(string(row.id))
		go func() {
			select {
			case <-ctx.Done():
				return
			case err := <-ch:
				if err == nil {
					store.Notify(app.ToastSuccess, i18n.T("agent_manage.updated", "id", row.name), "")
				}
			}
		}()
	}

	requestRemove := func() {
		st.removeAgentID.Set(string(row.id))
		st.removeAgentName.Set(row.name)
		st.removeAgentOpen.Set(true)
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		if !row.isFirst {
			kit.Divider()
		}
		kit.CardRow(func() {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Align(s.Center),
				s.Gap(10),
			).Children(func() {
				kit.AgentMark(row.icon, row.name, 20)
				ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						kit.Text(row.name).Style(s.SingleLine(true))
						if row.updateAvailable {
							kit.Tooltip(kit.StatusDot(kit.ToneAccent, 7), i18n.T("updates.available"))
						}
						if row.overridden {
							kit.Chip(i18n.T("cli.origin_override"), kit.WithChipTone(kit.ToneAccent))
						}
					})
					if row.sourceDetail != "" {
						kit.Caption(row.sourceDetail).Style(s.SingleLine(true))
					}
				})
			})
		}, func() {
			kit.IconButton(ds.IconChevronUp, i18n.T("settings.data_move"), moveUp,
				kit.WithDisabledFunc(func() bool {
					return row.prevID == "" || store.Settings.AgentUpdating.Get()
				}),
			)
			kit.IconButton(ds.IconChevronDown, i18n.T("settings.data_move"), moveDown,
				kit.WithDisabledFunc(func() bool {
					return row.nextID == "" || store.Settings.AgentUpdating.Get()
				}),
			)
			if !row.builtin || row.overridden {
				if row.hasSource {
					if row.updateAvailable {
						kit.PrimaryButton(i18n.T("skills.update"), updateAgent,
							kit.WithSize(kit.SizeSM),
							kit.WithDisabledFunc(store.Settings.AgentUpdating.Get),
						)
					} else {
						kit.IconButton(ds.IconRotateCW, i18n.T("skills.update"), updateAgent,
							kit.WithDisabledFunc(store.Settings.AgentUpdating.Get),
						)
					}
				}
				kit.IconButton(ds.IconTrash, i18n.T("common.remove"), requestRemove,
					kit.WithDisabledFunc(store.Settings.AgentUpdating.Get),
				)
			}
			kit.Switch(enabledSig, "")
		})
	})
}

func renderRemoveAgentDialog(store *app.Store, st *settingsState) {
	confirmRemove := func() {
		id := st.removeAgentID.Peek()
		name := st.removeAgentName.Peek()
		st.removeAgentOpen.Set(false)
		if id == "" {
			return
		}
		ch := store.Settings.RemoveAgent(id)
		go func() {
			if err := <-ch; err == nil {
				store.Notify(app.ToastSuccess, i18n.T("agent_manage.removed", "id", name), "")
			}
		}()
	}

	kit.Dialog(st.removeAgentOpen, i18n.T("common.remove"), func() {
		kit.SecondaryText(func() string {
			name := st.removeAgentName.Get()
			if name == "" {
				return st.removeAgentID.Get()
			}
			return name
		})
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { st.removeAgentOpen.Set(false) })
		kit.DangerButton(i18n.T("common.remove"), confirmRemove)
	})
}

func formatAgentSource(src *domain.AgentSourceRecord) string {
	if src == nil {
		return ""
	}
	if src.Repo != "" {
		return src.Repo
	}
	return src.Path
}

func diagnosticKey(d domain.PluginDiagnostic) string {
	return d.AgentID + "\x00" + d.File + "\x00" + d.Message
}
