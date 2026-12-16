package e2e_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

func TestCoreStorageEndToEnd(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	fakeHome := filepath.Join(tmp, "home")
	mustMkdir(t, fakeHome)
	t.Setenv("KITTER_USER_HOME", fakeHome)
	t.Setenv("KITTER_HOME", "")
	platform.ResetDataDirCache()
	t.Cleanup(platform.ResetDataDirCache)

	dataDir := filepath.Join(tmp, "data")
	mustMkdir(t, dataDir)

	agentReg, err := agent.Load(ctx, dataDir)
	if err != nil {
		t.Fatalf("load agent registry: %v", err)
	}
	if len(agentReg.Diagnostics()) > 0 {
		t.Fatalf("unexpected builtin plugin diagnostics: %+v", agentReg.Diagnostics())
	}

	// 1. Open fresh data directory and verify bundled $kitter skill initialization.
	lib, err := library.OpenWithAgents(dataDir, agentReg)
	if err != nil {
		t.Fatalf("open library: %v", err)
	}
	summaries, err := lib.ListSummaries(ctx)
	if err != nil {
		t.Fatalf("list summaries: %v", err)
	}
	if len(summaries) != 1 || summaries[0].Record.StorageName != domain.BuiltinSkillStorage || !summaries[0].Record.Origin.IsBuiltin() {
		t.Fatalf("expected only builtin $kitter skill on fresh dir, got %+v", summaries)
	}
	if !fileExists(filepath.Join(lib.LibraryDir(), domain.BuiltinSkillStorage, "SKILL.md")) {
		t.Fatalf("builtin SKILL.md was not materialized")
	}
	if err := lib.Remove(ctx, domain.BuiltinSkillStorage); err == nil {
		t.Fatalf("expected builtin skill removal to be rejected")
	}

	// 2. Local Link and Tracked Copy imports (with SHA256 source_hash).
	localRoot := filepath.Join(tmp, "local-skills")
	writeSkillMD(t, filepath.Join(localRoot, "alpha"), "alpha", "Alpha local skill", "1.2.0", "Body of alpha.\n")
	writeSkillMD(t, filepath.Join(localRoot, "beta"), "beta", "Beta tracked skill", "2.0.0", "Body of beta v1.\n")
	writeFile(t, filepath.Join(localRoot, "beta", "agents", "openai.yaml"), "interface:\n  display_name: Beta\n")

	if sum, err := source.ImportLocal(lib, localRoot, []string{"alpha"}, "Local Group", domain.LocalInstallCopy); err != nil {
		t.Fatalf("import local alpha: %v", err)
	} else if sum.Added != 1 || sum.Skipped != 0 {
		t.Fatalf("unexpected local import summary: %+v", sum)
	}
	if lib.IsLinkedSource("alpha") {
		t.Fatalf("expected alpha to be a self-contained copied directory, not a link")
	}
	alphaRec, err := lib.Record("alpha")
	if err != nil {
		t.Fatalf("record alpha: %v", err)
	}
	if alphaRec.Origin.SourceHash == "" {
		t.Fatalf("expected SHA256 source_hash on local copy alpha")
	}

	if sum, err := source.ImportLocal(lib, localRoot, []string{"beta"}, "Local Group", domain.LocalInstallCopy); err != nil {
		t.Fatalf("import local copy: %v", err)
	} else if sum.Added != 1 || sum.Skipped != 0 {
		t.Fatalf("unexpected copy import summary: %+v", sum)
	}
	if lib.IsLinkedSource("beta") {
		t.Fatalf("expected beta to be a copied directory, not a link")
	}
	betaRec, err := lib.Record("beta")
	if err != nil {
		t.Fatalf("record beta: %v", err)
	}
	if betaRec.Origin.SourceHash == "" {
		t.Fatalf("expected SHA256 source_hash on tracked local copy")
	}

	// Re-importing same identity is skipped.
	if sum, err := source.ImportLocal(lib, localRoot, []string{"beta"}, "", domain.LocalInstallCopy); err != nil {
		t.Fatalf("re-import beta: %v", err)
	} else if sum.Added != 0 || sum.Skipped != 1 {
		t.Fatalf("expected duplicate beta to be skipped, got %+v", sum)
	}

	// 3. Local Git repository import, update check, and update.
	gitRepo := filepath.Join(tmp, "git-skills-repo")
	initGitRepo(t, ctx, gitRepo)
	writeSkillMD(t, filepath.Join(gitRepo, "skills", "gamma"), "gamma", "Gamma git skill", "0.1.0", "Gamma v1.\n")
	gitCommitAll(t, ctx, gitRepo, "initial gamma")

	gitScan, err := source.ScanGit(ctx, gitRepo, agentReg)
	if err != nil {
		t.Fatalf("scan local git repo: %v", err)
	}
	defer gitScan.Close()
	if len(gitScan.Skills()) != 1 || gitScan.Skills()[0].Name != "gamma" {
		t.Fatalf("unexpected git scan skills: %+v", gitScan.Skills())
	}
	if sum, err := gitScan.ImportAll(lib, "Git Group", domain.LocalInstallCopy); err != nil {
		t.Fatalf("import git skills: %v", err)
	} else if sum.Added != 1 {
		t.Fatalf("expected 1 added git skill, got %+v", sum)
	}

	// 4. Groups, custom description, rename, and hierarchical tags.
	extraGroup, err := lib.CreateGroup("Workbench")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	if err := lib.RenameGroup(extraGroup.ID, "Core Tools"); err != nil {
		t.Fatalf("rename group: %v", err)
	}
	if err := lib.MoveToGroup("gamma", &extraGroup.ID); err != nil {
		t.Fatalf("move gamma to group: %v", err)
	}
	if err := lib.SetCustomDescription("beta", "Custom beta summary"); err != nil {
		t.Fatalf("set custom description: %v", err)
	}
	betaSummary, err := lib.Get("beta")
	if err != nil {
		t.Fatalf("get beta: %v", err)
	}
	if betaSummary.DisplayDescription() != "Custom beta summary" || betaSummary.OriginalDescription != "Beta tracked skill" {
		t.Fatalf("unexpected beta descriptions: display=%q orig=%q", betaSummary.DisplayDescription(), betaSummary.OriginalDescription)
	}
	if betaSummary.Version == nil || *betaSummary.Version != "2.0.0" {
		t.Fatalf("expected beta version 2.0.0, got %v", betaSummary.Version)
	}

	tagStore, err := tags.Load(dataDir)
	if err != nil {
		t.Fatalf("load tags: %v", err)
	}
	devTag, err := tagStore.Skills.Add("#Dev", nil)
	if err != nil {
		t.Fatalf("add root tag: %v", err)
	}
	debugTag, err := tagStore.Skills.Add("Debug", &devTag)
	if err != nil {
		t.Fatalf("add child tag: %v", err)
	}
	if _, err := tagStore.Skills.Add("TooDeep", &debugTag); err == nil {
		t.Fatalf("expected depth > 2 tag to fail")
	}
	tagStore.Skills.Assign("beta", debugTag)
	if !tagStore.Skills.MatchesFilter("beta", devTag) || !tagStore.Skills.MatchesFilter("beta", debugTag) {
		t.Fatalf("expected parent and child tag filters to match beta")
	}
	projTag, err := tagStore.Projects.Add("Work", nil)
	if err != nil {
		t.Fatalf("add project tag: %v", err)
	}
	tagStore.Projects.Assign("/tmp/sample", projTag)
	if err := tagStore.Save(); err != nil {
		t.Fatalf("save tags: %v", err)
	}

	// 5. Plugin-driven Trigger mode switching (Manual -> Automatic -> FollowSkill rollback).
	origBetaMD, err := os.ReadFile(filepath.Join(lib.LibraryDir(), "beta", "SKILL.md"))
	if err != nil {
		t.Fatalf("read original beta SKILL.md: %v", err)
	}
	origBetaOpenAI, err := os.ReadFile(filepath.Join(lib.LibraryDir(), "beta", "agents", "openai.yaml"))
	if err != nil {
		t.Fatalf("read original beta openai.yaml: %v", err)
	}

	if err := lib.SetTriggerMode("beta", domain.TriggerManual); err != nil {
		t.Fatalf("set beta manual trigger: %v", err)
	}
	if lib.TriggerMode("beta") != domain.TriggerManual {
		t.Fatalf("expected TriggerManual, got %s", lib.TriggerMode("beta"))
	}
	assertTriggerState(t, filepath.Join(lib.LibraryDir(), "beta"), true)
	if s, err := lib.Get("beta"); err != nil || !s.ManualOnly {
		t.Fatalf("expected beta summary ManualOnly=true, got err=%v manual=%v", err, s.ManualOnly)
	}

	if err := lib.SetTriggerMode("beta", domain.TriggerAutomatic); err != nil {
		t.Fatalf("set beta automatic trigger: %v", err)
	}
	assertTriggerState(t, filepath.Join(lib.LibraryDir(), "beta"), false)
	if s, err := lib.Get("beta"); err != nil || s.ManualOnly {
		t.Fatalf("expected beta summary ManualOnly=false, got err=%v manual=%v", err, s.ManualOnly)
	}

	if err := lib.SetTriggerMode("beta", domain.TriggerFollowSkill); err != nil {
		t.Fatalf("restore beta FollowSkill: %v", err)
	}
	restoredMD, _ := os.ReadFile(filepath.Join(lib.LibraryDir(), "beta", "SKILL.md"))
	restoredOpenAI, _ := os.ReadFile(filepath.Join(lib.LibraryDir(), "beta", "agents", "openai.yaml"))
	if string(restoredMD) != string(origBetaMD) || string(restoredOpenAI) != string(origBetaOpenAI) {
		t.Fatalf("FollowSkill did not restore exact original files")
	}

	// Also switch gamma to Manual BEFORE pushing a git update to verify update preserves trigger override!
	if err := lib.SetTriggerMode("gamma", domain.TriggerManual); err != nil {
		t.Fatalf("set gamma manual: %v", err)
	}

	// 6. CheckUpdates & UpdateAll for both tracked local copy and git repo.
	// Before modifying sources, neither should report updates (even with gamma's trigger override!).
	if avail, err := source.CheckUpdates(ctx, lib, nil); err != nil {
		t.Fatalf("check updates (clean): %v", err)
	} else if avail != 0 {
		t.Fatalf("expected 0 updates when unchanged (including trigger-overridden gamma), got %d", avail)
	}

	// Modify local beta source and commit new version to git gamma repo.
	writeSkillMD(t, filepath.Join(localRoot, "beta"), "beta", "Beta tracked skill", "2.1.0", "Body of beta v2.\n")
	writeSkillMD(t, filepath.Join(gitRepo, "skills", "gamma"), "gamma", "Gamma git skill", "0.2.0", "Gamma v2.\n")
	gitCommitAll(t, ctx, gitRepo, "update gamma to v2")

	if avail, err := source.CheckUpdates(ctx, lib, nil); err != nil {
		t.Fatalf("check updates (dirty): %v", err)
	} else if avail != 2 {
		t.Fatalf("expected 2 updates (beta + gamma), got %d", avail)
	}

	batchRep, err := source.UpdateAll(ctx, lib, nil, nil)
	if err != nil {
		t.Fatalf("update all: %v", err)
	}
	if batchRep.Updated != 2 || len(batchRep.Failures) != 0 {
		t.Fatalf("expected 2 updated, 0 failures; got %+v", batchRep)
	}
	gammaContent, _ := os.ReadFile(filepath.Join(lib.LibraryDir(), "gamma", "SKILL.md"))
	if !strings.Contains(string(gammaContent), "Gamma v2.") {
		t.Fatalf("expected updated gamma body, got:\n%s", string(gammaContent))
	}
	assertTriggerState(t, filepath.Join(lib.LibraryDir(), "gamma"), true)

	// 7. Project & global installation, managed vs unmanaged listing, reverse lookup, rename, repair, uninstall.
	projDir := filepath.Join(tmp, "demo-project")
	mustMkdir(t, projDir)
	if _, err := project.RegisterProject(dataDir, projDir); err != nil {
		t.Fatalf("register project: %v", err)
	}
	// Reload library so Config sees the registered project.
	lib, err = library.OpenWithAgents(dataDir, agentReg)
	if err != nil {
		t.Fatalf("reopen library: %v", err)
	}

	targets := []domain.InstallTarget{domain.UniversalTarget, domain.InstallTarget("claude-code")}
	if err := project.Install(ctx, agentReg, projDir, lib.LibraryDir(), "beta", targets); err != nil {
		t.Fatalf("install beta to project: %v", err)
	}
	if err := project.InstallGlobal(ctx, agentReg, lib.LibraryDir(), "alpha", []domain.InstallTarget{domain.UniversalTarget}); err != nil {
		t.Fatalf("install alpha globally: %v", err)
	}

	// Add an unmanaged direct skill inside project's universal dir.
	writeSkillMD(t, filepath.Join(projDir, ".agents", "skills", "handwritten"), "handwritten", "Unmanaged local", "1.0.0", "Manual.\n")

	listed, err := project.List(ctx, agentReg, projDir, lib.LibraryDir())
	if err != nil {
		t.Fatalf("list project skills: %v", err)
	}
	var sawBetaManaged, sawHandwrittenUnmanaged bool
	for _, ps := range listed {
		for _, inst := range ps.Installations {
			if ps.Name == "beta" && inst.Managed {
				sawBetaManaged = true
			}
			if ps.Name == "handwritten" && !inst.Managed {
				sawHandwrittenUnmanaged = true
			}
		}
	}
	if !sawBetaManaged || !sawHandwrittenUnmanaged {
		t.Fatalf("expected managed beta and unmanaged handwritten in project list, got %+v", listed)
	}

	// Reverse lookup across projects.
	matchedProjects := project.ProjectsWithSkill(ctx, agentReg, []string{projDir, fakeHome}, filepath.Join(lib.LibraryDir(), "beta"), "beta")
	if len(matchedProjects) != 1 || !platform.SamePath(matchedProjects[0], projDir) {
		t.Fatalf("unexpected reverse lookup for beta: %v", matchedProjects)
	}

	// Rename skill display name while preserving storage dir & project link validity.
	renamed, err := lib.Rename("beta", "beta-renamed")
	if err != nil {
		t.Fatalf("rename beta: %v", err)
	}
	if renamed.Name != "beta-renamed" || renamed.StorageName != "beta" {
		t.Fatalf("unexpected renamed record: %+v", renamed)
	}
	if !project.IsInstalledAnyFromPath(ctx, agentReg, projDir, filepath.Join(lib.LibraryDir(), "beta"), "beta") {
		t.Fatalf("expected project link to remain valid after rename")
	}

	// Broken link detection & repair.
	brokenRepairable := filepath.Join(projDir, ".agents", "skills", "gamma")
	brokenDangling := filepath.Join(projDir, ".agents", "skills", "ghost")
	if err := platform.CreateDirLink(filepath.Join(tmp, "old-lib", "gamma"), brokenRepairable); err != nil {
		t.Fatalf("create repairable broken link: %v", err)
	}
	if err := platform.CreateDirLink(filepath.Join(tmp, "old-lib", "ghost"), brokenDangling); err != nil {
		t.Fatalf("create dangling broken link: %v", err)
	}
	broken, err := project.FindBrokenLinks(ctx, agentReg, projDir)
	if err != nil || len(broken) != 2 {
		t.Fatalf("expected 2 broken links, got %d (err=%v)", len(broken), err)
	}
	rep, err := project.RepairBrokenLinks(ctx, agentReg, projDir, lib.LibraryDir(), true)
	if err != nil {
		t.Fatalf("repair broken links: %v", err)
	}
	if len(rep.Repaired) != 1 || len(rep.Removed) != 1 || len(rep.Failed) != 0 {
		t.Fatalf("unexpected repair report: %+v", rep)
	}
	if !fileExists(filepath.Join(brokenRepairable, "SKILL.md")) {
		t.Fatalf("expected repaired gamma link to resolve to SKILL.md")
	}
	if _, err := os.Lstat(brokenDangling); !os.IsNotExist(err) {
		t.Fatalf("expected unrepairable ghost link to be removed")
	}

	// Uninstall from project & global.
	if err := project.Uninstall(ctx, agentReg, projDir, lib.LibraryDir(), "beta", targets); err != nil {
		t.Fatalf("uninstall beta: %v", err)
	}
	if project.IsInstalledAny(ctx, agentReg, projDir, lib.LibraryDir(), "beta") {
		t.Fatalf("expected beta to be uninstalled from project")
	}
	if err := project.UninstallGlobal(ctx, agentReg, lib.LibraryDir(), "alpha", []domain.InstallTarget{domain.UniversalTarget}); err != nil {
		t.Fatalf("uninstall alpha globally: %v", err)
	}

	// 8. Reopen all persisted stores and verify full persistence integrity.
	reopenedLib, err := library.OpenWithAgents(dataDir, agentReg)
	if err != nil {
		t.Fatalf("reopen library final: %v", err)
	}
	if _, err := reopenedLib.Get("beta-renamed"); err != nil {
		t.Fatalf("expected beta-renamed after reopen: %v", err)
	}
	if reopenedLib.TriggerMode("gamma") != domain.TriggerManual {
		t.Fatalf("expected gamma TriggerManual persisted across reopen")
	}
	reopenedTags, err := tags.Load(dataDir)
	if err != nil {
		t.Fatalf("reopen tags: %v", err)
	}
	if !reopenedTags.Skills.MatchesFilter("beta", devTag) || !reopenedTags.Projects.MatchesFilter("/tmp/sample", projTag) {
		t.Fatalf("tags did not persist cleanly across reopen")
	}
}

func TestCoreStorageLegacyCompatAndDataMigration(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	fakeHome := filepath.Join(tmp, "home")
	mustMkdir(t, fakeHome)
	t.Setenv("KITTER_USER_HOME", fakeHome)
	t.Setenv("KITTER_HOME", "")
	platform.ResetDataDirCache()
	t.Cleanup(platform.ResetDataDirCache)

	// 1. Offline library_dir fallback preservation in config.json.
	dataDir := filepath.Join(tmp, "default-data")
	mustMkdir(t, filepath.Join(dataDir, "skills"))
	offlineLib := filepath.Join(tmp, "unmounted-drive", "skills")
	writeFile(t, filepath.Join(dataDir, "config.json"), `{"theme":"dark","library_dir":`+jsonQuote(offlineLib)+`}`)

	cfg, err := config.LoadFrom(dataDir)
	if err != nil {
		t.Fatalf("load config with offline lib: %v", err)
	}
	if !platform.SamePath(cfg.LibraryDir, filepath.Join(dataDir, "skills")) {
		t.Fatalf("expected fallback to local skills dir, got %s", cfg.LibraryDir)
	}
	if cfg.ThemeStyle != domain.DefaultThemeStyle {
		t.Fatalf("expected default theme_style %q, got %q", domain.DefaultThemeStyle, cfg.ThemeStyle)
	}
	if err := config.SaveTo(dataDir, cfg); err != nil {
		t.Fatalf("save fallback config: %v", err)
	}
	rawCfg, _ := os.ReadFile(filepath.Join(dataDir, "config.json"))
	var parsed map[string]any
	if err := json.Unmarshal(rawCfg, &parsed); err != nil {
		t.Fatalf("decode saved config: %v", err)
	}
	if parsed["library_dir"] != offlineLib {
		t.Fatalf("expected offline library_dir %q to be preserved on save, got %v", offlineLib, parsed["library_dir"])
	}

	// 2. Existing Rust v1 registry.json with repository/reference/skill_path remote_skill_sources & source group migration.
	legacyDir := filepath.Join(tmp, "legacy-data")
	writeSkillMD(t, filepath.Join(legacyDir, "skills", "s1"), "s1", "Skill 1", "", "Body 1\n")
	writeSkillMD(t, filepath.Join(legacyDir, "skills", "s2"), "s2", "Skill 2", "", "Body 2\n")
	legacyRegistry := `{
  "skills": {
    "s1": {
      "name": "s1",
      "storage_name": "s1",
      "origin": {"type": "npx", "repository": "acme/toolkit", "skill": "s1"},
      "update_available": false,
      "last_operated_at": 100
    },
    "s2": {
      "name": "s2",
      "storage_name": "s2",
      "origin": {"type": "npx", "repository": "acme/toolkit", "skill": "s2"},
      "update_available": false,
      "last_operated_at": 101
    }
  },
  "sources": {},
  "groups": [],
  "source_groups_migrated": false,
  "adopted_sources": {},
  "trigger_overrides": {},
  "remote_skill_sources": {
    "npx:acme/toolkit::s1": {
      "repository": "https://github.com/acme/toolkit",
      "reference": "main",
      "skill_path": "skills/s1"
    }
  }
}`
	writeFile(t, filepath.Join(legacyDir, "registry.json"), legacyRegistry)

	agentReg, err := agent.Load(ctx, legacyDir)
	if err != nil {
		t.Fatalf("load agents: %v", err)
	}
	legacyLib, err := library.OpenWithAgents(legacyDir, agentReg)
	if err != nil {
		t.Fatalf("open legacy library: %v", err)
	}
	if len(legacyLib.Groups()) != 1 {
		t.Fatalf("expected auto-migrated source group for 2 acme/toolkit skills, got %+v", legacyLib.Groups())
	}
	s1Rec, err := legacyLib.Record("s1")
	if err != nil {
		t.Fatalf("record s1: %v", err)
	}
	rem, ok := legacyLib.RemoteSkillSource(s1Rec)
	if !ok || rem.Repo != "https://github.com/acme/toolkit" || rem.Ref != "main" || rem.Subdir != "skills/s1" {
		t.Fatalf("expected legacy Rust RemoteSkill fields decoded, got ok=%v rem=%+v", ok, rem)
	}

	// 3. Data location migration (move to empty folder + relink project installations + location.json).
	projDir := filepath.Join(tmp, "migrated-proj")
	mustMkdir(t, projDir)
	if _, err := project.RegisterProject(legacyDir, projDir); err != nil {
		t.Fatalf("register project in legacyDir: %v", err)
	}
	if err := project.Install(ctx, agentReg, projDir, legacyLib.LibraryDir(), "s1", []domain.InstallTarget{domain.UniversalTarget}); err != nil {
		t.Fatalf("install s1 before move: %v", err)
	}

	movedDir := filepath.Join(tmp, "moved-data")
	defaultAnchor := filepath.Join(tmp, "default-anchor")
	mustMkdir(t, defaultAnchor)

	kind, report, err := config.ChangeLocationIn(ctx, agentReg, legacyDir, defaultAnchor, movedDir)
	if err != nil {
		t.Fatalf("move data location: %v", err)
	}
	if kind != config.DataFolderEmpty || len(report.StaleLinks) != 0 {
		t.Fatalf("expected clean empty move, got kind=%s stale=%v", kind, report.StaleLinks)
	}
	locTarget, err := platform.ReadLocation(defaultAnchor)
	if err != nil || !platform.SamePath(locTarget, movedDir) {
		t.Fatalf("expected location.json -> %s, got %s (err=%v)", movedDir, locTarget, err)
	}
	linkTarget, err := platform.ReadDirLink(filepath.Join(projDir, ".agents", "skills", "s1"))
	if err != nil || !platform.SamePath(linkTarget, filepath.Join(movedDir, "skills", "s1")) {
		t.Fatalf("expected relinked s1 -> %s, got %s (err=%v)", filepath.Join(movedDir, "skills", "s1"), linkTarget, err)
	}
}

func TestCoreStorageCustomPluginTriggerAndParsers(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "data")
	mustMkdir(t, filepath.Join(dataDir, "agents"))

	// Write a custom user agent plugin declaring its own trigger metadata & companion YAML.
	customPlugin := `import { defineAgent, standard } from "kitter";
export default defineAgent({
  apiVersion: 1,
  id: "custom-bot",
  name: "Custom Bot",
  trigger: {
    metadataKey: "custom-bot/manual",
    companionFile: "agents/custom-bot.yaml",
    companionYamlPath: "trigger.manual_only",
    invertBool: false,
  },
  skills: standard.skills({
    roots(ctx) { return []; },
  }),
  install: {
    project: ".custom-bot/skills",
    global: "~/.custom-bot/skills",
  },
});
`
	writeFile(t, filepath.Join(dataDir, "agents", "custom-bot.js"), customPlugin)

	reg, err := agent.Load(ctx, dataDir)
	if err != nil {
		t.Fatalf("load registry with custom plugin: %v", err)
	}
	if len(reg.Diagnostics()) != 0 {
		t.Fatalf("unexpected custom plugin diagnostics: %+v", reg.Diagnostics())
	}

	lib, err := library.OpenWithAgents(dataDir, reg)
	if err != nil {
		t.Fatalf("open library: %v", err)
	}
	srcDir := filepath.Join(tmp, "src-skill")
	writeSkillMD(t, srcDir, "delta", "Delta skill", "1.0.0", "Delta body.\n")
	if _, err := source.ImportLocal(lib, srcDir, []string{"delta"}, "", domain.LocalInstallCopy); err != nil {
		t.Fatalf("import delta: %v", err)
	}

	if err := lib.SetTriggerMode("delta", domain.TriggerManual); err != nil {
		t.Fatalf("set delta manual: %v", err)
	}
	// Verify custom plugin's companion file and metadata key were written dynamically!
	customYAMLPath := filepath.Join(lib.LibraryDir(), "delta", "agents", "custom-bot.yaml")
	rawCustom, err := os.ReadFile(customYAMLPath)
	if err != nil {
		t.Fatalf("expected custom plugin companion file to be created: %v", err)
	}
	var customDoc map[string]any
	if err := yaml.Unmarshal(rawCustom, &customDoc); err != nil {
		t.Fatalf("parse custom yaml: %v", err)
	}
	trigMap, _ := customDoc["trigger"].(map[string]any)
	if trigMap["manual_only"] != true {
		t.Fatalf("expected custom-bot.yaml trigger.manual_only=true, got %+v", customDoc)
	}
	fm, err := library.ReadFrontmatterDetails(filepath.Join(lib.LibraryDir(), "delta", "SKILL.md"))
	if err != nil {
		t.Fatalf("read delta frontmatter: %v", err)
	}
	meta, _ := fm.Fields["metadata"].(map[string]any)
	if meta["custom-bot/manual"] != true {
		t.Fatalf("expected custom-bot/manual=true in metadata, got %+v", meta)
	}

	// Switching back to FollowSkill must remove the newly created custom-bot.yaml!
	if err := lib.SetTriggerMode("delta", domain.TriggerFollowSkill); err != nil {
		t.Fatalf("restore delta FollowSkill: %v", err)
	}
	if fileExists(customYAMLPath) {
		t.Fatalf("expected custom-bot.yaml to be removed upon FollowSkill restore")
	}

	// Verify Git / skills.sh / npx / Claude marketplace parsers.
	norm, err := source.NormalizeNpxSource("npx skills add https://skills.sh/acme/tools/lint")
	if err != nil || norm != "https://skills.sh/acme/tools/lint" {
		t.Fatalf("NormalizeNpxSource failed: %q err=%v", norm, err)
	}
	tgt, err := source.ParseGitTarget(norm)
	if err != nil || tgt.Source.Repo != "https://github.com/acme/tools" || tgt.Skill != "lint" {
		t.Fatalf("ParseGitTarget skills.sh failed: %+v err=%v", tgt, err)
	}
	ghTree, err := source.ParseGitTarget("https://github.com/acme/tools/tree/v2/packages/skills")
	if err != nil || ghTree.Source.Repo != "https://github.com/acme/tools" || ghTree.Source.Ref != "v2" || ghTree.Source.Subdir != "packages/skills" {
		t.Fatalf("ParseGitTarget GitHub tree failed: %+v err=%v", ghTree, err)
	}
	pluginName, err := source.NormalizeClaudePlugin("claude plugin install my-pack@market")
	if err != nil || pluginName != "my-pack@market" {
		t.Fatalf("NormalizeClaudePlugin failed: %q err=%v", pluginName, err)
	}
	pluginDir := filepath.Join(tmp, "claude-pack")
	writeSkillMD(t, filepath.Join(pluginDir, "skills", "epsilon"), "epsilon", "Marketplace skill", "1.0.0", "Hi.\n")
	cScan, err := source.ScanClaudeDir(pluginName, pluginDir)
	if err != nil || len(cScan.Skills()) != 1 || cScan.Skills()[0].Name != "epsilon" {
		t.Fatalf("ScanClaudeDir failed: err=%v skills=%+v", err, cScan)
	}
	if sum, err := cScan.ImportAll(lib, "Marketplace", domain.LocalInstallCopy); err != nil || sum.Added != 1 {
		t.Fatalf("import claude marketplace skill failed: sum=%+v err=%v", sum, err)
	}
}

func assertTriggerState(t *testing.T, skillDir string, expectManual bool) {
	t.Helper()
	fm, err := library.ReadFrontmatterDetails(filepath.Join(skillDir, "SKILL.md"))
	if err != nil {
		t.Fatalf("read frontmatter: %v", err)
	}
	if fm.Fields["disable-model-invocation"] != expectManual {
		t.Fatalf("expected disable-model-invocation=%v, got %v", expectManual, fm.Fields["disable-model-invocation"])
	}
	meta, _ := fm.Fields["metadata"].(map[string]any)
	if meta["opencode/autoinvoke"] != !expectManual {
		t.Fatalf("expected metadata[opencode/autoinvoke]=%v, got %v", !expectManual, meta["opencode/autoinvoke"])
	}
	raw, err := os.ReadFile(filepath.Join(skillDir, "agents", "openai.yaml"))
	if err != nil {
		t.Fatalf("read agents/openai.yaml: %v", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal openai.yaml: %v", err)
	}
	policy, _ := doc["policy"].(map[string]any)
	if policy["allow_implicit_invocation"] != !expectManual {
		t.Fatalf("expected policy.allow_implicit_invocation=%v, got %v", !expectManual, policy["allow_implicit_invocation"])
	}
}

func writeSkillMD(t *testing.T, dir, name, desc, version, body string) {
	t.Helper()
	mustMkdir(t, dir)
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + name + "\n")
	b.WriteString("description: " + desc + "\n")
	if version != "" {
		b.WriteString("metadata:\n  version: \"" + version + "\"\n")
	}
	b.WriteString("---\n")
	b.WriteString(body)
	writeFile(t, filepath.Join(dir, "SKILL.md"), b.String())
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	mustMkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func mustMkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func jsonQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func initGitRepo(t *testing.T, ctx context.Context, dir string) {
	t.Helper()
	mustMkdir(t, dir)
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@kitter.local"},
		{"config", "user.name", "Kitter Test"},
	} {
		if _, err := platform.RunGit(ctx, dir, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
}

func gitCommitAll(t *testing.T, ctx context.Context, dir, msg string) {
	t.Helper()
	if _, err := platform.RunGit(ctx, dir, "add", "."); err != nil {
		t.Fatalf("git add: %v", err)
	}
	if _, err := platform.RunGit(ctx, dir, "commit", "-m", msg); err != nil {
		t.Fatalf("git commit: %v", err)
	}
}
