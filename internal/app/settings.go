package app

import (
	"context"
	"fmt"
	"maps"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/what1f/kitter/internal/core/adoption"
	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/effective"
	"github.com/what1f/kitter/internal/core/preset"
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
		s.DataDir.Set(dataDir)
		s.LibraryDir.Set(libDir)
		s.LibraryFallbackActive.Set(cfg.LibraryFallbackActive)
		s.ThemesDir.Set(themesDir)
		s.CurrentVersion.Set(version)
	})
	return nil
}

// ReloadAgents reloads all built-in and user agent plugins and rebinds dependent services.
func (s *SettingsStore) ReloadAgents() <-chan error {
	return s.runMutation(func() error {
		return s.reloadAgentsLocked(context.Background())
	})
}

func (s *SettingsStore) reloadAgentsLocked(ctx context.Context) error {
	s.root.mu.RLock()
	dataDir := s.root.dataDir
	homeDir := s.root.homeDir
	s.root.mu.RUnlock()

	reg, err := agent.Load(ctx, dataDir)
	if err != nil {
		return err
	}
	presetStore, err := preset.Open(dataDir, reg, s.root.linker)
	if err != nil {
		return err
	}
	presetStore.WithHomeDir(homeDir)

	s.root.mu.Lock()
	s.root.agents = reg
	if s.root.lib != nil {
		s.root.lib.SetAgentRegistry(reg)
	}
	s.root.linker.Bind(reg, s.root.lib, homeDir)
	s.root.presets = presetStore
	s.root.effective = effective.New(reg)
	s.root.adoption = adoption.NewScanner(reg)
	s.root.mu.Unlock()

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
		ctx := context.Background()
		parsed, err := agent.ParseSource(sourceInput)
		if err != nil {
			return err
		}

		s.root.mu.RLock()
		dataDir := s.root.dataDir
		exec := s.root.agents.Executor()
		s.root.mu.RUnlock()

		fetched, err := agent.Fetch(ctx, exec, dataDir, parsed)
		if err != nil {
			return err
		}
		defer fetched.Close()

		targetIDs := append([]string(nil), ids...)
		if len(targetIDs) == 0 {
			for _, c := range fetched.Candidates {
				if c.Status == agent.CandidateReady || c.Status == agent.CandidateOverride {
					targetIDs = append(targetIDs, c.ID)
				}
			}
		}
		if len(targetIDs) == 0 {
			return fmt.Errorf("no addable agent plugins found in %s: %w", sourceInput, domain.ErrInvalidPlugin)
		}
		if err := agent.Add(dataDir, fetched, targetIDs); err != nil {
			return err
		}
		return s.reloadAgentsLocked(ctx)
	})
}

// RemoveAgent deletes a managed user agent plugin and reloads the registry.
func (s *SettingsStore) RemoveAgent(id string) <-chan error {
	return s.runAgentOp(func() error {
		ctx := context.Background()
		s.root.mu.RLock()
		dataDir := s.root.dataDir
		s.root.mu.RUnlock()

		if err := agent.Remove(dataDir, id); err != nil {
			return err
		}
		s.mu.Lock()
		delete(s.agentUpdates, id)
		s.mu.Unlock()
		return s.reloadAgentsLocked(ctx)
	})
}

// UpdateAgent refreshes a managed user agent plugin from its recorded source.
func (s *SettingsStore) UpdateAgent(id string) <-chan error {
	return s.runAgentOp(func() error {
		ctx := context.Background()
		s.root.mu.RLock()
		dataDir := s.root.dataDir
		exec := s.root.agents.Executor()
		s.root.mu.RUnlock()

		if _, err := agent.Refresh(ctx, exec, dataDir, id); err != nil {
			return err
		}
		s.mu.Lock()
		delete(s.agentUpdates, id)
		s.mu.Unlock()
		return s.reloadAgentsLocked(ctx)
	})
}

// CheckAgentUpdates checks remote GitHub heads for managed user agent plugins.
func (s *SettingsStore) CheckAgentUpdates() <-chan error {
	return s.runAgentOp(func() error {
		ctx := context.Background()
		s.root.mu.RLock()
		dataDir := s.root.dataDir
		s.root.mu.RUnlock()

		res, err := agent.CheckUpdates(ctx, dataDir)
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
		ctx := context.Background()
		s.root.mu.RLock()
		dataDir := s.root.dataDir
		exec := s.root.agents.Executor()
		s.root.mu.RUnlock()

		if err := agent.SetEnabled(ctx, exec, dataDir, id, enabled); err != nil {
			return err
		}
		return s.reloadAgentsLocked(ctx)
	})
}

// MoveAgent reorders agent id immediately before or after targetID.
func (s *SettingsStore) MoveAgent(id, targetID string, after bool) <-chan error {
	return s.runMutation(func() error {
		ctx := context.Background()
		s.root.mu.RLock()
		dataDir := s.root.dataDir
		exec := s.root.agents.Executor()
		s.root.mu.RUnlock()

		if err := agent.Move(ctx, exec, dataDir, id, targetID, after); err != nil {
			return err
		}
		return s.reloadAgentsLocked(ctx)
	})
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
	s.root.mu.RLock()
	current := s.root.dataDir
	defaultDir := s.root.defaultDataDir
	s.root.mu.RUnlock()
	return config.InspectLocationIn(current, defaultDir, target)
}

// MoveDataDir migrates or switches the Kitter data directory to target and reloads Store.
func (s *SettingsStore) MoveDataDir(target string) <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() {
			s.MovingDataDir.Set(true)
			s.LastError.Set("")
		})
		defer s.root.Post(func() { s.MovingDataDir.Set(false) })

		ctx := context.Background()
		s.root.mu.RLock()
		reg := s.root.agents
		current := s.root.dataDir
		defaultDir := s.root.defaultDataDir
		s.root.mu.RUnlock()

		_, _, err := config.ChangeLocationIn(ctx, reg, current, defaultDir, target)
		if err != nil {
			s.reportError(err)
			return err
		}
		if err := s.root.reloadForDataDir(ctx, target); err != nil {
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
