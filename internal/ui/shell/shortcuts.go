package shell

import (
	"context"
	"sync/atomic"

	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
)

// registerShortcuts installs global desktop keyboard shortcuts:
//   - Cmd/Ctrl+1..4: switch between Skills, Projects, Presets, Settings
//   - Cmd/Ctrl+,:    open Settings
//   - Cmd/Ctrl+R:    refresh all store data off the UI thread
func registerShortcuts(ctx context.Context, store *app.Store) {
	var refreshing atomic.Bool

	ui.Shortcut(ui.Cmd, ui.Key1, func() { store.Navigate(app.PageSkills) })
	ui.Shortcut(ui.Cmd, ui.Key2, func() { store.Navigate(app.PageProjects) })
	ui.Shortcut(ui.Cmd, ui.Key3, func() { store.Navigate(app.PagePresets) })
	ui.Shortcut(ui.Cmd, ui.Key4, func() { store.Navigate(app.PageSettings) })
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() { store.Navigate(app.PageSettings) })

	ui.Shortcut(ui.Cmd, ui.KeyR, func() {
		if !refreshing.CompareAndSwap(false, true) {
			return
		}
		go func() {
			defer refreshing.Store(false)
			if ctx.Err() != nil {
				return
			}
			if err := store.RefreshAll(); err != nil && ctx.Err() == nil {
				store.Notify(app.ToastError, err.Error(), "")
			}
		}()
	})
}
