package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/what1f/kitter/internal/domain"
)

// PluginDir returns the user agent plugin directory under dataDir.
func PluginDir(dataDir string) string {
	return filepath.Join(dataDir, "agents")
}

// SettingsPath returns the agents.json path under dataDir.
func SettingsPath(dataDir string) string {
	return filepath.Join(dataDir, "agents.json")
}

// ReadSettings loads <dataDir>/agents.json, returning empty defaults when absent.
func ReadSettings(dataDir string) (domain.AgentSettings, error) {
	path := SettingsPath(dataDir)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return defaultSettings(), nil
		}
		return defaultSettings(), err
	}
	var s domain.AgentSettings
	if err := json.Unmarshal(raw, &s); err != nil {
		return defaultSettings(), err
	}
	return normalizeSettings(s), nil
}

// WriteSettings atomically persists <dataDir>/agents.json in camelCase JSON.
func WriteSettings(dataDir string, settings domain.AgentSettings) error {
	path := SettingsPath(dataDir)
	norm := normalizeSettings(settings)
	data, err := json.MarshalIndent(norm, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicWriteFile(path, data, 0o644)
}

func defaultSettings() domain.AgentSettings {
	return domain.AgentSettings{
		Order:    []string{},
		Disabled: []string{},
		Sources:  map[string]domain.AgentSourceRecord{},
	}
}

func normalizeSettings(s domain.AgentSettings) domain.AgentSettings {
	if s.Order == nil {
		s.Order = []string{}
	}
	if s.Disabled == nil {
		s.Disabled = []string{}
	}
	if s.Sources == nil {
		s.Sources = map[string]domain.AgentSourceRecord{}
	}
	return s
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".kitter-agents-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
