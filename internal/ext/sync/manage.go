package sync

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// AddFromLocal validates a local .js Sync plugin, installs it into <dataDir>/sync/<id>.js,
// persists its origin in sync.json, and reloads the registry.
func (r *Registry) AddFromLocal(ctx context.Context, filePath string) (domain.SyncPluginDescriptor, error) {
	if r.dataDir == "" {
		return domain.SyncPluginDescriptor{}, fmt.Errorf("registry has no dataDir: %w", domain.ErrInvalidArgument)
	}
	absPath, err := filepath.Abs(strings.TrimSpace(filePath))
	if err != nil {
		return domain.SyncPluginDescriptor{}, err
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return domain.SyncPluginDescriptor{}, err
	}
	spec, err := r.exec.Describe(ctx, PluginSource{Name: absPath, Code: string(raw)})
	if err != nil {
		return domain.SyncPluginDescriptor{}, err
	}

	dest := userPluginPath(r.dataDir, spec.ID)
	if err := platform.AtomicWriteFile(dest, raw, 0o644); err != nil {
		return domain.SyncPluginDescriptor{}, err
	}

	settings, err := ReadSettings(r.dataDir)
	if err != nil {
		settings = defaultSettings()
	}
	settings.Origins[spec.ID] = domain.PluginOrigin{
		Kind: "local",
		Path: absPath,
	}
	if err := WriteSettings(r.dataDir, settings); err != nil {
		return domain.SyncPluginDescriptor{}, err
	}
	if err := r.Reload(ctx); err != nil {
		return domain.SyncPluginDescriptor{}, err
	}
	def, ok := r.Get(spec.ID)
	if !ok {
		return domain.SyncPluginDescriptor{}, fmt.Errorf("installed sync plugin %q missing after reload", spec.ID)
	}
	return def.Descriptor(), nil
}

// AddFromGit clones a Git repository shallowly, validates discovered .js Sync plugin(s),
// installs them into <dataDir>/sync/, records origins, and reloads the registry.
func (r *Registry) AddFromGit(ctx context.Context, repoURL, subPath string) ([]domain.SyncPluginDescriptor, error) {
	if r.dataDir == "" {
		return nil, fmt.Errorf("registry has no dataDir: %w", domain.ErrInvalidArgument)
	}
	cleanURL := strings.TrimSpace(repoURL)
	if cleanURL == "" {
		return nil, fmt.Errorf("repoURL is required: %w", domain.ErrInvalidArgument)
	}

	tmpDir, err := os.MkdirTemp("", "kitter-sync-plugin-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	if _, err := platform.RunGit(ctx, "", "clone", "--depth", "1", cleanURL, tmpDir); err != nil {
		return nil, fmt.Errorf("clone sync plugin repo %s: %w", cleanURL, err)
	}
	refRes, _ := platform.RunGit(ctx, tmpDir, "rev-parse", "--abbrev-ref", "HEAD")
	commitRes, _ := platform.RunGit(ctx, tmpDir, "rev-parse", "HEAD")
	ref := refRes.StdoutString()
	commit := commitRes.StdoutString()

	files, err := discoverJSFiles(tmpDir, subPath)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no sync plugin .js files found in %s: %w", cleanURL, domain.ErrNotFound)
	}

	settings, err := ReadSettings(r.dataDir)
	if err != nil {
		settings = defaultSettings()
	}

	var installedIDs []string
	for _, absFile := range files {
		raw, err := os.ReadFile(absFile)
		if err != nil {
			continue
		}
		spec, err := r.exec.Describe(ctx, PluginSource{Name: absFile, Code: string(raw)})
		if err != nil {
			if subPath != "" {
				return nil, fmt.Errorf("invalid sync plugin %s: %w", absFile, err)
			}
			continue
		}
		dest := userPluginPath(r.dataDir, spec.ID)
		if err := platform.AtomicWriteFile(dest, raw, 0o644); err != nil {
			return nil, err
		}
		rel, _ := filepath.Rel(tmpDir, absFile)
		settings.Origins[spec.ID] = domain.PluginOrigin{
			Kind:   "git",
			Repo:   cleanURL,
			Ref:    ref,
			Commit: commit,
			Path:   filepath.ToSlash(rel),
		}
		installedIDs = append(installedIDs, spec.ID)
	}
	if len(installedIDs) == 0 {
		return nil, fmt.Errorf("no valid sync plugins found in %s: %w", cleanURL, domain.ErrInvalidPlugin)
	}

	if err := WriteSettings(r.dataDir, settings); err != nil {
		return nil, err
	}
	if err := r.Reload(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.SyncPluginDescriptor, 0, len(installedIDs))
	for _, id := range installedIDs {
		if def, ok := r.Get(id); ok {
			out = append(out, def.Descriptor())
		}
	}
	return out, nil
}

// Remove deletes a user-installed Sync plugin (or reverts a built-in override) and reloads.
func (r *Registry) Remove(ctx context.Context, id string) error {
	if r.dataDir == "" {
		return fmt.Errorf("registry has no dataDir: %w", domain.ErrInvalidArgument)
	}
	id = strings.TrimSpace(id)
	path := userPluginPath(r.dataDir, id)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("sync plugin %q is built-in or not installed by user: %w", id, domain.ErrNotFound)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	settings, err := ReadSettings(r.dataDir)
	if err != nil {
		settings = defaultSettings()
	}
	delete(settings.Origins, id)
	if settings.ActivePlugin == id {
		settings.ActivePlugin = ""
		settings.RemoteLabel = ""
	}
	delete(settings.PluginConfigs, id)
	if err := WriteSettings(r.dataDir, settings); err != nil {
		return err
	}
	return r.Reload(ctx)
}

// SetAutoSync toggles auto-sync persistence in sync.json.
func (r *Registry) SetAutoSync(enabled bool) error {
	r.mu.Lock()
	s := normalizeSettings(r.settings)
	s.AutoSync = enabled
	r.settings = s
	r.mu.Unlock()
	if r.dataDir != "" {
		return WriteSettings(r.dataDir, s)
	}
	return nil
}

// SetDeviceName updates the human-readable device name persisted in sync.json.
func (r *Registry) SetDeviceName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("device name cannot be empty: %w", domain.ErrInvalidArgument)
	}
	r.mu.Lock()
	s := normalizeSettings(r.settings)
	s.DeviceName = name
	r.settings = s
	r.mu.Unlock()
	if r.dataDir != "" {
		return WriteSettings(r.dataDir, s)
	}
	return nil
}

// MarkSynced records the latest successful sync timestamp and remote label.
func (r *Registry) MarkSynced(remoteLabel string, at uint64) error {
	r.mu.Lock()
	s := normalizeSettings(r.settings)
	if remoteLabel != "" {
		s.RemoteLabel = remoteLabel
	}
	s.LastSyncAt = at
	r.settings = s
	r.mu.Unlock()
	if r.dataDir != "" {
		return WriteSettings(r.dataDir, s)
	}
	return nil
}

func discoverJSFiles(root, subPath string) ([]string, error) {
	target := root
	if strings.TrimSpace(subPath) != "" {
		target = filepath.Join(root, filepath.FromSlash(strings.TrimSpace(subPath)))
	}
	info, err := os.Stat(target)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		if strings.HasSuffix(target, ".js") {
			return []string{target}, nil
		}
		return nil, fmt.Errorf("target %s is not a .js file: %w", subPath, domain.ErrInvalidArgument)
	}
	var out []string
	err = filepath.WalkDir(target, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".js") {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}
