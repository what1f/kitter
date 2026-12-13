package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/platform"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/shell"
)

const appVersion = "2.0.0"

func main() {
	if _, err := platform.EnsureValidTempDir(); err != nil {
		log.Fatalf("kitter-desktop: ensure temp dir: %v", err)
	}
	ds.EnsureBundledFonts()

	store, err := app.OpenDefault(
		app.WithCurrentVersion(appVersion),
		app.WithDirOpener(openDir),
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

	mygo.App.WhenReady(openMainWindow)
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
