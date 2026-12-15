package theme

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/resources"
)

const (
	Standard    = "standard"
	SolidGlass  = "solid_glass"
	LiquidGlass = "liquid_glass"

	ManifestFile    = "theme.json"
	MaxExtendsChain = 8
)

var builtinOrder = []string{Standard, SolidGlass, LiquidGlass}

type sourceKind int

const (
	sourceBuiltin sourceKind = iota
	sourceFile
	sourcePackage
)

type layer struct {
	id          string
	name        string
	extends     string
	doc         map[string]any
	source      sourceKind
	sourcePath  string
	assets      packageAssets
	diagnostics []domain.ThemeDiagnostic
}

type loadedTheme struct {
	theme       *domain.ResolvedTheme
	mergedDoc   map[string]any
	diagnostics []domain.ThemeDiagnostic
}

var (
	builtinCacheMu sync.RWMutex
	builtinCache   = map[string]*loadedTheme{}
)

// BuiltinIDs returns the built-in theme identifiers in display order.
func BuiltinIDs() []string {
	out := make([]string, len(builtinOrder))
	copy(out, builtinOrder)
	return out
}

// IsBuiltin reports whether id is a built-in theme identifier.
func IsBuiltin(id string) bool {
	return slices.Contains(builtinOrder, id)
}

// IsValidUserID reports whether id is valid for a user theme: non-empty,
// no leading dot, no path separators, and not colliding with a built-in id.
func IsValidUserID(id string) bool {
	if id == "" || strings.HasPrefix(id, ".") || strings.ContainsAny(id, `/\`) {
		return false
	}
	return !IsBuiltin(id)
}

// ThemesDir returns the themes folder inside a Kitter data directory.
func ThemesDir(dataDir string) string {
	return filepath.Join(dataDir, "themes")
}

// Builtin loads and returns a copy of a built-in theme by id.
func Builtin(id string) (*domain.ResolvedTheme, error) {
	loaded, err := loadBuiltinResolved(id)
	if err != nil {
		return nil, err
	}
	out := cloneResolvedTheme(loaded.theme)
	out.Name = localizedThemeName(out.ID, out.Name)
	return out, nil
}

// MustBuiltin returns a built-in theme by id, panicking if id is unknown.
func MustBuiltin(id string) *domain.ResolvedTheme {
	t, err := Builtin(id)
	if err != nil {
		panic(fmt.Sprintf("theme.MustBuiltin(%q): %v", id, err))
	}
	return t
}

func loadBuiltinResolved(id string) (*loadedTheme, error) {
	if !IsBuiltin(id) {
		return nil, fmt.Errorf("%w: built-in theme %q", domain.ErrNotFound, id)
	}
	builtinCacheMu.RLock()
	cached, ok := builtinCache[id]
	builtinCacheMu.RUnlock()
	if ok {
		return cached, nil
	}
	l, err := loadBuiltinLayer(id)
	if err != nil {
		return nil, err
	}
	loaded, err := resolveLayerChain("", l)
	if err != nil {
		return nil, err
	}
	builtinCacheMu.Lock()
	builtinCache[id] = loaded
	builtinCacheMu.Unlock()
	return loaded, nil
}

func loadBuiltinLayer(id string) (*layer, error) {
	if !IsBuiltin(id) {
		return nil, fmt.Errorf("%w: built-in theme %q", domain.ErrNotFound, id)
	}
	raw, err := resources.FS.ReadFile("themes/" + id + ".json")
	if err != nil {
		return nil, fmt.Errorf("read built-in theme %q: %w", id, err)
	}
	return parseLayer(id, string(raw), sourceBuiltin, "")
}

// locateUserTheme finds a user theme in themesDir. A package folder (<id>/theme.json)
// always wins over a single file (<id>.json). Built-in and invalid IDs are ignored.
func locateUserTheme(themesDir, id string) (sourceKind, string, bool) {
	if themesDir == "" || !IsValidUserID(id) {
		return 0, "", false
	}
	pkgDir := filepath.Join(themesDir, id)
	if isRegularFile(filepath.Join(pkgDir, ManifestFile)) {
		return sourcePackage, pkgDir, true
	}
	singleFile := filepath.Join(themesDir, id+".json")
	if isRegularFile(singleFile) {
		return sourceFile, singleFile, true
	}
	return 0, "", false
}

func readLayer(id string, kind sourceKind, path string) (*layer, error) {
	if kind == sourceBuiltin {
		return loadBuiltinLayer(id)
	}
	manifestPath := path
	if kind == sourcePackage {
		manifestPath = filepath.Join(path, ManifestFile)
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", domain.ErrNotFound, manifestPath)
		}
		return nil, err
	}
	l, err := parseLayer(id, string(raw), kind, path)
	if err != nil {
		return nil, err
	}
	if kind == sourcePackage {
		assets, assetDiags := scanPackageAssets(path)
		l.assets = assets
		l.diagnostics = append(l.diagnostics, assetDiags...)
	}
	return l, nil
}

func parseLayer(id, text string, kind sourceKind, sourcePath string) (*layer, error) {
	name, extends, cleanDoc, diags, err := parseAndValidateDoc(text)
	if err != nil {
		return nil, err
	}
	return &layer{
		id:          id,
		name:        name,
		extends:     extends,
		doc:         cleanDoc,
		source:      kind,
		sourcePath:  sourcePath,
		assets:      newPackageAssets(),
		diagnostics: diags,
	}, nil
}

func resolveLayerChain(themesDir string, top *layer) (*loadedTheme, error) {
	diags := append([]domain.ThemeDiagnostic(nil), top.diagnostics...)
	seen := map[string]bool{top.id: true}
	chain := []*layer{top}

	for {
		current := chain[len(chain)-1]
		if current.source == sourceBuiltin && current.id == Standard && current.extends == "" {
			break
		}
		next := current.extends
		if next == "" {
			next = Standard
		}
		if seen[next] || len(chain) >= MaxExtendsChain {
			diags = append(diags, errDiag("extends", fmt.Sprintf("extends cycle detected involving %q", next)))
			if next == Standard && seen[Standard] {
				break
			}
			next = Standard
		}

		var base *layer
		var err error
		if IsBuiltin(next) {
			base, err = loadBuiltinLayer(next)
		} else if kind, path, ok := locateUserTheme(themesDir, next); ok {
			base, err = readLayer(next, kind, path)
		} else {
			err = domain.ErrNotFound
		}
		if err != nil {
			diags = append(diags, errDiag("extends", fmt.Sprintf("missing or invalid base theme %q", next)))
			if seen[Standard] {
				break
			}
			base, err = loadBuiltinLayer(Standard)
			if err != nil {
				return nil, err
			}
		}
		if seen[base.id] {
			break
		}
		seen[base.id] = true
		chain = append(chain, base)
	}

	mergedDoc := map[string]any{}
	baseDoc := map[string]any{}
	assets := newPackageAssets()
	var resolved *domain.ResolvedTheme

	for i := len(chain) - 1; i >= 0; i-- {
		l := chain[i]
		if i == 0 {
			baseDoc = cloneMap(mergedDoc)
		}
		mergeMap(mergedDoc, l.doc)
		overlayAssets(&assets, l.assets)

		var layerDiags []domain.ThemeDiagnostic
		resolved = resolveTokens(mergedDoc, resolved, assets, &layerDiags)
		if i == 0 {
			diags = append(diags, layerDiags...)
		}
	}

	resolved.ID = top.id
	resolved.Name = top.name
	if resolved.Name == "" {
		resolved.Name = top.id
	}
	resolved.Extends = top.extends
	resolved.Builtin = top.source == sourceBuiltin
	resolved.SourcePath = top.sourcePath

	reportUnusedColors(top.doc, baseDoc, mergedDoc, &diags)
	reportMissingImages(resolved, assets.images, &diags)

	return &loadedTheme{
		theme:       resolved,
		mergedDoc:   mergedDoc,
		diagnostics: dedupeDiagnostics(diags),
	}, nil
}

func mergeMap(dst, src map[string]any) {
	for k, v := range src {
		if srcObj, ok := v.(map[string]any); ok {
			if dstObj, ok := dst[k].(map[string]any); ok {
				mergeMap(dstObj, srcObj)
				continue
			}
		}
		dst[k] = cloneValue(v)
	}
}

func cloneMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		return cloneMap(val)
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = cloneValue(item)
		}
		return out
	default:
		return val
	}
}

func cloneResolvedTheme(src *domain.ResolvedTheme) *domain.ResolvedTheme {
	if src == nil {
		return nil
	}
	cp := *src
	cp.Light = clonePalette(src.Light)
	cp.Dark = clonePalette(src.Dark)
	if src.Icons != nil {
		cp.Icons = make(map[string]domain.ThemeIconOverride, len(src.Icons))
		for k, v := range src.Icons {
			cp.Icons[k] = v
		}
	}
	if src.FontFiles != nil {
		cp.FontFiles = append([]string(nil), src.FontFiles...)
	}
	return &cp
}

func clonePalette(src domain.ThemeModePalette) domain.ThemeModePalette {
	out := domain.ThemeModePalette{
		Colors:    make(map[string]string, len(src.Colors)),
		Materials: make(map[domain.ThemeMaterialKind]domain.MaterialSpec, len(src.Materials)),
	}
	for k, v := range src.Colors {
		out.Colors[k] = v
	}
	for k, m := range src.Materials {
		mat := m
		if m.FillGradient != nil {
			g := *m.FillGradient
			g.Stops = append([]domain.GradientStop(nil), m.FillGradient.Stops...)
			mat.FillGradient = &g
		}
		if m.Shadows != nil {
			mat.Shadows = append([]domain.ShadowSpec(nil), m.Shadows...)
		}
		if m.Glass != nil {
			g := *m.Glass
			mat.Glass = &g
		}
		if m.Texture != nil {
			t := *m.Texture
			mat.Texture = &t
		}
		if m.Frame != nil {
			f := *m.Frame
			mat.Frame = &f
		}
		out.Materials[k] = mat
	}
	return out
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
