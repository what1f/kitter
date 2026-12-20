package app

import (
	"context"
	"strings"

	"github.com/what1f/kitter/internal/core/updater"
)

// NativeUpdate represents a signed desktop update returned by MyGo's built-in updater.
type NativeUpdate struct {
	Version string
	Notes   string
	Install func(ctx context.Context, onProgress func(downloaded, total int64)) error
}

// AppUpdater abstracts MyGo's native self-updater so desktop builds use signed in-place
// updates while headless tests can inject fakes or fall back to GitHub Releases.
type AppUpdater interface {
	Enabled() bool
	Check(ctx context.Context) (*NativeUpdate, error)
	Relaunch()
}

// WithAppUpdater wires MyGo's native updater implementation into Store.
func WithAppUpdater(u AppUpdater) OpenOption {
	return func(o *openOptions) { o.appUpdater = u }
}

// CanInstallAppUpdate reports whether a native signed update is ready to install in-place.
func (s *SettingsStore) CanInstallAppUpdate() bool {
	s.mu.Lock()
	ready := s.pendingUpdate != nil && s.pendingUpdate.Install != nil
	s.mu.Unlock()
	return ready
}

// CheckAppUpdateSilent runs a one-shot background update check on startup when native
// self-updating is enabled, lighting up the Settings dot without interrupting the user.
func (s *SettingsStore) CheckAppUpdateSilent() {
	s.root.mu.RLock()
	au := s.root.appUpdater
	s.root.mu.RUnlock()
	if au == nil || !au.Enabled() {
		return
	}
	up, err := au.Check(context.Background())
	if err != nil || up == nil {
		return
	}
	s.storeNativeUpdate(up)
}

// CheckAppUpdate checks for a newer Kitter release using MyGo's native updater when
// available, falling back to the GitHub Releases API in dev/uninstalled builds.
func (s *SettingsStore) CheckAppUpdate() <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() {
			s.UpdateStatus.Set(UpdateStatusChecking)
			s.UpdateError.Set("")
		})

		s.root.mu.RLock()
		au := s.root.appUpdater
		client := s.root.updater
		currentVer := s.root.currentVersion
		s.root.mu.RUnlock()

		if au != nil && au.Enabled() {
			up, err := au.Check(context.Background())
			if err != nil {
				msg := err.Error()
				s.root.Post(func() {
					s.UpdateStatus.Set(UpdateStatusError)
					s.UpdateError.Set(msg)
				})
				return err
			}
			if up == nil {
				s.mu.Lock()
				s.pendingUpdate = nil
				s.mu.Unlock()
				s.root.Post(func() {
					s.LatestRelease.Set(nil)
					s.ReleaseNotes.Set("")
					s.UpdateStatus.Set(UpdateStatusUpToDate)
					s.UpdateError.Set("")
				})
				return nil
			}
			s.storeNativeUpdate(up)
			return nil
		}

		rel, err := client.CheckLatest(context.Background())
		if err != nil {
			msg := err.Error()
			s.root.Post(func() {
				s.UpdateStatus.Set(UpdateStatusError)
				s.UpdateError.Set(msg)
			})
			return err
		}

		status := UpdateStatusUpToDate
		if currentVer == "" || updater.HasUpdate(currentVer, rel) {
			status = UpdateStatusAvailable
		}
		notes := rel.Notes
		s.root.Post(func() {
			s.LatestRelease.Set(rel)
			s.ReleaseNotes.Set(notes)
			s.UpdateStatus.Set(status)
			s.UpdateError.Set("")
		})
		return nil
	})
}

// InstallAppUpdate downloads, verifies, and stages the pending native update in place.
func (s *SettingsStore) InstallAppUpdate() <-chan error {
	return s.root.runAsync(func() error {
		s.mu.Lock()
		up := s.pendingUpdate
		s.mu.Unlock()
		if up == nil || up.Install == nil {
			return nil
		}

		s.root.Post(func() {
			s.UpdateProgress.Set(0)
			s.UpdateStatus.Set(UpdateStatusDownloading)
			s.UpdateError.Set("")
		})

		lastPct := -1
		err := up.Install(context.Background(), func(downloaded, total int64) {
			if total <= 0 {
				return
			}
			pct := int(downloaded * 100 / total)
			if pct > 100 {
				pct = 100
			}
			if pct == lastPct {
				return
			}
			lastPct = pct
			s.root.Post(func() {
				s.UpdateProgress.Set(pct)
				if pct >= 100 && s.UpdateStatus.Peek() == UpdateStatusDownloading {
					s.UpdateStatus.Set(UpdateStatusInstalling)
				}
			})
		})
		if err != nil {
			msg := err.Error()
			s.root.Post(func() {
				s.UpdateStatus.Set(UpdateStatusAvailable)
				s.UpdateError.Set(msg)
			})
			return err
		}

		s.root.Post(func() {
			s.UpdateProgress.Set(100)
			s.UpdateStatus.Set(UpdateStatusReadyToRestart)
			s.UpdateError.Set("")
		})
		return nil
	})
}

// RelaunchApp restarts Kitter into the newly installed version via MyGo.
func (s *SettingsStore) RelaunchApp() {
	s.root.mu.RLock()
	au := s.root.appUpdater
	s.root.mu.RUnlock()
	if au != nil {
		au.Relaunch()
	}
}

func (s *SettingsStore) storeNativeUpdate(up *NativeUpdate) {
	ver := strings.TrimPrefix(strings.TrimSpace(up.Version), "v")
	tag := "v" + ver
	s.mu.Lock()
	s.pendingUpdate = up
	s.mu.Unlock()
	s.root.Post(func() {
		s.LatestRelease.Set(&updater.Release{
			Version: ver,
			TagName: tag,
			Notes:   up.Notes,
		})
		s.ReleaseNotes.Set(up.Notes)
		s.UpdateStatus.Set(UpdateStatusAvailable)
		s.UpdateError.Set("")
	})
}
