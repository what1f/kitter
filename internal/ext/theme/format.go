package theme

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

func formatThemeJSON(name, extends string, mergedDoc map[string]any) string {
	root := make(map[string]any, len(mergedDoc)+2)
	root["name"] = name
	if extends != "" {
		root["extends"] = extends
	}
	for k, v := range mergedDoc {
		root[k] = v
	}
	var sb strings.Builder
	writeOrderedJSON(&sb, "", root, 0)
	sb.WriteByte('\n')
	return sb.String()
}

func canonicalKeyOrder(parent string) []string {
	switch parent {
	case "":
		return rootKeys
	case "font":
		return fontKeys
	case "text":
		return textKeys
	case "shape":
		return shapeKeys
	case "size":
		return sizeKeys
	case "materials":
		out := make([]string, 0, 12)
		for _, k := range domain.AllMaterialKinds() {
			out = append(out, string(k))
		}
		return out
	case "light", "dark":
		return modeKeys
	case "colors":
		out := make([]string, 0, len(colorKeys)+len(optionalColorKeys))
		out = append(out, colorKeys...)
		for _, opt := range optionalColorKeys {
			out = append(out, opt.key)
		}
		return out
	case "glass":
		return glassKeys
	case "texture":
		return textureKeys
	case "frame":
		return frameKeys
	default:
		if isMaterialKind(parent) {
			return materialKeys
		}
		return nil
	}
}

func writeOrderedJSON(sb *strings.Builder, parent string, val any, depth int) {
	indent := strings.Repeat("  ", depth)
	childIndent := strings.Repeat("  ", depth+1)
	switch v := val.(type) {
	case map[string]any:
		if len(v) == 0 {
			sb.WriteString("{}")
			return
		}
		order := canonicalKeyOrder(parent)
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			pi := slices.Index(order, keys[i])
			pj := slices.Index(order, keys[j])
			if pi < 0 {
				pi = len(order) + 1
			}
			if pj < 0 {
				pj = len(order) + 1
			}
			if pi != pj {
				return pi < pj
			}
			return keys[i] < keys[j]
		})
		sb.WriteString("{\n")
		for i, k := range keys {
			kb, _ := json.Marshal(k)
			sb.WriteString(childIndent)
			sb.Write(kb)
			sb.WriteString(": ")
			writeOrderedJSON(sb, k, v[k], depth+1)
			if i+1 < len(keys) {
				sb.WriteByte(',')
			}
			sb.WriteByte('\n')
		}
		sb.WriteString(indent)
		sb.WriteByte('}')
	case []any:
		if len(v) == 0 {
			sb.WriteString("[]")
			return
		}
		sb.WriteString("[\n")
		for i, item := range v {
			sb.WriteString(childIndent)
			writeOrderedJSON(sb, "", item, depth+1)
			if i+1 < len(v) {
				sb.WriteByte(',')
			}
			sb.WriteByte('\n')
		}
		sb.WriteString(indent)
		sb.WriteByte(']')
	default:
		b, _ := json.Marshal(v)
		sb.Write(b)
	}
}
