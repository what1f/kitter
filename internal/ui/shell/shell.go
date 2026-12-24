package shell

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/features/presets"
	"github.com/what1f/kitter/internal/ui/features/projects"
	"github.com/what1f/kitter/internal/ui/features/settings"
	"github.com/what1f/kitter/internal/ui/features/skills"
	"github.com/what1f/kitter/internal/ui/kit"
)

// Root returns the top-level MyGO view closure for the Kitter desktop window
// (suitable for ui.View(shell.Root(store)) and ui.NewTester(shell.Root(store), ...)).
func Root(store *app.Store) func() {
	return func() {
		if store == nil {
			return
		}

		store.BindCurrentUI()
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(func() {
			cancel()
			store.DetachUI()
		})

		pair, skinSignal := newSkinPairAndSignal(store)
		navSel := ui.NewSignal(string(store.ActivePage.Peek()))
		sidebarWidth := ui.NewSignal[float32](180)

		ui.Watch(store.ActivePage.Get, func(page, _ app.Page) {
			if next := string(page); navSel.Peek() != next {
				navSel.Set(next)
			}
		})
		ui.Watch(navSel.Get, func(id, _ string) {
			if id == "" {
				return
			}
			next := app.Page(id)
			if store.ActivePage.Peek() != next {
				store.ActivePage.Set(next)
			}
		})

		kit.ProvideSkin(skinSignal, func() {
			bindThemeSync(store, pair, skinSignal)
			registerShortcuts(ctx, store)
			bindToastBridge(store)

			kit.WindowShellResizable(
				sidebarWidth,
				func() { renderSidebar(store, navSel) },
				func() { renderContent(store) },
			).Limits(ui.SplitLimits{
				FirstMin:  160,
				FirstMax:  260,
				SecondMin: 600,
			})

			presets.RenderConflictsDialog(store)
			kit.ToastHost()
		})
	}
}

func renderSidebar(store *app.Store, navSel *ui.Signal[string]) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
	).Children(func() {
		ui.DynamicOn(store.LocaleVersion.Get, func(_ int) {
			kit.SidebarLayout(navSel, func() {
				kit.SidebarItem(string(app.PageSkills), ds.IconPackage, i18n.T("common.skills"))
				kit.SidebarItem(string(app.PageProjects), ds.IconFolder, i18n.T("common.projects"))
				kit.SidebarItem(string(app.PagePresets), ds.IconLayers, i18n.T("presets.title"))
			}, func() {
				renderSidebarSync(store)
				kit.SidebarItem(string(app.PageSettings), ds.IconSettings, i18n.T("common.settings"), func() {
					ui.Show(func() bool {
						st := store.Settings.UpdateStatus.Get()
						return st == app.UpdateStatusAvailable || st == app.UpdateStatusReadyToRestart
					}, func() {
						kit.StatusDot(kit.ToneAccent, 6)
					})
				})
			})
		})
	})
}

func renderSidebarSync(store *app.Store) {
	ui.Dynamic(func() {
		status := store.Sync.Status.Get()
		if status.PluginID == "" || status.State == domain.SyncStateDisconnected {
			return
		}
		kit.SidebarSyncRow(
			func() kit.StatusDotKind {
				st := store.Sync.Status.Get()
				if st.PendingConflicts > 0 || st.State == domain.SyncStateConflict {
					return kit.DotWarn
				}
				if st.State == domain.SyncStateError {
					return kit.DotError
				}
				if st.PluginID == "" || st.State == domain.SyncStateDisconnected {
					return kit.DotIdle
				}
				return kit.DotOK
			},
			func() string {
				st := store.Sync.Status.Get()
				if st.PendingConflicts > 0 {
					return i18n.T("sync.resolve_conflicts")
				}
				if ts := formatSidebarSyncTime(st.LastSyncAt); ts != "" {
					return ts
				}
				return i18n.T("sync.sync_now")
			},
			func() {
				st := store.Sync.Status.Peek()
				if st.PendingConflicts > 0 || st.State == domain.SyncStateError {
					store.ActivePage.Set(app.PageSettings)
					return
				}
				if !store.Sync.Syncing.Peek() {
					go func() { <-store.Sync.SyncNow() }()
				}
			},
		)
	})
}

func formatSidebarSyncTime(ts uint64) string {
	if ts == 0 {
		return ""
	}
	var t time.Time
	if ts >= 1_000_000_000_000 {
		t = time.UnixMilli(int64(ts))
	} else {
		t = time.Unix(int64(ts), 0)
	}
	if d := time.Since(t); d >= 0 && d < time.Minute {
		return i18n.T("sync.just_now")
	}
	now := time.Now()
	lt := t.Local()
	if lt.Year() == now.Year() && lt.YearDay() == now.YearDay() {
		return lt.Format("15:04")
	}
	return lt.Format("01-02 15:04")
}

func renderContent(store *app.Store) {
	ui.Box().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.DynamicOn(store.ActivePage.Get, func(page app.Page) {
			switch page {
			case app.PageProjects:
				projects.Page(store)
			case app.PagePresets:
				presets.Page(store)
			case app.PageSettings:
				settings.Page(store)
			default:
				skills.Page(store)
			}
		})
	})
}

func bindToastBridge(store *app.Store) {
	var lastID uint64
	ui.Watch(store.ToastEvent.Get, func(msg, _ *app.ToastMessage) {
		if msg == nil || msg.ID == 0 || msg.ID == lastID {
			return
		}
		lastID = msg.ID
		dispatchToast(msg)
	})
}

func dispatchToast(msg *app.ToastMessage) {
	if msg == nil {
		return
	}
	title := strings.TrimSpace(msg.Title)
	desc := strings.TrimSpace(msg.Description)
	if title == "" && desc == "" {
		return
	}
	if title == "" {
		title = desc
		desc = ""
	}
	if msg.ActionLabel != "" && msg.OnAction != nil {
		kit.NotifyAction(title, msg.ActionLabel, msg.OnAction)
		return
	}
	if msg.Kind == app.ToastError {
		kit.NotifyError(title, desc)
		return
	}
	if desc != "" || msg.Kind == app.ToastSuccess || msg.Kind == app.ToastWarning {
		if c := ui.Current(); c != nil {
			c.AddToast(ui.Toast{
				Title:       title,
				Description: desc,
				Type:        string(msg.Kind),
			})
			return
		}
	}
	kit.Notify(title)
}
