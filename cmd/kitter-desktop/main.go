package main

import (
	"log"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/shell"
)

var appVersion = "2.1.2"

func resolvedAppVersion() string {
	if v := strings.TrimSpace(mygo.App.Version()); v != "" && v != "0.0.0" {
		return v
	}
	return appVersion
}

func syncMyGoLocale(lang domain.Language) {
	if lang == domain.LanguageSystem || lang == "" {
		mygo.App.SetLocale("")
		return
	}
	mygo.App.SetLocale(i18n.LocaleFor(lang))
}

func installAppMenu(store *app.Store) {
	if runtime.GOOS != "darwin" {
		return
	}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{
			Label: "Kitter",
			Submenu: []*mygo.MenuItem{
				{Role: mygo.RoleAbout},
				{
					Label: i18n.T("settings.update_check") + "…",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						store.Navigate(app.PageSettings)
						go func() { _ = <-store.Settings.CheckAppUpdate() }()
					},
				},
				mygo.Separator(),
				{Role: mygo.RoleHide},
				{Role: mygo.RoleHideOthers},
				{Role: mygo.RoleUnhide},
				mygo.Separator(),
				{Role: mygo.RoleQuit},
			},
		},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleWindowMenu},
	}))
}

func main() {
	if _, err := platform.EnsureValidTempDir(); err != nil {
		log.Fatalf("kitter-desktop: ensure temp dir: %v", err)
	}
	ds.EnsureBundledFonts()
	platform.SetSystemHTTPProxy(netproxy.Proxy)
	mygo.Updater.SetHTTPClient(platform.NewUpdateHTTPClient())

	store, err := app.OpenDefault(
		app.WithCurrentVersion(resolvedAppVersion()),
		app.WithDirOpener(openDir),
		app.WithAppUpdater(nativeAppUpdater{}),
		app.WithLocaleSync(syncMyGoLocale),
	)
	if err != nil {
		log.Fatalf("kitter-desktop: open store: %v", err)
	}
	defer store.Close()

	var mainWin *mygo.Window
	openMainWindow := func() {
		mainWin = mygo.NewWindow(mygo.WindowOptions{
			Title:                "Kitter",
			Width:                1180,
			Height:               760,
			MinWidth:             940,
			MinHeight:            620,
			TitleBarStyle:        mygo.TitleBarHiddenInset,
			TrafficLightPosition: &mygo.Point{X: 16, Y: 17},
			StateKey:             "main",
			Content:              ui.View(shell.Root(store)),
		})
	}

	mygo.App.WhenReady(func() {
		syncMyGoLocale(store.Language.Peek())
		installAppMenu(store)
		mygo.App.OnLocaleChanged(func(string) {
			installAppMenu(store)
		})
		openMainWindow()
		go store.Settings.CheckAppUpdateSilent()
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			openMainWindow()
		} else if mainWin != nil {
			mainWin.Focus()
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
