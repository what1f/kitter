package core

import (
	"fmt"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/theme"
)

// ThemeListResult captures available themes and the active theme ID.
type ThemeListResult struct {
	Dir    string
	Active string
	Themes []domain.ThemeListEntry
}

// ListThemes returns all built-in and user themes alongside the active selection.
func (s *Service) ListThemes() (*ThemeListResult, error) {
	s.mu.RLock()
	dataDir := s.dataDir
	configured := s.cfg.ThemeStyle
	s.mu.RUnlock()

	entries, err := theme.List(dataDir)
	if err != nil {
		return nil, err
	}
	active := theme.Standard
	for _, e := range entries {
		if e.ID == configured {
			active = e.ID
			break
		}
	}
	return &ThemeListResult{
		Dir:    theme.ThemesDir(dataDir),
		Active: active,
		Themes: entries,
	}, nil
}

// ShowThemeJSON returns the canonical merged theme.json for id.
func (s *Service) ShowThemeJSON(id string) (string, error) {
	return theme.ShowJSON(s.DataDir(), id)
}

// CheckTheme validates a theme by ID or file/directory path.
func (s *Service) CheckTheme(target string) (*domain.ResolvedTheme, []domain.ThemeDiagnostic, error) {
	return theme.Check(s.DataDir(), target)
}

// UseTheme verifies id exists and saves it as the active theme style.
func (s *Service) UseTheme(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := theme.Load(s.dataDir, id); err != nil {
		return err
	}
	s.cfg.ThemeStyle = id
	if err := config.SaveTo(s.dataDir, s.cfg); err != nil {
		return err
	}
	s.lib.Config = s.cfg
	return nil
}

// CreateTheme creates a new user theme package copied from fromID.
func (s *Service) CreateTheme(id, name, fromID string) (string, error) {
	return theme.CreateFrom(s.DataDir(), id, name, fromID)
}

// AddTheme installs a theme file or package directory into <dataDir>/themes.
func (s *Service) AddTheme(sourcePath, idOverride string, force bool) (domain.ThemeListEntry, []domain.ThemeDiagnostic, error) {
	return theme.Add(s.DataDir(), sourcePath, idOverride, force)
}

// RemoveTheme deletes a user theme and resets active theme style to standard if it was active.
func (s *Service) RemoveTheme(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := theme.Remove(s.dataDir, id); err != nil {
		return err
	}
	if s.cfg.ThemeStyle == id {
		s.cfg.ThemeStyle = theme.Standard
		if err := config.SaveTo(s.dataDir, s.cfg); err != nil {
			return fmt.Errorf("reset active theme after remove: %w", err)
		}
		s.lib.Config = s.cfg
	}
	return nil
}

// ListThemeIcons lists replaceable UI icons and whether themeID overrides them.
func (s *Service) ListThemeIcons(themeID string) ([]theme.IconEntry, error) {
	return theme.ListIcons(s.DataDir(), themeID)
}
