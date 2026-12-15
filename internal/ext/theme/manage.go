package theme

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

func localizedThemeName(id, fallback string) string {
	if id == Standard {
		if label := i18n.T("settings.style_standard"); label != "" && label != "settings.style_standard" {
			return label
		}
	}
	return fallback
}

// IconEntry describes one replaceable UI icon and whether a theme overrides it.
type IconEntry struct {
	Name     string `json:"name"`
	Replaced bool   `json:"replaced"`
	Color    bool   `json:"color,omitempty"`
	FilePath string `json:"file_path,omitempty"`
}

// List returns built-in themes followed by valid user themes in <dataDir>/themes
// sorted case-insensitively by display name. Unparseable themes and user themes
// shadowing built-in IDs are skipped.
func List(dataDir string) ([]domain.ThemeListEntry, error) {
	entries := make([]domain.ThemeListEntry, 0, len(builtinOrder)+4)
	for _, id := range builtinOrder {
		loaded, err := loadBuiltinResolved(id)
		if err != nil {
			return nil, err
		}
		entries = append(entries, domain.ThemeListEntry{
			ID:      loaded.theme.ID,
			Name:    localizedThemeName(loaded.theme.ID, loaded.theme.Name),
			Builtin: true,
		})
	}

	themesDir := ThemesDir(dataDir)
	dirEntries, err := os.ReadDir(themesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return entries, nil
		}
		return nil, err
	}

	seen := map[string]bool{}
	var ids []string
	for _, de := range dirEntries {
		p := filepath.Join(themesDir, de.Name())
		var id string
		if de.IsDir() {
			if isRegularFile(filepath.Join(p, ManifestFile)) {
				id = de.Name()
			}
		} else if isRegularFile(p) && strings.EqualFold(filepath.Ext(de.Name()), ".json") {
			id = strings.TrimSuffix(de.Name(), filepath.Ext(de.Name()))
		}
		if id == "" || !IsValidUserID(id) || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}

	userEntries := make([]domain.ThemeListEntry, 0, len(ids))
	for _, id := range ids {
		kind, path, ok := locateUserTheme(themesDir, id)
		if !ok {
			continue
		}
		l, err := readLayer(id, kind, path)
		if err != nil {
			continue
		}
		loaded, err := resolveLayerChain(themesDir, l)
		if err != nil {
			continue
		}
		userEntries = append(userEntries, domain.ThemeListEntry{
			ID:      loaded.theme.ID,
			Name:    loaded.theme.Name,
			Builtin: false,
			Path:    path,
		})
	}

	sort.Slice(userEntries, func(i, j int) bool {
		li := strings.ToLower(userEntries[i].Name)
		lj := strings.ToLower(userEntries[j].Name)
		if li != lj {
			return li < lj
		}
		return userEntries[i].ID < userEntries[j].ID
	})

	return append(entries, userEntries...), nil
}

// Load loads and resolves a theme by id (built-in IDs win over user themes).
func Load(dataDir, id string) (*domain.ResolvedTheme, error) {
	loaded, err := loadResolved(dataDir, id)
	if err != nil {
		return nil, err
	}
	out := cloneResolvedTheme(loaded.theme)
	out.Name = localizedThemeName(out.ID, out.Name)
	return out, nil
}

// Resolve loads a theme by id, falling back to the standard built-in theme
// whenever id is missing or unreadable.
func Resolve(dataDir, id string) *domain.ResolvedTheme {
	if id != "" {
		if t, err := Load(dataDir, id); err == nil {
			return t
		}
	}
	return MustBuiltin(Standard)
}

// ShowJSON renders the complete, inheritance-flattened theme.json for id with
// canonical key ordering and a trailing newline.
func ShowJSON(dataDir, id string) (string, error) {
	loaded, err := loadResolved(dataDir, id)
	if err != nil {
		return "", err
	}
	return formatThemeJSON(localizedThemeName(loaded.theme.ID, loaded.theme.Name), loaded.theme.Extends, loaded.mergedDoc), nil
}

// CreateFrom creates a new theme package <dataDir>/themes/<id>/ populated with
// every token of fromID (defaults to "standard") plus empty icons/, images/, and fonts/ folders.
func CreateFrom(dataDir, id, name, fromID string) (string, error) {
	if err := validateUserID(id); err != nil {
		return "", err
	}
	if fromID == "" {
		fromID = Standard
	}
	themesDir := ThemesDir(dataDir)
	if _, _, exists := locateUserTheme(themesDir, id); exists {
		return "", fmt.Errorf("%w: theme %q", domain.ErrAlreadyExists, id)
	}
	base, err := loadResolved(dataDir, fromID)
	if err != nil {
		return "", err
	}

	displayName := strings.TrimSpace(name)
	if displayName == "" {
		displayName = id
	}
	pkgDir := filepath.Join(themesDir, id)
	for _, sub := range []string{IconsDir, FontsDir, ImagesDir} {
		if err := os.MkdirAll(filepath.Join(pkgDir, sub), 0o755); err != nil {
			return "", err
		}
	}
	content := formatThemeJSON(displayName, base.theme.ID, base.mergedDoc)
	if err := os.WriteFile(filepath.Join(pkgDir, ManifestFile), []byte(content), 0o644); err != nil {
		return "", err
	}
	return pkgDir, nil
}

// Add installs a single .json theme file or theme package directory from sourcePath
// into <dataDir>/themes. If idOverride is empty, the id is inferred from the source name.
func Add(dataDir, sourcePath, idOverride string, force bool) (domain.ThemeListEntry, []domain.ThemeDiagnostic, error) {
	info, err := os.Stat(sourcePath)
	if err != nil {
		if os.IsNotExist(err) {
			return domain.ThemeListEntry{}, nil, fmt.Errorf("%w: %s", domain.ErrNotFound, sourcePath)
		}
		return domain.ThemeListEntry{}, nil, err
	}
	isPkg := info.IsDir()
	cleanSrc := filepath.Clean(sourcePath)
	id := strings.TrimSpace(idOverride)
	if id == "" {
		base := filepath.Base(cleanSrc)
		if isPkg {
			id = base
		} else {
			id = strings.TrimSuffix(base, filepath.Ext(base))
		}
	}
	if err := validateUserID(id); err != nil {
		return domain.ThemeListEntry{}, nil, err
	}

	manifestPath := cleanSrc
	if isPkg {
		manifestPath = filepath.Join(cleanSrc, ManifestFile)
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			return domain.ThemeListEntry{}, nil, fmt.Errorf("%w: %s", domain.ErrNotFound, manifestPath)
		}
		return domain.ThemeListEntry{}, nil, err
	}
	if _, _, _, _, err := parseAndValidateDoc(string(raw)); err != nil {
		return domain.ThemeListEntry{}, nil, err
	}

	themesDir := ThemesDir(dataDir)
	if _, _, exists := locateUserTheme(themesDir, id); exists {
		if !force {
			return domain.ThemeListEntry{}, nil, fmt.Errorf("%w: theme %q", domain.ErrAlreadyExists, id)
		}
		if err := Remove(dataDir, id); err != nil {
			return domain.ThemeListEntry{}, nil, err
		}
	}
	if err := os.MkdirAll(themesDir, 0o755); err != nil {
		return domain.ThemeListEntry{}, nil, err
	}

	var destPath string
	if isPkg {
		destPath = filepath.Join(themesDir, id)
		if err := copyDirRecursive(cleanSrc, destPath); err != nil {
			return domain.ThemeListEntry{}, nil, err
		}
	} else {
		destPath = filepath.Join(themesDir, id+".json")
		if err := os.WriteFile(destPath, raw, 0o644); err != nil {
			return domain.ThemeListEntry{}, nil, err
		}
	}

	resolved, diags, err := Check(dataDir, id)
	if err != nil {
		return domain.ThemeListEntry{}, diags, err
	}
	entry := domain.ThemeListEntry{
		ID:      resolved.ID,
		Name:    resolved.Name,
		Builtin: false,
		Path:    destPath,
	}
	return entry, diags, nil
}

// Remove deletes a user theme from <dataDir>/themes. If both a package folder and
// a shadowed .json file exist for id, both are removed.
func Remove(dataDir, id string) error {
	if err := validateUserID(id); err != nil {
		return err
	}
	themesDir := ThemesDir(dataDir)
	kind, path, exists := locateUserTheme(themesDir, id)
	if !exists {
		return fmt.Errorf("%w: theme %q", domain.ErrNotFound, id)
	}
	switch kind {
	case sourcePackage:
		if err := os.RemoveAll(path); err != nil {
			return err
		}
	case sourceFile:
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	shadowFile := filepath.Join(themesDir, id+".json")
	if isRegularFile(shadowFile) {
		if err := os.Remove(shadowFile); err != nil {
			return err
		}
	}
	return nil
}

// ListIcons lists all replaceable built-in UI icons in canonical order,
// marking which ones are overridden by themeID (when non-empty).
func ListIcons(dataDir, themeID string) ([]IconEntry, error) {
	var overrides map[string]domain.ThemeIconOverride
	if strings.TrimSpace(themeID) != "" {
		t, err := Load(dataDir, themeID)
		if err != nil {
			return nil, err
		}
		overrides = t.Icons
	}
	out := make([]IconEntry, 0, len(canonicalIconNames))
	for _, name := range canonicalIconNames {
		entry := IconEntry{Name: name}
		if ov, ok := overrides[name]; ok {
			entry.Replaced = true
			entry.Color = ov.Color
			entry.FilePath = ov.FilePath
		}
		out = append(out, entry)
	}
	return out, nil
}

func loadResolved(dataDir, id string) (*loadedTheme, error) {
	if IsBuiltin(id) {
		return loadBuiltinResolved(id)
	}
	themesDir := ThemesDir(dataDir)
	kind, path, ok := locateUserTheme(themesDir, id)
	if !ok {
		return nil, fmt.Errorf("%w: theme %q", domain.ErrNotFound, id)
	}
	l, err := readLayer(id, kind, path)
	if err != nil {
		return nil, err
	}
	return resolveLayerChain(themesDir, l)
}

func validateUserID(id string) error {
	if IsBuiltin(id) {
		return fmt.Errorf("%w: built-in theme %q cannot be modified", domain.ErrInvalidArgument, id)
	}
	if !IsValidUserID(id) {
		return fmt.Errorf("%w: invalid theme id %q", domain.ErrInvalidArgument, id)
	}
	return nil
}

func copyDirRecursive(src, dst string) error {
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyDirRecursive(srcPath, dstPath); err != nil {
				return err
			}
		} else if entry.Type().IsRegular() {
			if err := copyFile(srcPath, dstPath); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
