package settings

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type syncUIState struct {
	snapshotsOpen, autoSync                  *ui.Signal[bool]
	deviceName                               *ui.Signal[string]
	connectOpen, connectBusy                 *ui.Signal[bool]
	connectPlugin                            *ui.Signal[*domain.SyncPluginDescriptor]
	connectTab                               *ui.Signal[int]
	connectError                             *ui.Signal[string]
	conflictOpen, conflictApplying           *ui.Signal[bool]
	conflictSel                              *ui.Signal[string]
	conflictChoices                          *ui.Signal[map[string]string]
	addOpen, addBusy, removeOpen             *ui.Signal[bool]
	addTab                                   *ui.Signal[int]
	addInput, addError, removeID, removeName *ui.Signal[string]
	mu                                       sync.Mutex
	pollCancel                               context.CancelFunc
}

func newSyncUIState(store *app.Store) *syncUIState {
	initStatus := store.Sync.Status.Peek()
	su := &syncUIState{
		snapshotsOpen: ui.NewSignal(false), autoSync: ui.NewSignal(initStatus.AutoSync),
		deviceName: ui.NewSignal(initStatus.DeviceName), connectOpen: ui.NewSignal(false),
		connectBusy: ui.NewSignal(false), connectTab: ui.NewSignal(0), connectError: ui.NewSignal(""),
		connectPlugin: ui.NewSignalFunc[*domain.SyncPluginDescriptor](nil, nil),
		conflictOpen:  ui.NewSignal(false), conflictApplying: ui.NewSignal(false), conflictSel: ui.NewSignal(""),
		conflictChoices: ui.NewSignalFunc[map[string]string](nil, nil),
		addOpen:         ui.NewSignal(false), addBusy: ui.NewSignal(false), addTab: ui.NewSignal(0),
		addInput: ui.NewSignal(""), addError: ui.NewSignal(""),
		removeOpen: ui.NewSignal(false), removeID: ui.NewSignal(""), removeName: ui.NewSignal(""),
	}
	return su
}

func (su *syncUIState) setPollCancel(cancel context.CancelFunc) {
	su.mu.Lock()
	prev := su.pollCancel
	su.pollCancel = cancel
	su.mu.Unlock()
	if prev != nil {
		prev()
	}
}

func (su *syncUIState) stopPoll() { su.setPollCancel(nil) }

func syncDotKind(status domain.SyncStatus) kit.StatusDotKind {
	if status.PendingConflicts > 0 || status.State == domain.SyncStateConflict {
		return kit.DotWarn
	}
	if status.State == domain.SyncStateError {
		return kit.DotError
	}
	if status.PluginID == "" || status.State == domain.SyncStateDisconnected {
		return kit.DotIdle
	}
	return kit.DotOK
}

func formatSyncTimestamp(ts uint64) string {
	if ts == 0 {
		return ""
	}
	t := time.Unix(int64(ts), 0)
	if ts >= 1_000_000_000_000 {
		t = time.UnixMilli(int64(ts))
	}
	if d := time.Since(t); d >= 0 && d < time.Minute {
		return i18n.T("sync.just_now")
	}
	now, lt := time.Now(), t.Local()
	if lt.Year() == now.Year() && lt.YearDay() == now.YearDay() {
		return lt.Format("15:04")
	}
	return lt.Format("01-02 15:04")
}

func shortSnapshotID(id string) string {
	if id = strings.TrimSpace(id); len(id) > 7 {
		return id[:7]
	}
	return id
}

func findSyncPlugin(plugins []domain.SyncPluginDescriptor, id string) *domain.SyncPluginDescriptor {
	for i := range plugins {
		if plugins[i].ID == id {
			cp := plugins[i]
			return &cp
		}
	}
	return nil
}

func syncCardRow(minH, padV, gap float32, fn func()) {
	attrs := []s.Attr{s.Direction(s.Horizontal), s.Align(s.Center), s.Width(s.Fill), s.Padding(padV, 16), s.Gap(gap)}
	if minH > 0 {
		attrs = append(attrs, s.MinHeight(minH))
	}
	ui.Row().Style(attrs...).Children(fn)
}

func renderSyncSection(store *app.Store, st *settingsState) {
	renderSectionTitle(i18n.T("settings.sync"), false, func() {
		kit.IconButton(ds.IconFolder, i18n.ShowInFileManagerLabel(), func() {
			if _, err := store.Sync.OpenDir(); err != nil {
				kit.NotifyError(i18n.T("errors.generic"), err.Error())
			}
		}, kit.WithVariant(kit.ButtonSecondary), kit.WithSize(kit.SizeSM))
		kit.IconButton(ds.IconPlus, i18n.T("agent_manage.add_button"), func() {
			openAddSyncPluginDialog(st)
		}, kit.WithVariant(kit.ButtonSecondary), kit.WithSize(kit.SizeSM))
	})

	ui.Watch(func() bool { return store.Sync.Status.Get().AutoSync }, func(on, _ bool) {
		if st.sync.autoSync.Peek() != on {
			st.sync.autoSync.Set(on)
		}
	})
	ui.Watch(st.sync.autoSync.Get, func(on, _ bool) {
		if store.Sync.Status.Peek().AutoSync == on {
			return
		}
		go func() {
			if err := <-store.Sync.SetAutoSync(on); err != nil {
				store.Post(func() { st.sync.autoSync.Set(!on) })
			}
		}()
	})
	ui.Watch(func() string { return store.Sync.Status.Get().DeviceName }, func(name, _ string) {
		if st.sync.deviceName.Peek() != name {
			st.sync.deviceName.Set(name)
		}
	})

	saveDeviceName := func() {
		name := strings.TrimSpace(st.sync.deviceName.Peek())
		if name != "" && name != store.Sync.Status.Peek().DeviceName {
			go func() { <-store.Sync.SetDeviceName(name) }()
		}
	}

	kit.FlushCard(func() {
		ui.Dynamic(func() {
			status := store.Sync.Status.Get()
			renderSyncActiveRow(store, st, status, store.Sync.Plugins.Get())
			if status.PendingConflicts > 0 {
				kit.Divider()
				syncCardRow(0, 10, 10, func() {
					kit.StateDot(kit.DotWarn, 8)
					kit.Text(i18n.T("sync.resolve_conflicts")).Style(s.Grow(1), s.SingleLine(true))
					kit.Button(i18n.T("sync.resolve_conflicts"), func() { openSyncConflictDialog(store, st) }, kit.WithSize(kit.SizeSM))
				})
			}
		})

		kit.Divider()
		kit.SettingRow(i18n.T("sync.auto_sync"), i18n.T("sync.auto_sync_hint"), func() {
			kit.Switch(st.sync.autoSync, "")
		})

		kit.Divider()
		kit.SettingRow(i18n.T("sync.device_name"), i18n.T("sync.device_name_hint"), func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Box().Style(s.Width(180)).Children(func() {
					kit.TextInput(st.sync.deviceName, kit.WithOnSubmit(saveDeviceName))
				})
				ui.Dynamic(func() {
					cur := strings.TrimSpace(st.sync.deviceName.Get())
					if cur != "" && cur != store.Sync.Status.Get().DeviceName {
						kit.IconButton(ds.IconCheck, i18n.T("sync.device_name"), saveDeviceName,
							kit.WithVariant(kit.ButtonSecondary), kit.WithSize(kit.SizeSM))
					}
				})
			})
		})

		ui.Dynamic(func() {
			status := store.Sync.Status.Get()
			active := findSyncPlugin(store.Sync.Plugins.Get(), status.PluginID)
			if status.PluginID == "" || status.State == domain.SyncStateDisconnected || active == nil || !active.SupportsVersions {
				return
			}
			kit.Divider()
			renderSyncSnapshotsRow(store, st, status)
		})
	})

	renderSyncBackendsCard(store, st)
}

func renderSyncActiveRow(store *app.Store, st *settingsState, status domain.SyncStatus, plugins []domain.SyncPluginDescriptor) {
	connected := status.PluginID != "" && status.State != domain.SyncStateDisconnected
	target := findSyncPlugin(plugins, status.PluginID)
	if target == nil && len(plugins) > 0 {
		cp := plugins[0]
		target = &cp
	}
	title, iconName := status.PluginName, ""
	if target != nil {
		if title == "" {
			title = target.Name
		}
		iconName = target.Icon
	}
	if title == "" {
		title = i18n.T("settings.sync")
	}

	syncCardRow(56, 12, 12, func() {
		kit.IconTile(pluginIconName(iconName), 32)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
				kit.StateDotFunc(func() kit.StatusDotKind { return syncDotKind(store.Sync.Status.Get()) }, 8)
				kit.Text(title).Style(s.SingleLine(true), s.FontWeight(s.Medium))
			})
			if connected && status.RemoteLabel != "" {
				kit.MonoMuted(status.RemoteLabel).Style(s.SingleLine(true))
			} else if connected && status.LastError != "" {
				kit.MutedText(status.LastError).Style(s.SingleLine(true))
			} else if !connected {
				kit.MutedText(i18n.T("sync.not_connected")).Style(s.SingleLine(true))
			}
		})

		if !connected {
			kit.PrimaryButton(i18n.T("sync.connect"), func() {
				if target != nil {
					openSyncConnectDialog(st, *target)
				}
			}, kit.WithSize(kit.SizeSM), kit.WithDisabled(target == nil))
			return
		}

		kit.Button(i18n.T("sync.sync_now"), func() { go func() { <-store.Sync.SyncNow() }() },
			kit.WithIcon(ds.IconRotateCW), kit.WithSize(kit.SizeSM), kit.WithDisabledFunc(store.Sync.Syncing.Get))

		pid, hasConflicts := status.PluginID, status.PendingConflicts > 0
		kit.EllipsisButton(i18n.T("agent_manage.more"), func(closeMenu func()) {
			if hasConflicts {
				kit.MenuAction(i18n.T("sync.resolve_conflicts"), ds.IconTriangleAlert, false, func() {
					closeMenu()
					openSyncConflictDialog(store, st)
				})
				kit.MenuSeparator()
			}
			kit.MenuAction(i18n.T("sync.disconnect"), ds.IconX, true, func() {
				closeMenu()
				go func() { <-store.Sync.Disconnect(pid) }()
			})
		})
	})
}

func renderSyncSnapshotsRow(store *app.Store, st *settingsState, status domain.SyncStatus) {
	toggle := func() {
		next := !st.sync.snapshotsOpen.Peek()
		st.sync.snapshotsOpen.Set(next)
		if next && len(store.Sync.Versions.Peek()) == 0 {
			go func() { <-store.Sync.RefreshVersions() }()
		}
	}

	syncCardRow(52, 10, 10, func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Cursor(s.CursorPointer)).OnClick(toggle).Children(func() {
			kit.Text(i18n.T("sync.snapshots")).Style(s.FontWeight(s.Medium))
			if ts := formatSyncTimestamp(status.LastSyncAt); ts != "" {
				kit.MutedText(ts).Style(s.SingleLine(true))
			}
		})
		kit.Button(i18n.T("sync.create_snapshot"), func() { go func() { <-store.Sync.CreateSnapshot("") }() },
			kit.WithSize(kit.SizeSM), kit.WithDisabledFunc(store.Sync.Syncing.Get))
		ui.DynamicOn(st.sync.snapshotsOpen.Get, func(open bool) {
			ico := ds.IconChevronRight
			if open {
				ico = ds.IconChevronDown
			}
			kit.IconButton(ico, i18n.T("sync.snapshots"), toggle, kit.WithSize(kit.SizeSM))
		})
	})

	ui.Dynamic(func() {
		if !st.sync.snapshotsOpen.Get() {
			return
		}
		for _, snap := range store.Sync.Versions.Get() {
			captured := snap
			kit.Divider()
			syncCardRow(0, 8, 12, func() {
				kit.MonoSecondary(shortSnapshotID(captured.ID)).Style(s.NoShrink(true))
				if captured.DeviceName != "" {
					kit.SecondaryText(captured.DeviceName).Style(s.SingleLine(true))
				}
				kit.MutedText(formatSyncTimestamp(captured.CreatedAt)).Style(s.Grow(1), s.SingleLine(true))
				kit.GhostButton(i18n.T("sync.restore"), func() { go func() { <-store.Sync.RestoreVersion(captured.ID) }() },
					kit.WithSize(kit.SizeSM), kit.WithDisabledFunc(store.Sync.Syncing.Get))
			})
		}
	})
}

func renderSyncBackendsCard(store *app.Store, st *settingsState) {
	ui.Dynamic(func() {
		plugins, diags, status := store.Sync.Plugins.Get(), store.Sync.Diagnostics.Get(), store.Sync.Status.Get()
		if len(plugins) == 0 && len(diags) == 0 {
			return
		}
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Width(s.Fill), s.Margin(16, 0, 8, 2)).Children(func() {
			kit.MutedText(i18n.T("sync.backends")).Style(s.FontWeight(s.Medium))
		})
		kit.FlushCard(func() {
			for i, p := range plugins {
				renderSyncBackendRow(store, st, p, status, i == len(plugins)-1 && len(diags) == 0)
			}
			for i, d := range diags {
				name := strings.TrimSpace(d.AgentID)
				if name == "" && d.File != "" {
					name = filepath.Base(d.File)
				}
				syncCardRow(48, 0, 12, func() {
					kit.IconTile(ds.IconCloud, 32)
					kit.Text(name).Style(s.Grow(1), s.SingleLine(true))
					kit.IconToned(ds.IconTriangleAlert, kit.ToneDanger, 14).Tooltip(d.Message)
				})
				if i < len(diags)-1 {
					kit.Divider()
				}
			}
		})
	})
}

func renderSyncBackendRow(store *app.Store, st *settingsState, p domain.SyncPluginDescriptor, status domain.SyncStatus, isLast bool) {
	isActive := status.PluginID == p.ID && status.State != domain.SyncStateDisconnected
	anyConnected := status.PluginID != "" && status.State != domain.SyncStateDisconnected
	captured := p

	syncCardRow(52, 8, 12, func() {
		kit.IconTile(pluginIconName(p.Icon), 32)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			kit.Text(p.Name).Style(s.SingleLine(true), s.FontWeight(s.Medium))
			if desc := domain.LocalizedText(p.Description, p.DescriptionI18n, i18n.LocaleFor(i18n.CurrentLanguage())); desc != "" {
				kit.MutedText(desc).Style(s.SingleLine(true))
			}
		})
		if p.Builtin {
			kit.Pill(i18n.T("projects.built_in"))
		}
		if isActive {
			kit.StateDot(syncDotKind(status), 8)
		} else {
			btnLabel := i18n.T("sync.connect")
			if anyConnected {
				btnLabel = i18n.T("sync.switch_backend")
			}
			kit.Button(btnLabel, func() { openSyncConnectDialog(st, captured) }, kit.WithSize(kit.SizeSM))
		}
		if !p.Builtin {
			kit.EllipsisButton(i18n.T("agent_manage.more"), func(closeMenu func()) {
				kit.MenuAction(i18n.ShowInFileManagerLabel(), ds.IconFolder, false, func() { closeMenu(); _, _ = store.Sync.OpenDir() })
				kit.MenuAction(i18n.T("source_manage.reload"), ds.IconRotateCW, false, func() { closeMenu(); go func() { <-store.Sync.ReloadPlugins() }() })
				kit.MenuSeparator()
				kit.MenuAction(i18n.T("common.remove"), ds.IconTrash, true, func() {
					closeMenu()
					st.sync.removeID.Set(captured.ID)
					st.sync.removeName.Set(captured.Name)
					st.sync.removeOpen.Set(true)
				})
			})
		}
	})
	if !isLast {
		kit.Divider()
	}
}
