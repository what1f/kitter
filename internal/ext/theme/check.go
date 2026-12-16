package theme

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

// Check validates a theme by built-in id, user theme id inside <dataDir>/themes,
// or an explicit path to a .json file or theme package directory.
func Check(dataDir, target string) (*domain.ResolvedTheme, []domain.ThemeDiagnostic, error) {
	if isExplicitPath(target) {
		return CheckPath(dataDir, target)
	}
	if IsBuiltin(target) {
		l, err := loadBuiltinLayer(target)
		if err != nil {
			return nil, nil, err
		}
		loaded, err := resolveLayerChain(ThemesDir(dataDir), l)
		if err != nil {
			return nil, nil, err
		}
		return loaded.theme, loaded.diagnostics, nil
	}
	themesDir := ThemesDir(dataDir)
	kind, path, ok := locateUserTheme(themesDir, target)
	if !ok {
		if _, err := os.Stat(target); err == nil {
			return CheckPath(dataDir, target)
		}
		return nil, nil, fmt.Errorf("%w: theme %q", domain.ErrNotFound, target)
	}
	return checkSource(themesDir, target, kind, path)
}

// CheckPath validates a theme file or package folder at path, resolving its extends
// chain against built-in themes and <dataDir>/themes.
func CheckPath(dataDir, path string) (*domain.ResolvedTheme, []domain.ThemeDiagnostic, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("%w: %s", domain.ErrNotFound, path)
		}
		return nil, nil, err
	}
	clean := filepath.Clean(path)
	if info.IsDir() {
		id := filepath.Base(clean)
		return checkSource(ThemesDir(dataDir), id, sourcePackage, clean)
	}
	base := filepath.Base(clean)
	id := strings.TrimSuffix(base, filepath.Ext(base))
	return checkSource(ThemesDir(dataDir), id, sourceFile, clean)
}

func checkSource(themesDir, id string, kind sourceKind, path string) (*domain.ResolvedTheme, []domain.ThemeDiagnostic, error) {
	l, err := readLayer(id, kind, path)
	if err != nil {
		diags := []domain.ThemeDiagnostic{{
			Severity: "error",
			Message:  err.Error(),
		}}
		return nil, diags, err
	}
	loaded, err := resolveLayerChain(themesDir, l)
	if err != nil {
		return nil, l.diagnostics, err
	}
	return loaded.theme, loaded.diagnostics, nil
}

func isExplicitPath(target string) bool {
	return strings.ContainsAny(target, `/\`) ||
		strings.HasPrefix(target, ".") ||
		strings.HasSuffix(strings.ToLower(target), ".json")
}

func reportUnusedColors(own, base, merged map[string]any, diags *[]domain.ThemeDiagnostic) {
	used := map[string]bool{}
	collectUsedColors(merged, used)
	for _, mode := range []string{"light", "dark"} {
		ownMode := asMap(own[mode])
		if ownMode == nil {
			continue
		}
		ownColors := asMap(ownMode["colors"])
		if ownColors == nil {
			continue
		}
		var baseColors map[string]any
		if bm := asMap(base[mode]); bm != nil {
			baseColors = asMap(bm["colors"])
		}
		for _, name := range sortedMapKeys(ownColors) {
			if isKnownColorKey(name) || (baseColors != nil && baseColors[name] != nil) || used[name] {
				continue
			}
			*diags = append(*diags, warnDiag(mode+".colors."+name, fmt.Sprintf("unused custom color %q", name)))
		}
	}
}

func collectUsedColors(merged map[string]any, used map[string]bool) {
	addRef := func(text string) {
		ref, ok := parseColorRef(text)
		if ok && !ref.isHex {
			used[ref.name] = true
		}
	}
	collectMats := func(mats map[string]any) {
		for _, rawMat := range mats {
			mat := asMap(rawMat)
			if mat == nil {
				continue
			}
			if s, ok := mat["fill"].(string); ok {
				if g, ok := parseGradient(s); ok {
					for _, st := range g.stops {
						if !st.color.isHex {
							used[st.color.name] = true
						}
					}
				} else {
					addRef(s)
				}
			}
			if s, ok := mat["border"].(string); ok {
				addRef(s)
			}
			if arr, ok := mat["shadows"].([]any); ok {
				for _, item := range arr {
					if s, ok := item.(string); ok {
						if ps, ok := parseShadow(s); ok && !ps.color.isHex {
							used[ps.color.name] = true
						}
					}
				}
			}
			if gm := asMap(mat["glass"]); gm != nil {
				if s, ok := gm["tint"].(string); ok {
					addRef(s)
				}
			}
		}
	}
	if m := asMap(merged["materials"]); m != nil {
		collectMats(m)
	}
	for _, mode := range []string{"light", "dark"} {
		mm := asMap(merged[mode])
		if mm == nil {
			continue
		}
		if cm := asMap(mm["colors"]); cm != nil {
			for _, v := range cm {
				if s, ok := v.(string); ok {
					addRef(s)
				}
			}
		}
		if mats := asMap(mm["materials"]); mats != nil {
			collectMats(mats)
		}
	}
}

func reportMissingImages(t *domain.ResolvedTheme, images map[string]string, diags *[]domain.ThemeDiagnostic) {
	for _, palette := range []domain.ThemeModePalette{t.Light, t.Dark} {
		for _, kind := range domain.AllMaterialKinds() {
			mat := palette.Materials[kind]
			if mat.Texture != nil {
				if _, ok := images[mat.Texture.Image]; !ok {
					*diags = append(*diags, errDiag(
						fmt.Sprintf("materials.%s.texture", kind),
						fmt.Sprintf("missing image %q in images/", mat.Texture.Image),
					))
				}
			}
			if mat.Frame != nil {
				if _, ok := images[mat.Frame.Image]; !ok {
					*diags = append(*diags, errDiag(
						fmt.Sprintf("materials.%s.frame", kind),
						fmt.Sprintf("missing image %q in images/", mat.Frame.Image),
					))
				}
			}
		}
	}
}

func dedupeDiagnostics(in []domain.ThemeDiagnostic) []domain.ThemeDiagnostic {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]domain.ThemeDiagnostic, 0, len(in))
	for _, d := range in {
		sig := d.Severity + "|" + d.Key + "|" + d.Message
		if seen[sig] {
			continue
		}
		seen[sig] = true
		out = append(out, d)
	}
	return out
}

func isMaterialKind(name string) bool {
	for _, k := range domain.AllMaterialKinds() {
		if string(k) == name {
			return true
		}
	}
	return false
}

func isKnownColorKey(name string) bool {
	if slices.Contains(colorKeys, name) {
		return true
	}
	for _, opt := range optionalColorKeys {
		if opt.key == name {
			return true
		}
	}
	return false
}

func warnDiag(key, msg string) domain.ThemeDiagnostic {
	return domain.ThemeDiagnostic{Severity: "warning", Key: key, Message: msg}
}

func errDiag(key, msg string) domain.ThemeDiagnostic {
	return domain.ThemeDiagnostic{Severity: "error", Key: key, Message: msg}
}
