package theme

import (
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

func mergeMaterialSpec(shared, modeMats map[string]any, name string) map[string]any {
	var out map[string]any
	if shared != nil {
		if v, ok := shared[name]; ok {
			if s, isStr := v.(string); isStr && strings.TrimSpace(s) == noneKeyword {
				out = map[string]any{}
			} else if m := asMap(v); m != nil {
				out = cloneMap(m)
			}
		}
	}
	if modeMats != nil {
		if v, ok := modeMats[name]; ok {
			if s, isStr := v.(string); isStr && strings.TrimSpace(s) == noneKeyword {
				return map[string]any{}
			}
			if m := asMap(v); m != nil {
				if out == nil {
					out = cloneMap(m)
				} else {
					mergeMap(out, m)
				}
			}
		}
	}
	return out
}

func resolveMaterial(
	path string,
	spec map[string]any,
	colors map[string]string,
	assets packageAssets,
	diags *[]domain.ThemeDiagnostic,
) domain.MaterialSpec {
	var mat domain.MaterialSpec
	if len(spec) == 0 {
		return mat
	}

	if fillStr, ok := spec["fill"].(string); ok && strings.TrimSpace(fillStr) != noneKeyword {
		resolveMaterialFill(path+".fill", fillStr, colors, &mat, diags)
	}
	if borderStr, ok := spec["border"].(string); ok && strings.TrimSpace(borderStr) != noneKeyword {
		if hex, ok := lookupColor(path+".border", borderStr, colors, diags); ok {
			mat.BorderColor = hex
		}
	}
	if rawShadows, ok := spec["shadows"].([]any); ok {
		mat.Shadows = resolveShadows(path+".shadows", rawShadows, colors, diags)
	}
	if glassVal, exists := spec["glass"]; exists {
		mat.Glass = resolveGlass(path+".glass", glassVal, colors, diags)
	}
	if texVal, exists := spec["texture"]; exists {
		mat.Texture = resolveTexture(path+".texture", texVal, assets, diags)
	}
	if frameVal, exists := spec["frame"]; exists {
		mat.Frame = resolveFrame(path+".frame", frameVal, assets, diags)
	}
	return mat
}

func resolveMaterialFill(path, fillStr string, colors map[string]string, mat *domain.MaterialSpec, diags *[]domain.ThemeDiagnostic) {
	if grad, isGrad := parseGradient(fillStr); isGrad {
		stops := make([]domain.GradientStop, 0, len(grad.stops))
		valid := true
		for _, st := range grad.stops {
			var hex string
			if st.color.isHex {
				hex = formatHex(st.color.hex)
			} else {
				h, ok := lookupColor(path, st.color.name, colors, diags)
				if !ok {
					valid = false
					continue
				}
				hex = h
			}
			stops = append(stops, domain.GradientStop{Color: hex, At: st.at})
		}
		if valid && len(stops) >= 2 {
			mat.FillGradient = &domain.GradientFillSpec{Angle: grad.angle, Stops: stops}
		}
		return
	}
	if hex, ok := lookupColor(path, fillStr, colors, diags); ok {
		mat.FillColor = hex
	}
}

func resolveShadows(path string, rawShadows []any, colors map[string]string, diags *[]domain.ThemeDiagnostic) []domain.ShadowSpec {
	shadows := make([]domain.ShadowSpec, 0, len(rawShadows))
	for _, item := range rawShadows {
		text, ok := item.(string)
		if !ok {
			continue
		}
		ps, ok := parseShadow(text)
		if !ok {
			continue
		}
		var hex string
		if ps.color.isHex {
			hex = formatHex(ps.color.hex)
		} else {
			h, ok := lookupColor(path, ps.color.name, colors, diags)
			if !ok {
				continue
			}
			hex = h
		}
		shadows = append(shadows, domain.ShadowSpec{
			Inset:  ps.inset,
			X:      ps.x,
			Y:      ps.y,
			Blur:   ps.blur,
			Spread: ps.spread,
			Color:  hex,
		})
	}
	if len(shadows) == 0 {
		return nil
	}
	return shadows
}

func resolveGlass(path string, v any, colors map[string]string, diags *[]domain.ThemeDiagnostic) *domain.GlassSpec {
	if s, ok := v.(string); ok && strings.TrimSpace(s) == noneKeyword {
		return nil
	}
	m := asMap(v)
	if m == nil {
		return nil
	}
	enabled := true
	if b, ok := m["enabled"].(bool); ok {
		enabled = b
	}
	style := "regular"
	if s, ok := m["style"].(string); ok && strings.TrimSpace(s) != "" {
		style = strings.TrimSpace(s)
	}
	var clarity float32
	if f, ok := toFiniteFloat(m["clarity"]); ok {
		clarity = float32(f)
	}
	var tint string
	if t, ok := m["tint"].(string); ok {
		trimmed := strings.TrimSpace(t)
		if trimmed != "" && trimmed != noneKeyword {
			if hex, ok := lookupColor(path+".tint", trimmed, colors, diags); ok {
				tint = hex
			}
		}
	}
	var scrollEdge string
	if se, ok := m["scroll_edge"].(string); ok {
		scrollEdge = strings.TrimSpace(se)
	}
	return &domain.GlassSpec{
		Enabled:    enabled,
		Style:      style,
		Clarity:    clarity,
		Tint:       tint,
		ScrollEdge: scrollEdge,
	}
}

func resolveTexture(path string, v any, assets packageAssets, diags *[]domain.ThemeDiagnostic) *domain.TextureSpec {
	if s, ok := v.(string); ok {
		trimmed := strings.TrimSpace(s)
		if trimmed == noneKeyword || !isImageName(trimmed) {
			return nil
		}
		return &domain.TextureSpec{
			Image:    trimmed,
			FilePath: assets.images[trimmed],
			Opacity:  1.0,
		}
	}
	m := asMap(v)
	if m == nil {
		return nil
	}
	img, ok := m["image"].(string)
	if !ok || strings.TrimSpace(img) == "" {
		*diags = append(*diags, errDiag(path, "texture requires image"))
		return nil
	}
	img = strings.TrimSpace(img)
	tex := &domain.TextureSpec{
		Image:    img,
		FilePath: assets.images[img],
		Opacity:  1.0,
	}
	if f, ok := toFiniteFloat(m["size"]); ok {
		tex.Size = float32(f)
	}
	if f, ok := toFiniteFloat(m["opacity"]); ok {
		tex.Opacity = float32(f)
	}
	if b, ok := m["pixelated"].(bool); ok {
		tex.Pixelated = b
	}
	return tex
}

func resolveFrame(path string, v any, assets packageAssets, diags *[]domain.ThemeDiagnostic) *domain.FrameSpec {
	if s, ok := v.(string); ok && strings.TrimSpace(s) == noneKeyword {
		return nil
	}
	m := asMap(v)
	if m == nil {
		return nil
	}
	img, hasImg := m["image"].(string)
	sliceVal, hasSlice := parseEdges(m["slice"])
	if !hasImg || strings.TrimSpace(img) == "" || !hasSlice {
		*diags = append(*diags, errDiag(path, "frame requires image and slice"))
		return nil
	}
	img = strings.TrimSpace(img)
	widthVal := sliceVal
	if w, ok := parseEdges(m["width"]); ok {
		widthVal = w
	}
	frame := &domain.FrameSpec{
		Image:    img,
		FilePath: assets.images[img],
		Slice:    sliceVal,
		Width:    widthVal,
	}
	if b, ok := m["repeat"].(bool); ok {
		frame.Repeat = b
	}
	if b, ok := m["fill"].(bool); ok {
		frame.Fill = b
	}
	if b, ok := m["pixelated"].(bool); ok {
		frame.Pixelated = b
	}
	return frame
}
