package source

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
	"github.com/what1f/kitter/resources"
)

// BuiltinOrder defines the default priority order of built-in Source plugins.
var BuiltinOrder = []string{
	"git",
	"claude-plugin",
	"archive",
	"local",
	"existing",
}

// PluginDir returns the user source plugin directory under dataDir.
func PluginDir(dataDir string) string {
	return filepath.Join(dataDir, "sources")
}

// SettingsPath returns the sources.json path under dataDir.
func SettingsPath(dataDir string) string {
	return filepath.Join(dataDir, "sources.json")
}

// BuiltinPlugins reads all embedded resources/sources/*.js in canonical order.
func BuiltinPlugins() ([]PluginSource, error) {
	out := make([]PluginSource, 0, len(BuiltinOrder))
	seen := make(map[string]bool, len(BuiltinOrder))

	for _, id := range BuiltinOrder {
		raw, err := fs.ReadFile(resources.FS, "sources/"+id+".js")
		if err != nil {
			return nil, fmt.Errorf("read embedded builtin source %q: %w", id, err)
		}
		seen[id] = true
		out = append(out, PluginSource{
			ID:   id,
			Name: "builtin:sources/" + id + ".js",
			Code: string(raw),
		})
	}

	entries, err := fs.ReadDir(resources.FS, "sources")
	if err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".js") {
				continue
			}
			id := strings.TrimSuffix(entry.Name(), ".js")
			if seen[id] {
				continue
			}
			raw, err := fs.ReadFile(resources.FS, "sources/"+entry.Name())
			if err != nil {
				return nil, fmt.Errorf("read embedded builtin source %q: %w", id, err)
			}
			out = append(out, PluginSource{
				ID:   id,
				Name: "builtin:sources/" + id + ".js",
				Code: string(raw),
			})
		}
	}
	return out, nil
}

// ReadSettings loads <dataDir>/sources.json, returning empty defaults when absent.
func ReadSettings(dataDir string) (domain.SourcePluginSettings, error) {
	if dataDir == "" {
		return defaultSettings(), nil
	}
	var s domain.SourcePluginSettings
	if err := platform.LoadJSON(SettingsPath(dataDir), &s); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return defaultSettings(), nil
		}
		return defaultSettings(), err
	}
	return normalizeSettings(s), nil
}

// WriteSettings atomically persists <dataDir>/sources.json.
func WriteSettings(dataDir string, s domain.SourcePluginSettings) error {
	if dataDir == "" {
		return fmt.Errorf("dataDir is empty: %w", domain.ErrInvalidArgument)
	}
	return platform.SaveJSON(SettingsPath(dataDir), normalizeSettings(s))
}

func defaultSettings() domain.SourcePluginSettings {
	return domain.SourcePluginSettings{
		Disabled: []string{},
		Order:    []string{},
		Origins:  map[string]domain.PluginOrigin{},
	}
}

func normalizeSettings(s domain.SourcePluginSettings) domain.SourcePluginSettings {
	if s.Disabled == nil {
		s.Disabled = []string{}
	}
	if s.Order == nil {
		s.Order = []string{}
	}
	if s.Origins == nil {
		s.Origins = map[string]domain.PluginOrigin{}
	}
	return s
}

func scanUserPluginFiles(dir string) ([]string, []domain.PluginDiagnostic) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []domain.PluginDiagnostic{{
			File:    dir,
			Message: fmt.Sprintf("read source plugin directory: %v", err),
		}}
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".js") {
			continue
		}
		files = append(files, filepath.Join(dir, entry.Name()))
	}
	sort.Strings(files)
	return files, nil
}
