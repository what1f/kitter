package theme

import (
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

func resolveColorAlias(path, name string, raw map[string]any, diags *[]domain.ThemeDiagnostic) (string, bool) {
	current := name
	visited := map[string]bool{}
	for step := 0; step < MaxExtendsChain; step++ {
		if visited[current] {
			*diags = append(*diags, errDiag(path, fmt.Sprintf("color alias cycle involving %q", current)))
			return "", false
		}
		visited[current] = true
		rawVal, exists := raw[current]
		text, ok := rawVal.(string)
		if !exists || !ok {
			*diags = append(*diags, errDiag(path, fmt.Sprintf("unknown color %q", current)))
			return "", false
		}
		ref, ok := parseColorRef(text)
		if !ok {
			return "", false
		}
		if ref.isHex {
			return formatHex(ref.hex), true
		}
		current = ref.name
	}
	*diags = append(*diags, errDiag(path, fmt.Sprintf("color alias chain too deep at %q", current)))
	return "", false
}

func lookupColor(path, text string, colors map[string]string, diags *[]domain.ThemeDiagnostic) (string, bool) {
	ref, ok := parseColorRef(text)
	if !ok {
		return "", false
	}
	if ref.isHex {
		return formatHex(ref.hex), true
	}
	hex, exists := colors[ref.name]
	if !exists {
		*diags = append(*diags, errDiag(path, fmt.Sprintf("unknown color %q", ref.name)))
		return "", false
	}
	return hex, true
}

func resolveTokens(
	doc map[string]any,
	fallback *domain.ResolvedTheme,
	assets packageAssets,
	diags *[]domain.ThemeDiagnostic,
) *domain.ResolvedTheme {
	out := &domain.ResolvedTheme{
		Font:  resolveFontTokens(doc, fallback),
		Text:  resolveTextTokens(doc, fallback),
		Shape: resolveShapeTokens(doc, fallback),
		Size:  resolveSizeTokens(doc, fallback),
	}
	var fbLight, fbDark *domain.ThemeModePalette
	if fallback != nil {
		fbLight = &fallback.Light
		fbDark = &fallback.Dark
	}
	out.Light = resolveMode(doc, "light", fbLight, assets, diags)
	out.Dark = resolveMode(doc, "dark", fbDark, assets, diags)
	out.Icons = buildIconOverrides(assets)
	if len(assets.fonts) > 0 {
		out.FontFiles = append([]string(nil), assets.fonts...)
	}
	return out
}

func resolveFontTokens(doc map[string]any, fb *domain.ResolvedTheme) domain.ThemeFontTokens {
	var out domain.ThemeFontTokens
	if fb != nil {
		out = fb.Font
	}
	if m := asMap(doc["font"]); m != nil {
		if s, ok := m["ui"].(string); ok && strings.TrimSpace(s) != "" {
			out.UI = strings.TrimSpace(s)
		}
		if s, ok := m["mono"].(string); ok && strings.TrimSpace(s) != "" {
			out.Mono = strings.TrimSpace(s)
		}
	}
	return out
}

func resolveTextTokens(doc map[string]any, fb *domain.ResolvedTheme) domain.ThemeTextTokens {
	out := domain.ThemeTextTokens{XS: 11, SM: 12, Base: 13, MD: 14, LG: 16, XL: 20, Title: 20}
	if fb != nil {
		out = fb.Text
	}
	m := asMap(doc["text"])
	if m == nil {
		return out
	}
	if v, ok := firstFloat(m, "xs", "caption"); ok {
		out.XS = v
	}
	if v, ok := firstFloat(m, "sm", "small"); ok {
		out.SM = v
	}
	if v, ok := firstFloat(m, "base", "body"); ok {
		out.Base = v
	}
	if v, ok := firstFloat(m, "md", "emphasis"); ok {
		out.MD = v
	}
	if v, ok := firstFloat(m, "lg", "title"); ok {
		out.LG = v
	}
	if v, ok := firstFloat(m, "xl", "display"); ok {
		out.XL = v
	}
	if v, ok := firstFloat(m, "display", "title"); ok {
		out.Title = v
	}
	return out
}

func resolveShapeTokens(doc map[string]any, fb *domain.ResolvedTheme) domain.ThemeShapeTokens {
	out := domain.ThemeShapeTokens{RadiusXS: 4, RadiusSM: 6, RadiusMD: 8, RadiusLG: 10, RadiusXL: 12, Border: 1}
	if fb != nil {
		out = fb.Shape
	}
	m := asMap(doc["shape"])
	if m == nil {
		return out
	}
	if v, ok := firstFloat(m, "radius_sm"); ok {
		out.RadiusSM = v
		if _, explicitXS := firstFloat(m, "radius_xs"); !explicitXS {
			out.RadiusXS = max(0, v-2)
		}
	}
	if v, ok := firstFloat(m, "radius_xs"); ok {
		out.RadiusXS = v
	}
	if v, ok := firstFloat(m, "radius_md"); ok {
		out.RadiusMD = v
	}
	if v, ok := firstFloat(m, "radius_lg"); ok {
		out.RadiusLG = v
	}
	if v, ok := firstFloat(m, "radius_xl"); ok {
		out.RadiusXL = v
	}
	if v, ok := firstFloat(m, "border"); ok {
		out.Border = v
	}
	return out
}

func resolveSizeTokens(doc map[string]any, fb *domain.ResolvedTheme) domain.ThemeSizeTokens {
	out := domain.ThemeSizeTokens{ControlSM: 28, ControlMD: 32, ControlLG: 36, RowHeight: 32, SidebarW: 220, Spacing: 8}
	if fb != nil {
		out = fb.Size
	}
	m := asMap(doc["size"])
	if m == nil {
		return out
	}
	if v, ok := firstFloat(m, "control_sm"); ok {
		out.ControlSM = v
	}
	if v, ok := firstFloat(m, "control_md"); ok {
		out.ControlMD = v
		if _, explicitLG := firstFloat(m, "control_lg"); !explicitLG {
			out.ControlLG = v + 4
		}
	}
	if v, ok := firstFloat(m, "control_lg"); ok {
		out.ControlLG = v
	}
	if v, ok := firstFloat(m, "row_height", "row"); ok {
		out.RowHeight = v
	}
	if v, ok := firstFloat(m, "sidebar_width"); ok {
		out.SidebarW = v
	}
	if v, ok := firstFloat(m, "spacing"); ok {
		out.Spacing = v
	}
	return out
}

func resolveMode(
	doc map[string]any,
	mode string,
	fb *domain.ThemeModePalette,
	assets packageAssets,
	diags *[]domain.ThemeDiagnostic,
) domain.ThemeModePalette {
	modeDoc := asMap(doc[mode])
	rawColors := map[string]any{}
	if modeDoc != nil {
		if cm := asMap(modeDoc["colors"]); cm != nil {
			rawColors = cm
		}
	}

	colors := make(map[string]string, len(rawColors)+len(colorKeys))
	for _, name := range sortedMapKeys(rawColors) {
		hex, ok := resolveColorAlias(mode+".colors."+name, name, rawColors, diags)
		if !ok && fb != nil {
			hex, ok = fb.Colors[name]
		}
		if ok {
			colors[name] = hex
		}
	}
	for _, key := range colorKeys {
		if _, ok := colors[key]; !ok && fb != nil {
			if hex, exists := fb.Colors[key]; exists {
				colors[key] = hex
			}
		}
	}
	for _, opt := range optionalColorKeys {
		if _, ok := colors[opt.key]; !ok && opt.fallback != "" {
			if hex, exists := colors[opt.fallback]; exists {
				colors[opt.key] = hex
			}
		}
	}

	materials := make(map[domain.ThemeMaterialKind]domain.MaterialSpec, 12)
	sharedMats := asMap(doc["materials"])
	var modeMats map[string]any
	if modeDoc != nil {
		modeMats = asMap(modeDoc["materials"])
	}
	for _, kind := range domain.AllMaterialKinds() {
		name := string(kind)
		spec := mergeMaterialSpec(sharedMats, modeMats, name)
		materials[kind] = resolveMaterial("materials."+name, spec, colors, assets, diags)
	}
	return domain.ThemeModePalette{
		Colors:    colors,
		Materials: materials,
	}
}
