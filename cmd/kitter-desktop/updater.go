package main

import (
	"context"

	"github.com/egoist/mygo"
	"github.com/what1f/kitter/internal/app"
)

type nativeAppUpdater struct{}

func (nativeAppUpdater) Enabled() bool {
	return mygo.Updater.Enabled()
}

func (nativeAppUpdater) Check(ctx context.Context) (*app.NativeUpdate, error) {
	up, err := mygo.Updater.Check(ctx)
	if err != nil || up == nil {
		return nil, err
	}
	return &app.NativeUpdate{
		Version: up.Version,
		Notes:   up.Notes,
		Install: up.Install,
	}, nil
}

func (nativeAppUpdater) Relaunch() {
	mygo.App.Relaunch()
}
