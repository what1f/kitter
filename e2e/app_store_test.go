package e2e

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/core/updater"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

func writeAppTestSkill(t *testing.T, parentDir, folderName, name, desc string) string {
	t.Helper()
	dir := filepath.Join(parentDir, folderName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir skill dir: %v", err)
	}
	content := "---\nname: " + name + "\ndescription: " + desc + "\n---\n\n# " + name + "\n\nInstructions for " + name + ".\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
	return dir
}

func TestAppStoreFullLifecycle(t *testing.T) {
	tmpRoot := t.TempDir()
	dataDir := filepath.Join(tmpRoot, "data")
	homeDir := filepath.Join(tmpRoot, "home")
	projectDir := filepath.Join(tmpRoot, "demo-project")
	localSrc := filepath.Join(tmpRoot, "local-skills")
	for _, d := range []string{homeDir, projectDir, localSrc} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	writeAppTestSkill(t, localSrc, "code-reviewer", "code-reviewer", "Reviews pull requests thoroughly")

	store, err := app.Open(dataDir,
		app.WithHomeDir(homeDir),
		app.WithCurrentVersion("0.1.0"),
		app.WithDirOpener(func(string) error { return nil }),
	)
	if err != nil {
		t.Fatalf("app.Open failed: %v", err)
	}
	defer store.Close()

	// 1. Verify initial bootstrap: 16 built-in agents, 3 built-in themes, built-in $kitter skill.
	agents := store.Settings.Agents.Peek()
	if len(agents) != 16 {
		t.Fatalf("expected 16 built-in agents, got %d", len(agents))
	}
	if diags := store.Settings.AgentDiagnostics.Peek(); len(diags) != 0 {
		t.Fatalf("expected 0 agent diagnostics, got %+v", diags)
	}

	themes := store.Themes.Peek()
	if len(themes) < 3 {
		t.Fatalf("expected at least 3 built-in themes, got %d", len(themes))
	}
	if rt := store.ResolvedTheme.Peek(); rt == nil || rt.ID != domain.DefaultThemeStyle {
		t.Fatalf("expected resolved default theme %q, got %+v", domain.DefaultThemeStyle, rt)
	}

	initialSkills := store.Skills.Items.Peek()
	hasBuiltin := false
	for _, sk := range initialSkills {
		if sk.Record.EffectiveStorageName() == domain.BuiltinSkillStorage {
			hasBuiltin = true
			break
		}
	}
	if !hasBuiltin {
		t.Fatalf("expected built-in %q skill in initial store, got %+v", domain.BuiltinSkillStorage, initialSkills)
	}

	// 2. Add local skill & inspect reactive signals and detail hydration.
	if err := <-store.Skills.AddFromLocal(localSrc, nil, "", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal failed: %v", err)
	}
	var addedStorage string
	for _, sk := range store.Skills.Items.Peek() {
		if sk.Record.Name == "code-reviewer" {
			addedStorage = sk.Record.EffectiveStorageName()
			break
		}
	}
	if addedStorage == "" {
		t.Fatalf("added local skill not found in Skills.Items")
	}

	store.Skills.Select(addedStorage)
	detail := store.Skills.SelectedDetail.Peek()
	if detail == nil || !strings.Contains(detail.Markdown, "Instructions for code-reviewer") {
		t.Fatalf("expected SKILL.md preview in SelectedDetail, got %+v", detail)
	}
	if detail.TriggerMode != domain.TriggerFollowSkill {
		t.Fatalf("expected initial trigger mode follow_skill, got %s", detail.TriggerMode)
	}

	if err := <-store.Skills.SetCustomDescription(addedStorage, "Custom PR reviewer"); err != nil {
		t.Fatalf("SetCustomDescription failed: %v", err)
	}
	if err := <-store.Skills.SetTriggerMode(addedStorage, domain.TriggerManual); err != nil {
		t.Fatalf("SetTriggerMode failed: %v", err)
	}
	detail = store.Skills.SelectedDetail.Peek()
	if detail.Summary.DisplayDescription() != "Custom PR reviewer" {
		t.Fatalf("expected custom description, got %q", detail.Summary.DisplayDescription())
	}
	if detail.TriggerMode != domain.TriggerManual {
		t.Fatalf("expected manual trigger mode, got %s", detail.TriggerMode)
	}

	// 3. Groups, tags, and reactive FilteredItems memo.
	if err := <-store.Skills.CreateGroup("Engineering"); err != nil {
		t.Fatalf("CreateGroup failed: %v", err)
	}
	groups := store.Skills.Groups.Peek()
	if len(groups) != 1 || groups[0].Name != "Engineering" {
		t.Fatalf("expected 1 group 'Engineering', got %+v", groups)
	}
	groupID := groups[0].ID

	if err := <-store.Skills.MoveToGroup(addedStorage, &groupID); err != nil {
		t.Fatalf("MoveToGroup failed: %v", err)
	}
	if err := <-store.Skills.ToggleGroupCollapsed(groupID); err != nil {
		t.Fatalf("ToggleGroupCollapsed failed: %v", err)
	}
	if !store.Skills.CollapsedGroups.Peek()[groupID] {
		t.Fatalf("expected group %s to be collapsed", groupID)
	}

	if err := <-store.Skills.CreateTag("review", nil); err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}
	skillTags := store.Skills.Tags.Peek()
	if len(skillTags) != 1 {
		t.Fatalf("expected 1 skill tag, got %+v", skillTags)
	}
	tagID := skillTags[0].ID
	if err := <-store.Skills.ToggleTag(addedStorage, tagID); err != nil {
		t.Fatalf("ToggleTag failed: %v", err)
	}

	// Verify FilteredItems memo reacts to GroupID, TagIDs, and SearchQuery.
	store.Skills.SetGroupID(groupID)
	store.Skills.ToggleFilterTag(tagID)
	store.Skills.SetSearchQuery("custom pr")
	filtered := store.Skills.FilteredItems.Peek()
	if len(filtered) != 1 || filtered[0].Record.EffectiveStorageName() != addedStorage {
		t.Fatalf("expected FilteredItems to match only %s, got %+v", addedStorage, filtered)
	}
	store.Skills.ClearFilters()
	if len(store.Skills.FilteredItems.Peek()) < 2 {
		t.Fatalf("expected all skills after ClearFilters, got %d", len(store.Skills.FilteredItems.Peek()))
	}

	// 4. Register project, install skill, and run asynchronous Effective scan.
	if err := <-store.Projects.AddProject(projectDir); err != nil {
		t.Fatalf("AddProject failed: %v", err)
	}
	if err := <-store.Skills.InstallToTargets(addedStorage, projectDir, false, []domain.InstallTarget{domain.UniversalTarget}); err != nil {
		t.Fatalf("InstallToTargets failed: %v", err)
	}
	if installed := store.Projects.InstalledSkills.Peek(); len(installed) == 0 {
		t.Fatalf("expected installed skills in ProjectsStore after InstallToTargets")
	}

	// Switch trigger mode back to automatic so effective scan includes it in catalog/tokens.
	if err := <-store.Skills.SetTriggerMode(addedStorage, domain.TriggerAutomatic); err != nil {
		t.Fatalf("SetTriggerMode automatic failed: %v", err)
	}

	if err := <-store.Projects.RefreshEffective(); err != nil {
		t.Fatalf("RefreshEffective failed: %v", err)
	}
	if store.Projects.Scanning.Peek() {
		t.Fatalf("expected Scanning == false after RefreshEffective completes")
	}
	estimates := store.Projects.EffectiveEstimates.Peek()
	if len(estimates) == 0 {
		t.Fatalf("expected non-empty EffectiveEstimates across enabled agents")
	}
	foundSkillInEffective := false
	for _, est := range estimates {
		for _, sk := range est.Skills {
			if sk.Name == "code-reviewer" {
				foundSkillInEffective = true
				break
			}
		}
	}
	if !foundSkillInEffective {
		t.Fatalf("expected installed skill 'code-reviewer' in EffectiveEstimates")
	}

	// Test project tagging.
	if err := <-store.Projects.CreateProjectTag("work", nil); err != nil {
		t.Fatalf("CreateProjectTag failed: %v", err)
	}
	projTags := store.Projects.ProjectTags.Peek()
	if len(projTags) != 1 {
		t.Fatalf("expected 1 project tag, got %+v", projTags)
	}
	if err := <-store.Projects.ToggleProjectTag(projectDir, projTags[0].ID); err != nil {
		t.Fatalf("ToggleProjectTag failed: %v", err)
	}

	// 5. Preset create, configure, install, conflict detection, and sync with decisions.
	if err := <-store.Presets.Create("Team Standards"); err != nil {
		t.Fatalf("Presets.Create failed: %v", err)
	}
	presetID := store.Presets.SelectedID.Peek()
	if presetID == "" {
		t.Fatalf("expected newly created preset to be selected")
	}
	if err := <-store.Presets.AddSkill(presetID, addedStorage); err != nil {
		t.Fatalf("Presets.AddSkill failed: %v", err)
	}
	if err := <-store.Presets.SetAgentsMD(presetID, "Follow Go idioms strictly."); err != nil {
		t.Fatalf("Presets.SetAgentsMD failed: %v", err)
	}
	if err := <-store.Presets.SetFile(presetID, "docs/rules.md", "Rule v1\n"); err != nil {
		t.Fatalf("Presets.SetFile failed: %v", err)
	}
	if store.Presets.SelectedFileContent.Peek() != "Rule v1\n" {
		t.Fatalf("expected SelectedFileContent 'Rule v1\\n', got %q", store.Presets.SelectedFileContent.Peek())
	}

	if err := <-store.Presets.Install(presetID, projectDir, []domain.InstallTarget{domain.UniversalTarget}); err != nil {
		t.Fatalf("Presets.Install failed: %v", err)
	}
	insts := store.Presets.Installations.Peek()
	if len(insts) != 1 || insts[0].Status.HasPendingChanges {
		t.Fatalf("expected 1 clean preset installation, got %+v", insts)
	}

	// Trigger a real file conflict: edit both project copy and preset template.
	if err := os.WriteFile(filepath.Join(projectDir, "docs", "rules.md"), []byte("Local edit\n"), 0o644); err != nil {
		t.Fatalf("modify project file: %v", err)
	}
	if err := <-store.Presets.SetFile(presetID, "docs/rules.md", "Rule v2\n"); err != nil {
		t.Fatalf("update preset file: %v", err)
	}
	syncErr := <-store.Presets.Sync(presetID, projectDir)
	var conflictErr *domain.FileConflictError
	if !errors.As(syncErr, &conflictErr) {
		t.Fatalf("expected FileConflictError from Sync, got %v", syncErr)
	}
	pending := store.Presets.PendingConflicts.Peek()
	if pending == nil || len(pending.Paths) != 1 || pending.Paths[0] != "docs/rules.md" {
		t.Fatalf("expected PendingConflicts for docs/rules.md, got %+v", pending)
	}
	if err := <-store.Presets.SyncWithDecisions(presetID, projectDir, app.FileDecisions{
		"docs/rules.md": domain.FileDecisionOverwrite,
	}); err != nil {
		t.Fatalf("SyncWithDecisions failed: %v", err)
	}
	if store.Presets.PendingConflicts.Peek() != nil {
		t.Fatalf("expected PendingConflicts cleared after resolution")
	}
	gotRule, err := os.ReadFile(filepath.Join(projectDir, "docs", "rules.md"))
	if err != nil || string(gotRule) != "Rule v2\n" {
		t.Fatalf("expected overwritten rule 'Rule v2\\n', got %q (err=%v)", string(gotRule), err)
	}

	if err := <-store.Presets.Uninstall(presetID, projectDir); err != nil {
		t.Fatalf("Presets.Uninstall failed: %v", err)
	}

	// 6. Theme & language switching with synchronized Signal updates.
	if err := store.Settings.SelectThemeMode(domain.ThemeModeDark); err != nil {
		t.Fatalf("SelectThemeMode failed: %v", err)
	}
	if store.ThemeMode.Peek() != domain.ThemeModeDark {
		t.Fatalf("expected ThemeModeDark, got %s", store.ThemeMode.Peek())
	}
	if err := store.Settings.SelectThemeStyle("liquid_glass"); err != nil {
		t.Fatalf("SelectThemeStyle liquid_glass failed: %v", err)
	}
	if store.ThemeStyle.Peek() != "liquid_glass" || store.ResolvedTheme.Peek().ID != "liquid_glass" {
		t.Fatalf("expected liquid_glass theme active, got style=%q resolved=%+v",
			store.ThemeStyle.Peek(), store.ResolvedTheme.Peek())
	}

	prevVer := store.LocaleVersion.Peek()
	if err := store.SetLanguage(domain.LanguageZhCN); err != nil {
		t.Fatalf("SetLanguage zh_cn failed: %v", err)
	}
	if store.Language.Peek() != domain.LanguageZhCN || i18n.CurrentLanguage() != domain.LanguageZhCN {
		t.Fatalf("expected LanguageZhCN synced, signal=%s i18n=%s", store.Language.Peek(), i18n.CurrentLanguage())
	}
	if store.LocaleVersion.Peek() <= prevVer {
		t.Fatalf("expected LocaleVersion to increment from %d, got %d", prevVer, store.LocaleVersion.Peek())
	}

	prevVer = store.LocaleVersion.Peek()
	if err := store.SetLanguage(domain.LanguageEn); err != nil {
		t.Fatalf("SetLanguage en failed: %v", err)
	}
	if store.LocaleVersion.Peek() <= prevVer || i18n.CurrentLanguage() != domain.LanguageEn {
		t.Fatalf("expected LanguageEn synced and LocaleVersion incremented")
	}

	// Navigation & toast signals.
	store.Navigate(app.PageSettings)
	if store.ActivePage.Peek() != app.PageSettings {
		t.Fatalf("expected ActivePage PageSettings, got %s", store.ActivePage.Peek())
	}
	store.Notify(app.ToastSuccess, "Saved", "All changes persisted")
	if toast := store.ToastEvent.Peek(); toast == nil || toast.Title != "Saved" {
		t.Fatalf("expected toast event 'Saved', got %+v", toast)
	}
	store.ClearToast()
	if store.ToastEvent.Peek() != nil {
		t.Fatalf("expected cleared toast")
	}

	store.WaitIdle()
	if store.Busy.Peek() {
		t.Fatalf("expected Busy == false after WaitIdle")
	}
}

func TestAppStoreAdoptionAndSettings(t *testing.T) {
	tmpRoot := t.TempDir()
	dataDir := filepath.Join(tmpRoot, "data")
	movedDataDir := filepath.Join(tmpRoot, "data-moved")
	homeDir := filepath.Join(tmpRoot, "home")
	scanProject := filepath.Join(tmpRoot, "scatter-project")
	unmanagedRoot := filepath.Join(scanProject, ".agents", "skills")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatalf("mkdir home: %v", err)
	}
	if err := os.MkdirAll(unmanagedRoot, 0o755); err != nil {
		t.Fatalf("mkdir unmanagedRoot: %v", err)
	}
	writeAppTestSkill(t, unmanagedRoot, "legacy-helper", "legacy-helper", "Scattered skill ready to adopt")

	// Mock GitHub Releases endpoint for CheckAppUpdate.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v2.5.0",
			"name":     "Kitter v2.5.0",
			"body":     "## Highlights\n- Faster sync\n",
			"html_url": "https://example.invalid/releases/v2.5.0",
		})
	}))
	defer srv.Close()

	openedThemesDir := ""
	store, err := app.Open(dataDir,
		app.WithHomeDir(homeDir),
		app.WithCurrentVersion("1.0.0"),
		app.WithUpdaterClient(updater.NewClient(updater.WithEndpoint(srv.URL))),
		app.WithDirOpener(func(dir string) error {
			openedThemesDir = dir
			return nil
		}),
	)
	if err != nil {
		t.Fatalf("app.Open failed: %v", err)
	}
	defer store.Close()

	// 1. Adoption scan and AdoptSelected -> refreshes SkillsStore.
	if err := <-store.Adoption.StartScan(scanProject); err != nil {
		t.Fatalf("Adoption.StartScan failed: %v", err)
	}
	cands := store.Adoption.Candidates.Peek()
	if len(cands) != 1 || cands[0].Name != "legacy-helper" {
		t.Fatalf("expected 1 adoption candidate 'legacy-helper', got %+v", cands)
	}
	if !store.Adoption.SelectedIDs.Peek()[cands[0].ID] {
		t.Fatalf("expected unmanaged candidate auto-selected")
	}
	if err := <-store.Adoption.AdoptSelected(); err != nil {
		t.Fatalf("Adoption.AdoptSelected failed: %v", err)
	}
	rep := store.Adoption.LastReport.Peek()
	if rep == nil || len(rep.Adopted) != 1 {
		t.Fatalf("expected 1 adopted skill in report, got %+v", rep)
	}
	foundAdopted := false
	for _, sk := range store.Skills.Items.Peek() {
		if sk.Record.Name == "legacy-helper" {
			foundAdopted = true
			break
		}
	}
	if !foundAdopted {
		t.Fatalf("expected adopted skill 'legacy-helper' in SkillsStore.Items")
	}

	// 2. App update check via mocked endpoint.
	if err := <-store.Settings.CheckAppUpdate(); err != nil {
		t.Fatalf("CheckAppUpdate failed: %v", err)
	}
	if store.Settings.UpdateStatus.Peek() != app.UpdateStatusAvailable {
		t.Fatalf("expected UpdateStatusAvailable, got %s", store.Settings.UpdateStatus.Peek())
	}
	if !strings.Contains(store.Settings.ReleaseNotes.Peek(), "Faster sync") {
		t.Fatalf("expected release notes populated, got %q", store.Settings.ReleaseNotes.Peek())
	}

	// 3. OpenThemesDir + ToggleAgent + MoveAgent.
	dir, err := store.Settings.OpenThemesDir()
	if err != nil || openedThemesDir != dir {
		t.Fatalf("OpenThemesDir failed: dir=%q opened=%q err=%v", dir, openedThemesDir, err)
	}
	firstID := string(store.Settings.Agents.Peek()[0].ID)
	secondID := string(store.Settings.Agents.Peek()[1].ID)
	if err := <-store.Settings.ToggleAgent(firstID, false); err != nil {
		t.Fatalf("ToggleAgent disable failed: %v", err)
	}
	if store.AgentRegistry().IsEnabled(firstID) {
		t.Fatalf("expected agent %s disabled", firstID)
	}
	if err := <-store.Settings.ToggleAgent(firstID, true); err != nil {
		t.Fatalf("ToggleAgent enable failed: %v", err)
	}
	if err := <-store.Settings.MoveAgent(secondID, firstID, false); err != nil {
		t.Fatalf("MoveAgent failed: %v", err)
	}
	if string(store.Settings.Agents.Peek()[0].ID) != secondID {
		t.Fatalf("expected %s moved before %s, got first=%s", secondID, firstID, store.Settings.Agents.Peek()[0].ID)
	}

	// 4. Data directory migration via SettingsStore.MoveDataDir.
	if err := <-store.Settings.MoveDataDir(movedDataDir); err != nil {
		t.Fatalf("MoveDataDir failed: %v", err)
	}
	if !platform.SamePath(store.DataDir.Peek(), movedDataDir) {
		t.Fatalf("expected DataDir %q after move, got %q", movedDataDir, store.DataDir.Peek())
	}
	if len(store.Skills.Items.Peek()) < 2 {
		t.Fatalf("expected skills preserved after data dir move, got %d", len(store.Skills.Items.Peek()))
	}
}
