package e2e

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/what1f/kitter/internal/core/adoption"
	"github.com/what1f/kitter/internal/core/effective"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/core/updater"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

func writeSkillFixture(t *testing.T, dir, name, description string, extraFrontmatter string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + name + "\n")
	if description != "" {
		b.WriteString("description: " + description + "\n")
	}
	if extraFrontmatter != "" {
		b.WriteString(extraFrontmatter)
		if !strings.HasSuffix(extraFrontmatter, "\n") {
			b.WriteString("\n")
		}
	}
	b.WriteString("---\n\nBody for " + name + ".\n")
	manifest := filepath.Join(dir, "SKILL.md")
	if err := os.WriteFile(manifest, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("write %s: %v", manifest, err)
	}
	return manifest
}

func TestCoreEngineEffectivePipeline(t *testing.T) {
	ctx := context.Background()
	reg, err := agent.Load(ctx, "")
	if err != nil {
		t.Fatalf("agent.Load: %v", err)
	}
	if diags := reg.Diagnostics(); len(diags) != 0 {
		t.Fatalf("unexpected builtin diagnostics: %+v", diags)
	}

	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	repo := filepath.Join(tmp, "repo")
	project := filepath.Join(repo, "app")
	libDir := filepath.Join(tmp, "library")
	for _, d := range []string{home, filepath.Join(repo, ".git"), project, libDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	// 1. Managed skill in library symlinked into project .agents/skills.
	libSkill := filepath.Join(libDir, "managed-skill")
	writeSkillFixture(t, libSkill, "managed-skill", "Managed from Kitter library", "")
	projManagedLink := filepath.Join(project, ".agents", "skills", "managed-skill")
	if err := platform.CreateDirLink(libSkill, projManagedLink); err != nil {
		t.Fatalf("CreateDirLink managed-skill: %v", err)
	}

	// 2. Colliding skill in both project and user roots to verify firstWins vs keepAll.
	writeSkillFixture(t, filepath.Join(project, ".agents", "skills", "shared-skill"), "shared-skill", "Project version wins", "")
	writeSkillFixture(t, filepath.Join(home, ".agents", "skills", "shared-skill"), "shared-skill", "User version", "")

	// 3. Manual-only skill (must not count toward IncludedCount).
	writeSkillFixture(t, filepath.Join(project, ".agents", "skills", "manual-skill"), "manual-skill", "Manual trigger only", "disable-model-invocation: true")

	// 4. User-only skill.
	writeSkillFixture(t, filepath.Join(home, ".agents", "skills", "user-only"), "user-only", "Available globally", "")

	// 5. .ignore test for pi (RespectIgnoreFiles: true).
	piSkills := filepath.Join(project, ".pi", "skills")
	writeSkillFixture(t, filepath.Join(piSkills, "kept-pi"), "kept-pi", "Visible to pi", "")
	writeSkillFixture(t, filepath.Join(piSkills, "ignored-pi"), "ignored-pi", "Ignored by .ignore", "")
	if err := os.WriteFile(filepath.Join(piSkills, ".ignore"), []byte("ignored-pi/\n"), 0o644); err != nil {
		t.Fatalf("write .ignore: %v", err)
	}

	eng := effective.New(reg)
	envLookup := func(string) (string, bool) { return "", false }

	// Evaluate all 16 built-in plugins in parallel (also exercises -race).
	res, err := eng.Evaluate(ctx, effective.EvalOptions{
		HomeDir:    home,
		ProjectDir: project,
		LibraryDir: libDir,
		View:       effective.ViewAll,
		Parallel:   true,
		EnvLookup:  envLookup,
	})
	if err != nil {
		t.Fatalf("Evaluate(ViewAll): %v", err)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("expected 0 diagnostics across 16 builtin plugins, got %+v", res.Diagnostics)
	}
	if len(res.Estimates) != 16 {
		t.Fatalf("expected 16 agent estimates, got %d", len(res.Estimates))
	}

	byID := make(map[domain.AgentID]domain.AgentContextEstimate, len(res.Estimates))
	for _, est := range res.Estimates {
		byID[est.AgentID] = est
		cat := res.RenderedCatalogs[est.AgentID]
		if est.CatalogBytes != len(cat) {
			t.Fatalf("%s: CatalogBytes=%d, len(catalog)=%d", est.AgentID, est.CatalogBytes, len(cat))
		}
		if est.EstimatedTokens != effective.ApproxTokenCount(cat) {
			t.Fatalf("%s: EstimatedTokens=%d, want %d", est.AgentID, est.EstimatedTokens, effective.ApproxTokenCount(cat))
		}
	}

	// Cursor uses collision=firstWins and standard XML catalog.
	cursorEst := byID["cursor"]
	if cursorEst.EstimatedTokens <= 0 {
		t.Fatalf("expected positive tokens for cursor, got %d", cursorEst.EstimatedTokens)
	}
	var sawManaged, sawSharedProj, sawManual, sawUserOnly bool
	sharedCount := 0
	for _, sk := range cursorEst.Skills {
		switch sk.Name {
		case "managed-skill":
			sawManaged = true
			if !sk.Managed {
				t.Errorf("managed-skill should be marked Managed=true")
			}
		case "shared-skill":
			sharedCount++
			if sk.Description == "Project version wins" {
				sawSharedProj = true
			}
		case "manual-skill":
			sawManual = true
			if sk.Visibility != domain.VisibilityManualOnly {
				t.Errorf("manual-skill visibility = %q, want manualOnly", sk.Visibility)
			}
		case "user-only":
			sawUserOnly = true
			if sk.Scope != domain.ScopeUser {
				t.Errorf("user-only scope = %q, want user", sk.Scope)
			}
		}
	}
	if !sawManaged || !sawSharedProj || !sawManual || !sawUserOnly {
		t.Fatalf("cursor missing expected skills: managed=%v sharedProj=%v manual=%v userOnly=%v",
			sawManaged, sawSharedProj, sawManual, sawUserOnly)
	}
	if sharedCount != 1 {
		t.Fatalf("cursor (firstWins) should collapse shared-skill to 1 entry, got %d", sharedCount)
	}
	// manual-skill is excluded from IncludedCount.
	if cursorEst.IncludedCount != 3 {
		t.Fatalf("cursor IncludedCount = %d, want 3 (managed-skill, shared-skill, user-only)", cursorEst.IncludedCount)
	}
	if !strings.Contains(res.RenderedCatalogs["cursor"], "<available_skills>") {
		t.Fatalf("cursor catalog should render XML, got:\n%s", res.RenderedCatalogs["cursor"])
	}

	// Pi honors .ignore files and renders custom catalog with <location>.
	piEst := byID["pi"]
	var sawKeptPi, sawIgnoredPi bool
	for _, sk := range piEst.Skills {
		if sk.Name == "kept-pi" {
			sawKeptPi = true
		}
		if sk.Name == "ignored-pi" {
			sawIgnoredPi = true
		}
	}
	if !sawKeptPi || sawIgnoredPi {
		t.Fatalf("pi ignore check failed: kept=%v ignored=%v", sawKeptPi, sawIgnoredPi)
	}

	// Verify ViewProject vs ViewGlobal.
	projRes, err := eng.Evaluate(ctx, effective.EvalOptions{
		HomeDir:    home,
		ProjectDir: project,
		LibraryDir: libDir,
		View:       effective.ViewProject,
		AgentIDs:   []string{"cursor"},
		EnvLookup:  envLookup,
	})
	if err != nil {
		t.Fatalf("Evaluate(ViewProject): %v", err)
	}
	for _, sk := range projRes.Estimates[0].Skills {
		if sk.Scope != domain.ScopeLocal && sk.Scope != domain.ScopeRepository {
			t.Fatalf("ViewProject leaked non-project skill %q (scope=%q)", sk.Name, sk.Scope)
		}
	}

	globRes, err := eng.Evaluate(ctx, effective.EvalOptions{
		HomeDir:    home,
		ProjectDir: project,
		LibraryDir: libDir,
		View:       effective.ViewGlobal,
		AgentIDs:   []string{"cursor"},
		EnvLookup:  envLookup,
	})
	if err != nil {
		t.Fatalf("Evaluate(ViewGlobal): %v", err)
	}
	for _, sk := range globRes.Estimates[0].Skills {
		if sk.Name == "managed-skill" || sk.Name == "manual-skill" {
			t.Fatalf("ViewGlobal leaked project skill %q", sk.Name)
		}
	}

	// Verify custom plugin with builtins + lastWins collision + custom catalog.render.
	customPlugin := agent.PluginSource{
		ID:   "synth",
		Name: "synth.js",
		Code: `
			import { defineAgent, standard } from "kitter";
			export default defineAgent({
				apiVersion: 1,
				id: "synth",
				name: "Synth Agent",
				skills: standard.skills({
					roots: ctx => [{ path: ctx.path(".agents/skills", ctx.cwd), scope: "repository" }],
					builtins: () => [{ id: "shared-skill", name: "shared-skill", description: "Builtin baseline" }],
					collision: "lastWins",
					catalog: {
						render: entries => ({
							text: entries.map(e => e.name + ":" + e.description).join("\n"),
							included: entries.length,
						}),
					},
				}),
			});
		`,
	}
	customReg := agent.LoadCustom(ctx, reg.Executor(), []agent.PluginSource{customPlugin}, nil, nil)
	customEng := effective.New(customReg)
	customRes, err := customEng.Evaluate(ctx, effective.EvalOptions{
		HomeDir:    home,
		ProjectDir: project,
		View:       effective.ViewAll,
		EnvLookup:  envLookup,
	})
	if err != nil || len(customRes.Diagnostics) != 0 {
		t.Fatalf("custom plugin eval failed: err=%v diags=%+v", err, customRes.Diagnostics)
	}
	var synthSharedDesc string
	for _, sk := range customRes.Estimates[0].Skills {
		if sk.Name == "shared-skill" {
			synthSharedDesc = sk.Description
		}
	}
	if synthSharedDesc != "Project version wins" {
		t.Fatalf("lastWins should replace builtin with project skill, got desc=%q", synthSharedDesc)
	}
}

type testSkillLinker struct {
	home string
	reg  *agent.Registry
}

func (l *testSkillLinker) targetRoot(ctx context.Context, project string, target domain.InstallTarget) (string, bool) {
	if target.IsUniversal() {
		return filepath.Join(project, ".agents", "skills"), true
	}
	def, ok := l.reg.Agent(string(target))
	if !ok {
		return "", false
	}
	if platform.SamePath(project, l.home) {
		p, ok, diag := l.reg.Executor().InstallGlobal(ctx, def, l.home)
		return p, diag == nil && ok
	}
	p, ok, diag := l.reg.Executor().InstallProject(ctx, def, project, l.home)
	return p, diag == nil && ok
}

func (l *testSkillLinker) InstallToProject(ctx context.Context, project string, skill domain.SkillSummary, targets []domain.InstallTarget) error {
	for _, target := range targets {
		root, ok := l.targetRoot(ctx, project, target)
		if !ok {
			continue
		}
		link := filepath.Join(root, skill.Record.Name)
		if err := platform.CreateDirLink(skill.Path, link); err != nil {
			return err
		}
	}
	return nil
}

func (l *testSkillLinker) RemoveFromProject(ctx context.Context, project string, skill domain.SkillSummary, targets []domain.InstallTarget) error {
	for _, target := range targets {
		root, ok := l.targetRoot(ctx, project, target)
		if !ok {
			continue
		}
		link := filepath.Join(root, skill.Record.Name)
		if isLink, err := platform.IsDirLink(link); err == nil && isLink {
			if err := platform.RemoveDirLink(link); err != nil {
				return err
			}
		}
	}
	return nil
}

func (l *testSkillLinker) HasSkill(ctx context.Context, project string, skill domain.SkillSummary, target domain.InstallTarget) bool {
	root, ok := l.targetRoot(ctx, project, target)
	if !ok {
		return false
	}
	link := filepath.Join(root, skill.Record.Name)
	return platform.SamePath(link, skill.Path)
}

func TestCoreEnginePresetLifecycle(t *testing.T) {
	ctx := context.Background()
	reg, err := agent.Load(ctx, "")
	if err != nil {
		t.Fatalf("agent.Load: %v", err)
	}

	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "data")
	home := filepath.Join(tmp, "home")
	project := filepath.Join(tmp, "project")
	libDir := filepath.Join(tmp, "library")
	for _, d := range []string{dataDir, home, project, libDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	t.Setenv("KITTER_USER_HOME", home)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))

	skillA := filepath.Join(libDir, "alpha")
	skillB := filepath.Join(libDir, "beta")
	writeSkillFixture(t, skillA, "alpha", "Alpha skill", "")
	writeSkillFixture(t, skillB, "beta", "Beta skill", "")
	skills := []domain.SkillSummary{
		{Path: skillA, Record: domain.SkillRecord{Name: "alpha", StorageName: "alpha"}},
		{Path: skillB, Record: domain.SkillRecord{Name: "beta", StorageName: "beta"}},
	}

	// Pre-install skillB manually in project so uninstall must NOT remove non-owned skillB.
	preExistingLink := filepath.Join(project, ".agents", "skills", "beta")
	if err := platform.CreateDirLink(skillB, preExistingLink); err != nil {
		t.Fatalf("CreateDirLink pre-existing: %v", err)
	}

	linker := &testSkillLinker{home: home, reg: reg}
	store, err := preset.Open(dataDir, reg, linker)
	if err != nil {
		t.Fatalf("preset.Open: %v", err)
	}
	store.WithHomeDir(home)

	// CRUD: Create -> Rename -> AddSkills -> ReorderSkills
	p, err := store.Create("Backend Kit")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := store.Rename(p.ID, "Go Backend Kit"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if err := store.AddSkills(p.ID, []string{"alpha", "beta"}); err != nil {
		t.Fatalf("AddSkills: %v", err)
	}
	if err := store.ReorderSkills(p.ID, []string{"beta", "alpha"}); err != nil {
		t.Fatalf("ReorderSkills: %v", err)
	}
	gotPreset, err := store.Resolve("Go Backend Kit")
	if err != nil || len(gotPreset.Skills) != 2 || gotPreset.Skills[0] != "beta" || gotPreset.Skills[1] != "alpha" {
		t.Fatalf("unexpected preset after reorder: %+v err=%v", gotPreset, err)
	}

	// AGENTS.md + nested instruction file tree
	if err := store.SetAgentsMD(p.ID, "Always run go test -race."); err != nil {
		t.Fatalf("SetAgentsMD: %v", err)
	}
	if err := store.SetFile(p.ID, "docs/style/go.md", []byte("Use gofmt.\n")); err != nil {
		t.Fatalf("SetFile go.md: %v", err)
	}
	if err := store.SetFile(p.ID, "docs/perf.md", []byte("Profile first.\n")); err != nil {
		t.Fatalf("SetFile perf.md: %v", err)
	}
	if err := store.MoveFile(p.ID, "docs/perf.md", "docs/deep/perf.md"); err != nil {
		t.Fatalf("MoveFile: %v", err)
	}
	files, err := store.ListFiles(p.ID)
	if err != nil || len(files) != 2 || files[0] != "docs/deep/perf.md" || files[1] != "docs/style/go.md" {
		t.Fatalf("ListFiles = %v, err=%v", files, err)
	}

	// Pre-populate project AGENTS.md with user text.
	projAgentsMD := filepath.Join(project, "AGENTS.md")
	if err := os.WriteFile(projAgentsMD, []byte("# User Project Notes\nKeep this intact.\n"), 0o644); err != nil {
		t.Fatalf("write project AGENTS.md: %v", err)
	}

	// Install into project.
	report, err := store.Install(ctx, p.ID, project, []domain.InstallTarget{domain.UniversalTarget}, skills)
	if err != nil {
		t.Fatalf("Install project: %v", err)
	}
	// Only alpha should be newly installed; beta was already linked.
	if report.Installed != 1 {
		t.Fatalf("Install report.Installed = %d, want 1", report.Installed)
	}

	mdBytes, err := os.ReadFile(projAgentsMD)
	if err != nil {
		t.Fatalf("read project AGENTS.md: %v", err)
	}
	mdText := string(mdBytes)
	if !strings.Contains(mdText, "# User Project Notes") ||
		!strings.Contains(mdText, preset.StartMarker(p.ID)) ||
		!strings.Contains(mdText, "Always run go test -race.") ||
		!strings.Contains(mdText, preset.EndMarker(p.ID)) {
		t.Fatalf("project AGENTS.md missing user text or managed block:\n%s", mdText)
	}

	// Install into global scope using agents with global instructions (codex & claude-code resolved dynamically via Registry).
	globalCodexMD := filepath.Join(home, ".codex", "AGENTS.md")
	if err := os.MkdirAll(filepath.Dir(globalCodexMD), 0o755); err != nil {
		t.Fatalf("mkdir codex home: %v", err)
	}
	if err := os.WriteFile(globalCodexMD, []byte("# My Global Codex Rules\n"), 0o644); err != nil {
		t.Fatalf("write global codex AGENTS.md: %v", err)
	}
	if _, err := store.Install(ctx, p.ID, home, []domain.InstallTarget{"codex", "claude-code"}, skills); err != nil {
		t.Fatalf("Install global: %v", err)
	}
	codexGlobalText, err := os.ReadFile(globalCodexMD)
	if err != nil {
		t.Fatalf("read global codex AGENTS.md: %v", err)
	}
	if !strings.Contains(string(codexGlobalText), "# My Global Codex Rules") ||
		!strings.Contains(string(codexGlobalText), preset.StartMarker(p.ID)) {
		t.Fatalf("global codex AGENTS.md missing expected content:\n%s", string(codexGlobalText))
	}
	claudeGlobalMD := filepath.Join(home, ".claude", "CLAUDE.md")
	claudeGlobalText, err := os.ReadFile(claudeGlobalMD)
	if err != nil || !strings.Contains(string(claudeGlobalText), preset.StartMarker(p.ID)) {
		t.Fatalf("global claude CLAUDE.md missing managed block: err=%v text=%q", err, string(claudeGlobalText))
	}

	// Trigger file conflicts: modify both owned files locally, then update preset content.
	if err := os.WriteFile(filepath.Join(project, "docs/style/go.md"), []byte("User custom style.\n"), 0o644); err != nil {
		t.Fatalf("modify go.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs/deep/perf.md"), []byte("User custom perf.\n"), 0o644); err != nil {
		t.Fatalf("modify perf.md: %v", err)
	}
	if err := store.SetFile(p.ID, "docs/style/go.md", []byte("Use gofmt v2.\n")); err != nil {
		t.Fatalf("update preset go.md: %v", err)
	}

	// Sync without decisions must return *domain.FileConflictError.
	_, syncErr := store.Sync(ctx, p.ID, project, skills, nil)
	var conflictErr *domain.FileConflictError
	if !errors.As(syncErr, &conflictErr) {
		t.Fatalf("expected *domain.FileConflictError, got %v", syncErr)
	}
	if len(conflictErr.Paths) != 2 {
		t.Fatalf("expected 2 conflicted paths, got %v", conflictErr.Paths)
	}

	// Resolve: Overwrite go.md, Skip perf.md.
	decisions := preset.FileDecisions{
		"docs/style/go.md":  domain.FileDecisionOverwrite,
		"docs/deep/perf.md": domain.FileDecisionSkip,
	}
	if _, err := store.Sync(ctx, p.ID, project, skills, decisions); err != nil {
		t.Fatalf("Sync with decisions: %v", err)
	}
	gotGo, _ := os.ReadFile(filepath.Join(project, "docs/style/go.md"))
	gotPerf, _ := os.ReadFile(filepath.Join(project, "docs/deep/perf.md"))
	if string(gotGo) != "Use gofmt v2.\n" {
		t.Fatalf("overwritten go.md = %q, want preset v2", string(gotGo))
	}
	if string(gotPerf) != "User custom perf.\n" {
		t.Fatalf("skipped perf.md = %q, want user edit preserved", string(gotPerf))
	}

	// Reload from presets.json to ensure JSON roundtrip fidelity.
	reloaded, err := preset.Open(dataDir, reg, linker)
	if err != nil {
		t.Fatalf("reopen preset store: %v", err)
	}
	reloaded.WithHomeDir(home)

	// Uninstall from project: owned alpha removed, pre-existing beta untouched,
	// unmodified go.md removed, user-modified perf.md untouched, user AGENTS.md preserved.
	if _, err := reloaded.Uninstall(ctx, p.ID, project, skills); err != nil {
		t.Fatalf("Uninstall project: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(project, ".agents", "skills", "alpha")); !os.IsNotExist(err) {
		t.Fatalf("owned skill alpha link should be removed")
	}
	if !platform.SamePath(preExistingLink, skillB) {
		t.Fatalf("non-owned pre-existing skill beta link should remain intact")
	}
	if _, err := os.Stat(filepath.Join(project, "docs/style/go.md")); !os.IsNotExist(err) {
		t.Fatalf("unmodified owned go.md should be removed on uninstall")
	}
	if gotPerfAfter, err := os.ReadFile(filepath.Join(project, "docs/deep/perf.md")); err != nil || string(gotPerfAfter) != "User custom perf.\n" {
		t.Fatalf("user-modified perf.md should remain intact on uninstall: err=%v text=%q", err, string(gotPerfAfter))
	}
	afterMD, err := os.ReadFile(projAgentsMD)
	if err != nil {
		t.Fatalf("user AGENTS.md should still exist: %v", err)
	}
	if !strings.Contains(string(afterMD), "# User Project Notes") || strings.Contains(string(afterMD), preset.StartMarker(p.ID)) {
		t.Fatalf("uninstall should remove only preset block from AGENTS.md, got:\n%s", string(afterMD))
	}

	// Uninstall from global: user codex AGENTS.md preserved, empty claude CLAUDE.md removed.
	if _, err := reloaded.Uninstall(ctx, p.ID, home, skills); err != nil {
		t.Fatalf("Uninstall global: %v", err)
	}
	afterCodex, err := os.ReadFile(globalCodexMD)
	if err != nil || !strings.Contains(string(afterCodex), "# My Global Codex Rules") || strings.Contains(string(afterCodex), preset.StartMarker(p.ID)) {
		t.Fatalf("global codex AGENTS.md should keep user text without preset block: err=%v text=%q", err, string(afterCodex))
	}
	if _, err := os.Stat(claudeGlobalMD); !os.IsNotExist(err) {
		t.Fatalf("global claude CLAUDE.md with no user text should be deleted on uninstall")
	}
}

func TestCoreEngineAdoptionScanAndAdopt(t *testing.T) {
	ctx := context.Background()
	reg, err := agent.Load(ctx, "")
	if err != nil {
		t.Fatalf("agent.Load: %v", err)
	}

	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	project := filepath.Join(tmp, "project")
	libDir := filepath.Join(tmp, "library")
	externalSrc := filepath.Join(tmp, "external-src")
	aliasTarget := filepath.Join(tmp, "alias-root")
	pluginRoot := filepath.Join(tmp, "native-plugin-skills")
	for _, d := range []string{home, project, libDir, externalSrc, aliasTarget, pluginRoot} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	// 1. Direct skill inside project/.agents/skills.
	writeSkillFixture(t, filepath.Join(project, ".agents", "skills", "direct-skill"), "direct-skill", "Directly installed", "")

	// 2. Link skill inside project/.cursor/skills -> pointing to externalSrc/linked-skill.
	linkedSource := filepath.Join(externalSrc, "linked-skill")
	writeSkillFixture(t, linkedSource, "linked-skill", "Symlinked from external folder", "")
	cursorLink := filepath.Join(project, ".cursor", "skills", "linked-skill")
	if err := platform.CreateDirLink(linkedSource, cursorLink); err != nil {
		t.Fatalf("CreateDirLink cursorLink: %v", err)
	}

	// 3. Alias skill: project/.claude/skills is itself a symlink to aliasTarget.
	writeSkillFixture(t, filepath.Join(aliasTarget, "aliased-skill"), "aliased-skill", "Inside symlinked root", "")
	if err := platform.CreateDirLink(aliasTarget, filepath.Join(project, ".claude", "skills")); err != nil {
		t.Fatalf("CreateDirLink alias root: %v", err)
	}

	// 4. Plugin-contributed skill observed via PluginRoots.
	writeSkillFixture(t, filepath.Join(pluginRoot, "plugin-skill"), "plugin-skill", "From native plugin", "")

	// 5. Already-managed skill in library (also linked in home/.agents/skills).
	managedDir := filepath.Join(libDir, "already-managed")
	writeSkillFixture(t, managedDir, "already-managed", "Already in library", "")
	if err := platform.CreateDirLink(managedDir, filepath.Join(home, ".agents", "skills", "already-managed")); err != nil {
		t.Fatalf("CreateDirLink already-managed: %v", err)
	}

	// 6. Decoy skills placed inside plugin cache directories declared via adoption.ignoreDirs.
	writeSkillFixture(t, filepath.Join(home, ".claude", "plugins", "cache", "skills", "decoy-claude"), "decoy-claude", "Must be ignored", "")
	writeSkillFixture(t, filepath.Join(home, ".codex", "plugins", "skills", "decoy-codex"), "decoy-codex", "Must be ignored", "")
	writeSkillFixture(t, filepath.Join(home, ".pi", "agent", "extensions", "skills", "decoy-pi"), "decoy-pi", "Must be ignored", "")
	writeSkillFixture(t, filepath.Join(project, ".opencode", "plugins", "skills", "decoy-opencode"), "decoy-opencode", "Must be ignored", "")

	scanner := adoption.NewScanner(reg)

	// Verify context cancellation.
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := scanner.Scan(cancelCtx, adoption.ScanOptions{HomeDir: home, LibraryDir: libDir}); !errors.Is(err, domain.ErrCanceled) {
		t.Fatalf("expected ErrCanceled on canceled context, got %v", err)
	}

	managed := []domain.SkillSummary{
		{
			Path: managedDir,
			Record: domain.SkillRecord{
				Name:        "already-managed",
				StorageName: "already-managed",
				Origin: domain.SkillOrigin{
					Type: domain.OriginLocal,
					Path: managedDir,
				},
			},
		},
	}

	scanRes, err := scanner.Scan(ctx, adoption.ScanOptions{
		HomeDir:     home,
		Projects:    []string{project},
		LibraryDir:  libDir,
		Managed:     managed,
		PluginRoots: []string{pluginRoot},
	})
	if err != nil {
		t.Fatalf("adoption.Scan: %v", err)
	}

	byName := make(map[string]domain.AdoptionCandidate, len(scanRes.Candidates))
	for _, c := range scanRes.Candidates {
		byName[c.Name] = c
	}

	for _, decoy := range []string{"decoy-claude", "decoy-codex", "decoy-pi", "decoy-opencode"} {
		if _, found := byName[decoy]; found {
			t.Fatalf("plugin cache decoy %q should have been ignored via AllAdoptionIgnoreDirs()", decoy)
		}
	}
	if _, found := byName["already-managed"]; found {
		t.Fatalf("library-managed skill should not appear as unmanaged candidate")
	}

	checkRefKind := func(name string, want domain.ReferenceKind) domain.AdoptionCandidate {
		t.Helper()
		c, ok := byName[name]
		if !ok {
			t.Fatalf("expected candidate %q in %+v", name, scanRes.Candidates)
		}
		if len(c.References) == 0 || c.References[0].Kind != want {
			t.Fatalf("candidate %q refs = %+v, want kind %q", name, c.References, want)
		}
		return c
	}
	directCand := checkRefKind("direct-skill", domain.ReferenceDirect)
	linkCand := checkRefKind("linked-skill", domain.ReferenceLink)
	checkRefKind("aliased-skill", domain.ReferenceAlias)
	checkRefKind("plugin-skill", domain.ReferencePlugin)

	// Adopt direct-skill and linked-skill into library.
	importer := adoption.LibraryImporterFunc(func(_ context.Context, req adoption.ImportRequest) (adoption.ImportResult, error) {
		dest := filepath.Join(libDir, req.Candidate.Name)
		if err := platform.CopyDirRecursive(req.Candidate.Source, dest); err != nil {
			return adoption.ImportResult{}, err
		}
		return adoption.ImportResult{
			StorageName: req.Candidate.Name,
			LibraryPath: dest,
		}, nil
	})
	adoptReport, err := adoption.Adopt(ctx, scanRes, []domain.AdoptionCandidate{directCand, linkCand}, importer)
	if err != nil {
		t.Fatalf("adoption.Adopt: %v", err)
	}
	if len(adoptReport.Failures) != 0 {
		t.Fatalf("unexpected adopt failures: %+v", adoptReport.Failures)
	}
	if len(adoptReport.Adopted) != 2 || adoptReport.RelinkedCount != 1 {
		t.Fatalf("adoptReport = %+v, want 2 adopted and 1 relinked", adoptReport)
	}

	// Verify cursorLink now points into libraryDir/linked-skill!
	newTarget, err := platform.ReadDirLink(cursorLink)
	if err != nil {
		t.Fatalf("ReadDirLink after adopt: %v", err)
	}
	wantTarget := filepath.Join(libDir, "linked-skill")
	if !platform.SamePath(newTarget, wantTarget) {
		t.Fatalf("relinked cursorLink target = %q, want %q", newTarget, wantTarget)
	}
	// Verify direct-skill remains a real directory (not replaced).
	if isLink, _ := platform.IsDirLink(filepath.Join(project, ".agents", "skills", "direct-skill")); isLink {
		t.Fatalf("Direct reference must never be replaced with a symlink")
	}
}

func TestCoreEngineUpdater(t *testing.T) {
	ctx := context.Background()

	// Build real .tar.gz and .zip CLI archives in memory.
	newBinContent := []byte("#!/bin/sh\necho kitter-v2.5.0\n")
	tarGzBytes := buildTestTarGz(t, "kitter", newBinContent)
	tarGzDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(tarGzBytes))

	winBinContent := []byte("MZ-kitter-v2.5.0-windows")
	zipBytes := buildTestZip(t, "kitter.exe", winBinContent)
	zipDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(zipBytes))

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":     "v2.5.0",
				"name":         "Kitter v2.5.0",
				"body":         "## Changelog\r\n- Pure Go core engine\r\n- Atomic CLI self-update\r\n",
				"html_url":     srv.URL + "/releases/tag/v2.5.0",
				"published_at": "2026-12-12T00:00:00Z",
				"assets": []map[string]any{
					{
						"name":                 "Kitter-2.5.0-cli-macos-arm64.tar.gz",
						"browser_download_url": srv.URL + "/assets/cli-macos.tar.gz",
						"size":                 len(tarGzBytes),
						"digest":               tarGzDigest,
					},
					{
						"name":                 "Kitter-2.5.0-cli-windows-x86_64.zip",
						"browser_download_url": srv.URL + "/assets/cli-windows.zip",
						"size":                 len(zipBytes),
						"digest":               zipDigest,
					},
					{
						"name":                 "Kitter-2.5.0-macos-arm64.dmg",
						"browser_download_url": srv.URL + "/assets/desktop.dmg",
						"size":                 128,
					},
				},
			})
		case "/assets/cli-macos.tar.gz":
			_, _ = w.Write(tarGzBytes)
		case "/assets/cli-windows.zip":
			_, _ = w.Write(zipBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := updater.NewClient(updater.WithEndpoint(srv.URL + "/releases/latest"))
	rel, err := client.CheckLatest(ctx)
	if err != nil {
		t.Fatalf("CheckLatest: %v", err)
	}
	if rel.Version != "2.5.0" || rel.TagName != "v2.5.0" {
		t.Fatalf("unexpected release version: %+v", rel)
	}
	if !strings.Contains(rel.Notes, "Pure Go core engine") || strings.Contains(rel.Notes, "\r") {
		t.Fatalf("unexpected normalized release notes: %q", rel.Notes)
	}

	// Version comparison checks.
	if !updater.HasUpdate("2.4.9", rel) || updater.HasUpdate("2.5.0", rel) || updater.HasUpdate("2.6.0", rel) {
		t.Fatalf("HasUpdate semantics mismatch")
	}
	if cmp, err := updater.CompareVersions("2.5.0-beta.1", "2.5.0"); err != nil || cmp >= 0 {
		t.Fatalf("prerelease should sort below stable: cmp=%d err=%v", cmp, err)
	}

	// Asset matching checks.
	if _, err := updater.MatchDesktopAsset(rel, "darwin", "arm64"); err != nil {
		t.Fatalf("MatchDesktopAsset darwin/arm64: %v", err)
	}

	// Atomic CLI self-update with tar.gz.
	tmp := t.TempDir()
	unixBin := filepath.Join(tmp, "kitter")
	if err := os.WriteFile(unixBin, []byte("old-binary"), 0o755); err != nil {
		t.Fatalf("write old binary: %v", err)
	}
	var sawDownloading, sawInstalling bool
	err = client.UpdateCLIAt(ctx, rel, unixBin, "darwin", "arm64", func(p updater.Progress) {
		if p.Stage == "downloading" && p.Done > 0 {
			sawDownloading = true
		}
		if p.Stage == "installing" {
			sawInstalling = true
		}
	})
	if err != nil {
		t.Fatalf("UpdateCLIAt tar.gz: %v", err)
	}
	if !sawDownloading || !sawInstalling {
		t.Fatalf("expected downloading & installing progress callbacks, got dl=%v inst=%v", sawDownloading, sawInstalling)
	}
	gotBin, err := os.ReadFile(unixBin)
	if err != nil || !bytes.Equal(gotBin, newBinContent) {
		t.Fatalf("updated unix binary mismatch: err=%v got=%q", err, string(gotBin))
	}

	// Atomic CLI self-update with zip (windows asset).
	winBin := filepath.Join(tmp, "kitter.exe")
	if err := os.WriteFile(winBin, []byte("old-win-binary"), 0o755); err != nil {
		t.Fatalf("write old win binary: %v", err)
	}
	if err := client.UpdateCLIAt(ctx, rel, winBin, "windows", "amd64", nil); err != nil {
		t.Fatalf("UpdateCLIAt zip: %v", err)
	}
	gotWinBin, err := os.ReadFile(winBin)
	if err != nil || !bytes.Equal(gotWinBin, winBinContent) {
		t.Fatalf("updated win binary mismatch: err=%v got=%q", err, string(gotWinBin))
	}
}

func buildTestTarGz(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{
		Name: name,
		Mode: 0o755,
		Size: int64(len(content)),
	}); err != nil {
		t.Fatalf("tar WriteHeader: %v", err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatalf("tar Write: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar Close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip Close: %v", err)
	}
	return buf.Bytes()
}

func buildTestZip(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fw, err := zw.Create(name)
	if err != nil {
		t.Fatalf("zip Create: %v", err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatalf("zip Write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip Close: %v", err)
	}
	return buf.Bytes()
}

func TestJimuPluginEffectiveSkillsE2E(t *testing.T) {
	ctx := context.Background()
	reg, err := agent.Load(ctx, "")
	if err != nil {
		t.Fatalf("agent.Load: %v", err)
	}
	def, ok := reg.Agent("jimu")
	if !ok {
		t.Fatal("missing built-in jimu agent")
	}

	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	jimuHome := filepath.Join(tmp, "custom-jimu")
	repo := filepath.Join(tmp, "repo")
	project := filepath.Join(repo, "sub")
	extraDir := filepath.Join(tmp, "extra-skills")
	removedDir := filepath.Join(tmp, "removed-skills")
	for _, d := range []string{home, jimuHome, filepath.Join(repo, ".git"), project, extraDir, removedDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Verify install & instructions target resolution with JIMU_HOME.
	t.Setenv("JIMU_HOME", jimuHome)
	envLookup := func(k string) (string, bool) {
		if k == "JIMU_HOME" {
			return jimuHome, true
		}
		return "", false
	}
	if got, ok, diag := reg.Executor().InstallProject(ctx, def, project, home); diag != nil || !ok || got != filepath.Join(project, ".jimu", "skills") {
		t.Fatalf("InstallProject = (%q, %v, %+v)", got, ok, diag)
	}
	if got, ok, diag := reg.Executor().InstallGlobal(ctx, def, home); diag != nil || !ok || got != filepath.Join(jimuHome, "skills") {
		t.Fatalf("InstallGlobal = (%q, %v, %+v)", got, ok, diag)
	}
	if got, ok, diag := reg.Executor().InstructionsGlobal(ctx, def, home); diag != nil || !ok || got != filepath.Join(jimuHome, "AGENTS.md") {
		t.Fatalf("InstructionsGlobal = (%q, %v, %+v)", got, ok, diag)
	}

	// 1. Project .jimu/skills + repo .agents/skills + JIMU_HOME/skills (including root .md).
	writeSkillFixture(t, filepath.Join(project, ".jimu", "skills", "local-jimu"), "local-jimu", "Local Jimu skill", "paths: \"src/**\"")
	writeSkillFixture(t, filepath.Join(repo, ".agents", "skills", "shared-repo"), "shared-repo", "Shared repo skill", "")
	writeSkillFixture(t, filepath.Join(jimuHome, "skills", "underscore-manual"), "underscore-manual", "Manual via snake_case", "disable_model_invocation: true")
	openaiDir := filepath.Join(jimuHome, "skills", "yaml-manual")
	writeSkillFixture(t, openaiDir, "yaml-manual", "Manual via openai.yaml", "")
	if err := os.MkdirAll(filepath.Join(openaiDir, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(openaiDir, "agents", "openai.yaml"), []byte("policy:\n  allow_implicit_invocation: false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jimuHome, "skills", "standalone.md"), []byte("# Standalone Heading\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Extra dirs configured via user + project settings (gated by trusted_projects.json).
	writeSkillFixture(t, filepath.Join(extraDir, "from-project-settings"), "from-project-settings", "From trusted project settings", "")
	writeSkillFixture(t, filepath.Join(removedDir, "from-user-removed"), "from-user-removed", "Removed by project settings", "")
	userSettings, _ := json.Marshal(map[string]any{"skills": map[string]any{"dirs": []string{removedDir}}})
	if err := os.WriteFile(filepath.Join(jimuHome, "settings.json"), userSettings, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".jimu"), 0o755); err != nil {
		t.Fatal(err)
	}
	projSettings, _ := json.Marshal(map[string]any{"skills": map[string]any{"dirs": []string{"-" + removedDir, extraDir}}})
	if err := os.WriteFile(filepath.Join(repo, ".jimu", "settings.json"), projSettings, 0o644); err != nil {
		t.Fatal(err)
	}

	eng := effective.New(reg)
	evalJimu := func() (domain.AgentContextEstimate, string) {
		t.Helper()
		res, err := eng.Evaluate(ctx, effective.EvalOptions{
			HomeDir:    home,
			ProjectDir: project,
			View:       effective.ViewAll,
			AgentIDs:   []string{"jimu"},
			EnvLookup:  envLookup,
		})
		if err != nil {
			t.Fatalf("Evaluate(jimu): %v", err)
		}
		if len(res.Diagnostics) != 0 {
			t.Fatalf("unexpected diagnostics: %+v", res.Diagnostics)
		}
		return res.Estimates[0], res.RenderedCatalogs["jimu"]
	}

	// Untrusted project: project settings are ignored, user settings still apply.
	untrustedEst, _ := evalJimu()
	untrustedVis := map[string]domain.SkillVisibility{}
	for _, sk := range untrustedEst.Skills {
		untrustedVis[sk.Name] = sk.Visibility
	}
	if _, ok := untrustedVis["from-project-settings"]; ok {
		t.Fatalf("untrusted project settings should be ignored: %+v", untrustedVis)
	}
	if untrustedVis["from-user-removed"] != domain.VisibilityAutomatic {
		t.Fatalf("expected user settings dir to apply before trust: %+v", untrustedVis)
	}

	// Trust project root: project settings apply (adds extraDir and removes removedDir).
	trustedJSON, _ := json.Marshal([]string{repo})
	if err := os.WriteFile(filepath.Join(jimuHome, "trusted_projects.json"), trustedJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	est, catalogText := evalJimu()
	vis := map[string]domain.SkillVisibility{}
	for _, sk := range est.Skills {
		vis[sk.Name] = sk.Visibility
	}
	if vis["local-jimu"] != domain.VisibilityAutomatic {
		t.Fatalf("expected local-jimu automatic (jimu ignores paths), got %+v", vis)
	}
	if vis["shared-repo"] != domain.VisibilityAutomatic || vis["standalone"] != domain.VisibilityAutomatic {
		t.Fatalf("expected shared-repo and standalone.md automatic, got %+v", vis)
	}
	if vis["underscore-manual"] != domain.VisibilityManualOnly || vis["yaml-manual"] != domain.VisibilityManualOnly {
		t.Fatalf("expected underscore-manual and yaml-manual manualOnly, got %+v", vis)
	}
	if vis["from-project-settings"] != domain.VisibilityAutomatic {
		t.Fatalf("expected trusted project extra dir skill, got %+v", vis)
	}
	if _, ok := vis["from-user-removed"]; ok {
		t.Fatalf("expected -path in trusted project settings to remove user dir: %+v", vis)
	}
	if !strings.HasPrefix(catalogText, "When a task matches a skill below, read its SKILL.md file at <location> before proceeding.\n\n<available_skills>\n") {
		t.Fatalf("unexpected jimu catalog header:\n%s", catalogText)
	}
	if !strings.Contains(catalogText, "<name>local-jimu</name>") || strings.Contains(catalogText, "underscore-manual") || strings.Contains(catalogText, "yaml-manual") {
		t.Fatalf("unexpected jimu catalog entries:\n%s", catalogText)
	}
}
