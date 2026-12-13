package shell

import (
	"context"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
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

			kit.WindowShell(
				func() { renderSidebar(store, navSel) },
				func() { renderContent(store) },
			)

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
				kit.SidebarItem(string(app.PageSettings), ds.IconSettings, i18n.T("common.settings"))
			})
		})
	})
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
