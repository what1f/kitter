package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

const modulePrefix = "github.com/what1f/kitter/"

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

// TestLayerImportBoundaries enforces the strict 6-layer dependency graph documented in docs/ARCHITECTURE.md.
func TestLayerImportBoundaries(t *testing.T) {
	root := repoRoot(t)
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedImports | packages.NeedFiles,
		Dir:  root,
	}
	pkgs, err := packages.Load(cfg, "./cmd/...", "./internal/...")
	if err != nil {
		t.Fatalf("load packages: %v", err)
	}

	for _, pkg := range pkgs {
		rel := strings.TrimPrefix(pkg.PkgPath, modulePrefix)
		if rel == "internal/archtest" {
			continue
		}
		for imp := range pkg.Imports {
			checkImportAllowed(t, rel, imp)
		}
	}
}

func checkImportAllowed(t *testing.T, fromRel, imp string) {
	t.Helper()
	impRel := strings.TrimPrefix(imp, modulePrefix)
	isLocal := strings.HasPrefix(imp, modulePrefix)
	isMyGo := imp == "github.com/egoist/mygo" || strings.HasPrefix(imp, "github.com/egoist/mygo/")

	switch {
	case fromRel == "internal/domain":
		if isLocal || isMyGo {
			t.Errorf("L1 violation: %s must not import %s", fromRel, imp)
		}

	case fromRel == "internal/platform":
		if isMyGo || (isLocal && impRel != "internal/domain") {
			t.Errorf("L2 violation: %s may only import internal/domain, got %s", fromRel, imp)
		}

	case fromRel == "internal/ext" || strings.HasPrefix(fromRel, "internal/ext/"):
		if isMyGo {
			t.Errorf("L3 violation: %s must not import mygo (%s)", fromRel, imp)
		}
		if isLocal && (strings.HasPrefix(impRel, "internal/core") || strings.HasPrefix(impRel, "internal/app") || strings.HasPrefix(impRel, "internal/ui")) {
			t.Errorf("L3 violation: %s must not import higher layer %s", fromRel, imp)
		}

	case fromRel == "internal/core" || strings.HasPrefix(fromRel, "internal/core/"):
		if isMyGo {
			t.Errorf("L4 violation: %s must not import mygo (%s)", fromRel, imp)
		}
		if isLocal && (strings.HasPrefix(impRel, "internal/app") || strings.HasPrefix(impRel, "internal/ui")) {
			t.Errorf("L4 violation: %s must not import UI/app layer %s", fromRel, imp)
		}

	case fromRel == "cmd/kitter":
		if isMyGo || (isLocal && (strings.HasPrefix(impRel, "internal/app") || strings.HasPrefix(impRel, "internal/ui"))) {
			t.Errorf("CLI isolation violation: cmd/kitter must stay free of mygo/app/ui, got %s", imp)
		}

	case fromRel == "internal/app" || strings.HasPrefix(fromRel, "internal/app/"):
		if isLocal && strings.HasPrefix(impRel, "internal/ui") {
			t.Errorf("L5 violation: %s must not import internal/ui (%s)", fromRel, imp)
		}

	case fromRel == "internal/ui/ds":
		if isLocal && (strings.HasPrefix(impRel, "internal/core") || strings.HasPrefix(impRel, "internal/app") ||
			strings.HasPrefix(impRel, "internal/ui/kit") || strings.HasPrefix(impRel, "internal/ui/shell") || strings.HasPrefix(impRel, "internal/ui/features")) {
			t.Errorf("DS violation: internal/ui/ds must not import %s", imp)
		}

	case fromRel == "internal/ui/kit":
		if isLocal && (strings.HasPrefix(impRel, "internal/core") || strings.HasPrefix(impRel, "internal/app") ||
			strings.HasPrefix(impRel, "internal/ui/shell") || strings.HasPrefix(impRel, "internal/ui/features")) {
			t.Errorf("Kit violation: internal/ui/kit must stay a pure presentational library, got %s", imp)
		}

	case strings.HasPrefix(fromRel, "internal/ui/features/"):
		if isLocal && strings.HasPrefix(impRel, "internal/core") {
			t.Errorf("Feature violation: %s must access business logic via internal/app, not %s", fromRel, imp)
		}
		if isLocal && strings.HasPrefix(impRel, "internal/ui/features/") {
			fromFeat := featureName(fromRel)
			toFeat := featureName(impRel)
			if fromFeat != toFeat {
				t.Errorf("Feature isolation violation: %s must not import sibling feature %s", fromRel, imp)
			}
		}
	}
}

func featureName(rel string) string {
	rest := strings.TrimPrefix(rel, "internal/ui/features/")
	name, _, _ := strings.Cut(rest, "/")
	return name
}

// TestDesignSystemEnforcement ensures features and shell never bypass internal/ui/kit
// with raw colors, visual styles, or direct MyGO visual widget constructors.
func TestDesignSystemEnforcement(t *testing.T) {
	root := repoRoot(t)
	bannedStyleCalls := map[string]bool{
		"Hex": true, "ParseHex": true, "RGB": true, "RGBA": true, "Oklch": true, "P3": true, "LightDark": true,
		"Background": true, "BorderColor": true, "BorderWidth": true, "BorderStyle": true,
		"Radius": true, "Shadow": true, "FontSize": true, "TextColor": true, "Font": true,
	}
	bannedUIWidgets := map[string]bool{
		"Button": true, "PrimaryButton": true, "TextInput": true, "SearchField": true,
		"Select": true, "Combobox": true, "Checkbox": true, "Switch": true, "Radio": true,
		"Dialog": true, "AlertDialog": true, "Popover": true, "Menu": true, "ContextMenu": true,
		"SegmentedControl": true, "Tabs": true, "Slider": true,
	}

	dirs := []string{
		filepath.Join(root, "internal", "ui", "features"),
		filepath.Join(root, "internal", "ui", "shell"),
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		walkGoFiles(t, dir, func(path string, f *ast.File, fset *token.FileSet) {
			styleAliases := collectAliases(f, "github.com/egoist/mygo/style")
			uiAliases := collectAliases(f, "github.com/egoist/mygo/ui")
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				ident, ok := sel.X.(*ast.Ident)
				if !ok {
					return true
				}
				pos := fset.Position(call.Pos())
				if styleAliases[ident.Name] && bannedStyleCalls[sel.Sel.Name] {
					t.Errorf("%s:%d: raw style call %s.%s forbidden in features/shell; use internal/ui/kit or ds",
						relPath(root, path), pos.Line, ident.Name, sel.Sel.Name)
				}
				if uiAliases[ident.Name] && bannedUIWidgets[sel.Sel.Name] {
					t.Errorf("%s:%d: raw widget %s.%s forbidden in features/shell; use internal/ui/kit",
						relPath(root, path), pos.Line, ident.Name, sel.Sel.Name)
				}
				return true
			})
		})
	}
}

// TestNoHardcodedAgentIDs prevents agent-specific logic from leaking into core, app, or ui.
func TestNoHardcodedAgentIDs(t *testing.T) {
	root := repoRoot(t)
	bannedLiterals := map[string]bool{
		"claude-code": true, "codex": true, "cursor": true, "opencode": true,
		"antigravity": true, "openclaw": true, "dimagent": true, "hermes": true,
		"copilot": true, "droid": true, "grok": true, "trae": true, "jimu": true,
	}
	dirs := []string{
		filepath.Join(root, "internal", "core"),
		filepath.Join(root, "internal", "app"),
		filepath.Join(root, "internal", "ui"),
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			continue
		}
		walkGoFiles(t, dir, func(path string, f *ast.File, fset *token.FileSet) {
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				val := strings.Trim(lit.Value, "\"`")
				if bannedLiterals[val] {
					pos := fset.Position(lit.Pos())
					t.Errorf("%s:%d: hardcoded agent id %q forbidden outside resources/agents and internal/ext/agent",
						relPath(root, path), pos.Line, val)
				}
				return true
			})
		})
	}
}

// TestFileLengthLimit enforces a 500-line hard cap on internal production Go files.
func TestFileLengthLimit(t *testing.T) {
	const maxLines = 500
	root := repoRoot(t)
	internalDir := filepath.Join(root, "internal")
	err := filepath.WalkDir(internalDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines := strings.Count(string(data), "\n") + 1
		if lines > maxLines {
			t.Errorf("%s has %d lines (hard limit: %d); split by responsibility", relPath(root, path), lines, maxLines)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func walkGoFiles(t *testing.T, dir string, fn func(path string, f *ast.File, fset *token.FileSet)) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		fn(path, f, fset)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func collectAliases(f *ast.File, targetPath string) map[string]bool {
	aliases := map[string]bool{}
	for _, imp := range f.Imports {
		p := strings.Trim(imp.Path.Value, `"`)
		if p != targetPath {
			continue
		}
		if imp.Name != nil {
			aliases[imp.Name.Name] = true
		} else {
			parts := strings.Split(p, "/")
			aliases[parts[len(parts)-1]] = true
		}
	}
	return aliases
}

func relPath(root, path string) string {
	r, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(r)
}
