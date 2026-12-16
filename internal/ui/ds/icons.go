package ds

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/assets"
	"github.com/what1f/kitter/internal/domain"
)

// IconName identifies a built-in monochrome UI icon stored under assets/icons/*.svg.
type IconName string

const (
	IconArchive       IconName = "archive"
	IconCheck         IconName = "check"
	IconChevronDown   IconName = "chevron-down"
	IconChevronRight  IconName = "chevron-right"
	IconChevronUp     IconName = "chevron-up"
	IconClock         IconName = "clock-3"
	IconCloud         IconName = "cloud"
	IconCopy          IconName = "copy"
	IconCrown         IconName = "crown"
	IconDownload      IconName = "download"
	IconEllipsis      IconName = "ellipsis"
	IconExternalLink  IconName = "external-link"
	IconFile          IconName = "file"
	IconFolder        IconName = "folder"
	IconFolderOpen    IconName = "folder-open"
	IconGitBranch     IconName = "git-branch"
	IconGitHub        IconName = "github"
	IconGlobe         IconName = "globe"
	IconHand          IconName = "hand"
	IconHash          IconName = "hash"
	IconHistory       IconName = "history"
	IconHouse         IconName = "house"
	IconLayers        IconName = "layers"
	IconLink          IconName = "link"
	IconListFilter    IconName = "list-filter"
	IconPackage       IconName = "package"
	IconPencil        IconName = "pencil"
	IconPlus          IconName = "plus"
	IconPuzzle        IconName = "puzzle"
	IconRotateCW      IconName = "rotate-cw"
	IconSearch        IconName = "search"
	IconSettings      IconName = "settings"
	IconSidebar       IconName = "sidebar"
	IconSparkle       IconName = "sparkle"
	IconTrash         IconName = "trash"
	IconTriangleAlert IconName = "triangle-alert"
	IconAlertTriangle IconName = IconTriangleAlert
	IconX             IconName = "x"
)

// AllIconNames returns every replaceable built-in UI icon identifier.
func AllIconNames() []IconName {
	return []IconName{
		IconArchive, IconCheck, IconChevronDown, IconChevronRight, IconChevronUp,
		IconClock, IconCloud, IconCopy, IconCrown, IconDownload, IconEllipsis,
		IconExternalLink, IconFile, IconFolder, IconFolderOpen, IconGitBranch,
		IconGitHub, IconGlobe, IconHand, IconHash, IconHistory, IconHouse,
		IconLayers, IconLink, IconListFilter, IconPackage, IconPencil, IconPlus,
		IconPuzzle, IconRotateCW, IconSearch, IconSettings, IconSidebar,
		IconSparkle, IconTrash, IconTriangleAlert, IconX,
	}
}

// BrandOpticalCorrection normalizes visual weight across third-party brand SVGs
// so grouped marks appear optically equal in size while keeping official colors.
type BrandOpticalCorrection struct {
	Scale   float32
	OffsetY float32
}

// BrandIcon is a resolved full-color third-party brand mark ready for ui.Image.
type BrandIcon struct {
	SVG             *ui.SVG
	Bitmap          *ui.Bitmap
	ClipRadiusRatio float32
	OpticalScale    float32
	OffsetY         float32
}

// brandOpticalTable matches original Kitter optical balancing (src/ui/components.rs:241-250),
// keyed strictly by asset SVG filenames so visual balancing stays decoupled from agent IDs.
var brandOpticalTable = map[string]BrandOpticalCorrection{
	"provider-claude.svg":   {Scale: 1.4, OffsetY: 0},
	"provider-codex.svg":    {Scale: 1.25, OffsetY: 0},
	"provider-opencode.svg": {Scale: 1.1, OffsetY: 0},
	"provider-grok.svg":     {Scale: 1.1, OffsetY: 0},
}

type inlineBrandCacheEntry struct {
	svg             *ui.SVG
	bitmap          *ui.Bitmap
	clipRadiusRatio float32
}

var (
	iconCacheMu      sync.RWMutex
	builtinSVGCache  = map[string]*ui.SVG{}
	inlineBrandCache = map[string]inlineBrandCacheEntry{}

	svgDataImageRe = regexp.MustCompile(`(?is)<image\b[^>]*\b(?:xlink:)?href\s*=\s*["']data:image/[^;,"']+;base64,([^"']+)["']`)
	svgViewBoxRe   = regexp.MustCompile(`(?is)\bviewBox\s*=\s*["']\s*[-+]?[0-9.]+\s+[-+]?[0-9.]+\s+([0-9.]+)\s+([0-9.]+)\s*["']`)
	svgClipRectRx  = regexp.MustCompile(`(?is)<clipPath\b[^>]*>.*?<rect\b[^>]*\brx\s*=\s*["']([0-9.]+)["']`)
)

// ResolveIcon returns the parsed SVG for a UI icon name and reports whether it should
// be rendered in full color (true only when a theme pack placed it under icons/color/).
// Standard UI icons return isColor=false so kit renders them monochrome via ui.Icon.
func ResolveIcon(skin *ResolvedSkin, name IconName) (svg *ui.SVG, isColor bool) {
	if skin != nil && skin.Icons != nil {
		if ov, ok := skin.Icons[name]; ok && ov.SVG != nil {
			return ov.SVG, ov.Color
		}
	}
	return loadEmbeddedSVG("icons/" + string(name) + ".svg"), false
}

// ResolveBrandIcon loads an official third-party brand SVG (preserving original colors)
// along with its optical scaling factor. Callers MUST paint BrandIcon.SVG via ui.Image,
// never ui.Icon, so brand colors are never washed to monochrome.
func ResolveBrandIcon(icon domain.AgentIcon, dark bool) BrandIcon {
	if dark && strings.TrimSpace(icon.DarkSVG) != "" {
		if entry := parseInlineBrand(icon.DarkSVG); entry.bitmap != nil || entry.svg != nil {
			return BrandIcon{
				SVG:             entry.svg,
				Bitmap:          entry.bitmap,
				ClipRadiusRatio: entry.clipRadiusRatio,
				OpticalScale:    1.0,
			}
		}
	}
	if strings.TrimSpace(icon.LightSVG) != "" {
		if entry := parseInlineBrand(icon.LightSVG); entry.bitmap != nil || entry.svg != nil {
			return BrandIcon{
				SVG:             entry.svg,
				Bitmap:          entry.bitmap,
				ClipRadiusRatio: entry.clipRadiusRatio,
				OpticalScale:    1.0,
			}
		}
	}
	if strings.TrimSpace(icon.BuiltinName) == "" {
		return BrandIcon{OpticalScale: 1.0}
	}

	baseFile := normalizeBrandAssetFilename(icon.BuiltinName)
	var svg *ui.SVG
	if dark {
		darkFile := strings.TrimSuffix(baseFile, ".svg") + ".dark.svg"
		svg = loadEmbeddedSVG("icons/" + darkFile)
	}
	if svg == nil {
		svg = loadEmbeddedSVG("icons/" + baseFile)
	}

	corr, ok := brandOpticalTable[baseFile]
	if !ok || corr.Scale <= 0 {
		corr = BrandOpticalCorrection{Scale: 1.0}
	}
	return BrandIcon{
		SVG:          svg,
		OpticalScale: corr.Scale,
		OffsetY:      corr.OffsetY,
	}
}

func normalizeBrandAssetFilename(raw string) string {
	name := strings.TrimSpace(raw)
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimSuffix(name, ".dark.svg")
	name = strings.TrimSuffix(name, ".svg")
	if !strings.HasPrefix(name, "provider-") {
		name = "provider-" + name
	}
	return name + ".svg"
}

// inlineLucideSVGs provides crisp Lucide 24x24 monochrome SVG fallbacks for built-in
// icons that are not shipped as standalone files under assets/icons/.
var inlineLucideSVGs = map[string]string{
	"icons/archive.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="20" height="5" x="2" y="3" rx="1"/><path d="M4 8v11a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8"/><path d="M10 12h4"/></svg>`,
	"icons/cloud.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M17.5 19H9a7 7 0 1 1 6.71-9h1.79a4.5 4.5 0 1 1 0 9Z"/></svg>`,
	"icons/copy.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/></svg>`,
	"icons/external-link.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/></svg>`,
	"icons/git-branch.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="6" x2="6" y1="3" y2="15"/><circle cx="18" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="M18 9a9 9 0 0 1-9 9"/></svg>`,
	"icons/globe.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"/><path d="M2 12h20"/></svg>`,
	"icons/history.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/><path d="M12 7v5l4 2"/></svg>`,
	"icons/link.svg": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/></svg>`,
}

func loadEmbeddedSVG(assetPath string) *ui.SVG {
	iconCacheMu.RLock()
	if svg, ok := builtinSVGCache[assetPath]; ok {
		iconCacheMu.RUnlock()
		return svg
	}
	iconCacheMu.RUnlock()

	data, err := assets.FS.ReadFile(assetPath)
	if err != nil {
		if inline, ok := inlineLucideSVGs[assetPath]; ok {
			data = []byte(inline)
		} else {
			return nil
		}
	}
	svg, err := ui.ParseSVG(data)
	if err != nil {
		return nil
	}

	iconCacheMu.Lock()
	builtinSVGCache[assetPath] = svg
	iconCacheMu.Unlock()
	return svg
}

func parseInlineBrand(src string) inlineBrandCacheEntry {
	sum := sha256.Sum256([]byte(src))
	key := hex.EncodeToString(sum[:])

	iconCacheMu.RLock()
	if entry, ok := inlineBrandCache[key]; ok {
		iconCacheMu.RUnlock()
		return entry
	}
	iconCacheMu.RUnlock()

	var entry inlineBrandCacheEntry
	svg, err := ui.ParseSVG([]byte(src))
	if err == nil && svg != nil && !slices.Contains(svg.Unsupported(), "<image>") {
		entry.svg = svg
	} else if bmp, ratio := decodeEmbeddedSVGImage(src); bmp != nil {
		entry.bitmap = bmp
		entry.clipRadiusRatio = ratio
	} else if err == nil && svg != nil {
		entry.svg = svg
	}

	iconCacheMu.Lock()
	inlineBrandCache[key] = entry
	iconCacheMu.Unlock()
	return entry
}

// decodeEmbeddedSVGImage decodes custom agent SVGs that wrap a data-URI raster
// <image href="data:image/png;base64,..."/> (which MyGO's SVG renderer does not paint).
func decodeEmbeddedSVGImage(src string) (*ui.Bitmap, float32) {
	m := svgDataImageRe.FindStringSubmatch(src)
	if len(m) < 2 {
		return nil, 0
	}
	b64 := strings.Join(strings.Fields(m[1]), "")
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(b64)
		if err != nil {
			return nil, 0
		}
	}
	bmp, err := ui.DecodeBitmap(raw)
	if err != nil || bmp == nil {
		return nil, 0
	}

	var ratio float32
	if vm := svgViewBoxRe.FindStringSubmatch(src); len(vm) == 3 {
		if rm := svgClipRectRx.FindStringSubmatch(src); len(rm) == 2 {
			vw, errW := strconv.ParseFloat(vm[1], 64)
			vh, errH := strconv.ParseFloat(vm[2], 64)
			rx, errR := strconv.ParseFloat(rm[1], 64)
			if errW == nil && errH == nil && errR == nil && vw > 0 && vh > 0 && rx > 0 {
				side := min(vw, vh)
				r := float32(rx / side)
				if r > 0.5 {
					r = 0.5
				}
				ratio = r
			}
		}
	}
	return bmp, ratio
}
