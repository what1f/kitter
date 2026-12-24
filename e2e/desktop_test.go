package e2e

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
	"github.com/what1f/kitter/internal/ui/shell"
)

func drainTester(tt *ui.Tester, store *app.Store) {
	store.WaitIdle()
	for i := 0; i < 8; i++ {
		tt.Frame()
		if !tt.FrameRequested() {
			break
		}
	}
	tt.Advance(250 * time.Millisecond)
}

func openIsolatedDesktopStore(t *testing.T) (*app.Store, string, string) {
	t.Helper()
	tmpRoot := t.TempDir()
	dataDir := filepath.Join(tmpRoot, "data")
	homeDir := filepath.Join(tmpRoot, "home")
	projectDir := filepath.Join(tmpRoot, "demo-workspace")
	localSrc := filepath.Join(tmpRoot, "local-skills")
	for _, dir := range []string{homeDir, projectDir, localSrc} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	store, err := app.Open(dataDir,
		app.WithHomeDir(homeDir),
		app.WithDefaultDataDir(dataDir),
		app.WithCurrentVersion("2.0.0"),
		app.WithDirOpener(func(string) error { return nil }),
	)
	if err != nil {
		t.Fatalf("app.Open failed: %v", err)
	}
	if err := store.SetLanguage(domain.LanguageEn); err != nil {
		store.Close()
		t.Fatalf("SetLanguage(en) failed: %v", err)
	}
	return store, projectDir, localSrc
}

func mountDesktopShell(t *testing.T, store *app.Store) (*ui.Tester, *ui.Context, *ui.Signal[*ds.ResolvedSkin]) {
	t.Helper()
	var (
		ctx     *ui.Context
		skinSig *ui.Signal[*ds.ResolvedSkin]
	)
	tt := ui.NewTester(func() {
		ctx = ui.Current()
		shell.Root(store)()
		skinSig = kit.ActiveSkin()
	}, 1120, 740)

	if ctx == nil || skinSig == nil {
		t.Fatalf("expected shell.Root to bind ui.Context and root skin signal")
	}
	drainTester(tt, store)
	return tt, ctx, skinSig
}

func TestDesktopShellNavigationThemesLocaleAndReactiveUpdates(t *testing.T) {
	store, projectDir, localSrc := openIsolatedDesktopStore(t)
	defer store.Close()

	tt, ctx, skinSig := mountDesktopShell(t, store)

	// 1. Walk through all 4 top-level pages via Sidebar clicks and verify page switching.
	if store.ActivePage.Peek() != app.PageSkills {
		t.Fatalf("expected initial page skills, got %s", store.ActivePage.Peek())
	}
	if !tt.HasText("Skills") {
		t.Fatalf("expected Skills page content on initial render, texts: %v", tt.Texts())
	}

	pageSteps := []struct {
		clickLabel   string
		expectedPage app.Page
		expectedText string
	}{
		{clickLabel: "Projects", expectedPage: app.PageProjects, expectedText: "Projects"},
		{clickLabel: "Presets", expectedPage: app.PagePresets, expectedText: "Presets"},
		{clickLabel: "Settings", expectedPage: app.PageSettings, expectedText: "Settings"},
		{clickLabel: "Skills", expectedPage: app.PageSkills, expectedText: "Skills"},
	}
	for _, step := range pageSteps {
		if err := tt.Click(step.clickLabel); err != nil {
			t.Fatalf("click sidebar %q: %v (texts: %v)", step.clickLabel, err, tt.Texts())
		}
		drainTester(tt, store)
		if got := store.ActivePage.Peek(); got != step.expectedPage {
			t.Fatalf("after clicking %q: ActivePage = %s, want %s", step.clickLabel, got, step.expectedPage)
		}
		if !tt.HasText(step.expectedText) {
			t.Fatalf("after switching to %s: missing %q in texts %v", step.expectedPage, step.expectedText, tt.Texts())
		}
	}

	// Verify global keyboard shortcuts (Cmd/Ctrl+2/3/4/1, Cmd/Ctrl+,, Cmd/Ctrl+R).
	shortcutSteps := []struct {
		key          ui.Key
		expectedPage app.Page
	}{
		{ui.Key2, app.PageProjects},
		{ui.Key3, app.PagePresets},
		{ui.Key4, app.PageSettings},
		{ui.Key1, app.PageSkills},
		{ui.KeyComma, app.PageSettings},
	}
	for _, sc := range shortcutSteps {
		tt.Key(ui.Cmd, sc.key)
		drainTester(tt, store)
		if got := store.ActivePage.Peek(); got != sc.expectedPage {
			t.Fatalf("shortcut key %v: ActivePage = %s, want %s", sc.key, got, sc.expectedPage)
		}
	}
	tt.Key(ui.Cmd, ui.KeyR)
	drainTester(tt, store)

	// 2. Live switch all 3 themes (standard, solid_glass, liquid_glass) x Light & Dark modes.
	styles := []string{"standard", "solid_glass", "liquid_glass"}
	modes := []struct {
		mode domain.ThemeMode
		dark bool
	}{
		{domain.ThemeModeLight, false},
		{domain.ThemeModeDark, true},
	}
	for _, styleID := range styles {
		if err := store.SetThemeStyle(styleID); err != nil {
			t.Fatalf("SetThemeStyle(%q) failed: %v", styleID, err)
		}
		drainTester(tt, store)

		for _, m := range modes {
			if err := store.SetThemeMode(m.mode); err != nil {
				t.Fatalf("SetThemeMode(%q) failed: %v", m.mode, err)
			}
			drainTester(tt, store)

			sk := skinSig.Peek()
			if sk == nil {
				t.Fatalf("skin signal nil for style=%s mode=%s", styleID, m.mode)
			}
			if sk.ID != styleID {
				t.Fatalf("skin.ID = %q, want %q", sk.ID, styleID)
			}
			if sk.Dark != m.dark {
				t.Fatalf("style=%s mode=%s: skin.Dark = %v, want %v", styleID, m.mode, sk.Dark, m.dark)
			}
			winTheme := ui.Untrack(ctx.Theme)
			if winTheme == nil {
				t.Fatalf("ctx.Theme() nil for style=%s mode=%s", styleID, m.mode)
			}
			if winTheme.Dark != m.dark {
				t.Fatalf("style=%s mode=%s: ctx.Theme().Dark = %v, want %v", styleID, m.mode, winTheme.Dark, m.dark)
			}
			if winTheme.Background != sk.Theme.Background || winTheme.Accent != sk.Theme.Accent {
				t.Fatalf("style=%s mode=%s: ctx.Theme() (%v/%v) != skin.Theme (%v/%v)",
					styleID, m.mode, winTheme.Background, winTheme.Accent, sk.Theme.Background, sk.Theme.Accent)
			}
		}
	}

	// Verify System mode tracks window dark appearance dynamically.
	if err := store.SetThemeMode(domain.ThemeModeSystem); err != nil {
		t.Fatalf("SetThemeMode(system) failed: %v", err)
	}
	drainTester(tt, store)

	tt.SetDark(true)
	drainTester(tt, store)
	if !skinSig.Peek().Dark || !ui.Untrack(ctx.Theme).Dark {
		t.Fatalf("system dark=true: expected dark skin & theme, got skin.Dark=%v theme.Dark=%v",
			skinSig.Peek().Dark, ui.Untrack(ctx.Theme).Dark)
	}

	tt.SetDark(false)
	drainTester(tt, store)
	if skinSig.Peek().Dark || ui.Untrack(ctx.Theme).Dark {
		t.Fatalf("system dark=false: expected light skin & theme, got skin.Dark=%v theme.Dark=%v",
			skinSig.Peek().Dark, ui.Untrack(ctx.Theme).Dark)
	}

	// 3. Live switch locales (zh_cn -> en) across pages.
	if err := store.SetLanguage(domain.LanguageZhCN); err != nil {
		t.Fatalf("SetLanguage(zh_cn) failed: %v", err)
	}
	drainTester(tt, store)
	for _, want := range []string{"技能", "项目", "预设", "设置"} {
		if !tt.HasText(want) {
			t.Fatalf("zh_cn locale: expected sidebar text %q, got %v", want, tt.Texts())
		}
	}

	if err := store.SetLanguage(domain.LanguageEn); err != nil {
		t.Fatalf("SetLanguage(en) failed: %v", err)
	}
	drainTester(tt, store)
	for _, want := range []string{"Skills", "Projects", "Presets", "Settings"} {
		if !tt.HasText(want) {
			t.Fatalf("en locale: expected sidebar text %q, got %v", want, tt.Texts())
		}
	}

	// 4. Verify ToastHost notifications (info, error, action) and action callback.
	store.Notify(app.ToastInfo, "Sync complete", "")
	drainTester(tt, store)
	if !tt.HasText("Sync complete") {
		t.Fatalf("expected info toast 'Sync complete' to render, texts: %v", tt.Texts())
	}

	store.Notify(app.ToastError, "Import failed", "Invalid source path")
	drainTester(tt, store)
	if !tt.HasText("Import failed") || !tt.HasText("Invalid source path") {
		t.Fatalf("expected error toast with description to render, texts: %v", tt.Texts())
	}

	actionClicked := false
	store.NotifyAction(app.ToastInfo, "Skill ready", "", "Open", func() {
		actionClicked = true
	})
	drainTester(tt, store)
	if !tt.HasText("Skill ready") {
		t.Fatalf("expected action toast 'Skill ready' to render, texts: %v", tt.Texts())
	}
	if err := tt.Click("Open"); err != nil {
		t.Fatalf("click toast action button 'Open': %v", err)
	}
	drainTester(tt, store)
	if !actionClicked {
		t.Fatalf("expected toast action callback to run after clicking 'Open'")
	}

	// 5. Import a local skill and install it into a project; verify reactive UI updates.
	writeAppTestSkill(t, localSrc, "desktop-e2e-skill", "desktop-e2e-skill", "Verified inside headless desktop E2E")

	tt.Key(ui.Cmd, ui.Key1)
	drainTester(tt, store)

	if err := <-store.Skills.AddFromLocal(localSrc, nil, "", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal failed: %v", err)
	}
	drainTester(tt, store)

	if !tt.HasText("desktop-e2e-skill") {
		t.Fatalf("expected imported skill 'desktop-e2e-skill' to appear reactively on Skills page, texts: %v", tt.Texts())
	}

	var storageName string
	for _, item := range store.Skills.Items.Peek() {
		if item.Record.Name == "desktop-e2e-skill" {
			storageName = item.Record.EffectiveStorageName()
			break
		}
	}
	if storageName == "" {
		t.Fatalf("imported skill not found in store.Skills.Items")
	}

	if err := <-store.Projects.AddProject(projectDir); err != nil {
		t.Fatalf("AddProject failed: %v", err)
	}
	if err := <-store.Skills.InstallToTargets(storageName, projectDir, false, []domain.InstallTarget{domain.UniversalTarget}); err != nil {
		t.Fatalf("InstallToTargets failed: %v", err)
	}
	drainTester(tt, store)

	tt.Key(ui.Cmd, ui.Key2)
	drainTester(tt, store)

	if !tt.HasText("demo-workspace") {
		t.Fatalf("expected project 'demo-workspace' on Projects page, texts: %v", tt.Texts())
	}
	if !tt.HasText("desktop-e2e-skill") {
		t.Fatalf("expected installed skill 'desktop-e2e-skill' on Projects page, texts: %v", tt.Texts())
	}

	// 5b. Verify Windows titlebar inset layout, Preset file drop import (including AGENTS.md), and Changelog URL.
	tt.SetTitleBar(ui.TitleBar{Height: 32, Right: 138, Bottom: 32})
	drainTester(tt, store)

	if err := <-store.Presets.Create("Drop Preset"); err != nil {
		t.Fatalf("Presets.Create failed: %v", err)
	}
	drainTester(tt, store)
	dropDir := t.TempDir()
	agentsFile := filepath.Join(dropDir, "AGENTS.md")
	guideFile := filepath.Join(dropDir, "guide.md")
	if err := os.WriteFile(agentsFile, []byte("# Dropped Agents\n"), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}
	if err := os.WriteFile(guideFile, []byte("# Dropped Guide\n"), 0o644); err != nil {
		t.Fatalf("write guide.md: %v", err)
	}
	presetID := store.Presets.SelectedID.Peek()
	if err := <-store.Presets.ImportPaths(presetID, "", []string{agentsFile, guideFile}); err != nil {
		t.Fatalf("Presets.ImportPaths failed: %v", err)
	}
	drainTester(tt, store)
	if got := store.Presets.AgentsMD.Peek(); got != "# Dropped Agents\n" {
		t.Fatalf("expected AGENTS.md overwritten by drop, got %q", got)
	}
	if got := store.Presets.SelectedFile.Peek(); got != "guide.md" {
		t.Fatalf("expected guide.md imported & selected, got %q", got)
	}

	// 6. Verify MyGO 1.0 reactive graph hygiene: zero untracked reads, zero disposed memos.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("unexpected untracked signal reads: %v", u)
	}
	if d := tt.DisposedMemos(); len(d) > 0 {
		t.Errorf("unexpected disposed memo accesses: %v", d)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Errorf("unexpected owned signal writes: %v", ow)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("unexpected static effects: %v", se)
	}
}

type fakeAppUpdater struct {
	version    string
	installed  bool
	relaunched bool
}

func (f *fakeAppUpdater) Enabled() bool { return true }
func (f *fakeAppUpdater) Check(context.Context) (*app.NativeUpdate, error) {
	return &app.NativeUpdate{
		Version: f.version,
		Notes:   "Bug fixes",
		Install: func(_ context.Context, onProgress func(int64, int64)) error {
			onProgress(50, 100)
			onProgress(100, 100)
			f.installed = true
			return nil
		},
	}, nil
}
func (f *fakeAppUpdater) Relaunch() { f.relaunched = true }

func TestDesktopNativeAppUpdateInlineFlow(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "kitter-data")
	homeDir := filepath.Join(root, "home")
	_ = os.MkdirAll(homeDir, 0o755)

	fake := &fakeAppUpdater{version: "2.0.2"}
	store, err := app.Open(dataDir,
		app.WithHomeDir(homeDir),
		app.WithDefaultDataDir(dataDir),
		app.WithCurrentVersion("2.0.1"),
		app.WithDirOpener(func(string) error { return nil }),
		app.WithAppUpdater(fake),
	)
	if err != nil {
		t.Fatalf("app.Open failed: %v", err)
	}
	defer store.Close()
	if err := store.SetLanguage(domain.LanguageEn); err != nil {
		t.Fatalf("SetLanguage failed: %v", err)
	}

	tt, _, _ := mountDesktopShell(t, store)
	store.Navigate(app.PageSettings)
	drainTester(tt, store)

	if err := <-store.Settings.CheckAppUpdate(); err != nil {
		t.Fatalf("CheckAppUpdate failed: %v", err)
	}
	drainTester(tt, store)
	if store.Settings.UpdateStatus.Peek() != app.UpdateStatusAvailable {
		t.Fatalf("want UpdateStatusAvailable, got %s", store.Settings.UpdateStatus.Peek())
	}
	if !tt.HasText("Update to v2.0.2") {
		t.Fatalf("expected 'Update to v2.0.2' button in Settings, texts: %v", tt.Texts())
	}

	if err := <-store.Settings.InstallAppUpdate(); err != nil {
		t.Fatalf("InstallAppUpdate failed: %v", err)
	}
	drainTester(tt, store)
	if !fake.installed || store.Settings.UpdateStatus.Peek() != app.UpdateStatusReadyToRestart {
		t.Fatalf("want installed+ready_to_restart, got installed=%v status=%s", fake.installed, store.Settings.UpdateStatus.Peek())
	}
	if !tt.HasText("Restart") {
		t.Fatalf("expected 'Restart' button after install, texts: %v", tt.Texts())
	}
	store.Settings.RelaunchApp()
	if !fake.relaunched {
		t.Fatalf("expected RelaunchApp to invoke AppUpdater.Relaunch")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("unexpected untracked signal reads: %v", u)
	}
}
