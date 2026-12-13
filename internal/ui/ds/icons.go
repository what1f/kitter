package ds

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/assets"
	"github.com/what1f/kitter/internal/domain"
)

// IconName identifies a built-in monochrome UI icon stored under assets/icons/*.svg.
type IconName string

const (
	IconCheck         IconName = "check"
	IconChevronDown   IconName = "chevron-down"
	IconChevronRight  IconName = "chevron-right"
	IconChevronUp     IconName = "chevron-up"
	IconClock         IconName = "clock-3"
	IconCrown         IconName = "crown"
	IconDownload      IconName = "download"
	IconEllipsis      IconName = "ellipsis"
	IconFile          IconName = "file"
	IconFolder        IconName = "folder"
	IconFolderOpen    IconName = "folder-open"
	IconGitHub        IconName = "github"
	IconHand          IconName = "hand"
	IconHash          IconName = "hash"
	IconHouse         IconName = "house"
	IconLayers        IconName = "layers"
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
	IconX             IconName = "x"
)

// AllIconNames returns every replaceable built-in UI icon identifier.
func AllIconNames() []IconName {
	return []IconName{
		IconCheck, IconChevronDown, IconChevronRight, IconChevronUp,
		IconClock, IconCrown, IconDownload, IconEllipsis, IconFile, IconFolder, IconFolderOpen,
		IconGitHub, IconHand, IconHash, IconHouse, IconLayers, IconListFilter,
		IconPackage, IconPencil, IconPlus, IconPuzzle, IconRotateCW, IconSearch,
		IconSettings, IconSidebar, IconSparkle, IconTrash, IconTriangleAlert, IconX,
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
	SVG          *ui.SVG
	OpticalScale float32
	OffsetY      float32
}

// brandOpticalTable matches original Kitter optical balancing (src/ui/components.rs:241-250),
// keyed strictly by asset SVG filenames so visual balancing stays decoupled from agent IDs.
var brandOpticalTable = map[string]BrandOpticalCorrection{
	"provider-claude.svg":   {Scale: 1.4, OffsetY: 0},
	"provider-codex.svg":    {Scale: 1.25, OffsetY: 0},
	"provider-opencode.svg": {Scale: 1.1, OffsetY: 0},
	"provider-grok.svg":     {Scale: 1.1, OffsetY: 0},
}

var (
	iconCacheMu      sync.RWMutex
	builtinSVGCache  = map[string]*ui.SVG{}
	inlineSVGCache   = map[string]*ui.SVG{}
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
		if svg := parseInlineSVG(icon.DarkSVG); svg != nil {
			return BrandIcon{SVG: svg, OpticalScale: 1.0}
		}
	}
	if strings.TrimSpace(icon.LightSVG) != "" {
		if svg := parseInlineSVG(icon.LightSVG); svg != nil {
			return BrandIcon{SVG: svg, OpticalScale: 1.0}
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

func loadEmbeddedSVG(assetPath string) *ui.SVG {
	iconCacheMu.RLock()
	if svg, ok := builtinSVGCache[assetPath]; ok {
		iconCacheMu.RUnlock()
		return svg
	}
	iconCacheMu.RUnlock()

	data, err := assets.FS.ReadFile(assetPath)
	if err != nil {
		return nil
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

func parseInlineSVG(src string) *ui.SVG {
	sum := sha256.Sum256([]byte(src))
	key := hex.EncodeToString(sum[:])

	iconCacheMu.RLock()
	if svg, ok := inlineSVGCache[key]; ok {
		iconCacheMu.RUnlock()
		return svg
	}
	iconCacheMu.RUnlock()

	svg, err := ui.ParseSVG([]byte(src))
	if err != nil {
		return nil
	}

	iconCacheMu.Lock()
	inlineSVGCache[key] = svg
	iconCacheMu.Unlock()
	return svg
}
