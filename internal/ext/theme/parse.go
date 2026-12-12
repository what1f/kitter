package theme

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

const noneKeyword = "none"

type colorRef struct {
	isHex bool
	hex   uint32 // 0xRRGGBBAA
	name  string
}

func isColorName(name string) bool {
	if name == "" || name == noneKeyword {
		return false
	}
	first := name[0]
	if first < 'a' || first > 'z' {
		return false
	}
	for i := 1; i < len(name); i++ {
		c := name[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return true
}

// parseHex parses #rgb, #rrggbb, or #rrggbbaa into 0xRRGGBBAA.
func parseHex(text string) (uint32, bool) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "#") {
		return 0, false
	}
	hex := trimmed[1:]
	for i := 0; i < len(hex); i++ {
		c := hex[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return 0, false
		}
	}
	switch len(hex) {
	case 3:
		v, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return 0, false
		}
		r := ((v >> 8) & 0xf) * 0x11
		g := ((v >> 4) & 0xf) * 0x11
		b := (v & 0xf) * 0x11
		return uint32((r << 24) | (g << 16) | (b << 8) | 0xff), true
	case 6:
		v, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return 0, false
		}
		return uint32((v << 8) | 0xff), true
	case 8:
		v, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return 0, false
		}
		return uint32(v), true
	default:
		return 0, false
	}
}

func formatHex(color uint32) string {
	if color&0xff == 0xff {
		return fmt.Sprintf("#%06x", color>>8)
	}
	return fmt.Sprintf("#%08x", color)
}

func parseColorRef(text string) (colorRef, bool) {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "#") {
		v, ok := parseHex(trimmed)
		if !ok {
			return colorRef{}, false
		}
		return colorRef{isHex: true, hex: v}, true
	}
	if isColorName(trimmed) {
		return colorRef{name: trimmed}, true
	}
	return colorRef{}, false
}

type parsedGradientStop struct {
	color colorRef
	at    float32
}

type parsedGradient struct {
	angle float32
	stops []parsedGradientStop
}

func parseGradient(text string) (parsedGradient, bool) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "linear-gradient(") || !strings.HasSuffix(trimmed, ")") {
		return parsedGradient{}, false
	}
	inner := trimmed[len("linear-gradient(") : len(trimmed)-1]
	rawParts := strings.Split(inner, ",")
	parts := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		parts = append(parts, strings.TrimSpace(p))
	}
	angle := float64(180)
	if len(parts) > 0 && strings.HasSuffix(parts[0], "deg") {
		degStr := strings.TrimSpace(strings.TrimSuffix(parts[0], "deg"))
		a, err := strconv.ParseFloat(degStr, 64)
		if err != nil || math.IsNaN(a) || math.IsInf(a, 0) {
			return parsedGradient{}, false
		}
		angle = math.Mod(a, 360)
		if angle < 0 {
			angle += 360
		}
		parts = parts[1:]
	}
	if len(parts) < 2 {
		return parsedGradient{}, false
	}
	stops := make([]parsedGradientStop, 0, len(parts))
	for i, part := range parts {
		fields := strings.Fields(part)
		if len(fields) < 1 || len(fields) > 2 {
			return parsedGradient{}, false
		}
		ref, ok := parseColorRef(fields[0])
		if !ok {
			return parsedGradient{}, false
		}
		at := float32(i) / float32(len(parts)-1)
		if len(fields) == 2 {
			if !strings.HasSuffix(fields[1], "%") {
				return parsedGradient{}, false
			}
			pctStr := strings.TrimSuffix(fields[1], "%")
			pct, err := strconv.ParseFloat(pctStr, 64)
			if err != nil || math.IsNaN(pct) || math.IsInf(pct, 0) || pct < 0 || pct > 100 {
				return parsedGradient{}, false
			}
			at = float32(pct / 100.0)
		}
		stops = append(stops, parsedGradientStop{color: ref, at: at})
	}
	return parsedGradient{angle: float32(angle), stops: stops}, true
}

type parsedShadow struct {
	inset  bool
	x      float32
	y      float32
	blur   float32
	spread float32
	color  colorRef
}

func parseShadow(text string) (parsedShadow, bool) {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return parsedShadow{}, false
	}
	inset := false
	if fields[0] == "inset" {
		inset = true
		fields = fields[1:]
	}
	if len(fields) < 3 || len(fields) > 5 {
		return parsedShadow{}, false
	}
	col, ok := parseColorRef(fields[len(fields)-1])
	if !ok {
		return parsedShadow{}, false
	}
	numFields := fields[:len(fields)-1]
	var nums [4]float32
	for i, f := range numFields {
		s := strings.TrimSuffix(f, "px")
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return parsedShadow{}, false
		}
		nums[i] = float32(v)
	}
	if nums[2] < 0 {
		return parsedShadow{}, false
	}
	return parsedShadow{
		inset:  inset,
		x:      nums[0],
		y:      nums[1],
		blur:   nums[2],
		spread: nums[3],
		color:  col,
	}, true
}

func parseEdges(v any) ([4]float32, bool) {
	readNum := func(x any) (float32, bool) {
		f, ok := toFiniteFloat(x)
		if !ok || f < 0 || f > 1000 {
			return 0, false
		}
		return float32(f), true
	}
	if n, ok := readNum(v); ok {
		return [4]float32{n, n, n, n}, true
	}
	arr, ok := v.([]any)
	if !ok {
		return [4]float32{}, false
	}
	vals := make([]float32, 0, len(arr))
	for _, item := range arr {
		n, ok := readNum(item)
		if !ok {
			return [4]float32{}, false
		}
		vals = append(vals, n)
	}
	switch len(vals) {
	case 1:
		return [4]float32{vals[0], vals[0], vals[0], vals[0]}, true
	case 2:
		return [4]float32{vals[0], vals[1], vals[0], vals[1]}, true
	case 4:
		return [4]float32{vals[0], vals[1], vals[2], vals[3]}, true
	default:
		return [4]float32{}, false
	}
}

func firstFloat(m map[string]any, keys ...string) (float32, bool) {
	for _, k := range keys {
		if f, ok := toFiniteFloat(m[k]); ok {
			return float32(f), true
		}
	}
	return 0, false
}

func toFiniteFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
