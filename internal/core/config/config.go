package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// FileName is the configuration filename inside the Kitter data directory.
const FileName = "config.json"

// Path returns the active config.json path under platform.ResolveDataDir().
func Path() string {
	return filepath.Join(platform.ResolveDataDir(), FileName)
}

// Load reads config.json from the active Kitter data directory.
func Load() (domain.AppConfig, error) {
	return LoadFrom(platform.ResolveDataDir())
}

// LoadFrom reads config.json from dataDir, applying defaults and fallback library
// resolution while preserving the stored library_dir when falling back.
func LoadFrom(dataDir string) (domain.AppConfig, error) {
	if dataDir == "" {
		return domain.AppConfig{}, fmt.Errorf("dataDir is empty: %w", domain.ErrInvalidArgument)
	}
	defaultLib := filepath.Join(dataDir, "skills")
	cfgPath := filepath.Join(dataDir, FileName)

	if _, err := os.Stat(cfgPath); errors.Is(err, os.ErrNotExist) {
		return domain.DefaultAppConfig(defaultLib), nil
	}

	var cfg domain.AppConfig
	if err := platform.LoadJSON(cfgPath, &cfg); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return domain.DefaultAppConfig(defaultLib), nil
		}
		return domain.AppConfig{}, fmt.Errorf("%s: %w", i18n.T("errors.config_invalid"), err)
	}

	normalizeLoadedConfig(&cfg, defaultLib)

	stored := cfg.LibraryDir
	resolved := resolveLibraryDir(dataDir, stored)
	cfg.LibraryDir = resolved
	if resolved != stored && filepath.IsAbs(stored) {
		cfg.LibraryFallbackActive = resolved
		cfg.LibraryFallbackStored = stored
	}
	return cfg, nil
}

// Save writes cfg to the active Kitter data directory.
func Save(cfg domain.AppConfig) error {
	return SaveTo(platform.ResolveDataDir(), cfg)
}

// SaveTo writes cfg atomically to <dataDir>/config.json. When cfg is running
// on a fallback library path and has not been explicitly changed, the originally
// configured library_dir is preserved on disk.
func SaveTo(dataDir string, cfg domain.AppConfig) error {
	if dataDir == "" {
		return fmt.Errorf("dataDir is empty: %w", domain.ErrInvalidArgument)
	}
	out := cloneConfig(cfg)
	normalizeLoadedConfig(&out, filepath.Join(dataDir, "skills"))
	if out.LibraryFallbackActive != "" && out.LibraryFallbackStored != "" &&
		platform.SamePath(out.LibraryFallbackActive, out.LibraryDir) {
		out.LibraryDir = out.LibraryFallbackStored
	}
	sort.Strings(out.CollapsedSkillGroups)
	out.CollapsedSkillGroups = dedupSortedStrings(out.CollapsedSkillGroups)
	return platform.SaveJSON(filepath.Join(dataDir, FileName), &out)
}

// RememberProject records path in RecentProjects (moving it to the front) and
// initializes its activity timestamp if it has not been recorded yet.
func RememberProject(cfg *domain.AppConfig, path string) {
	if cfg == nil || path == "" {
		return
	}
	clean := filepath.Clean(path)
	ensureCollections(cfg)
	_, hasActivity := cfg.ProjectActivity[clean]

	filtered := make([]string, 0, len(cfg.RecentProjects)+1)
	filtered = append(filtered, clean)
	for _, item := range cfg.RecentProjects {
		if item != clean {
			filtered = append(filtered, item)
		}
	}
	cfg.RecentProjects = filtered

	if !hasActivity {
		TouchProject(cfg, clean)
	} else {
		pruneProjectActivity(cfg)
	}
}

// TouchProject ensures path is present in RecentProjects and advances its
// monotonic activity timestamp.
func TouchProject(cfg *domain.AppConfig, path string) {
	if cfg == nil || path == "" {
		return
	}
	clean := filepath.Clean(path)
	ensureCollections(cfg)

	found := false
	for _, p := range cfg.RecentProjects {
		if p == clean {
			found = true
			break
		}
	}
	if !found {
		cfg.RecentProjects = append([]string{clean}, cfg.RecentProjects...)
	}

	now := uint64(time.Now().UnixMilli())
	var maxExisting uint64
	for _, ts := range cfg.ProjectActivity {
		if ts > maxExisting {
			maxExisting = ts
		}
	}
	next := maxExisting + 1
	if now > next {
		next = now
	}
	cfg.ProjectActivity[clean] = next
	pruneProjectActivity(cfg)
}

// RemoveProject removes path from RecentProjects and ProjectActivity.
func RemoveProject(cfg *domain.AppConfig, path string) {
	if cfg == nil || path == "" {
		return
	}
	clean := filepath.Clean(path)
	filtered := make([]string, 0, len(cfg.RecentProjects))
	for _, p := range cfg.RecentProjects {
		if p != clean && !platform.SamePath(p, clean) {
			filtered = append(filtered, p)
		}
	}
	cfg.RecentProjects = filtered
	if cfg.ProjectActivity != nil {
		delete(cfg.ProjectActivity, clean)
		for k := range cfg.ProjectActivity {
			if platform.SamePath(k, clean) {
				delete(cfg.ProjectActivity, k)
			}
		}
	}
}

// ProjectPaths returns RecentProjects ordered by descending activity timestamp,
// preserving their slice index as tie-breaker.
func ProjectPaths(cfg domain.AppConfig) []string {
	type indexed struct {
		idx  int
		path string
		act  uint64
	}
	items := make([]indexed, len(cfg.RecentProjects))
	for i, p := range cfg.RecentProjects {
		items[i] = indexed{
			idx:  i,
			path: p,
			act:  cfg.ProjectActivity[p],
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].act != items[j].act {
			return items[i].act > items[j].act
		}
		return items[i].idx < items[j].idx
	})
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.path
	}
	return out
}

// SetCollapsedGroup marks a skill group as collapsed or expanded.
func SetCollapsedGroup(cfg *domain.AppConfig, groupID string, collapsed bool) {
	if cfg == nil || groupID == "" {
		return
	}
	ensureCollections(cfg)
	cfg.CollapsedSkillGroupsInit = true

	next := make([]string, 0, len(cfg.CollapsedSkillGroups)+1)
	found := false
	for _, id := range cfg.CollapsedSkillGroups {
		if id == groupID {
			found = true
			if collapsed {
				next = append(next, id)
			}
			continue
		}
		next = append(next, id)
	}
	if collapsed && !found {
		next = append(next, groupID)
	}
	sort.Strings(next)
	cfg.CollapsedSkillGroups = next
}

func resolveLibraryDir(dataDir, stored string) string {
	if stored == "" {
		return filepath.Join(dataDir, "skills")
	}
	if !filepath.IsAbs(stored) {
		return filepath.Join(dataDir, stored)
	}
	own := filepath.Join(dataDir, "skills")
	if stored == own {
		return stored
	}
	ownInfo, ownErr := os.Stat(own)
	if ownErr != nil || !ownInfo.IsDir() {
		return stored
	}
	_, storedErr := os.Stat(stored)
	storedMissing := errors.Is(storedErr, os.ErrNotExist)
	otherDataFolder := filepath.Base(stored) == "skills" && isRegularFile(filepath.Join(filepath.Dir(stored), FileName))
	if storedMissing || otherDataFolder {
		return own
	}
	return stored
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func normalizeLoadedConfig(cfg *domain.AppConfig, defaultLib string) {
	if cfg.Language == "" {
		cfg.Language = domain.LanguageSystem
	}
	if cfg.Theme == "" {
		cfg.Theme = domain.ThemeModeSystem
	}
	if cfg.ThemeStyle == "" {
		cfg.ThemeStyle = domain.DefaultThemeStyle
	}
	cfg.DefaultInstallMode = domain.NormalizeInstallMode(cfg.DefaultInstallMode)
	if cfg.LibraryDir == "" {
		cfg.LibraryDir = defaultLib
	}
	ensureCollections(cfg)
}

func ensureCollections(cfg *domain.AppConfig) {
	if cfg.RecentProjects == nil {
		cfg.RecentProjects = []string{}
	}
	if cfg.ProjectActivity == nil {
		cfg.ProjectActivity = map[string]uint64{}
	}
	if cfg.CollapsedSkillGroups == nil {
		cfg.CollapsedSkillGroups = []string{}
	}
}

func pruneProjectActivity(cfg *domain.AppConfig) {
	if cfg.ProjectActivity == nil {
		return
	}
	present := make(map[string]bool, len(cfg.RecentProjects))
	for _, p := range cfg.RecentProjects {
		present[p] = true
	}
	for k := range cfg.ProjectActivity {
		if !present[k] {
			delete(cfg.ProjectActivity, k)
		}
	}
}

func cloneConfig(cfg domain.AppConfig) domain.AppConfig {
	out := cfg
	out.RecentProjects = append([]string{}, cfg.RecentProjects...)
	out.CollapsedSkillGroups = append([]string{}, cfg.CollapsedSkillGroups...)
	out.ProjectActivity = make(map[string]uint64, len(cfg.ProjectActivity))
	for k, v := range cfg.ProjectActivity {
		out.ProjectActivity[k] = v
	}
	return out
}

func dedupSortedStrings(in []string) []string {
	if len(in) <= 1 {
		return in
	}
	out := in[:1]
	for _, s := range in[1:] {
		if s != out[len(out)-1] {
			out = append(out, s)
		}
	}
	return out
}
