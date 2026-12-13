package settings

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type agentRowModel struct {
	id           domain.AgentID
	name         string
	icon         domain.AgentIcon
	enabled      bool
	builtin      bool
	overridden   bool
	hasSource    bool
	sourceLabel  string
	sourceDetail string
}

func renderAgentsSection(ctx context.Context, store *app.Store, st *settingsState) {
	rows := ui.NewMemoFunc(func() []agentRowModel {
		list := store.Settings.Agents.Get()
		out := make([]agentRowModel, 0, len(list))
		for _, item := range list {
			row := agentRowModel{
				id:         item.ID,
				name:       item.Name,
				icon:       item.Icon,
				enabled:    item.Enabled,
				builtin:    item.Builtin,
				overridden: item.Overridden,
			}
			if row.name == "" {
				row.name = string(item.ID)
			}
			if item.Source != nil {
				row.hasSource = true
				row.sourceDetail = formatAgentSource(item.Source)
				row.sourceLabel = compactAgentSource(item.Source)
			}
			out = append(out, row)
		}
		return out
	}, slices.Equal)

	openAgentsDir := func() {
		dataDir := store.Settings.DataDir.Peek()
		if dataDir == "" {
			dataDir = store.DataDirPath()
		}
		if dataDir == "" {
			return
		}
		dir := filepath.Join(dataDir, "agents")
		go func() {
			if ctx.Err() != nil {
				return
			}
			if err := openPluginDir(ctx, dir); err != nil {
				store.Notify(app.ToastError, i18n.T("settings.plugin_directory_failed", "error", err.Error()), "")
			}
		}()
	}

	openAdd := func() {
		st.addAgent.reset()
		st.addAgent.open.Set(true)
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		settingsSectionHeader(i18n.T("settings.agents"), func() {
			kit.IconButton(ds.IconFolder, i18n.T("agent_manage.open_directory"), openAgentsDir,
				kit.WithVariant(kit.ButtonSecondary),
				kit.WithSize(kit.SizeSM),
			)
			kit.IconButton(ds.IconPlus, i18n.T("agent_manage.add"), openAdd,
				kit.WithVariant(kit.ButtonSecondary),
				kit.WithSize(kit.SizeSM),
			)
		})

		kit.FlushCard(func() {
			ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
				kit.EmptyState(ds.IconPuzzle, i18n.T("agent_manage.no_candidates"), "")
			}, func() {
				ui.For(rows, agentRowKey, func(row agentRowModel) {
					renderAgentRow(ctx, store, st, row)
				})
			})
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
	})
}

func renderAgentRow(ctx context.Context, store *app.Store, st *settingsState, row agentRowModel) {
	enabledSig := ui.NewSignal(row.enabled)
	lastDesired := row.enabled

	ui.Watch(func() bool {
		return agentEnabledState(store.Settings.Agents.Get(), row.id, row.enabled)
	}, func(ext, _ bool) {
		if ext == lastDesired && enabledSig.Peek() == ext {
			return
		}
		lastDesired = ext
		enabledSig.Set(ext)
	})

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
						actual := agentEnabledState(store.Settings.Agents.Peek(), row.id, !on)
						lastDesired = actual
						enabledSig.Set(actual)
					})
				}
			}
		}()
	})

	moveUp := func() {
		prevID, _ := agentNeighbors(store.Settings.Agents.Peek(), row.id)
		if prevID == "" {
			return
		}
		ch := store.Settings.MoveAgent(string(row.id), prevID, false)
		go func() {
			select {
			case <-ctx.Done():
			case <-ch:
			}
		}()
	}

	moveDown := func() {
		_, nextID := agentNeighbors(store.Settings.Agents.Peek(), row.id)
		if nextID == "" {
			return
		}
		ch := store.Settings.MoveAgent(string(row.id), nextID, true)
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

	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Show(func() bool {
			return !isFirstAgent(store.Settings.Agents.Get(), row.id)
		}, func() {
			kit.Divider()
		})

		kit.FlushCardRow(func() {
			kit.AgentMark(row.icon, row.name, 20)
			kit.Text(row.name).Style(
				s.FontWeight(s.Medium),
				s.SingleLine(true),
			)
			ui.Show(func() bool {
				return agentHasUpdate(store.Settings.Agents.Get(), row.id)
			}, func() {
				kit.Tooltip(kit.StatusDot(kit.ToneAccent, 7), i18n.T("updates.available"))
			})
		}, func() {
			ui.Row().Style(
				s.Align(s.Center),
				s.Gap(2),
				s.NoShrink(true),
				s.Opacity(0),
				s.GroupHover(s.Opacity(1)),
				s.GroupFocusWithin(s.Opacity(1)),
				ds.TransitionHover(),
			).Children(func() {
				kit.IconButton(ds.IconChevronUp, i18n.T("settings.data_move"), moveUp,
					kit.WithDisabledFunc(func() bool {
						prevID, _ := agentNeighbors(store.Settings.Agents.Get(), row.id)
						return prevID == "" || store.Settings.AgentUpdating.Get()
					}),
				)
				kit.IconButton(ds.IconChevronDown, i18n.T("settings.data_move"), moveDown,
					kit.WithDisabledFunc(func() bool {
						_, nextID := agentNeighbors(store.Settings.Agents.Get(), row.id)
						return nextID == "" || store.Settings.AgentUpdating.Get()
					}),
				)
			})

			if row.builtin && !row.overridden {
				kit.Pill(i18n.T("projects.built_in"))
			} else {
				pillLabel := row.sourceLabel
				if pillLabel == "" && row.overridden {
					pillLabel = i18n.T("cli.origin_override")
				}
				if pillLabel == "" {
					pillLabel = i18n.T("agent_manage.local")
				}
				if row.sourceDetail != "" {
					kit.Pill(pillLabel, kit.WithPillTooltip(row.sourceDetail))
				} else {
					kit.Pill(pillLabel)
				}
				if row.hasSource {
					kit.IconButton(ds.IconRotateCW, i18n.T("skills.update"), updateAgent,
						kit.WithDisabledFunc(store.Settings.AgentUpdating.Get),
					)
				}
				kit.DangerIconButton(ds.IconTrash, i18n.T("common.remove"), requestRemove,
					kit.WithDisabledFunc(store.Settings.AgentUpdating.Get),
				)
			}

			kit.Switch(enabledSig, "").Style(s.MarginLeft(4))
		}).Group().Style(s.Padding(11, 16), s.MinHeight(48))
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

func openPluginDir(ctx context.Context, dir string) error {
	if err := platform.EnsureDir(dir); err != nil {
		return err
	}
	var cmd string
	switch runtime.GOOS {
	case "darwin":
		cmd = "open"
	case "windows":
		cmd = "explorer"
	default:
		cmd = "xdg-open"
	}
	_, err := platform.RunCommand(ctx, "", 0, cmd, dir)
	return err
}

func isFirstAgent(list []app.AgentListItem, id domain.AgentID) bool {
	return len(list) > 0 && list[0].ID == id
}

func agentNeighbors(list []app.AgentListItem, id domain.AgentID) (prevID, nextID string) {
	for i, item := range list {
		if item.ID != id {
			continue
		}
		if i > 0 {
			prevID = string(list[i-1].ID)
		}
		if i+1 < len(list) {
			nextID = string(list[i+1].ID)
		}
		return prevID, nextID
	}
	return "", ""
}

func agentEnabledState(list []app.AgentListItem, id domain.AgentID, fallback bool) bool {
	for _, item := range list {
		if item.ID == id {
			return item.Enabled
		}
	}
	return fallback
}

func agentHasUpdate(list []app.AgentListItem, id domain.AgentID) bool {
	for _, item := range list {
		if item.ID == id {
			return item.UpdateAvailable
		}
	}
	return false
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

func compactAgentSource(src *domain.AgentSourceRecord) string {
	if src == nil {
		return ""
	}
	if repo := strings.TrimSpace(src.Repo); repo != "" {
		repo = strings.TrimPrefix(repo, "https://github.com/")
		repo = strings.TrimPrefix(repo, "http://github.com/")
		repo = strings.TrimSuffix(repo, ".git")
		return repo
	}
	if p := strings.TrimSpace(src.Path); p != "" {
		base := filepath.Base(p)
		if base != "" && base != "." && base != string(filepath.Separator) {
			return base
		}
		return p
	}
	return ""
}

func agentRowKey(r agentRowModel) string {
	if r.overridden {
		return string(r.id) + "\x00override\x00" + r.sourceDetail
	}
	if r.builtin {
		return string(r.id) + "\x00builtin"
	}
	return string(r.id) + "\x00custom\x00" + r.sourceDetail
}

func diagnosticKey(d domain.PluginDiagnostic) string {
	return d.AgentID + "\x00" + d.File + "\x00" + d.Message
}
