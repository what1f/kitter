package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/core"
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

func TestDuplicateSkillNameInstallStatusIsolation(t *testing.T) {
	tmpRoot := t.TempDir()
	dataDir := filepath.Join(tmpRoot, "data")
	homeDir := filepath.Join(tmpRoot, "home")
	projectDir := filepath.Join(tmpRoot, "project")
	localSrcA := filepath.Join(tmpRoot, "my-skill")
	localSrcB := filepath.Join(tmpRoot, "goal-workflow")
	for _, d := range []string{homeDir, projectDir, localSrcA, localSrcB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	t.Setenv("HOME", homeDir)

	writeAppTestSkill(t, localSrcA, "understand", "understand", "Local my-skill understand")
	writeAppTestSkill(t, localSrcB, "understand", "understand", "Second source understand")

	store, err := app.Open(dataDir,
		app.WithHomeDir(homeDir),
		app.WithCurrentVersion("0.1.0"),
		app.WithDirOpener(func(string) error { return nil }),
	)
	if err != nil {
		t.Fatalf("app.Open failed: %v", err)
	}
	defer store.Close()

	if err := <-store.Skills.AddFromLocal(localSrcA, nil, "my-skill", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal A failed: %v", err)
	}
	if err := <-store.Skills.AddFromLocal(localSrcB, nil, "goal-workflow", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal B failed: %v", err)
	}

	var storageA, storageB string
	for _, sk := range store.Skills.Items.Peek() {
		if sk.Record.Name != "understand" {
			continue
		}
		if strings.Contains(sk.OriginalDescription, "my-skill") {
			storageA = sk.Record.EffectiveStorageName()
		} else if strings.Contains(sk.OriginalDescription, "Second source") {
			storageB = sk.Record.EffectiveStorageName()
		}
	}
	if storageA == "" || storageB == "" || storageA == storageB {
		t.Fatalf("expected two distinct storage names for duplicate 'understand' skills, got A=%q B=%q", storageA, storageB)
	}

	// 1. Install ONLY storageA globally (symlink mode). storageB must NOT show as globally installed.
	if err := <-store.Skills.InstallWithMode(storageA, app.GlobalProjectPath, []domain.InstallTarget{domain.UniversalTarget}, domain.InstallModeSymlink, false); err != nil {
		t.Fatalf("InstallWithMode A global symlink failed: %v", err)
	}
	globalMap := store.Skills.GlobalInstalled.Peek()
	if !globalMap[storageA] {
		t.Fatalf("expected %q to be globally installed, map=%+v", storageA, globalMap)
	}
	if globalMap[storageB] {
		t.Fatalf("expected duplicate %q NOT to be globally installed, map=%+v", storageB, globalMap)
	}

	store.Skills.SetInstallFilter(app.InstallFilterGlobal)
	filteredGlobal := store.Skills.FilteredItems.Peek()
	if len(filteredGlobal) != 1 || filteredGlobal[0].Record.EffectiveStorageName() != storageA {
		t.Fatalf("expected InstallFilterGlobal to return only %q, got %+v", storageA, filteredGlobal)
	}
	store.Skills.ClearFilters()

	store.Skills.Select(storageA)
	detailA := store.Skills.SelectedDetail.Peek()
	if detailA == nil || len(detailA.Installations) != 1 || !detailA.Installations[0].IsGlobal {
		t.Fatalf("expected global installation on detailA, got %+v", detailA)
	}
	store.Skills.Select(storageB)
	detailB := store.Skills.SelectedDetail.Peek()
	if detailB == nil || len(detailB.Installations) != 0 {
		t.Fatalf("expected 0 installations on detailB, got %+v", detailB)
	}

	// 2. Install storageA and storageB to different agent targets in the same project (copy mode),
	// verifying detail targets, project filter with global+project coexistence, ambiguous CLI uninstall,
	// ProjectsStore SkillStorage metadata, and empty-target id:<storage> uninstall isolation.
	if err := <-store.Projects.AddProject(projectDir); err != nil {
		t.Fatalf("AddProject failed: %v", err)
	}
	if err := <-store.Skills.InstallWithMode(storageA, projectDir, []domain.InstallTarget{"claude-code"}, domain.InstallModeCopy, false); err != nil {
		t.Fatalf("InstallWithMode A project claude-code failed: %v", err)
	}
	if err := <-store.Skills.InstallWithMode(storageB, projectDir, []domain.InstallTarget{"cursor"}, domain.InstallModeCopy, false); err != nil {
		t.Fatalf("InstallWithMode B project cursor failed: %v", err)
	}

	// storageA is installed both globally and in 1 project; InstallFilterProjects must include both A and B.
	store.Skills.SetInstallFilter(app.InstallFilterProjects)
	projFiltered := store.Skills.FilteredItems.Peek()
	foundProjFilterA, foundProjFilterB := false, false
	for _, sk := range projFiltered {
		switch sk.Record.EffectiveStorageName() {
		case storageA:
			foundProjFilterA = true
		case storageB:
			foundProjFilterB = true
		}
	}
	if !foundProjFilterA || !foundProjFilterB {
		t.Fatalf("expected InstallFilterProjects to include both A (%v) and B (%v), got %+v", foundProjFilterA, foundProjFilterB, projFiltered)
	}
	store.Skills.ClearFilters()

	// ProjectsStore.InstalledSkills must populate distinct SkillStorage values for A and B.
	if err := store.Projects.Refresh(); err != nil {
		t.Fatalf("Projects.Refresh failed: %v", err)
	}
	seenProjStorages := map[string]domain.InstallTarget{}
	for _, ps := range store.Projects.InstalledSkills.Peek() {
		if ps.Name != "understand" {
			continue
		}
		for _, inst := range ps.Installations {
			if inst.SkillStorage != "" {
				seenProjStorages[inst.SkillStorage] = inst.Target
			}
		}
	}
	if seenProjStorages[storageA] != "claude-code" || seenProjStorages[storageB] != "cursor" {
		t.Fatalf("expected Projects.InstalledSkills to distinguish A->claude-code and B->cursor, got %+v", seenProjStorages)
	}

	// Ambiguous bare-name uninstall must fail with ErrInvalidArgument and keep both installations intact.
	ctx := context.Background()
	svc, err := core.Open(dataDir, core.WithHomeDir(homeDir))
	if err != nil {
		t.Fatalf("core.Open failed: %v", err)
	}
	if _, err := svc.UninstallWithOptions(ctx, core.UninstallSkillsRequest{
		SkillSelectors: []string{"understand"},
		ProjectDir:     projectDir,
	}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("expected ErrInvalidArgument for ambiguous bare-name uninstall, got %v", err)
	}

	store.Skills.Select(storageA)
	detailA = store.Skills.SelectedDetail.Peek()
	var projTargetsA []domain.InstallTarget
	for _, inst := range detailA.Installations {
		if !inst.IsGlobal {
			projTargetsA = append(projTargetsA, inst.Targets...)
		}
	}
	if len(projTargetsA) != 1 || projTargetsA[0] != "claude-code" {
		t.Fatalf("expected detailA project targets [claude-code], got %+v", projTargetsA)
	}

	store.Skills.Select(storageB)
	detailB = store.Skills.SelectedDetail.Peek()
	if len(detailB.Installations) != 1 || detailB.Installations[0].IsGlobal || len(detailB.Installations[0].Targets) != 1 || detailB.Installations[0].Targets[0] != "cursor" {
		t.Fatalf("expected detailB project targets [cursor] only, got %+v", detailB.Installations)
	}

	// Uninstall storageB from project with EMPTY targets (all targets); storageA's claude-code installation must remain intact.
	if err := <-store.Skills.UninstallWithForce(storageB, projectDir, nil, false); err != nil {
		t.Fatalf("UninstallWithForce B (empty targets) failed: %v", err)
	}
	store.Skills.Select(storageB)
	if got := store.Skills.SelectedDetail.Peek().Installations; len(got) != 0 {
		t.Fatalf("expected 0 installations for B after uninstall, got %+v", got)
	}
	store.Skills.Select(storageA)
	foundProjA := false
	for _, inst := range store.Skills.SelectedDetail.Peek().Installations {
		if !inst.IsGlobal && len(inst.Targets) == 1 && inst.Targets[0] == "claude-code" {
			foundProjA = true
		}
	}
	if !foundProjA {
		t.Fatalf("expected storageA claude-code installation to remain intact after uninstalling storageB, got %+v", store.Skills.SelectedDetail.Peek().Installations)
	}

	// 3. Stale manifest symlink retarget: install storageA to cursor via symlink, manually retarget
	// the symlink to storageB while leaving stale manifest pointing to storageA.
	// Uninstalling id:storageA must NOT remove B's symlink, while id:storageB MUST remove it.
	if err := <-store.Skills.InstallWithMode(storageA, projectDir, []domain.InstallTarget{"cursor"}, domain.InstallModeSymlink, false); err != nil {
		t.Fatalf("InstallWithMode A project cursor symlink failed: %v", err)
	}
	cursorLink := filepath.Join(projectDir, ".cursor", "skills", "understand")
	if err := platform.RemoveDirLink(cursorLink); err != nil {
		t.Fatalf("remove cursorLink: %v", err)
	}
	if err := platform.CreateDirLink(store.Skills.SkillDir(storageB), cursorLink); err != nil {
		t.Fatalf("retarget cursorLink to B: %v", err)
	}
	if err := <-store.Skills.UninstallWithForce(storageA, projectDir, []domain.InstallTarget{"cursor"}, false); err != nil {
		t.Fatalf("UninstallWithForce A cursor failed: %v", err)
	}
	if _, err := os.Lstat(cursorLink); err != nil {
		t.Fatalf("expected retargeted B symlink at %s to survive uninstall of A, err=%v", cursorLink, err)
	}
	if err := <-store.Skills.UninstallWithForce(storageB, projectDir, []domain.InstallTarget{"cursor"}, false); err != nil {
		t.Fatalf("UninstallWithForce B cursor failed: %v", err)
	}
	if _, err := os.Lstat(cursorLink); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected retargeted B symlink at %s to be removed by uninstall of B, err=%v", cursorLink, err)
	}

	// 4. Switch storageA global install to copy mode and verify isolation still holds.
	if err := <-store.Skills.UninstallWithForce(storageA, app.GlobalProjectPath, []domain.InstallTarget{domain.UniversalTarget}, false); err != nil {
		t.Fatalf("UninstallWithForce A global failed: %v", err)
	}
	if err := <-store.Skills.InstallWithMode(storageA, app.GlobalProjectPath, []domain.InstallTarget{domain.UniversalTarget}, domain.InstallModeCopy, false); err != nil {
		t.Fatalf("InstallWithMode A global copy failed: %v", err)
	}
	globalMap = store.Skills.GlobalInstalled.Peek()
	if !globalMap[storageA] || globalMap[storageB] {
		t.Fatalf("expected global copy install only on A (%q), got map=%+v", storageA, globalMap)
	}

	// 5. Deleting storageA from library must detach its copy deployment records so a newly imported
	// same-name skill C that reuses storageA's directory name does NOT inherit A's old copy installs.
	globalCopyDir := filepath.Join(homeDir, ".agents", "skills", "understand")
	if err := <-store.Skills.Remove(storageA); err != nil {
		t.Fatalf("Remove storageA failed: %v", err)
	}
	localSrcC := filepath.Join(tmpRoot, "third-source")
	writeAppTestSkill(t, localSrcC, "understand", "understand", "Third source understand")
	if err := <-store.Skills.AddFromLocal(localSrcC, nil, "third-source", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal C failed: %v", err)
	}
	var storageC string
	for _, sk := range store.Skills.Items.Peek() {
		if sk.Record.Name == "understand" && strings.Contains(sk.OriginalDescription, "Third source") {
			storageC = sk.Record.EffectiveStorageName()
			break
		}
	}
	if storageC != storageA {
		t.Fatalf("expected third-source 'understand' to reuse deleted storage %q, got %q", storageA, storageC)
	}
	if store.Skills.GlobalInstalled.Peek()[storageC] {
		t.Fatalf("expected reused storage %q NOT to inherit deleted skill's global copy install", storageC)
	}
	store.Skills.Select(storageC)
	if got := store.Skills.SelectedDetail.Peek().Installations; len(got) != 0 {
		t.Fatalf("expected 0 installations on newly imported %q, got %+v", storageC, got)
	}
	if _, err := os.Stat(filepath.Join(globalCopyDir, "SKILL.md")); err != nil {
		t.Fatalf("expected detached old copy at %s to remain untouched on disk: %v", globalCopyDir, err)
	}

	// 6. Dangling managed symlink recorded in deployments.json must be cleaned up by id:<storage> uninstall.
	if err := <-store.Skills.InstallWithMode(storageB, projectDir, []domain.InstallTarget{"cursor"}, domain.InstallModeSymlink, false); err != nil {
		t.Fatalf("InstallWithMode B cursor symlink failed: %v", err)
	}
	if err := platform.RemoveDirLink(cursorLink); err != nil {
		t.Fatalf("remove cursorLink: %v", err)
	}
	if err := platform.CreateDirLink(filepath.Join(tmpRoot, "missing-target"), cursorLink); err != nil {
		t.Fatalf("create dangling cursorLink: %v", err)
	}
	if err := <-store.Skills.UninstallWithForce(storageB, projectDir, nil, false); err != nil {
		t.Fatalf("UninstallWithForce B dangling symlink failed: %v", err)
	}
	if _, err := os.Lstat(cursorLink); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected dangling symlink %s to be removed, err=%v", cursorLink, err)
	}
	var manifest domain.DeploymentManifest
	if err := platform.LoadJSON(filepath.Join(dataDir, "deployments.json"), &manifest); err != nil {
		t.Fatalf("load deployments.json: %v", err)
	}
	for _, rec := range manifest.Records {
		if platform.SamePath(filepath.Dir(rec.Path), filepath.Dir(cursorLink)) && filepath.Base(rec.Path) == filepath.Base(cursorLink) {
			t.Fatalf("expected dangling symlink manifest record for %s to be removed, still found %+v", cursorLink, rec)
		}
	}

	// 7. Renamed duplicate skills: even when both skills are renamed in registry so bare "understand"
	// returns ErrNotFound from lib.Resolve, uninstalling by bare "understand" (including mixed with
	// an explicit id:<storage> selector) must return ErrInvalidArgument and keep both symlinks intact.
	claudeLink := filepath.Join(projectDir, ".claude", "skills", "understand")
	if err := os.RemoveAll(claudeLink); err != nil {
		t.Fatalf("clear previous claudeLink copy: %v", err)
	}
	if err := <-store.Skills.InstallWithMode(storageC, projectDir, []domain.InstallTarget{"claude-code"}, domain.InstallModeSymlink, false); err != nil {
		t.Fatalf("InstallWithMode C claude-code symlink failed: %v", err)
	}
	if err := <-store.Skills.InstallWithMode(storageB, projectDir, []domain.InstallTarget{"cursor"}, domain.InstallModeSymlink, false); err != nil {
		t.Fatalf("InstallWithMode B cursor symlink failed: %v", err)
	}
	if err := <-store.Skills.Rename(storageC, "understand-c"); err != nil {
		t.Fatalf("Rename C failed: %v", err)
	}
	if err := <-store.Skills.Rename(storageB, "understand-b"); err != nil {
		t.Fatalf("Rename B failed: %v", err)
	}
	svc2, err := core.Open(dataDir, core.WithHomeDir(homeDir))
	if err != nil {
		t.Fatalf("core.Open 2 failed: %v", err)
	}
	for _, req := range []core.UninstallSkillsRequest{
		{SkillSelectors: []string{"understand"}, ProjectDir: projectDir},
		{SkillSelectors: []string{"understand", "id:" + storageC}, ProjectDir: projectDir},
		{SkillSelectors: []string{"understand"}, ProjectDir: projectDir, Targets: []domain.InstallTarget{"cursor"}},
	} {
		if _, err := svc2.UninstallWithOptions(ctx, req); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("expected ErrInvalidArgument for renamed duplicate request %+v, got %v", req, err)
		}
	}
	if _, err := os.Lstat(claudeLink); err != nil {
		t.Fatalf("expected claudeLink to survive ambiguous renamed uninstall: %v", err)
	}
	if _, err := os.Lstat(cursorLink); err != nil {
		t.Fatalf("expected cursorLink to survive ambiguous renamed uninstall: %v", err)
	}

	// 8. Deleting a renamed skill from library must still remove its original-named symlink,
	// and deleting a skill pointed to by a retargeted symlink in an unregistered project must
	// also remove that symlink so storage reuse cannot hijack the unregistered project.
	if err := <-store.Skills.Remove(storageC); err != nil {
		t.Fatalf("Remove renamed storageC failed: %v", err)
	}
	if _, err := os.Lstat(claudeLink); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected original symlink %s of renamed skill to be removed on library delete, err=%v", claudeLink, err)
	}

	// Retarget an existing symlink recorded under a different storage in an unregistered project to storageB.
	unregProj := filepath.Join(tmpRoot, "unregistered-proj")
	if err := os.MkdirAll(unregProj, 0o755); err != nil {
		t.Fatal(err)
	}
	localSrcD := filepath.Join(tmpRoot, "fourth-source")
	writeAppTestSkill(t, localSrcD, "understand", "understand", "Fourth source understand")
	if err := <-store.Skills.AddFromLocal(localSrcD, nil, "fourth-source", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal D failed: %v", err)
	}
	var storageD string
	for _, sk := range store.Skills.Items.Peek() {
		if sk.Record.Name == "understand" && strings.Contains(sk.OriginalDescription, "Fourth source") {
			storageD = sk.Record.EffectiveStorageName()
			break
		}
	}
	if err := <-store.Projects.AddProject(unregProj); err != nil {
		t.Fatalf("AddProject unregProj: %v", err)
	}
	if err := <-store.Skills.InstallWithMode(storageD, unregProj, []domain.InstallTarget{"cursor"}, domain.InstallModeSymlink, false); err != nil {
		t.Fatalf("install D into unregProj: %v", err)
	}
	unregLink := filepath.Join(unregProj, ".cursor", "skills", "understand")
	if err := platform.RemoveDirLink(unregLink); err != nil {
		t.Fatalf("remove unregLink: %v", err)
	}
	if err := platform.CreateDirLink(store.Skills.SkillDir(storageB), unregLink); err != nil {
		t.Fatalf("retarget unregLink to B: %v", err)
	}
	if err := <-store.Projects.RemoveProject(unregProj); err != nil {
		t.Fatalf("RemoveProject unregProj: %v", err)
	}
	if err := <-store.Skills.Remove(storageB); err != nil {
		t.Fatalf("Remove storageB failed: %v", err)
	}
	if _, err := os.Lstat(unregLink); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected retargeted symlink %s in unregistered project to be removed on library delete, err=%v", unregLink, err)
	}
	// The stale manifest record originally owned by storageD for unregLink must also be removed.
	var afterUnregManifest domain.DeploymentManifest
	if err := platform.LoadJSON(filepath.Join(dataDir, "deployments.json"), &afterUnregManifest); err != nil {
		t.Fatalf("load deployments.json after removing storageB: %v", err)
	}
	for _, rec := range afterUnregManifest.Records {
		if platform.SamePath(filepath.Dir(rec.Path), filepath.Dir(unregLink)) && filepath.Base(rec.Path) == filepath.Base(unregLink) {
			t.Fatalf("expected stale manifest record for removed retargeted symlink %s to be deleted, still found %+v", unregLink, rec)
		}
	}

	// Also verify reverse batch-delete order (delete original manifest owner D first, then real target E):
	// deleting D must rebind the manifest entry to E so subsequently deleting E still cleans up the symlink.
	localSrcE := filepath.Join(tmpRoot, "fifth-source")
	writeAppTestSkill(t, localSrcE, "understand", "understand", "Fifth source understand")
	if err := <-store.Skills.AddFromLocal(localSrcE, nil, "fifth-source", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal E failed: %v", err)
	}
	var storageE string
	for _, sk := range store.Skills.Items.Peek() {
		if sk.Record.Name == "understand" && strings.Contains(sk.OriginalDescription, "Fifth source") {
			storageE = sk.Record.EffectiveStorageName()
			break
		}
	}
	if err := <-store.Projects.AddProject(unregProj); err != nil {
		t.Fatalf("re-add unregProj: %v", err)
	}
	if err := <-store.Skills.InstallWithMode(storageD, unregProj, []domain.InstallTarget{"cursor"}, domain.InstallModeSymlink, false); err != nil {
		t.Fatalf("install D into unregProj (2): %v", err)
	}
	if err := platform.RemoveDirLink(unregLink); err != nil {
		t.Fatalf("remove unregLink (2): %v", err)
	}
	if err := platform.CreateDirLink(store.Skills.SkillDir(storageE), unregLink); err != nil {
		t.Fatalf("retarget unregLink to E: %v", err)
	}
	if err := <-store.Projects.RemoveProject(unregProj); err != nil {
		t.Fatalf("RemoveProject unregProj (2): %v", err)
	}
	batchRes := <-store.Skills.BatchRemove([]string{storageD, storageE})
	if batchRes.Failed != 0 || batchRes.Succeeded != 2 {
		t.Fatalf("expected BatchRemove([D, E]) to succeed for both, got %+v", batchRes)
	}
	if _, err := os.Lstat(unregLink); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected retargeted symlink %s to be removed in [D, E] delete order, err=%v", unregLink, err)
	}
}

func TestAppStoreInstallTargetUniversalResolution(t *testing.T) {
	tmpRoot := t.TempDir()
	dataDir := filepath.Join(tmpRoot, "data")
	homeDir := filepath.Join(tmpRoot, "home")
	projectDir := filepath.Join(tmpRoot, "project")
	for _, dir := range []string{homeDir, projectDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	store, err := app.Open(dataDir, app.WithHomeDir(homeDir))
	if err != nil {
		t.Fatalf("app.Open failed: %v", err)
	}
	defer store.Close()

	byTarget := func(opts []app.InstallTargetOption) map[domain.InstallTarget]app.InstallTargetOption {
		m := make(map[domain.InstallTarget]app.InstallTargetOption, len(opts))
		for _, opt := range opts {
			m[opt.Target] = opt
		}
		return m
	}

	globalOpts := byTarget(store.InstallTargetOptions(app.GlobalProjectPath))
	for _, id := range []domain.InstallTarget{"codex", "pi", "jimu", "opencode", "omp", "amp", "openclaw", "dimagent", "grok", "cursor", "droid", "copilot"} {
		opt, ok := globalOpts[id]
		if !ok {
			t.Fatalf("global targets missing %q", id)
		}
		if !opt.SupportsUniversal {
			t.Fatalf("expected %q to support global universal (~/.agents/skills)", id)
		}
	}
	for _, id := range []domain.InstallTarget{"claude-code", "antigravity", "trae", "hermes"} {
		opt, ok := globalOpts[id]
		if !ok {
			t.Fatalf("global targets missing %q", id)
		}
		if opt.SupportsUniversal {
			t.Fatalf("expected %q not to support global universal (~/.agents/skills)", id)
		}
	}
	for _, id := range []domain.InstallTarget{"openclaw", "omp", "grok"} {
		opt := globalOpts[id]
		if !opt.CanInstall || opt.RelativePath == "" {
			t.Fatalf("expected hook-based global install target %q to resolve display path, got %+v", id, opt)
		}
	}

	projectOpts := byTarget(store.InstallTargetOptions(projectDir))
	for _, id := range []domain.InstallTarget{"codex", "pi", "jimu", "opencode", "omp", "amp", "openclaw", "dimagent", "grok", "cursor", "droid", "copilot", "antigravity", "trae"} {
		opt, ok := projectOpts[id]
		if !ok {
			t.Fatalf("project targets missing %q", id)
		}
		if !opt.SupportsUniversal {
			t.Fatalf("expected %q to support project universal (.agents/skills)", id)
		}
	}
	for _, id := range []domain.InstallTarget{"claude-code"} {
		opt, ok := projectOpts[id]
		if !ok {
			t.Fatalf("project targets missing %q", id)
		}
		if opt.SupportsUniversal {
			t.Fatalf("expected %q not to support project universal (.agents/skills)", id)
		}
	}
}
