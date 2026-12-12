package theme

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

type optionalColorDef struct {
	key      string
	fallback string
}

var (
	rootKeys = []string{
		"$schema", "name", "extends", "font", "text", "shape", "size", "materials", "light", "dark",
	}
	fontKeys = []string{"ui", "mono", "medium", "semibold"}
	textKeys = []string{
		"caption", "small", "body", "emphasis", "title", "display",
		"xs", "sm", "base", "md", "lg", "xl",
	}
	shapeKeys = []string{
		"radius_xs", "radius_sm", "radius_md", "radius_lg", "radius_xl",
		"radius_modal", "radius_pill", "border", "divider",
	}
	sizeKeys = []string{
		"control_sm", "control_md", "control_lg",
		"row", "row_height", "row_double", "row_setting",
		"pane_header", "card_header", "file_bar", "tab_bar",
		"segment", "chip", "badge", "avatar",
		"icon", "icon_sm", "icon_xs",
		"sidebar_width", "spacing",
	}
	modeKeys     = []string{"colors", "materials"}
	materialKeys = []string{"fill", "border", "shadows", "glass", "texture", "frame"}
	glassKeys    = []string{"enabled", "style", "clarity", "tint", "scroll_edge"}
	textureKeys  = []string{"image", "size", "opacity", "pixelated"}
	frameKeys    = []string{"image", "slice", "width", "repeat", "fill", "pixelated"}

	colorKeys = []string{
		"window", "window_border", "base", "sidebar", "pane", "surface", "elevated",
		"avatar", "raised", "hover", "selected", "border", "border_strong",
		"text", "sidebar_text", "secondary", "muted", "accent", "focus",
		"primary", "on_primary", "success", "warning", "danger", "on_danger",
		"danger_soft", "overlay",
	}
	optionalColorKeys = []optionalColorDef{
		{key: "dialog_base", fallback: "base"},
		{key: "dialog_pane", fallback: "pane"},
		{key: "dialog_surface", fallback: "surface"},
		{key: "switch_track", fallback: ""},
		{key: "switch_thumb", fallback: ""},
	}
)

func parseAndValidateDoc(text string) (name, extends string, cleanDoc map[string]any, diags []domain.ThemeDiagnostic, err error) {
	var raw any
	if decErr := json.Unmarshal([]byte(text), &raw); decErr != nil {
		return "", "", nil, nil, fmt.Errorf("%w: invalid JSON: %v", domain.ErrInvalidTheme, decErr)
	}
	root := asMap(raw)
	if root == nil {
		return "", "", nil, nil, fmt.Errorf("%w: theme root must be a JSON object", domain.ErrInvalidTheme)
	}

	cleanDoc = map[string]any{}
	for _, key := range sortedMapKeys(root) {
		val := root[key]
		switch key {
		case "$schema", "name", "extends":
		case "font":
			if cleaned := cleanFont(val, &diags); cleaned != nil {
				cleanDoc[key] = cleaned
			}
		case "text":
			if cleaned := cleanNumbers("text", textKeys, val, &diags); cleaned != nil {
				cleanDoc[key] = cleaned
			}
		case "shape":
			if cleaned := cleanNumbers("shape", shapeKeys, val, &diags); cleaned != nil {
				cleanDoc[key] = cleaned
			}
		case "size":
			if cleaned := cleanNumbers("size", sizeKeys, val, &diags); cleaned != nil {
				cleanDoc[key] = cleaned
			}
		case "materials":
			if cleaned := cleanMaterials("materials", val, &diags); cleaned != nil {
				cleanDoc[key] = cleaned
			}
		case "light", "dark":
			if cleaned := cleanMode(key, val, &diags); cleaned != nil {
				cleanDoc[key] = cleaned
			}
		default:
			diags = append(diags, warnDiag(key, fmt.Sprintf("unknown key %q", key)))
		}
	}

	if v, exists := root["name"]; exists {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			name = strings.TrimSpace(s)
		} else {
			diags = append(diags, errDiag("name", "name must be a non-empty string"))
		}
	}
	if v, exists := root["extends"]; exists {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			extends = strings.TrimSpace(s)
		} else {
			diags = append(diags, errDiag("extends", "extends must be a non-empty string"))
		}
	}
	return name, extends, cleanDoc, diags, nil
}

func cleanFont(v any, diags *[]domain.ThemeDiagnostic) map[string]any {
	obj := asMap(v)
	if obj == nil {
		*diags = append(*diags, errDiag("font", "must be an object"))
		return nil
	}
	clean := map[string]any{}
	for _, key := range sortedMapKeys(obj) {
		val := obj[key]
		switch key {
		case "ui", "mono":
			if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
				clean[key] = strings.TrimSpace(s)
			} else {
				*diags = append(*diags, errDiag("font."+key, "must be a non-empty font family string"))
			}
		case "medium", "semibold":
			if f, ok := toFiniteFloat(val); ok && f == float64(int(f)) && f >= 100 && f <= 900 {
				clean[key] = f
			} else {
				*diags = append(*diags, errDiag("font."+key, "weight must be an integer between 100 and 900"))
			}
		default:
			*diags = append(*diags, warnDiag("font."+key, fmt.Sprintf("unknown key %q", "font."+key)))
		}
	}
	return clean
}

func cleanNumbers(path string, allowed []string, v any, diags *[]domain.ThemeDiagnostic) map[string]any {
	obj := asMap(v)
	if obj == nil {
		*diags = append(*diags, errDiag(path, "must be an object"))
		return nil
	}
	clean := map[string]any{}
	for _, key := range sortedMapKeys(obj) {
		val := obj[key]
		if !slices.Contains(allowed, key) {
			*diags = append(*diags, warnDiag(path+"."+key, fmt.Sprintf("unknown key %q", path+"."+key)))
			continue
		}
		if f, ok := toFiniteFloat(val); ok && f >= 0 && f <= 1000 {
			clean[key] = f
		} else {
			*diags = append(*diags, errDiag(path+"."+key, "must be a number between 0 and 1000"))
		}
	}
	return clean
}

func cleanMode(mode string, v any, diags *[]domain.ThemeDiagnostic) map[string]any {
	obj := asMap(v)
	if obj == nil {
		*diags = append(*diags, errDiag(mode, "must be an object"))
		return nil
	}
	clean := map[string]any{}
	for _, key := range sortedMapKeys(obj) {
		val := obj[key]
		switch key {
		case "colors":
			colorPath := mode + ".colors"
			cmap := asMap(val)
			if cmap == nil {
				*diags = append(*diags, errDiag(colorPath, "must be an object"))
				continue
			}
			valid := map[string]any{}
			for _, name := range sortedMapKeys(cmap) {
				cval := cmap[name]
				if !isColorName(name) {
					*diags = append(*diags, errDiag(colorPath+"."+name, fmt.Sprintf("invalid color name %q", name)))
					continue
				}
				if s, ok := cval.(string); ok {
					if _, ok := parseColorRef(s); ok {
						valid[name] = strings.TrimSpace(s)
						continue
					}
				}
				*diags = append(*diags, errDiag(colorPath+"."+name, "invalid color value"))
			}
			clean[key] = valid
		case "materials":
			if cleaned := cleanMaterials(mode+".materials", val, diags); cleaned != nil {
				clean[key] = cleaned
			}
		default:
			*diags = append(*diags, warnDiag(mode+"."+key, fmt.Sprintf("unknown key %q", mode+"."+key)))
		}
	}
	return clean
}

func cleanMaterials(path string, v any, diags *[]domain.ThemeDiagnostic) map[string]any {
	obj := asMap(v)
	if obj == nil {
		*diags = append(*diags, errDiag(path, "must be an object"))
		return nil
	}
	clean := map[string]any{}
	for _, name := range sortedMapKeys(obj) {
		val := obj[name]
		if !isMaterialKind(name) {
			*diags = append(*diags, warnDiag(path+"."+name, fmt.Sprintf("unknown material %q", name)))
			continue
		}
		mpath := path + "." + name
		if s, ok := val.(string); ok && strings.TrimSpace(s) == noneKeyword {
			clean[name] = noneKeyword
			continue
		}
		matObj := asMap(val)
		if matObj == nil {
			*diags = append(*diags, errDiag(mpath, "material must be an object or \"none\""))
			continue
		}
		clean[name] = cleanSingleMaterial(mpath, matObj, diags)
	}
	return clean
}

func cleanSingleMaterial(mpath string, matObj map[string]any, diags *[]domain.ThemeDiagnostic) map[string]any {
	valid := map[string]any{}
	for _, key := range sortedMapKeys(matObj) {
		mval := matObj[key]
		switch key {
		case "fill":
			if s, ok := mval.(string); ok {
				trimmed := strings.TrimSpace(s)
				if trimmed == noneKeyword {
					valid[key] = noneKeyword
					continue
				}
				if _, ok := parseColorRef(trimmed); ok {
					valid[key] = trimmed
					continue
				}
				if _, ok := parseGradient(trimmed); ok {
					valid[key] = trimmed
					continue
				}
			}
			*diags = append(*diags, errDiag(mpath+".fill", "invalid fill color or gradient"))
		case "border":
			if s, ok := mval.(string); ok {
				trimmed := strings.TrimSpace(s)
				if trimmed == noneKeyword {
					valid[key] = noneKeyword
					continue
				}
				if _, ok := parseColorRef(trimmed); ok {
					valid[key] = trimmed
					continue
				}
			}
			*diags = append(*diags, errDiag(mpath+".border", "invalid border color"))
		case "shadows":
			if s, ok := mval.(string); ok && strings.TrimSpace(s) == noneKeyword {
				valid[key] = []any{}
				continue
			}
			arr, ok := mval.([]any)
			if !ok {
				*diags = append(*diags, errDiag(mpath+".shadows", "must be a list of shadow strings"))
				continue
			}
			kept := make([]any, 0, len(arr))
			for i, item := range arr {
				if s, ok := item.(string); ok {
					if _, ok := parseShadow(s); ok {
						kept = append(kept, s)
						continue
					}
				}
				*diags = append(*diags, errDiag(fmt.Sprintf("%s.shadows[%d]", mpath, i), "invalid shadow syntax"))
			}
			valid[key] = kept
		case "glass":
			if cleaned, ok := cleanGlass(mpath+".glass", mval, diags); ok {
				valid[key] = cleaned
			}
		case "texture":
			if cleaned, ok := cleanTexture(mpath+".texture", mval, diags); ok {
				valid[key] = cleaned
			}
		case "frame":
			if cleaned, ok := cleanFrame(mpath+".frame", mval, diags); ok {
				valid[key] = cleaned
			}
		default:
			*diags = append(*diags, warnDiag(mpath+"."+key, fmt.Sprintf("unknown key %q", mpath+"."+key)))
		}
	}
	return valid
}

func cleanGlass(path string, v any, diags *[]domain.ThemeDiagnostic) (any, bool) {
	if s, ok := v.(string); ok && strings.TrimSpace(s) == noneKeyword {
		return noneKeyword, true
	}
	obj := asMap(v)
	if obj == nil {
		*diags = append(*diags, errDiag(path, "must be an object or \"none\""))
		return nil, false
	}
	clean := map[string]any{}
	for _, key := range sortedMapKeys(obj) {
		val := obj[key]
		switch key {
		case "enabled":
			if b, ok := val.(bool); ok {
				clean[key] = b
			} else {
				*diags = append(*diags, errDiag(path+".enabled", "must be a boolean"))
			}
		case "style":
			if s, ok := val.(string); ok && (s == "regular" || s == "clear") {
				clean[key] = s
			} else {
				*diags = append(*diags, errDiag(path+".style", "must be \"regular\" or \"clear\""))
			}
		case "clarity":
			if f, ok := toFiniteFloat(val); ok && f >= 0 && f <= 1 {
				clean[key] = f
			} else {
				*diags = append(*diags, errDiag(path+".clarity", "must be a number between 0 and 1"))
			}
		case "tint":
			if s, ok := val.(string); ok {
				trimmed := strings.TrimSpace(s)
				if trimmed == "" || trimmed == noneKeyword {
					clean[key] = trimmed
					continue
				}
				if _, ok := parseColorRef(trimmed); ok {
					clean[key] = trimmed
					continue
				}
			}
			*diags = append(*diags, errDiag(path+".tint", "invalid tint color"))
		case "scroll_edge":
			if s, ok := val.(string); ok && (s == "" || s == "soft" || s == "hard") {
				clean[key] = s
			} else {
				*diags = append(*diags, errDiag(path+".scroll_edge", "must be \"\", \"soft\", or \"hard\""))
			}
		default:
			*diags = append(*diags, warnDiag(path+"."+key, fmt.Sprintf("unknown key %q", path+"."+key)))
		}
	}
	return clean, true
}

func cleanTexture(path string, v any, diags *[]domain.ThemeDiagnostic) (any, bool) {
	if s, ok := v.(string); ok {
		trimmed := strings.TrimSpace(s)
		if trimmed == noneKeyword || isImageName(trimmed) {
			return trimmed, true
		}
		*diags = append(*diags, errDiag(path, "invalid texture image name"))
		return nil, false
	}
	obj := asMap(v)
	if obj == nil {
		*diags = append(*diags, errDiag(path, "must be an image filename, object, or \"none\""))
		return nil, false
	}
	clean := map[string]any{}
	for _, key := range sortedMapKeys(obj) {
		val := obj[key]
		switch key {
		case "image":
			if s, ok := val.(string); ok && isImageName(s) {
				clean[key] = strings.TrimSpace(s)
			} else {
				*diags = append(*diags, errDiag(path+".image", "must be a .png/.jpg/.jpeg filename"))
			}
		case "size":
			if f, ok := toFiniteFloat(val); ok && f >= 1 && f <= 1000 {
				clean[key] = f
			} else {
				*diags = append(*diags, errDiag(path+".size", "must be a number between 1 and 1000"))
			}
		case "opacity":
			if f, ok := toFiniteFloat(val); ok && f >= 0 && f <= 1 {
				clean[key] = f
			} else {
				*diags = append(*diags, errDiag(path+".opacity", "must be a number between 0 and 1"))
			}
		case "pixelated":
			if b, ok := val.(bool); ok {
				clean[key] = b
			} else {
				*diags = append(*diags, errDiag(path+".pixelated", "must be a boolean"))
			}
		default:
			*diags = append(*diags, warnDiag(path+"."+key, fmt.Sprintf("unknown key %q", path+"."+key)))
		}
	}
	return clean, true
}

func cleanFrame(path string, v any, diags *[]domain.ThemeDiagnostic) (any, bool) {
	if s, ok := v.(string); ok && strings.TrimSpace(s) == noneKeyword {
		return noneKeyword, true
	}
	obj := asMap(v)
	if obj == nil {
		*diags = append(*diags, errDiag(path, "must be an object or \"none\""))
		return nil, false
	}
	clean := map[string]any{}
	for _, key := range sortedMapKeys(obj) {
		val := obj[key]
		switch key {
		case "image":
			if s, ok := val.(string); ok && isImageName(s) {
				clean[key] = strings.TrimSpace(s)
			} else {
				*diags = append(*diags, errDiag(path+".image", "must be a .png/.jpg/.jpeg filename"))
			}
		case "slice", "width":
			if _, ok := parseEdges(val); ok {
				clean[key] = val
			} else {
				*diags = append(*diags, errDiag(path+"."+key, "must be a number or 1/2/4-element array in 0..1000"))
			}
		case "repeat", "fill", "pixelated":
			if b, ok := val.(bool); ok {
				clean[key] = b
			} else {
				*diags = append(*diags, errDiag(path+"."+key, "must be a boolean"))
			}
		default:
			*diags = append(*diags, warnDiag(path+"."+key, fmt.Sprintf("unknown key %q", path+"."+key)))
		}
	}
	return clean, true
}
