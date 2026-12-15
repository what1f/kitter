package ds

import (
	"os"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/assets"
	"github.com/what1f/kitter/internal/domain"
)

type bitmapCacheKey struct {
	path      string
	modUnix   int64
	size      int64
	pixelated bool
}

type svgFileCacheKey struct {
	path    string
	modUnix int64
	size    int64
}

var (
	bundledFontOnce sync.Once

	assetCacheMu    sync.RWMutex
	bitmapCache     = map[bitmapCacheKey]*ui.Bitmap{}
	svgFileCache    = map[svgFileCacheKey]*ui.SVG{}
	registeredFonts = map[string]bool{}
)

// EnsureBundledFonts registers embedded monospace fonts with MyGO once.
func EnsureBundledFonts() {
	bundledFontOnce.Do(func() {
		for _, name := range []string{
			"fonts/JetBrainsMono-Regular.ttf",
			"fonts/JetBrainsMono-Bold.ttf",
		} {
			if data, err := assets.FS.ReadFile(name); err == nil {
				_ = ui.RegisterFont(data, "JetBrains Mono")
			}
		}
	})
}

func loadCachedBitmap(path string, pixelated bool) *ui.Bitmap {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	key := bitmapCacheKey{
		path:      path,
		modUnix:   info.ModTime().UnixNano(),
		size:      info.Size(),
		pixelated: pixelated,
	}
	assetCacheMu.RLock()
	if bmp, ok := bitmapCache[key]; ok {
		assetCacheMu.RUnlock()
		return bmp
	}
	assetCacheMu.RUnlock()

	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	bmp, err := ui.DecodeBitmap(data)
	if err != nil {
		return nil
	}
	if pixelated {
		bmp.Pixelated()
	}

	assetCacheMu.Lock()
	bitmapCache[key] = bmp
	assetCacheMu.Unlock()
	return bmp
}

func loadCachedSVGFile(path string) *ui.SVG {
	info, err := os.Stat(path)
	if err != nil {
		return nil
	}
	key := svgFileCacheKey{
		path:    path,
		modUnix: info.ModTime().UnixNano(),
		size:    info.Size(),
	}
	assetCacheMu.RLock()
	if svg, ok := svgFileCache[key]; ok {
		assetCacheMu.RUnlock()
		return svg
	}
	assetCacheMu.RUnlock()

	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	svg, err := ui.ParseSVG(data)
	if err != nil {
		return nil
	}

	assetCacheMu.Lock()
	svgFileCache[key] = svg
	assetCacheMu.Unlock()
	return svg
}

func registerThemeFonts(paths []string) {
	for _, p := range paths {
		if p == "" {
			continue
		}
		assetCacheMu.RLock()
		done := registeredFonts[p]
		assetCacheMu.RUnlock()
		if done {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if err := ui.RegisterFont(data, ""); err == nil {
			assetCacheMu.Lock()
			registeredFonts[p] = true
			assetCacheMu.Unlock()
		}
	}
}

// DefaultTheme builds a pure data fallback domain.ResolvedTheme with standard tokens.
func DefaultTheme() *domain.ResolvedTheme {
	return &domain.ResolvedTheme{
		ID:      "standard",
		Name:    "Standard",
		Builtin: true,
		Font:    domain.ThemeFontTokens{UI: "", Mono: "JetBrains Mono"},
		Text:    domain.ThemeTextTokens{XS: 11, SM: 12, Base: 13, MD: 14, LG: 16, XL: 18, Title: 20},
		Shape:   domain.ThemeShapeTokens{RadiusXS: 2, RadiusSM: 6, RadiusMD: 8, RadiusLG: 10, RadiusXL: 12, Border: 1},
		Size:    domain.ThemeSizeTokens{ControlSM: 28, ControlMD: 32, ControlLG: 36, RowHeight: 32, SidebarW: 180, Spacing: 4},
		Light: domain.ThemeModePalette{
			Colors: defaultLightHex(),
			Materials: map[domain.ThemeMaterialKind]domain.MaterialSpec{
				domain.MaterialPopover: {
					Shadows: []domain.ShadowSpec{
						{X: 0, Y: 10, Blur: 15, Spread: -3, Color: "#0000001a"},
						{X: 0, Y: 4, Blur: 6, Spread: -4, Color: "#0000001a"},
					},
				},
				domain.MaterialDialog: {
					Shadows: []domain.ShadowSpec{
						{X: 0, Y: 25, Blur: 50, Spread: -12, Color: "#00000040"},
					},
				},
			},
		},
		Dark: domain.ThemeModePalette{
			Colors: defaultDarkHex(),
			Materials: map[domain.ThemeMaterialKind]domain.MaterialSpec{
				domain.MaterialPopover: {
					Shadows: []domain.ShadowSpec{
						{X: 0, Y: 10, Blur: 15, Spread: -3, Color: "#00000028"},
						{X: 0, Y: 4, Blur: 6, Spread: -4, Color: "#00000024"},
					},
				},
				domain.MaterialDialog: {
					Shadows: []domain.ShadowSpec{
						{X: 0, Y: 25, Blur: 50, Spread: -12, Color: "#00000059"},
					},
				},
			},
		},
	}
}

func defaultLightHex() map[string]string {
	return map[string]string{
		"window": "#f5f5f5", "window_border": "#64646459",
		"base": "#ffffff", "sidebar": "#ffffffb3", "pane": "#ffffff",
		"surface": "#ffffff", "elevated": "#ffffff", "avatar": "#f2f2f2",
		"raised": "#0d0d0d0d", "hover": "#0d0d0d0a", "selected": "#0d0d0d14",
		"border": "#0d0d0d14", "border_strong": "#0d0d0d21",
		"text": "#0d0d0d", "sidebar_text": "#0d0d0dd9",
		"secondary": "#0d0d0db0", "muted": "#0d0d0d7d",
		"accent": "#0169cc", "focus": "#0169cc",
		"primary": "#0d0d0d", "on_primary": "#ffffff",
		"success": "#1a7f37", "warning": "#c98700",
		"danger": "#e02e2a", "on_danger": "#ffffff", "danger_soft": "#e02e2a17",
		"overlay": "#00000024", "shadow": "#0000001a", "shadow_deep": "#00000040",
	}
}

func defaultDarkHex() map[string]string {
	return map[string]string{
		"window": "#141414", "window_border": "#b0b0b04d",
		"base": "#181818", "sidebar": "#161616", "pane": "#1c1c1c",
		"surface": "#1c1c1c", "elevated": "#262626", "avatar": "#2a2a2a",
		"raised": "#ffffff0f", "hover": "#ffffff0d", "selected": "#ffffff1a",
		"border": "#ffffff14", "border_strong": "#ffffff24",
		"text": "#dfdfdf", "sidebar_text": "#ffffffd9",
		"secondary": "#ffffffb5", "muted": "#ffffff80",
		"accent": "#339cff", "focus": "#339cff",
		"primary": "#ececec", "on_primary": "#0d0d0d",
		"success": "#3fb950", "warning": "#e3b341",
		"danger": "#ff6762", "on_danger": "#ffffff", "danger_soft": "#ff67621f",
		"overlay": "#00000066", "shadow": "#0000001a", "shadow_deep": "#00000040",
	}
}
