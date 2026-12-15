package e2e

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/shell"
)

// TestDesktopVisualSnapshots renders all 4 pages in Light and Dark mode to KITTER_DUMP_DIR
// using MyGO's headless ui.Tester.Image() so visuals can be inspected without stealing focus.
func TestDesktopVisualSnapshots(t *testing.T) {
	outDir := os.Getenv("KITTER_DUMP_DIR")
	if outDir == "" {
		t.Skip("set KITTER_DUMP_DIR to export visual snapshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	ds.EnsureBundledFonts()

	var store *app.Store
	var err error
	if customData := os.Getenv("KITTER_DUMP_DATA_DIR"); customData != "" {
		homeDir, _ := os.UserHomeDir()
		store, err = app.Open(customData, app.WithHomeDir(homeDir), app.WithCurrentVersion("2.0.0"))
		if err != nil {
			t.Fatalf("open custom store: %v", err)
		}
		defer store.Close()
		_ = store.SetLanguage(domain.LanguageEn)
		_ = store.SetThemeStyle("standard")
		_ = store.SetThemeMode(domain.ThemeModeLight)
		_ = store.RefreshAll()
		_ = <-store.Projects.SelectProject(app.GlobalProjectPath)
		store.WaitIdle()
	} else {
		root := t.TempDir()
		dataDir := filepath.Join(root, "data")
		homeDir := filepath.Join(root, "home")
		proj1 := filepath.Join(homeDir, "projects", "kitter")
		proj2 := filepath.Join(homeDir, "projects", "lankide")
		for _, d := range []string{dataDir, homeDir, proj1, proj2} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}

		skillFixtures := []struct {
			name  string
			desc  string
			group string
		}{
			{"code-review", "Review code changes for standards, spec conformance, and security.", "self"},
			{"frontend-design", "Create distinctive, production-grade frontend interfaces with high design quality.", "self"},
			{"git-workflow", "Manage branches, worktrees, clean commits, and release tags safely.", "self"},
			{"browser-tools", "Automate and inspect web pages with headless browser verification.", "tools"},
			{"test-runner", "Run targeted end-to-end verification suites with clear diagnostics.", "tools"},
		}

		store, err = app.Open(dataDir, app.WithHomeDir(homeDir), app.WithCurrentVersion("2.0.0"))
		if err != nil {
			t.Fatalf("open store: %v", err)
		}
		defer store.Close()

		_ = store.SetLanguage(domain.LanguageEn)
		_ = store.SetThemeStyle("standard")
		_ = store.SetThemeMode(domain.ThemeModeLight)

		for _, sf := range skillFixtures {
			srcDir := filepath.Join(root, "src-skills", sf.name)
			if err := os.MkdirAll(srcDir, 0o755); err != nil {
				t.Fatal(err)
			}
			md := "---\nname: " + sf.name + "\ndescription: " + sf.desc + "\n---\n\n# " + sf.name + "\n\n" + sf.desc + "\n"
			if err := os.WriteFile(filepath.Join(srcDir, "SKILL.md"), []byte(md), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := <-store.Skills.AddFromLocal(srcDir, []string{sf.name}, sf.group, domain.LocalInstallCopy); err != nil {
				t.Fatalf("add %s: %v", sf.name, err)
			}
		}

		_ = <-store.Projects.AddProject(proj1)
		_ = <-store.Projects.AddProject(proj2)
		_ = <-store.Skills.InstallToTargets(domain.BuiltinSkillStorage, homeDir, true, []domain.InstallTarget{domain.UniversalTarget})
		_ = <-store.Skills.InstallToTargets("code-review", proj1, false, []domain.InstallTarget{domain.UniversalTarget})
		_ = <-store.Skills.InstallToTargets("code-review", proj2, false, []domain.InstallTarget{domain.UniversalTarget})
		_ = <-store.Skills.InstallToTargets("frontend-design", proj1, false, []domain.InstallTarget{domain.UniversalTarget})
		_ = <-store.Skills.InstallToTargets("git-workflow", proj1, false, []domain.InstallTarget{domain.UniversalTarget})

		_ = <-store.Presets.Create("frontend")
		if all := store.Presets.Presets.Peek(); len(all) > 0 {
			pid := all[0].ID
			_ = <-store.Presets.AddSkill(pid, "code-review")
			_ = <-store.Presets.AddSkill(pid, "frontend-design")
			_ = <-store.Presets.SetAgentsMD(pid, "# Frontend Rules\n\nUse unified design system components.\n")
			_ = <-store.Presets.Install(pid, proj1, []domain.InstallTarget{domain.UniversalTarget})
		}
		_ = store.RefreshAll()
		_ = <-store.Projects.SelectProject(proj1)
		store.WaitIdle()
	}

	tester := ui.NewTester(shell.Root(store), 1180, 760)
	defer tester.Close()

	save := func(name string) {
		tester.Frame()
		tester.Frame()
		img := tester.Image()
		f, err := os.Create(filepath.Join(outDir, name+".png"))
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode %s: %v", name, err)
		}
	}

	modes := []struct {
		name string
		mode domain.ThemeMode
		dark bool
	}{
		{"light", domain.ThemeModeLight, false},
		{"dark", domain.ThemeModeDark, true},
	}
	pages := []struct {
		name string
		page app.Page
	}{
		{"skills", app.PageSkills},
		{"projects", app.PageProjects},
		{"presets", app.PagePresets},
		{"settings", app.PageSettings},
	}

	for _, m := range modes {
		tester.SetDark(m.dark)
		_ = store.SetThemeMode(m.mode)
		for _, p := range pages {
			store.Navigate(p.page)
			store.WaitIdle()
			save(p.name + "-" + m.name)
		}
	}
}
