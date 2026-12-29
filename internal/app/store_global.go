package app

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/ext/theme"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// Navigate switches the active top-level desktop page.
func (s *Store) Navigate(page Page) {
	s.Post(func() {
		s.ActivePage.Set(page)
	})
}

// Notify publishes a toast notification on Store.ToastEvent.
func (s *Store) Notify(kind ToastKind, title, description string) {
	s.NotifyAction(kind, title, description, "", nil)
}

// NotifyAction publishes a toast notification with an optional action callback.
func (s *Store) NotifyAction(kind ToastKind, title, description, actionLabel string, onAction func()) {
	msg := &ToastMessage{
		ID:          s.toastSeq.Add(1),
		Kind:        kind,
		Title:       title,
		Description: description,
		ActionLabel: actionLabel,
		OnAction:    onAction,
	}
	s.Post(func() {
		s.ToastEvent.Set(msg)
	})
}

// ClearToast clears the currently active toast message.
func (s *Store) ClearToast() {
	s.Post(func() {
		s.ToastEvent.Set(nil)
	})
}

// RefreshAll reloads persisted configuration, themes, and all sub-store signals.
func (s *Store) RefreshAll() error {
	curCfg, err := s.svc.ReloadConfig()
	if err != nil {
		return err
	}
	s.syncFromCore()
	s.mu.RLock()
	dataDir := s.dataDir
	s.mu.RUnlock()

	platform.SetNetworkProxy(curCfg.NetworkProxy)
	i18n.SetLanguage(curCfg.Language)
	themes, _ := theme.List(dataDir)
	resolved := theme.Resolve(dataDir, curCfg.ThemeStyle)

	s.Post(func() {
		s.DataDir.Set(dataDir)
		s.ThemeMode.Set(curCfg.Theme)
		s.ThemeStyle.Set(curCfg.ThemeStyle)
		s.Themes.Set(themes)
		s.ResolvedTheme.Set(resolved)
		s.Language.Set(curCfg.Language)
		s.LocaleVersion.Update(func(v int) int { return v + 1 })
	})

	if err := s.Skills.Refresh(); err != nil {
		return err
	}
	if err := s.Projects.Refresh(); err != nil {
		return err
	}
	if err := s.Presets.Refresh(); err != nil {
		return err
	}
	if err := s.Sources.Refresh(); err != nil {
		return err
	}
	if err := s.Sync.Refresh(); err != nil {
		return err
	}
	return s.Settings.Refresh()
}

// SetLanguage updates the persisted language, syncs i18n, and bumps LocaleVersion.
func (s *Store) SetLanguage(lang domain.Language) error {
	if err := s.svc.SetLanguage(lang); err != nil {
		return err
	}
	s.syncFromCore()

	s.mu.RLock()
	syncFn := s.localeSync
	s.mu.RUnlock()
	if syncFn != nil {
		syncFn(lang)
	}
	s.Post(func() {
		s.Language.Set(lang)
		s.LocaleVersion.Update(func(v int) int { return v + 1 })
	})
	return nil
}

// SetThemeMode updates and persists the light/dark/system appearance mode.
func (s *Store) SetThemeMode(mode domain.ThemeMode) error {
	if err := s.svc.SetThemeMode(mode); err != nil {
		return err
	}
	s.syncFromCore()

	s.Post(func() {
		s.ThemeMode.Set(mode)
	})
	return nil
}

// SetThemeStyle selects, resolves, and persists a theme style ID.
func (s *Store) SetThemeStyle(styleID string) error {
	if styleID == "" {
		styleID = domain.DefaultThemeStyle
	}
	s.mu.RLock()
	dataDir := s.dataDir
	s.mu.RUnlock()
	resolved, err := theme.Load(dataDir, styleID)
	if err != nil {
		return err
	}
	if err := s.svc.SetThemeStyle(resolved.ID); err != nil {
		return err
	}
	s.syncFromCore()

	s.Post(func() {
		s.ThemeStyle.Set(resolved.ID)
		s.ResolvedTheme.Set(resolved)
	})
	return nil
}

// ReloadThemes refreshes the available theme list and re-resolves the active theme.
func (s *Store) ReloadThemes() error {
	s.mu.RLock()
	dataDir := s.dataDir
	styleID := s.cfg.ThemeStyle
	s.mu.RUnlock()

	themes, err := theme.List(dataDir)
	if err != nil {
		return err
	}
	resolved := theme.Resolve(dataDir, styleID)
	s.Post(func() {
		s.Themes.Set(themes)
		s.ThemeStyle.Set(resolved.ID)
		s.ResolvedTheme.Set(resolved)
	})
	return nil
}

// Config returns a snapshot of the current AppConfig.
func (s *Store) Config() domain.AppConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// DataDirPath returns the active Kitter data directory path.
func (s *Store) DataDirPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dataDir
}

// HomeDir returns the resolved user home directory used by this Store.
func (s *Store) HomeDir() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.homeDir
}

// AgentRegistry returns the currently loaded agent plugin registry.
func (s *Store) AgentRegistry() *agent.Registry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.agents
}

// Library returns the underlying skill library service.
func (s *Store) Library() *library.Library {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lib
}

// TagStore returns the underlying hierarchical tags store.
func (s *Store) TagStore() *tags.Store {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tags
}

// PresetStore returns the underlying preset store.
func (s *Store) PresetStore() *preset.Store {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.presets
}

// OpenPath opens a local directory, file, or URL with the host OS handler.
func (s *Store) OpenPath(target string) error {
	s.mu.RLock()
	opener := s.dirOpener
	s.mu.RUnlock()
	if opener != nil {
		return opener(target)
	}
	return openDirOS(target)
}

// OpenAgentsDir ensures <dataDir>/agents exists and opens it with the host file manager.
func (s *SettingsStore) OpenAgentsDir() (string, error) {
	s.root.mu.RLock()
	dir := filepath.Join(s.root.dataDir, "agents")
	s.root.mu.RUnlock()
	if err := platform.EnsureDir(dir); err != nil {
		return "", err
	}
	return dir, s.root.OpenPath(dir)
}

// runAsync runs fn in a tracked background goroutine, toggling Busy and delivering the
// completion error on a buffered channel (size 1) after all posted state updates complete.
func (s *Store) runAsync(fn func() error) <-chan error {
	done := make(chan error, 1)
	s.bgWG.Add(1)
	if s.busyCount.Add(1) == 1 {
		s.Post(func() { s.Busy.Set(true) })
	}
	go func() {
		defer s.bgWG.Done()
		err := fn()
		if s.busyCount.Add(-1) == 0 {
			s.Post(func() { s.Busy.Set(false) })
		}
		done <- err
		close(done)
	}()
	return done
}

func (s *Store) reloadForDataDir(ctx context.Context, newDataDir string) error {
	if err := s.loadServices(ctx, platform.NormalizePath(newDataDir)); err != nil {
		return err
	}
	return s.RefreshAll()
}

func openDirOS(target string) error {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return nil
	}
	lower := strings.ToLower(trimmed)
	isURL := strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "mailto:")
	if !isURL {
		trimmed = filepath.Clean(trimmed)
	}
	switch runtime.GOOS {
	case "darwin":
		_, err := platform.RunCommand(context.Background(), "", 0, "open", trimmed)
		return err
	case "windows":
		if isURL {
			_, err := platform.RunCommand(context.Background(), "", 0, "rundll32", "url.dll,FileProtocolHandler", trimmed)
			return err
		}
		_, err := platform.RunCommand(context.Background(), "", 0, "explorer", trimmed)
		return err
	default:
		_, err := platform.RunCommand(context.Background(), "", 0, "xdg-open", trimmed)
		return err
	}
}
