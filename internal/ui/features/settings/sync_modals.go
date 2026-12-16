package settings

import (
	"context"
	"maps"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/kit"
)

func openSyncConnectDialog(st *settingsState, plugin domain.SyncPluginDescriptor) {
	st.sync.stopPoll()
	cp := plugin
	st.sync.connectPlugin.Set(&cp)
	tab := 0
	if plugin.AuthMode == domain.SyncAuthConfig {
		tab = 1
	}
	st.sync.connectTab.Set(tab)
	st.sync.connectBusy.Set(false)
	st.sync.connectError.Set("")
	st.sync.connectOpen.Set(true)
}

func renderSyncConnectDialog(ctx context.Context, store *app.Store, st *settingsState) {
	ui.Watch(st.sync.connectOpen.Get, func(open, _ bool) {
		if !open {
			st.sync.stopPoll()
			store.Sync.CancelDeviceFlow()
		}
	})

	ui.DynamicOn(st.sync.connectOpen.Get, func(open bool) {
		if !open {
			return
		}
		plugin := st.sync.connectPlugin.Peek()
		if plugin == nil {
			return
		}
		strFields, boolFields := initSyncSchemaSignals(plugin.ConfigSchema)
		isOAuthTab := func(tab int) bool {
			return plugin.AuthMode == domain.SyncAuthOAuthDevice || (plugin.AuthMode == domain.SyncAuthHybrid && tab == 0)
		}
		startOAuth := func() { triggerSyncDeviceFlow(ctx, store, st, plugin.ID) }
		if isOAuthTab(st.sync.connectTab.Peek()) {
			startOAuth()
		}
		ui.Watch(st.sync.connectTab.Get, func(tab, _ int) {
			if !st.sync.connectOpen.Peek() {
				return
			}
			st.sync.connectError.Set("")
			if isOAuthTab(tab) {
				if store.Sync.DeviceFlow.Peek() == nil {
					startOAuth()
				}
			} else {
				st.sync.stopPoll()
			}
		})

		submitConfig := func() {
			if st.sync.connectBusy.Peek() {
				return
			}
			cfg := collectSyncSchemaConfig(plugin.ConfigSchema, strFields, boolFields)
			st.sync.connectBusy.Set(true)
			st.sync.connectError.Set("")
			pid := plugin.ID
			go func() {
				err := <-store.Sync.Connect(pid, cfg)
				store.Post(func() {
					st.sync.connectBusy.Set(false)
					if err != nil {
						st.sync.connectError.Set(err.Error())
						return
					}
					st.sync.connectOpen.Set(false)
				})
			}()
		}

		kit.DialogSized(st.sync.connectOpen, 500, i18n.T("sync.connect")+" "+plugin.Name, func() {
			if plugin.AuthMode == domain.SyncAuthHybrid {
				kit.SegmentedFill(st.sync.connectTab, i18n.T("sync.github_login"), i18n.T("sync.custom_remote"))
			}
			ui.DynamicOn(st.sync.connectTab.Get, func(tab int) {
				if isOAuthTab(tab) {
					renderSyncOAuthPanel(store, st, startOAuth)
					return
				}
				renderSyncConfigFields(plugin.ConfigSchema, strFields, boolFields, submitConfig)
			})
			kit.FieldError(st.sync.connectError)
		}, func() {
			kit.GhostButton(i18n.T("common.cancel"), func() {
				st.sync.stopPoll()
				store.Sync.CancelDeviceFlow()
				st.sync.connectOpen.Set(false)
			})
			ui.DynamicOn(st.sync.connectTab.Get, func(tab int) {
				if isOAuthTab(tab) {
					kit.PrimaryButton(i18n.T("sync.waiting_auth"), nil, kit.WithDisabled(true))
					return
				}
				kit.PrimaryButton(i18n.T("sync.connect"), submitConfig, kit.WithDisabledFunc(st.sync.connectBusy.Get))
			})
		})
	})
}

func initSyncSchemaSignals(schema []domain.SyncConfigField) (map[string]*ui.Signal[string], map[string]*ui.Signal[bool]) {
	strFields := make(map[string]*ui.Signal[string], len(schema))
	boolFields := make(map[string]*ui.Signal[bool], len(schema))
	for _, f := range schema {
		if f.Kind == domain.SyncFieldToggle {
			boolFields[f.Key] = ui.NewSignal(strings.EqualFold(f.Default, "true") || f.Default == "1")
		} else {
			strFields[f.Key] = ui.NewSignal(f.Default)
		}
	}
	return strFields, boolFields
}

func collectSyncSchemaConfig(schema []domain.SyncConfigField, strFields map[string]*ui.Signal[string], boolFields map[string]*ui.Signal[bool]) map[string]string {
	cfg := make(map[string]string, len(schema))
	for _, f := range schema {
		if f.Kind == domain.SyncFieldToggle {
			if boolFields[f.Key].Peek() {
				cfg[f.Key] = "true"
			} else {
				cfg[f.Key] = "false"
			}
		} else {
			cfg[f.Key] = strings.TrimSpace(strFields[f.Key].Peek())
		}
	}
	return cfg
}

func triggerSyncDeviceFlow(ctx context.Context, store *app.Store, st *settingsState, pluginID string) {
	if st.sync.connectBusy.Peek() {
		return
	}
	st.sync.stopPoll()
	st.sync.connectBusy.Set(true)
	st.sync.connectError.Set("")
	go func() {
		err := <-store.Sync.StartDeviceFlow(pluginID)
		store.Post(func() {
			st.sync.connectBusy.Set(false)
			if err != nil {
				st.sync.connectError.Set(err.Error())
				return
			}
			if df := store.Sync.DeviceFlow.Peek(); df != nil && st.sync.connectOpen.Peek() {
				startSyncDevicePoll(ctx, store, st, pluginID, *df)
			}
		})
	}()
}

func renderSyncOAuthPanel(store *app.Store, st *settingsState, onRetry func()) {
	kit.MutedText(i18n.T("sync.device_code_hint"))
	ui.Dynamic(func() {
		df := store.Sync.DeviceFlow.Get()
		if df == nil {
			if st.sync.connectError.Get() != "" {
				kit.Button(i18n.T("sync.connect"), onRetry, kit.WithSize(kit.SizeSM))
				return
			}
			kit.MutedText(i18n.T("sync.waiting_auth"))
			return
		}
		code, verifyURL := df.UserCode, df.VerificationURI
		kit.DeviceCodeBox(code,
			func() { mygo.Clipboard.WriteText(code); kit.Notify(i18n.T("sync.copy_code")) },
			func() {
				if verifyURL != "" {
					_ = store.OpenPath(verifyURL)
				}
			},
		)
	})
}

func renderSyncConfigFields(schema []domain.SyncConfigField, strFields map[string]*ui.Signal[string], boolFields map[string]*ui.Signal[bool], onSubmit func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		for _, field := range schema {
			f := field
			label := syncConfigFieldLabel(f)
			kit.Field(label, func() {
				switch f.Kind {
				case domain.SyncFieldPassword:
					kit.TextInput(strFields[f.Key], kit.WithPlaceholder(f.Placeholder), kit.WithPassword(true), kit.WithOnSubmit(onSubmit))
				case domain.SyncFieldURL:
					kit.TextInput(strFields[f.Key], kit.WithPlaceholder(f.Placeholder), kit.WithMono(), kit.WithOnSubmit(onSubmit))
				case domain.SyncFieldSelect:
					kit.Select(strFields[f.Key], f.Options, kit.WithSelectLabel(label))
				case domain.SyncFieldToggle:
					kit.Switch(boolFields[f.Key], "")
				default:
					opts := []kit.InputOption{kit.WithPlaceholder(f.Placeholder), kit.WithOnSubmit(onSubmit)}
					if f.Secret {
						opts = append(opts, kit.WithPassword(true))
					}
					kit.TextInput(strFields[f.Key], opts...)
				}
			}, kit.WithRequired(f.Required))
		}
	})
}

func syncConfigFieldLabel(f domain.SyncConfigField) string {
	switch f.Key {
	case "remote_url":
		return i18n.T("sync.remote_url")
	case "branch":
		return i18n.T("sync.branch")
	case "token":
		return i18n.T("sync.token")
	case "repo_name":
		return i18n.T("sync.repo_name")
	}
	if f.Label != "" {
		return f.Label
	}
	return f.Key
}

func startSyncDevicePoll(parentCtx context.Context, store *app.Store, st *settingsState, pluginID string, df domain.SyncDeviceFlowStart) {
	pollCtx, cancel := context.WithCancel(parentCtx)
	st.sync.setPollCancel(cancel)
	interval := max(time.Duration(df.Interval)*time.Second, 5*time.Second)
	go func() {
		defer cancel()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-pollCtx.Done():
				return
			case <-ticker.C:
				res := <-store.Sync.PollDeviceFlow(pluginID, df.DeviceCode)
				if pollCtx.Err() != nil {
					return
				}
				if res.Status == "complete" {
					store.Post(func() { st.sync.stopPoll(); st.sync.connectOpen.Set(false) })
					return
				}
				if res.Status == "error" {
					msg := res.Error
					store.Post(func() {
						st.sync.stopPoll()
						if msg != "" {
							st.sync.connectError.Set(msg)
						}
					})
					return
				}
			}
		}
	}()
}

func openSyncConflictDialog(store *app.Store, st *settingsState) {
	conflicts := store.Sync.Conflicts.Peek()
	choices := make(map[string]string, len(conflicts))
	first := ""
	for i, c := range conflicts {
		if i == 0 {
			first = c.StorageName
		}
		choices[c.StorageName] = string(domain.SyncChoiceLocal)
	}
	st.sync.conflictSel.Set(first)
	st.sync.conflictChoices.Set(choices)
	st.sync.conflictApplying.Set(false)
	st.sync.conflictOpen.Set(true)
}

func renderSyncConflictDialog(store *app.Store, st *settingsState) {
	ui.DynamicOn(st.sync.conflictOpen.Get, func(open bool) {
		if !open {
			return
		}
		kit.DialogSized(st.sync.conflictOpen, 600, i18n.T("sync.resolve_conflicts"), func() {
			ui.Dynamic(func() {
				conflicts := store.Sync.Conflicts.Get()
				if len(conflicts) == 0 {
					return
				}
				sel, active := st.sync.conflictSel.Get(), conflicts[0]
				for _, c := range conflicts {
					if c.StorageName == sel {
						active = c
						break
					}
				}
				renderSyncConflictBody(st, conflicts, active)
			})
		}, func() {
			kit.GhostButton(i18n.T("sync.resolve_later"), func() { st.sync.conflictOpen.Set(false) })
			kit.PrimaryButton(i18n.T("sync.apply_choices"), func() { applySyncConflictChoices(store, st) },
				kit.WithDisabledFunc(st.sync.conflictApplying.Get))
		})
	})
}

func applySyncConflictChoices(store *app.Store, st *settingsState) {
	if st.sync.conflictApplying.Peek() {
		return
	}
	conflicts := store.Sync.Conflicts.Peek()
	choices := maps.Clone(st.sync.conflictChoices.Peek())
	st.sync.conflictApplying.Set(true)
	go func() {
		for _, c := range conflicts {
			choice := domain.SyncConflictChoice(choices[c.StorageName])
			if choice == "" {
				choice = domain.SyncChoiceLocal
			}
			if err := <-store.Sync.ResolveConflict(c.StorageName, choice); err != nil {
				store.Post(func() { st.sync.conflictApplying.Set(false) })
				return
			}
		}
		store.Post(func() {
			st.sync.conflictApplying.Set(false)
			st.sync.conflictOpen.Set(false)
		})
	}()
}

func renderSyncConflictBody(st *settingsState, conflicts []domain.SyncConflict, active domain.SyncConflict) {
	kit.FlushCard(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.MinHeight(248)).Children(func() {
			ui.Column().Style(s.Width(184), s.NoShrink(true), s.Padding(6), s.Gap(2)).Children(func() {
				for _, item := range conflicts {
					c := item
					kit.ListRow(kit.ListRowOptions{
						Selected: func() bool { return st.sync.conflictSel.Get() == c.StorageName },
						OnClick:  func() { st.sync.conflictSel.Set(c.StorageName) },
						Content: func() {
							kit.StateDot(kit.DotWarn, 8)
							kit.Text(c.SkillName).Style(s.Grow(1), s.SingleLine(true))
						},
					})
				}
			})
			kit.VerticalDivider()
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(14, 16), s.Gap(12)).Children(func() {
				kit.Text(active.SkillName).Style(s.FontWeight(s.Semibold), s.SingleLine(true))
				kit.MutedText(i18n.T("sync.conflict_desc"))
				ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Gap(10)).Children(func() {
					renderConflictVersionBox(i18n.T("sync.local_version"), active.LocalDevice, active.LocalModifiedAt)
					renderConflictVersionBox(i18n.T("sync.remote_version"), active.RemoteDevice, active.RemoteModifiedAt)
				})
				if active.Summary != "" {
					kit.MutedText(active.Summary)
				}
				picked := st.sync.conflictChoices.Peek()[active.StorageName]
				if picked == "" {
					picked = string(domain.SyncChoiceLocal)
				}
				choiceSig, storageKey := ui.NewSignal(picked), active.StorageName
				ui.Watch(choiceSig.Get, func(val, _ string) {
					next := maps.Clone(st.sync.conflictChoices.Peek())
					if next == nil {
						next = map[string]string{}
					}
					next[storageKey] = val
					st.sync.conflictChoices.Set(next)
				})
				kit.ConflictChoiceRow(choiceSig, []kit.ChoiceOption{
					{Value: string(domain.SyncChoiceLocal), Label: i18n.T("sync.keep_local")},
					{Value: string(domain.SyncChoiceRemote), Label: i18n.T("sync.use_remote")},
					{Value: string(domain.SyncChoiceBoth), Label: i18n.T("sync.keep_both")},
				})
			})
		})
	})
}

func renderConflictVersionBox(label, device string, modifiedAt uint64) {
	ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
		kit.InsetBox(func() {
			kit.MutedText(label).Style(s.FontWeight(s.Semibold))
			if device != "" {
				kit.Text(device).Style(s.SingleLine(true))
			}
			if ts := formatSyncTimestamp(modifiedAt); ts != "" {
				kit.MonoMuted(ts)
			}
		})
	})
}

func openAddSyncPluginDialog(st *settingsState) {
	st.sync.addTab.Set(0)
	st.sync.addInput.Set("")
	st.sync.addBusy.Set(false)
	st.sync.addError.Set("")
	st.sync.addOpen.Set(true)
}

func renderAddSyncPluginDialog(store *app.Store, st *settingsState) {
	renderAddPluginDialog(
		store, st.sync.addOpen, st.sync.addTab, st.sync.addInput, st.sync.addBusy, st.sync.addError,
		i18n.T("settings.sync"),
		func(url string) <-chan error { return store.Sync.AddPluginFromGit(url, "") },
		func(path string) <-chan error { return store.Sync.AddPluginFromLocal(path) },
	)
}

func renderRemoveSyncPluginDialog(store *app.Store, st *settingsState) {
	ui.DynamicOn(st.sync.removeOpen.Get, func(open bool) {
		if !open {
			return
		}
		id, name := st.sync.removeID.Peek(), st.sync.removeName.Peek()
		kit.ConfirmDialog(st.sync.removeOpen, kit.ConfirmDialogOptions{
			Title:        i18n.T("common.remove") + " " + name,
			ConfirmLabel: i18n.T("common.remove"),
			CancelLabel:  i18n.T("common.cancel"),
			Danger:       true,
			OnConfirm:    func() { go func() { <-store.Sync.RemovePlugin(id) }() },
		})
	})
}
