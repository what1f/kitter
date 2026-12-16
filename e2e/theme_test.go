package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/theme"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestThemeBuiltinsValidAndResolved(t *testing.T) {
	dataDir := t.TempDir()

	ids := theme.BuiltinIDs()
	if len(ids) != 3 || ids[0] != theme.Standard || ids[1] != theme.SolidGlass || ids[2] != theme.LiquidGlass {
		t.Fatalf("unexpected builtin ids: %v", ids)
	}

	for _, id := range ids {
		resolved, diags, err := theme.Check(dataDir, id)
		if err != nil {
			t.Fatalf("Check(%q) failed: %v", id, err)
		}
		if len(diags) != 0 {
			t.Errorf("built-in theme %q has unexpected diagnostics: %+v", id, diags)
		}
		if resolved == nil || resolved.ID != id || !resolved.Builtin {
			t.Fatalf("built-in theme %q metadata mismatch: %+v", id, resolved)
		}
		if len(resolved.Light.Materials) != 12 || len(resolved.Dark.Materials) != 12 {
			t.Errorf("built-in theme %q expected 12 materials per mode, got light=%d dark=%d",
				id, len(resolved.Light.Materials), len(resolved.Dark.Materials))
		}
		if resolved.Light.Colors["accent"] == "" || resolved.Dark.Colors["accent"] == "" {
			t.Errorf("built-in theme %q missing resolved accent color", id)
		}
		if resolved.Light.Colors["dialog_base"] == "" || resolved.Dark.Colors["dialog_pane"] == "" {
			t.Errorf("built-in theme %q missing optional fallback dialog colors", id)
		}

		jsonText, err := theme.ShowJSON(dataDir, id)
		if err != nil {
			t.Fatalf("ShowJSON(%q) failed: %v", id, err)
		}
		if !strings.HasSuffix(jsonText, "\n") || !strings.Contains(jsonText, `"name":`) {
			t.Errorf("ShowJSON(%q) unexpected output format", id)
		}
	}

	lg, err := theme.Load(dataDir, theme.LiquidGlass)
	if err != nil {
		t.Fatalf("Load(liquid_glass) failed: %v", err)
	}
	if lg.Extends != theme.SolidGlass {
		t.Errorf("liquid_glass extends = %q, want %q", lg.Extends, theme.SolidGlass)
	}
	for _, kind := range []domain.ThemeMaterialKind{
		domain.MaterialSidebar, domain.MaterialPopover, domain.MaterialDialog, domain.MaterialControl, domain.MaterialState,
	} {
		lightMat := lg.Light.Materials[kind]
		darkMat := lg.Dark.Materials[kind]
		if lightMat.Glass == nil || !lightMat.Glass.Enabled {
			t.Errorf("liquid_glass light.%s expected enabled glass, got %+v", kind, lightMat.Glass)
		}
		if darkMat.Glass == nil || !darkMat.Glass.Enabled {
			t.Errorf("liquid_glass dark.%s expected enabled glass, got %+v", kind, darkMat.Glass)
		}
		if lightMat.Glass != nil && !strings.HasPrefix(lightMat.Glass.Tint, "#") {
			t.Errorf("liquid_glass light.%s tint not resolved to hex: %q", kind, lightMat.Glass.Tint)
		}
		if darkMat.Glass != nil && !strings.HasPrefix(darkMat.Glass.Tint, "#") {
			t.Errorf("liquid_glass dark.%s tint not resolved to hex: %q", kind, darkMat.Glass.Tint)
		}
	}
	if lg.Light.Materials[domain.MaterialSidebar].Glass.ScrollEdge != "soft" {
		t.Errorf("liquid_glass sidebar scroll_edge = %q, want soft", lg.Light.Materials[domain.MaterialSidebar].Glass.ScrollEdge)
	}
}

func TestThemeSingleFileInheritanceAndResolution(t *testing.T) {
	dataDir := t.TempDir()
	themesDir := theme.ThemesDir(dataDir)

	// User theme trying to shadow a built-in id must be ignored.
	writeTestFile(t, filepath.Join(themesDir, "standard.json"), `{"name": "Fake Standard", "light": {"colors": {"accent": "#ff0000"}}}`)

	// Single-file theme extending solid_glass with shorthand #rgb, alias chain, gradient, and shadow.
	writeTestFile(t, filepath.Join(themesDir, "ocean.json"), `{
		"name": "Ocean",
		"extends": "solid_glass",
		"shape": { "radius_xl": 18 },
		"materials": {
			"primary": {
				"fill": "linear-gradient(135deg, brand 0%, accent_deep 100%)",
				"shadows": ["inset 0 1 0 0 #fff", "0 4 12 -2 #00000040"]
			}
		},
		"light": {
			"colors": {
				"brand": "#0af",
				"accent": "brand",
				"focus": "accent",
				"accent_deep": "#004488ff"
			}
		},
		"dark": {
			"colors": {
				"brand": "#5bf",
				"accent": "brand",
				"focus": "accent",
				"accent_deep": "#113366"
			}
		}
	}`)

	// Verify built-in standard was not shadowed.
	std, err := theme.Load(dataDir, theme.Standard)
	if err != nil {
		t.Fatalf("Load(standard) failed: %v", err)
	}
	if std.Name == "Evil Standard" || !std.Builtin {
		t.Fatalf("built-in standard was shadowed: %+v", std)
	}

	ocean, diags, err := theme.Check(dataDir, "ocean")
	if err != nil {
		t.Fatalf("Check(ocean) failed: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("ocean expected 0 diagnostics, got %+v", diags)
	}
	if ocean.Shape.RadiusXL != 18 {
		t.Errorf("ocean radius_xl = %v, want 18", ocean.Shape.RadiusXL)
	}
	if ocean.Light.Colors["focus"] != "#00aaff" {
		t.Errorf("ocean light focus = %q, want #00aaff", ocean.Light.Colors["focus"])
	}
	if ocean.Light.Colors["accent_deep"] != "#004488" {
		t.Errorf("ocean light accent_deep = %q, want #004488 (normalized opaque)", ocean.Light.Colors["accent_deep"])
	}

	prim := ocean.Light.Materials[domain.MaterialPrimary]
	if prim.FillGradient == nil || prim.FillGradient.Angle != 135 || len(prim.FillGradient.Stops) != 2 {
		t.Fatalf("ocean primary gradient mismatch: %+v", prim.FillGradient)
	}
	if prim.FillGradient.Stops[0].Color != "#00aaff" || prim.FillGradient.Stops[1].Color != "#004488" {
		t.Errorf("ocean primary gradient stops = %+v", prim.FillGradient.Stops)
	}
	if len(prim.Shadows) != 2 || !prim.Shadows[0].Inset || prim.Shadows[0].Color != "#ffffff" || prim.Shadows[1].Color != "#00000040" {
		t.Errorf("ocean primary shadows mismatch: %+v", prim.Shadows)
	}
}

func TestThemePackageAssetsNoneClearingAndPrecedence(t *testing.T) {
	dataDir := t.TempDir()
	themesDir := theme.ThemesDir(dataDir)

	// Base package with texture, 9-slice frame, icons (mono + color), and font.
	baseDir := filepath.Join(themesDir, "pixel_base")
	writeTestFile(t, filepath.Join(baseDir, "theme.json"), `{
		"name": "Pixel Base",
		"extends": "liquid_glass",
		"materials": {
			"content": { "texture": { "image": "grain.png", "size": 64, "opacity": 0.5, "pixelated": true } },
			"dialog": { "frame": { "image": "bevel.png", "slice": [4, 8], "width": [4, 6, 8, 10], "repeat": true, "fill": true, "pixelated": true } },
			"pane": { "frame": { "image": "bevel.png", "slice": 6 } }
		}
	}`)
	writeTestFile(t, filepath.Join(baseDir, "images", "grain.png"), "fake-png")
	writeTestFile(t, filepath.Join(baseDir, "images", "bevel.png"), "fake-png")
	writeTestFile(t, filepath.Join(baseDir, "icons", "folder.svg"), "<svg/>")
	writeTestFile(t, filepath.Join(baseDir, "icons", "color", "folder.svg"), "<svg color/>")
	writeTestFile(t, filepath.Join(baseDir, "icons", "search.svg"), "<svg/>")
	writeTestFile(t, filepath.Join(baseDir, "fonts", "Pixel.ttf"), "fake-font")

	// Child package AND a shadowed single file with same id: package must win.
	writeTestFile(t, filepath.Join(themesDir, "pixel_child.json"), `{"name": "Shadowed File"}`)
	childDir := filepath.Join(themesDir, "pixel_child")
	writeTestFile(t, filepath.Join(childDir, "theme.json"), `{
		"name": "Pixel Child",
		"extends": "pixel_base",
		"materials": {
			"content": { "texture": "none" },
			"dialog": { "frame": "none", "glass": "none" },
			"sidebar": "none"
		}
	}`)
	// Override color folder icon back to monochrome in child, add another font.
	writeTestFile(t, filepath.Join(childDir, "icons", "folder.svg"), "<svg child-mono/>")
	writeTestFile(t, filepath.Join(childDir, "fonts", "PixelMono.otf"), "fake-font-2")

	base, baseDiags, err := theme.Check(dataDir, "pixel_base")
	if err != nil {
		t.Fatalf("Check(pixel_base) failed: %v", err)
	}
	if len(baseDiags) != 0 {
		t.Fatalf("pixel_base expected 0 diagnostics, got %+v", baseDiags)
	}
	if base.Light.Materials[domain.MaterialContent].Texture == nil ||
		base.Light.Materials[domain.MaterialContent].Texture.FilePath == "" ||
		base.Light.Materials[domain.MaterialContent].Texture.Size != 64 ||
		!base.Light.Materials[domain.MaterialContent].Texture.Pixelated {
		t.Fatalf("pixel_base content texture mismatch: %+v", base.Light.Materials[domain.MaterialContent].Texture)
	}
	dlgFrame := base.Light.Materials[domain.MaterialDialog].Frame
	if dlgFrame == nil || dlgFrame.Slice != [4]float32{4, 8, 4, 8} || dlgFrame.Width != [4]float32{4, 6, 8, 10} || !dlgFrame.Repeat || !dlgFrame.Fill {
		t.Fatalf("pixel_base dialog frame mismatch: %+v", dlgFrame)
	}
	paneFrame := base.Light.Materials[domain.MaterialPane].Frame
	if paneFrame == nil || paneFrame.Slice != [4]float32{6, 6, 6, 6} || paneFrame.Width != [4]float32{6, 6, 6, 6} {
		t.Fatalf("pixel_base pane frame single-value slice/width mismatch: %+v", paneFrame)
	}
	// Within pixel_base, icons/color/folder.svg wins over icons/folder.svg.
	if !base.Icons["folder"].Color || !strings.Contains(base.Icons["folder"].FilePath, filepath.Join("icons", "color", "folder.svg")) {
		t.Errorf("pixel_base color icon precedence failed: %+v", base.Icons["folder"])
	}

	child, childDiags, err := theme.Check(dataDir, "pixel_child")
	if err != nil {
		t.Fatalf("Check(pixel_child) failed: %v", err)
	}
	if len(childDiags) != 0 {
		t.Fatalf("pixel_child expected 0 diagnostics, got %+v", childDiags)
	}
	if child.Name != "Pixel Child" {
		t.Errorf("package did not win over shadowed .json file: name=%q", child.Name)
	}
	if child.Light.Materials[domain.MaterialContent].Texture != nil {
		t.Errorf("texture \"none\" did not clear inherited texture")
	}
	if child.Light.Materials[domain.MaterialDialog].Frame != nil {
		t.Errorf("frame \"none\" did not clear inherited frame")
	}
	if child.Light.Materials[domain.MaterialDialog].Glass != nil {
		t.Errorf("glass \"none\" did not clear inherited glass")
	}
	if child.Light.Materials[domain.MaterialSidebar].Glass != nil || child.Light.Materials[domain.MaterialSidebar].BorderColor != "" {
		t.Errorf("material \"none\" did not clear inherited sidebar material: %+v", child.Light.Materials[domain.MaterialSidebar])
	}
	// Inherited pane frame and search icon must remain, while folder icon is overridden to child's mono icon.
	if child.Light.Materials[domain.MaterialPane].Frame == nil || child.Light.Materials[domain.MaterialPane].Frame.FilePath == "" {
		t.Errorf("child lost inherited pane frame")
	}
	if child.Icons["search"].FilePath == "" || child.Icons["folder"].Color {
		t.Errorf("child icon inheritance/override failed: search=%+v folder=%+v", child.Icons["search"], child.Icons["folder"])
	}
	if len(child.FontFiles) != 2 {
		t.Errorf("child expected 2 inherited+own font files, got %v", child.FontFiles)
	}
}

func TestThemeDiagnosticsCyclesAndBadTokens(t *testing.T) {
	dataDir := t.TempDir()
	themesDir := theme.ThemesDir(dataDir)

	// Extends cycle: cycle_a -> cycle_b -> cycle_a
	writeTestFile(t, filepath.Join(themesDir, "cycle_a.json"), `{"name": "A", "extends": "cycle_b"}`)
	writeTestFile(t, filepath.Join(themesDir, "cycle_b.json"), `{"name": "B", "extends": "cycle_a"}`)

	_, cycleDiags, err := theme.Check(dataDir, "cycle_a")
	if err != nil {
		t.Fatalf("Check(cycle_a) unexpected fatal err: %v", err)
	}
	if !hasDiag(cycleDiags, "error", "extends", "cycle") {
		t.Errorf("expected extends cycle error diagnostic, got %+v", cycleDiags)
	}

	// Bad tokens package: unknown key, invalid number, color alias cycle, invalid glass, missing image, unknown icon, unused color.
	badDir := filepath.Join(themesDir, "broken_pkg")
	writeTestFile(t, filepath.Join(badDir, "theme.json"), `{
		"name": "Broken",
		"mystery_root": true,
		"shape": { "radius_md": 9999, "bad_shape_key": 4 },
		"materials": {
			"sidebar": {
				"glass": { "style": "frosted", "clarity": 2.5, "scroll_edge": "blurry", "extra_g": 1 }
			},
			"content": { "texture": "missing.png" }
		},
		"light": {
			"colors": {
				"loop_a": "loop_b",
				"loop_b": "loop_a",
				"accent": "#12345",
				"typo_unused": "#112233"
			}
		}
	}`)
	writeTestFile(t, filepath.Join(badDir, "icons", "not-a-real-icon.svg"), "<svg/>")

	// Also add an unparseable JSON file; List should skip it and Check should return ErrInvalidTheme.
	writeTestFile(t, filepath.Join(themesDir, "corrupt.json"), `{not valid json`)

	_, badDiags, err := theme.Check(dataDir, "broken_pkg")
	if err != nil {
		t.Fatalf("Check(broken_pkg) unexpected fatal err: %v", err)
	}
	checks := []struct {
		sev, key, substr string
	}{
		{"warning", "mystery_root", "unknown key"},
		{"error", "shape.radius_md", "between 0 and 1000"},
		{"warning", "shape.bad_shape_key", "unknown key"},
		{"error", "materials.sidebar.glass.style", "regular"},
		{"error", "materials.sidebar.glass.clarity", "between 0 and 1"},
		{"error", "materials.sidebar.glass.scroll_edge", "soft"},
		{"warning", "materials.sidebar.glass.extra_g", "unknown key"},
		{"error", "materials.content.texture", "missing image"},
		{"error", "light.colors.loop_a", "cycle"},
		{"error", "light.colors.accent", "invalid color"},
		{"warning", "light.colors.typo_unused", "unused custom color"},
		{"warning", "icons/not-a-real-icon", "unknown icon"},
	}
	for _, c := range checks {
		if !hasDiag(badDiags, c.sev, c.key, c.substr) {
			t.Errorf("missing diagnostic (%s, %s, %q) in %+v", c.sev, c.key, c.substr, badDiags)
		}
	}

	if _, _, err := theme.Check(dataDir, "corrupt"); !errors.Is(err, domain.ErrInvalidTheme) {
		t.Errorf("Check(corrupt) err = %v, want ErrInvalidTheme", err)
	}
	entries, err := theme.List(dataDir)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	for _, e := range entries {
		if e.ID == "corrupt" {
			t.Errorf("List should skip unparseable theme corrupt.json")
		}
	}
}

func TestThemeManageCreateAddRemoveAndIcons(t *testing.T) {
	dataDir := t.TempDir()

	// 1. CreateFrom liquid_glass
	pkgDir, err := theme.CreateFrom(dataDir, "aurora", "Aurora", theme.LiquidGlass)
	if err != nil {
		t.Fatalf("CreateFrom failed: %v", err)
	}
	for _, sub := range []string{theme.IconsDir, theme.ImagesDir, theme.FontsDir} {
		if info, err := os.Stat(filepath.Join(pkgDir, sub)); err != nil || !info.IsDir() {
			t.Errorf("CreateFrom missing %s dir", sub)
		}
	}

	resolved, diags, err := theme.Check(dataDir, "aurora")
	if err != nil {
		t.Fatalf("Check(aurora) failed: %v", err)
	}
	if len(diags) != 0 {
		t.Fatalf("created aurora theme has unexpected diagnostics: %+v", diags)
	}
	if resolved.Name != "Aurora" || resolved.Extends != theme.LiquidGlass {
		t.Errorf("aurora metadata mismatch: %+v", resolved)
	}

	// Duplicate CreateFrom fails with ErrAlreadyExists
	if _, err := theme.CreateFrom(dataDir, "aurora", "Aurora 2", theme.Standard); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Errorf("duplicate CreateFrom err = %v, want ErrAlreadyExists", err)
	}

	// Add a custom icon into aurora and verify ListIcons
	writeTestFile(t, filepath.Join(pkgDir, "icons", "sparkle.svg"), "<svg/>")
	icons, err := theme.ListIcons(dataDir, "aurora")
	if err != nil {
		t.Fatalf("ListIcons failed: %v", err)
	}
	if len(icons) != len(theme.IconNames()) {
		t.Fatalf("ListIcons count = %d, want %d", len(icons), len(theme.IconNames()))
	}
	foundSparkle := false
	for _, ic := range icons {
		if ic.Name == "sparkle" {
			foundSparkle = true
			if !ic.Replaced || ic.Color || ic.FilePath == "" {
				t.Errorf("sparkle icon entry unexpected: %+v", ic)
			}
		}
	}
	if !foundSparkle {
		t.Errorf("sparkle icon not found in ListIcons")
	}

	// 2. Add external single-file theme with id override and force replace
	extDir := t.TempDir()
	extFile := filepath.Join(extDir, "sunset.json")
	writeTestFile(t, extFile, `{"name": "Sunset", "light": {"colors": {"accent": "#e05a2b"}}}`)

	entry, addDiags, err := theme.Add(dataDir, extFile, "warm", false)
	if err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	if entry.ID != "warm" || entry.Name != "Sunset" || len(addDiags) != 0 {
		t.Errorf("Add result unexpected: entry=%+v diags=%+v", entry, addDiags)
	}
	if _, _, err := theme.Add(dataDir, extFile, "warm", false); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Errorf("duplicate Add without force err = %v, want ErrAlreadyExists", err)
	}
	writeTestFile(t, extFile, `{"name": "Sunset v2", "light": {"colors": {"accent": "#d9480f"}}}`)
	entry2, _, err := theme.Add(dataDir, extFile, "warm", true)
	if err != nil || entry2.Name != "Sunset v2" {
		t.Fatalf("Add with force failed: entry=%+v err=%v", entry2, err)
	}

	// Check external path directly via CheckPath
	extChecked, extDiags, err := theme.Check(dataDir, extFile)
	if err != nil || len(extDiags) != 0 || extChecked.Light.Colors["accent"] != "#d9480f" {
		t.Fatalf("Check(external path) failed: theme=%+v diags=%+v err=%v", extChecked, extDiags, err)
	}

	// Add an external package directory with custom icon + image
	extPkg := filepath.Join(extDir, "nordic")
	writeTestFile(t, filepath.Join(extPkg, "theme.json"), `{
		"name": "Nordic",
		"materials": { "content": { "texture": "frost.png" } }
	}`)
	writeTestFile(t, filepath.Join(extPkg, "images", "frost.png"), "png-bytes")
	writeTestFile(t, filepath.Join(extPkg, "icons", "color", "crown.svg"), "<svg/>")
	pkgEntry, pkgDiags, err := theme.Add(dataDir, extPkg, "", false)
	if err != nil || pkgEntry.ID != "nordic" || len(pkgDiags) != 0 {
		t.Fatalf("Add(external pkg) failed: entry=%+v diags=%+v err=%v", pkgEntry, pkgDiags, err)
	}
	nordic, err := theme.Load(dataDir, "nordic")
	if err != nil || nordic.Light.Materials[domain.MaterialContent].Texture == nil || !nordic.Icons["crown"].Color {
		t.Fatalf("loaded nordic pkg mismatch: theme=%+v err=%v", nordic, err)
	}

	// 3. List ordering: 3 built-ins first, then Aurora, Nordic, Sunset v2
	list, err := theme.List(dataDir)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(list) != 6 || list[0].ID != theme.Standard || list[1].ID != theme.SolidGlass || list[2].ID != theme.LiquidGlass ||
		list[3].ID != "aurora" || list[4].ID != "nordic" || list[5].ID != "warm" {
		t.Fatalf("unexpected List order: %+v", list)
	}

	// 4. Remove rejects built-in, removes both package and shadowed .json file, Resolve falls back to standard
	writeTestFile(t, filepath.Join(theme.ThemesDir(dataDir), "aurora.json"), `{"name": "Shadowed Aurora"}`)
	if err := theme.Remove(dataDir, theme.Standard); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Errorf("Remove(standard) err = %v, want ErrInvalidArgument", err)
	}
	if err := theme.Remove(dataDir, "aurora"); err != nil {
		t.Fatalf("Remove(aurora) failed: %v", err)
	}
	if _, err := theme.Load(dataDir, "aurora"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Load(aurora) after Remove err = %v, want ErrNotFound", err)
	}
	fallback := theme.Resolve(dataDir, "aurora")
	if fallback.ID != theme.Standard {
		t.Errorf("Resolve missing theme returned %q, want %q", fallback.ID, theme.Standard)
	}
}

func hasDiag(diags []domain.ThemeDiagnostic, severity, key, substr string) bool {
	for _, d := range diags {
		if d.Severity == severity && d.Key == key && strings.Contains(strings.ToLower(d.Message), strings.ToLower(substr)) {
			return true
		}
	}
	return false
}
