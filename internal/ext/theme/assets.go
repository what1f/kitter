package theme

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

const (
	IconsDir      = "icons"
	ColorIconsDir = "color"
	ImagesDir     = "images"
	FontsDir      = "fonts"
)

var (
	imageExts = []string{".png", ".jpg", ".jpeg"}
	fontExts  = []string{".ttf", ".otf", ".ttc"}

	canonicalIconNames = []string{
		"check",
		"chevron-down",
		"chevron-right",
		"chevron-up",
		"clock-3",
		"crown",
		"download",
		"ellipsis",
		"file",
		"folder",
		"folder-open",
		"hand",
		"hash",
		"house",
		"layers",
		"loader-circle",
		"package",
		"pencil",
		"plus",
		"rotate-cw",
		"search",
		"settings",
		"sidebar",
		"sparkle",
		"trash",
		"triangle-alert",
		"x",
	}
)

// IconNames returns the canonical sorted list of UI icons replaceable by a theme package.
func IconNames() []string {
	out := make([]string, len(canonicalIconNames))
	copy(out, canonicalIconNames)
	return out
}

// IsKnownIcon reports whether name is one of the replaceable built-in UI icons.
func IsKnownIcon(name string) bool {
	return slices.Contains(canonicalIconNames, name)
}

type packageAssets struct {
	icons      map[string]string
	colorIcons map[string]string
	images     map[string]string
	fonts      []string
}

func newPackageAssets() packageAssets {
	return packageAssets{
		icons:      map[string]string{},
		colorIcons: map[string]string{},
		images:     map[string]string{},
	}
}

func isImageName(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || strings.ContainsAny(trimmed, `/\`) {
		return false
	}
	ext := strings.ToLower(filepath.Ext(trimmed))
	return slices.Contains(imageExts, ext)
}

func scanPackageAssets(pkgDir string) (packageAssets, []domain.ThemeDiagnostic) {
	assets := newPackageAssets()
	var diags []domain.ThemeDiagnostic

	iconsRoot := filepath.Join(pkgDir, IconsDir)
	scanIconDir := func(dir, prefix string, color bool) {
		for _, file := range sortedRegularFiles(dir) {
			if strings.ToLower(filepath.Ext(file)) != ".svg" {
				continue
			}
			base := filepath.Base(file)
			name := strings.TrimSuffix(base, filepath.Ext(base))
			if !IsKnownIcon(name) {
				diags = append(diags, domain.ThemeDiagnostic{
					Severity: "warning",
					Key:      "icons/" + prefix + name,
					Message:  fmt.Sprintf("unknown icon %q", prefix+name),
				})
				continue
			}
			if color {
				assets.colorIcons[name] = file
			} else {
				assets.icons[name] = file
			}
		}
	}

	scanIconDir(iconsRoot, "", false)
	scanIconDir(filepath.Join(iconsRoot, ColorIconsDir), ColorIconsDir+"/", true)

	for _, file := range sortedRegularFiles(filepath.Join(pkgDir, ImagesDir)) {
		ext := strings.ToLower(filepath.Ext(file))
		if slices.Contains(imageExts, ext) {
			assets.images[filepath.Base(file)] = file
		}
	}

	for _, file := range sortedRegularFiles(filepath.Join(pkgDir, FontsDir)) {
		ext := strings.ToLower(filepath.Ext(file))
		if slices.Contains(fontExts, ext) {
			assets.fonts = append(assets.fonts, file)
		}
	}

	return assets, diags
}

// overlayAssets applies a child package's assets on top of accumulated base assets.
// The nearest theme's icon wins regardless of monochrome vs color; within one package,
// color icons override monochrome icons.
func overlayAssets(dst *packageAssets, src packageAssets) {
	for name, path := range src.icons {
		delete(dst.colorIcons, name)
		dst.icons[name] = path
	}
	for name, path := range src.colorIcons {
		delete(dst.icons, name)
		dst.colorIcons[name] = path
	}
	for name, path := range src.images {
		dst.images[name] = path
	}
	for _, font := range src.fonts {
		if !slices.Contains(dst.fonts, font) {
			dst.fonts = append(dst.fonts, font)
		}
	}
}

func buildIconOverrides(assets packageAssets) map[string]domain.ThemeIconOverride {
	if len(assets.icons) == 0 && len(assets.colorIcons) == 0 {
		return nil
	}
	out := make(map[string]domain.ThemeIconOverride, len(assets.icons)+len(assets.colorIcons))
	for name, path := range assets.icons {
		out[name] = domain.ThemeIconOverride{
			Name:     name,
			FilePath: path,
			Color:    false,
		}
	}
	for name, path := range assets.colorIcons {
		out[name] = domain.ThemeIconOverride{
			Name:     name,
			FilePath: path,
			Color:    true,
		}
	}
	return out
}

func sortedRegularFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, path)
	}
	sort.Strings(files)
	return files
}
