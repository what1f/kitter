package app

import (
	"context"
	"fmt"
	"maps"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/updater"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/ext/theme"
	"github.com/what1f/kitter/internal/platform"
)

// AgentListItem represents one agent plugin row in Settings.
type AgentListItem struct {
	ID              domain.AgentID
	Name            string
	Icon            domain.AgentIcon
	Enabled         bool
	Builtin         bool
	Overridden      bool
	GlobalOnly      bool
	Source          *domain.AgentSourceRecord
	UpdateAvailable bool
}

// AppUpdateStatus classifies desktop application release check state.
type AppUpdateStatus string

const (
	UpdateStatusIdle      AppUpdateStatus = "idle"
	UpdateStatusChecking  AppUpdateStatus = "checking"
	UpdateStatusUpToDate  AppUpdateStatus = "up_to_date"
	UpdateStatusAvailable AppUpdateStatus = "available"
	UpdateStatusError     AppUpdateStatus = "error"
)

// SettingsStore manages agent plugins, themes, data directory migration, and app update checks.
type SettingsStore struct {
	root *Store

	Agents                *ui.Signal[[]AgentListItem]
	AgentDiagnostics      *ui.Signal[[]domain.PluginDiagnostic]
	AgentUpdating         *ui.Signal[bool]
	DefaultInstallMode    *ui.Signal[domain.InstallMode]
	DataDir               *ui.Signal[string]
	LibraryDir            *ui.Signal[string]
	LibraryFallbackActive *ui.Signal[string]
	MovingDataDir         *ui.Signal[bool]
	ThemesDir             *ui.Signal[string]
	UpdateStatus          *ui.Signal[AppUpdateStatus]
	LatestRelease         *ui.Signal[*updater.Release]
	ReleaseNotes          *ui.Signal[string]
	UpdateError           *ui.Signal[string]
	CurrentVersion        *ui.Signal[string]
	LastError             *ui.Signal[string]

	mu           sync.Mutex
	agentUpdates map[string]bool
}

func newSettingsStore(root *Store) *SettingsStore {
	return &SettingsStore{
		root:                  root,
		Agents:                ui.NewSignalFunc[[]AgentListItem](nil, nil),
		AgentDiagnostics:      ui.NewSignalFunc[[]domain.PluginDiagnostic](nil, nil),
		AgentUpdating:         ui.NewSignal(false),
		DefaultInstallMode:    ui.NewSignal(domain.NormalizeInstallMode(root.cfg.DefaultInstallMode)),
		DataDir:               ui.NewSignal(root.dataDir),
		LibraryDir:            ui.NewSignal(""),
		LibraryFallbackActive: ui.NewSignal(""),
		MovingDataDir:         ui.NewSignal(false),
		ThemesDir:             ui.NewSignal(theme.ThemesDir(root.dataDir)),
		UpdateStatus:          ui.NewSignal(UpdateStatusIdle),
		LatestRelease:         ui.NewSignalFunc[*updater.Release](nil, nil),
		ReleaseNotes:          ui.NewSignal(""),
		UpdateError:           ui.NewSignal(""),
		CurrentVersion:        ui.NewSignal(root.currentVersion),
		LastError:             ui.NewSignal(""),
		agentUpdates:          map[string]bool{},
	}
}

// Refresh syncs agent list items, diagnostics, data directory, and theme directory signals.
func (s *SettingsStore) Refresh() error {
	s.root.mu.RLock()
	reg := s.root.agents
	dataDir := s.root.dataDir
	cfg := s.root.cfg
	libDir := ""
	if s.root.lib != nil {
		libDir = s.root.lib.LibraryDir()
	}
	version := s.root.currentVersion
	s.root.mu.RUnlock()

	s.mu.Lock()
	updates := maps.Clone(s.agentUpdates)
	s.mu.Unlock()

	settings := reg.Settings()
	allDefs := reg.AllAgents()
	items := make([]AgentListItem, 0, len(allDefs))
	for _, def := range allDefs {
		idStr := string(def.ID)
		var srcCopy *domain.AgentSourceRecord
		if rec, ok := settings.Sources[idStr]; ok {
			cp := rec
			srcCopy = &cp
		}
		items = append(items, AgentListItem{
			ID:              def.ID,
			Name:            def.Spec.Name,
			Icon:            def.Spec.Icon,
			Enabled:         reg.IsEnabled(idStr),
			Builtin:         def.Origin.Kind == agent.OriginBuiltin,
			Overridden:      def.Origin.Kind == agent.OriginOverride,
			GlobalOnly:      def.Spec.GlobalOnly,
			Source:          srcCopy,
			UpdateAvailable: updates[idStr],
		})
	}
	diags := append([]domain.PluginDiagnostic(nil), reg.Diagnostics()...)
	themesDir := theme.ThemesDir(dataDir)

	s.root.Post(func() {
		s.Agents.Set(items)
		s.AgentDiagnostics.Set(diags)
		s.DefaultInstallMode.Set(domain.NormalizeInstallMode(cfg.DefaultInstallMode))
		s.DataDir.Set(dataDir)
		s.LibraryDir.Set(libDir)
		s.LibraryFallbackActive.Set(cfg.LibraryFallbackActive)
		s.ThemesDir.Set(themesDir)
		s.CurrentVersion.Set(version)
	})
	return nil
}

// ReloadAgents reloads all built-in and user agent plugins via core.Service.
func (s *SettingsStore) ReloadAgents() <-chan error {
	return s.runMutation(func() error {
		if err := s.root.svc.ReloadAgents(context.Background()); err != nil {
			return err
		}
		return s.refreshAfterAgentReload()
	})
}

func (s *SettingsStore) refreshAfterAgentReload() error {
	s.root.syncFromCore()
	if err := s.Refresh(); err != nil {
		return err
	}
	_ = s.root.Skills.Refresh()
	_ = s.root.Projects.Refresh()
	_ = s.root.Presets.Refresh()
	return nil
}

// AddAgent fetches and installs user agent plugin(s) from a local path or GitHub repo.
// When ids is empty, all addable (ready or override) candidates are installed.
func (s *SettingsStore) AddAgent(sourceInput string, ids []string) <-chan error {
	return s.runAgentOp(func() error {
		added, _, err := s.root.svc.AddAgents(context.Background(), sourceInput, ids)
		if err != nil {
			return err
		}
		if len(added) == 0 {
			return fmt.Errorf("no addable agent plugins found in %s: %w", sourceInput, domain.ErrInvalidPlugin)
		}
		return s.refreshAfterAgentReload()
	})
}

// RemoveAgent deletes a managed user agent plugin and reloads the registry.
func (s *SettingsStore) RemoveAgent(id string) <-chan error {
	return s.runAgentOp(func() error {
		if err := s.root.svc.RemoveAgent(context.Background(), id); err != nil {
			return err
		}
		s.mu.Lock()
		delete(s.agentUpdates, id)
		s.mu.Unlock()
		return s.refreshAfterAgentReload()
	})
}

// UpdateAgent refreshes a managed user agent plugin from its recorded source.
func (s *SettingsStore) UpdateAgent(id string) <-chan error {
	return s.runAgentOp(func() error {
		if _, err := s.root.svc.UpdateAgent(context.Background(), id); err != nil {
			return err
		}
		s.mu.Lock()
		delete(s.agentUpdates, id)
		s.mu.Unlock()
		return s.refreshAfterAgentReload()
	})
}

// CheckAgentUpdates checks remote GitHub heads for managed user agent plugins.
func (s *SettingsStore) CheckAgentUpdates() <-chan error {
	return s.runAgentOp(func() error {
		res, err := s.root.svc.CheckAgentUpdates(context.Background())
		if err != nil {
			return err
		}
		next := make(map[string]bool, len(res.Updates))
		for _, id := range res.Updates {
			next[id] = true
		}
		s.mu.Lock()
		s.agentUpdates = next
		s.mu.Unlock()
		return s.Refresh()
	})
}

// ToggleAgent enables or disables an agent plugin by ID and reloads the registry.
func (s *SettingsStore) ToggleAgent(id string, enabled bool) <-chan error {
	return s.runMutation(func() error {
		if err := s.root.svc.SetAgentEnabled(context.Background(), id, enabled); err != nil {
			return err
		}
		return s.refreshAfterAgentReload()
	})
}

// MoveAgent reorders agent id immediately before or after targetID.
func (s *SettingsStore) MoveAgent(id, targetID string, after bool) <-chan error {
	return s.runMutation(func() error {
		if err := s.root.svc.MoveAgent(context.Background(), id, targetID, after); err != nil {
			return err
		}
		return s.refreshAfterAgentReload()
	})
}

func (s *SettingsStore) SetNetworkProxy(value string) error {
	if err := s.root.svc.SetNetworkProxy(value); err != nil {
		return err
	}
	s.root.syncFromCore()
	return nil
}

// SetDefaultInstallMode updates and persists the default skill deployment mode (symlink or copy).
func (s *SettingsStore) SetDefaultInstallMode(mode domain.InstallMode) error {
	normalized := domain.NormalizeInstallMode(mode)
	if err := s.root.svc.SetDefaultInstallMode(normalized); err != nil {
		return err
	}
	s.root.syncFromCore()
	s.root.Post(func() {
		s.DefaultInstallMode.Set(normalized)
	})
	return nil
}

// SelectThemeMode changes and persists the light/dark/system theme mode.
func (s *SettingsStore) SelectThemeMode(mode domain.ThemeMode) error {
	return s.root.SetThemeMode(mode)
}

// SelectThemeStyle changes, resolves, and persists the active theme style ID.
func (s *SettingsStore) SelectThemeStyle(styleID string) error {
	return s.root.SetThemeStyle(styleID)
}

// ReloadThemes rescans <dataDir>/themes and re-resolves the active theme.
func (s *SettingsStore) ReloadThemes() error {
	return s.root.ReloadThemes()
}

// OpenThemesDir ensures <dataDir>/themes exists and opens it with the OS file manager.
func (s *SettingsStore) OpenThemesDir() (string, error) {
	s.root.mu.RLock()
	dir := theme.ThemesDir(s.root.dataDir)
	opener := s.root.dirOpener
	s.root.mu.RUnlock()

	if err := platform.EnsureDir(dir); err != nil {
		return "", err
	}
	if opener != nil {
		if err := opener(dir); err != nil {
			return dir, err
		}
	}
	return dir, nil
}

// InspectDataDir validates target and reports whether moving will migrate or switch data.
func (s *SettingsStore) InspectDataDir(target string) (config.DataFolder, error) {
	return s.root.svc.InspectDataDir(target)
}

// MoveDataDir migrates or switches the Kitter data directory to target via core.Service and reloads Store.
func (s *SettingsStore) MoveDataDir(target string) <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() {
			s.MovingDataDir.Set(true)
			s.LastError.Set("")
		})
		defer s.root.Post(func() { s.MovingDataDir.Set(false) })

		if _, _, err := s.root.svc.MoveDataDir(context.Background(), target); err != nil {
			s.reportError(err)
			return err
		}
		s.root.syncFromCore()
		if err := s.root.RefreshAll(); err != nil {
			s.reportError(err)
			return err
		}
		return nil
	})
}

// CheckAppUpdate queries the configured updater endpoint for a newer Kitter release.
func (s *SettingsStore) CheckAppUpdate() <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() {
			s.UpdateStatus.Set(UpdateStatusChecking)
			s.UpdateError.Set("")
		})

		s.root.mu.RLock()
		client := s.root.updater
		currentVer := s.root.currentVersion
		s.root.mu.RUnlock()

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

func (s *SettingsStore) runMutation(fn func() error) <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() { s.LastError.Set("") })
		if err := fn(); err != nil {
			s.reportError(err)
			return err
		}
		return nil
	})
}

func (s *SettingsStore) runAgentOp(fn func() error) <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() {
			s.AgentUpdating.Set(true)
			s.LastError.Set("")
		})
		defer s.root.Post(func() { s.AgentUpdating.Set(false) })
		if err := fn(); err != nil {
			s.reportError(err)
			return err
		}
		return nil
	})
}

func (s *SettingsStore) reportError(err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	s.root.Post(func() { s.LastError.Set(msg) })
	s.root.Notify(ToastError, msg, "")
}
