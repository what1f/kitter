package sync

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

// BuiltinOrder defines the default order of built-in Sync plugins.
var BuiltinOrder = []string{
	"git-sync",
}

// PluginDir returns the user sync plugin directory under dataDir.
func PluginDir(dataDir string) string {
	return filepath.Join(dataDir, "sync")
}

// WorkDir returns a dedicated writable working directory for a Sync plugin under dataDir.
func WorkDir(dataDir, pluginID string) string {
	return filepath.Join(dataDir, "sync-work", pluginID)
}

// SettingsPath returns the sync.json path under dataDir.
func SettingsPath(dataDir string) string {
	return filepath.Join(dataDir, "sync.json")
}

// BuiltinPlugins reads all embedded resources/sync/*.js in canonical order.
func BuiltinPlugins() ([]PluginSource, error) {
	out := make([]PluginSource, 0, len(BuiltinOrder))
	seen := make(map[string]bool, len(BuiltinOrder))

	for _, id := range BuiltinOrder {
		raw, err := fs.ReadFile(resources.FS, "sync/"+id+".js")
		if err != nil {
			return nil, fmt.Errorf("read embedded builtin sync %q: %w", id, err)
		}
		seen[id] = true
		out = append(out, PluginSource{
			ID:   id,
			Name: "builtin:sync/" + id + ".js",
			Code: string(raw),
		})
	}

	entries, err := fs.ReadDir(resources.FS, "sync")
	if err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".js") {
				continue
			}
			id := strings.TrimSuffix(entry.Name(), ".js")
			if seen[id] {
				continue
			}
			raw, err := fs.ReadFile(resources.FS, "sync/"+entry.Name())
			if err != nil {
				return nil, fmt.Errorf("read embedded builtin sync %q: %w", id, err)
			}
			out = append(out, PluginSource{
				ID:   id,
				Name: "builtin:sync/" + id + ".js",
				Code: string(raw),
			})
		}
	}
	return out, nil
}

// ReadSettings loads <dataDir>/sync.json, returning normalized defaults when absent.
func ReadSettings(dataDir string) (domain.SyncSettings, error) {
	if dataDir == "" {
		return defaultSettings(), nil
	}
	var s domain.SyncSettings
	if err := platform.LoadJSON(SettingsPath(dataDir), &s); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return defaultSettings(), nil
		}
		return defaultSettings(), err
	}
	return normalizeSettings(s), nil
}

// WriteSettings atomically persists <dataDir>/sync.json.
func WriteSettings(dataDir string, s domain.SyncSettings) error {
	if dataDir == "" {
		return fmt.Errorf("dataDir is empty: %w", domain.ErrInvalidArgument)
	}
	return platform.SaveJSON(SettingsPath(dataDir), normalizeSettings(s))
}

func defaultSettings() domain.SyncSettings {
	host, _ := os.Hostname()
	return domain.SyncSettings{
		DeviceName:    strings.TrimSpace(host),
		PluginConfigs: map[string]map[string]string{},
		Origins:       map[string]domain.PluginOrigin{},
	}
}

func normalizeSettings(s domain.SyncSettings) domain.SyncSettings {
	if s.PluginConfigs == nil {
		s.PluginConfigs = map[string]map[string]string{}
	}
	if s.Origins == nil {
		s.Origins = map[string]domain.PluginOrigin{}
	}
	if strings.TrimSpace(s.DeviceName) == "" {
		if host, err := os.Hostname(); err == nil {
			s.DeviceName = strings.TrimSpace(host)
		}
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
			Message: fmt.Sprintf("read sync plugin directory: %v", err),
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
