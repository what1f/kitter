package source

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// AddFromLocal validates a local .js Source plugin, installs it into <dataDir>/sources/<id>.js,
// persists its origin in sources.json, and reloads the registry.
func (r *Registry) AddFromLocal(ctx context.Context, filePath string) (domain.SourcePluginDescriptor, error) {
	if r.dataDir == "" {
		return domain.SourcePluginDescriptor{}, fmt.Errorf("registry has no dataDir: %w", domain.ErrInvalidArgument)
	}
	absPath, err := filepath.Abs(strings.TrimSpace(filePath))
	if err != nil {
		return domain.SourcePluginDescriptor{}, err
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return domain.SourcePluginDescriptor{}, err
	}
	spec, err := r.exec.Describe(ctx, PluginSource{Name: absPath, Code: string(raw)})
	if err != nil {
		return domain.SourcePluginDescriptor{}, err
	}

	dest := userPluginPath(r.dataDir, spec.ID)
	if err := platform.AtomicWriteFile(dest, raw, 0o644); err != nil {
		return domain.SourcePluginDescriptor{}, err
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
		return domain.SourcePluginDescriptor{}, err
	}
	if err := r.Reload(ctx); err != nil {
		return domain.SourcePluginDescriptor{}, err
	}
	def, ok := r.Get(spec.ID)
	if !ok {
		return domain.SourcePluginDescriptor{}, fmt.Errorf("installed plugin %q missing after reload", spec.ID)
	}
	return def.Descriptor(), nil
}

// AddFromGit clones a Git repository shallowly, validates discovered .js Source plugin(s),
// installs them into <dataDir>/sources/, records origin metadata, and reloads the registry.
func (r *Registry) AddFromGit(ctx context.Context, repoURL, subPath string) ([]domain.SourcePluginDescriptor, error) {
	if r.dataDir == "" {
		return nil, fmt.Errorf("registry has no dataDir: %w", domain.ErrInvalidArgument)
	}
	cleanURL := strings.TrimSpace(repoURL)
	if cleanURL == "" {
		return nil, fmt.Errorf("repoURL is required: %w", domain.ErrInvalidArgument)
	}

	tmpDir, err := os.MkdirTemp("", "kitter-src-plugin-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	if _, err := platform.RunGit(ctx, "", "clone", "--depth", "1", cleanURL, tmpDir); err != nil {
		return nil, fmt.Errorf("clone plugin repo %s: %w", cleanURL, err)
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
		return nil, fmt.Errorf("no source plugin .js files found in %s: %w", cleanURL, domain.ErrNotFound)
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
				return nil, fmt.Errorf("invalid source plugin %s: %w", absFile, err)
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
		return nil, fmt.Errorf("no valid source plugins found in %s: %w", cleanURL, domain.ErrInvalidPlugin)
	}

	if err := WriteSettings(r.dataDir, settings); err != nil {
		return nil, err
	}
	if err := r.Reload(ctx); err != nil {
		return nil, err
	}
	out := make([]domain.SourcePluginDescriptor, 0, len(installedIDs))
	for _, id := range installedIDs {
		if def, ok := r.Get(id); ok {
			out = append(out, def.Descriptor())
		}
	}
	return out, nil
}

// Remove deletes a user-installed Source plugin (or reverts a built-in override) and reloads.
func (r *Registry) Remove(ctx context.Context, id string) error {
	if r.dataDir == "" {
		return fmt.Errorf("registry has no dataDir: %w", domain.ErrInvalidArgument)
	}
	id = strings.TrimSpace(id)
	path := userPluginPath(r.dataDir, id)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("source plugin %q is built-in or not installed by user: %w", id, domain.ErrNotFound)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	settings, err := ReadSettings(r.dataDir)
	if err != nil {
		settings = defaultSettings()
	}
	delete(settings.Origins, id)
	settings.Disabled = slices.DeleteFunc(settings.Disabled, func(s string) bool { return s == id })
	settings.Order = slices.DeleteFunc(settings.Order, func(s string) bool { return s == id })
	if err := WriteSettings(r.dataDir, settings); err != nil {
		return err
	}
	return r.Reload(ctx)
}

// Toggle enables or disables a Source plugin by ID and reloads the registry.
func (r *Registry) Toggle(ctx context.Context, id string, enabled bool) error {
	if r.dataDir == "" {
		return fmt.Errorf("registry has no dataDir: %w", domain.ErrInvalidArgument)
	}
	id = strings.TrimSpace(id)
	if _, ok := r.Get(id); !ok {
		return fmt.Errorf("unknown source plugin %q: %w", id, domain.ErrNotFound)
	}
	settings, err := ReadSettings(r.dataDir)
	if err != nil {
		settings = defaultSettings()
	}
	settings.Disabled = slices.DeleteFunc(settings.Disabled, func(s string) bool { return s == id })
	if !enabled {
		settings.Disabled = append(settings.Disabled, id)
		sort.Strings(settings.Disabled)
	}
	if err := WriteSettings(r.dataDir, settings); err != nil {
		return err
	}
	return r.Reload(ctx)
}

// Reorder persists a custom display/match priority order for Source plugins and reloads.
func (r *Registry) Reorder(ctx context.Context, order []string) error {
	if r.dataDir == "" {
		return fmt.Errorf("registry has no dataDir: %w", domain.ErrInvalidArgument)
	}
	settings, err := ReadSettings(r.dataDir)
	if err != nil {
		settings = defaultSettings()
	}
	seen := make(map[string]bool, len(order))
	clean := make([]string, 0, len(order))
	for _, id := range order {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		clean = append(clean, id)
	}
	settings.Order = clean
	if err := WriteSettings(r.dataDir, settings); err != nil {
		return err
	}
	return r.Reload(ctx)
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
