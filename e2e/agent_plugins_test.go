package e2e

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/ext/jsrt"
)

func TestAgentPluginsBuiltinLoadAndExtensions(t *testing.T) {
	ctx := context.Background()
	reg, err := agent.Load(ctx, "")
	if err != nil {
		t.Fatalf("Load builtins: %v", err)
	}
	if diags := reg.Diagnostics(); len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for built-in plugins, got %+v", diags)
	}
	if got := len(reg.Agents()); got != 16 {
		t.Fatalf("expected 16 built-in agents, got %d", got)
	}

	// Verify orthogonal ScanOptions normalization from prelude.js sugar.
	checkScan := func(id string, want domain.ScanOptions) {
		t.Helper()
		def, ok := reg.Agent(id)
		if !ok || def.Spec.Skills == nil {
			t.Fatalf("missing agent %q or skills spec", id)
		}
		if got := def.Spec.Skills.Scan; got != want {
			t.Fatalf("%s scan options mismatch:\n got: %+v\nwant: %+v", id, got, want)
		}
	}
	checkScan("dimagent", domain.ScanOptions{
		Mode:                domain.ScanModeRecursive,
		IncludeHidden:       true,
		SkipNodeModules:     false,
		RespectIgnoreFiles:  false,
		IncludeRootManifest: false,
		MaxDepth:            11,
		MaxDirectories:      2000,
		MaxEntries:          20000,
	})
	checkScan("pi", domain.ScanOptions{
		Mode:                domain.ScanModeRecursive,
		IncludeHidden:       true,
		SkipNodeModules:     true,
		RespectIgnoreFiles:  true,
		IncludeRootManifest: true,
	})
	checkScan("claude-code", domain.ScanOptions{
		Mode:                domain.ScanModeDirectChildren,
		IncludeHidden:       true,
		SkipNodeModules:     false,
		RespectIgnoreFiles:  false,
		IncludeRootManifest: true,
	})
	checkScan("omp", domain.ScanOptions{
		Mode:                domain.ScanModeDirectChildren,
		IncludeHidden:       false,
		SkipNodeModules:     false,
		RespectIgnoreFiles:  false,
		IncludeRootManifest: false,
	})
	checkScan("codex", domain.ScanOptions{
		Mode:                domain.ScanModeRecursive,
		IncludeHidden:       false,
		SkipNodeModules:     true,
		RespectIgnoreFiles:  false,
		IncludeRootManifest: true,
		MaxDepth:            6,
		MaxDirectories:      2000,
		MaxEntries:          20000,
	})
	checkScan("cursor", agent.DefaultScanOptions())

	// Verify alias resolution declared inside plugins.
	aliasCases := map[string]domain.AgentID{
		"claude":      "claude-code",
		"claude_code": "claude-code",
		"claude-code": "claude-code",
		"open_code":   "opencode",
		"dim_agent":   "dimagent",
		"open_claw":   "openclaw",
	}
	for input, want := range aliasCases {
		got, ok := reg.Resolve(input)
		if !ok || got != want {
			t.Fatalf("Resolve(%q) = (%q, %v), want (%q, true)", input, got, ok, want)
		}
	}

	// Verify adoption.ignoreDirs migrated from src/adoption.rs into plugins.
	ignoreDirs := reg.AllAdoptionIgnoreDirs()
	if len(ignoreDirs) < 27 {
		t.Fatalf("expected >= 27 aggregated adoption.ignoreDirs rules, got %d", len(ignoreDirs))
	}
	hasSeq := func(want []string) bool {
		for _, seq := range ignoreDirs {
			if slices.Equal(seq, want) {
				return true
			}
		}
		return false
	}
	for _, want := range [][]string{
		{".claude", "plugins"},
		{".codex", "extensions"},
		{".cursor", "packages"},
		{".config", "opencode", "plugins"},
		{".pi", "agent", "extensions"},
		{".omp", "agent", "packages"},
	} {
		if !hasSeq(want) {
			t.Fatalf("missing adoption.ignoreDirs entry %v", want)
		}
	}

	// Verify trigger rules migrated from src/trigger.rs into codex & opencode.
	codex, _ := reg.Agent("codex")
	if codex.Spec.Trigger == nil || codex.Spec.Trigger.CompanionFile != "agents/openai.yaml" ||
		codex.Spec.Trigger.CompanionYAMLPath != "policy.allow_implicit_invocation" || !codex.Spec.Trigger.InvertBool {
		t.Fatalf("unexpected codex trigger rule: %+v", codex.Spec.Trigger)
	}
	opencode, _ := reg.Agent("opencode")
	if opencode.Spec.Trigger == nil || opencode.Spec.Trigger.MetadataKey != "opencode/autoinvoke" ||
		opencode.Spec.Trigger.RemoveNestedKey != "opencode.autoinvoke" || !opencode.Spec.Trigger.InvertBool {
		t.Fatalf("unexpected opencode trigger rule: %+v", opencode.Spec.Trigger)
	}
	jimu, _ := reg.Agent("jimu")
	if jimu.Spec.Trigger == nil || jimu.Spec.Trigger.CompanionFile != "agents/openai.yaml" ||
		jimu.Spec.Trigger.CompanionYAMLPath != "policy.allow_implicit_invocation" || !jimu.Spec.Trigger.InvertBool {
		t.Fatalf("unexpected jimu trigger rule: %+v", jimu.Spec.Trigger)
	}
	if rules := reg.AllTriggerRules(); len(rules) != 3 {
		t.Fatalf("expected 3 aggregated trigger rules, got %d", len(rules))
	}
}

func TestAgentPluginsHooksExecution(t *testing.T) {
	ctx := context.Background()
	reg, err := agent.Load(ctx, "")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	exec := reg.Executor()

	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	repo := filepath.Join(tmp, "workspace", "demo")
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	host := agent.HostContext{
		Home:     home,
		Cwd:      repo,
		RepoRoot: repo,
		IsGlobal: false,
		EnvLookup: func(string) (string, bool) {
			return "", false
		},
	}
	globalHost := agent.HostContext{
		Home:     home,
		Cwd:      home,
		IsGlobal: true,
		EnvLookup: func(string) (string, bool) {
			return "", false
		},
	}

	// Run skills.roots across ALL 15 built-in agents in both project and global modes.
	for _, def := range reg.Agents() {
		roots, diag := exec.SkillsRoots(ctx, def, host)
		if diag != nil {
			t.Fatalf("SkillsRoots(%s, project) failed: %+v", def.ID, diag)
		}
		if len(roots) == 0 {
			t.Fatalf("SkillsRoots(%s, project) returned 0 roots", def.ID)
		}
		gRoots, gDiag := exec.SkillsRoots(ctx, def, globalHost)
		if gDiag != nil {
			t.Fatalf("SkillsRoots(%s, global) failed: %+v", def.ID, gDiag)
		}
		if len(gRoots) == 0 {
			t.Fatalf("SkillsRoots(%s, global) returned 0 roots", def.ID)
		}
	}

	// Verify install & instructions resolution (template + hook).
	omp, _ := reg.Agent("omp")
	if p, ok, diag := exec.InstallGlobal(ctx, omp, home); diag != nil || !ok || !strings.HasSuffix(p, filepath.Join(".omp", "agent", "skills")) {
		t.Fatalf("omp InstallGlobal = (%q, %v, %+v)", p, ok, diag)
	}
	if p, ok, diag := exec.InstructionsGlobal(ctx, omp, home); diag != nil || !ok || !strings.HasSuffix(p, filepath.Join(".omp", "agent", "AGENTS.md")) {
		t.Fatalf("omp InstructionsGlobal = (%q, %v, %+v)", p, ok, diag)
	}
	hermes, _ := reg.Agent("hermes")
	if _, ok, diag := exec.InstallProject(ctx, hermes, repo, home); diag != nil || ok {
		t.Fatalf("untrusted hermes InstallProject should return unavailable, got ok=%v diag=%+v", ok, diag)
	}

	// Verify builtins hook on opencode.
	opencode, _ := reg.Agent("opencode")
	builtins, diag := exec.SkillsBuiltins(ctx, opencode, host)
	if diag != nil {
		t.Fatalf("opencode SkillsBuiltins: %+v", diag)
	}
	if len(builtins) != 1 || builtins[0].ID != "customize-opencode" {
		t.Fatalf("unexpected opencode builtins: %+v", builtins)
	}

	// Verify filter + catalog.render hooks across custom and XML renderers.
	skillDir := filepath.Join(repo, ".codex", "skills", "demo-skill")
	skillFile := filepath.Join(skillDir, "SKILL.md")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skillFile, []byte("---\nname: demo-skill\ndescription: Demo <skill> & test\n---\nBody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	promptPath := skillFile
	sampleEntries := []agent.SkillEntry{{
		Key:                    1,
		ID:                     "demo-skill",
		Name:                   "demo-skill",
		Description:            "Demo <skill> & test",
		HasExplicitDescription: true,
		File:                   skillFile,
		Dir:                    skillDir,
		Root:                   &agent.SkillEntryRoot{Path: filepath.Join(repo, ".codex", "skills"), Scope: domain.ScopeRepository},
		Scope:                  domain.ScopeRepository,
		Frontmatter:            map[string]any{"name": "demo-skill", "description": "Demo <skill> & test"},
		Visibility:             domain.VisibilityAutomatic,
		PromptPath:             &promptPath,
		Source:                 domain.EntrySourceFilesystem,
	}}

	codex, _ := reg.Agent("codex")
	filtered, diag := exec.SkillsFilter(ctx, codex, sampleEntries, host)
	if diag != nil || len(filtered) != 1 || filtered[0].Visibility != domain.VisibilityAutomatic {
		t.Fatalf("codex SkillsFilter = (%+v, %+v)", filtered, diag)
	}
	cat, diag := exec.SkillsCatalogRender(ctx, codex, sampleEntries, host)
	if diag != nil || cat.Included != 1 || !strings.Contains(cat.Text, "<skills_instructions>") || !strings.Contains(cat.Text, "demo-skill") {
		t.Fatalf("codex SkillsCatalogRender = (%+v, %+v)", cat, diag)
	}

	claude, _ := reg.Agent("claude-code")
	cCat, diag := exec.SkillsCatalogRender(ctx, claude, sampleEntries, host)
	if diag != nil || cCat.Included != 1 || !strings.Contains(cCat.Text, "<system-reminder>") {
		t.Fatalf("claude-code SkillsCatalogRender = (%+v, %+v)", cCat, diag)
	}

	cursor, _ := reg.Agent("cursor")
	xCat, diag := exec.SkillsCatalogRender(ctx, cursor, sampleEntries, host)
	if diag != nil || xCat.Included != 1 || !strings.Contains(xCat.Text, "Demo &lt;skill&gt; &amp; test") {
		t.Fatalf("cursor XML catalog = (%+v, %+v)", xCat, diag)
	}

	jimu, _ := reg.Agent("jimu")
	jCat, diag := exec.SkillsCatalogRender(ctx, jimu, sampleEntries, host)
	if diag != nil || jCat.Included != 1 || !strings.Contains(jCat.Text, "<available_skills>") || !strings.Contains(jCat.Text, "<location>") {
		t.Fatalf("jimu SkillsCatalogRender = (%+v, %+v)", jCat, diag)
	}

	// Module cache must hold exactly the 16 compiled built-in modules (no recompilation leak).
	if got := exec.Engine().CacheSize(); got != 16 {
		t.Fatalf("expected 16 cached compiled modules, got %d", got)
	}
}

func TestAgentPluginsOverrideDiagnosticsAndSandbox(t *testing.T) {
	ctx := context.Background()

	// 1. Valid override replaces built-in in-place without shifting order.
	dataDir := t.TempDir()
	agentsDir := agent.PluginDir(dataDir)
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	overrideCode := `export default { apiVersion: 1, id: "codex", name: "Custom Codex", globalOnly: true };`
	if err := os.WriteFile(filepath.Join(agentsDir, "codex.js"), []byte(overrideCode), 0o644); err != nil {
		t.Fatal(err)
	}
	reg, err := agent.Load(ctx, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reg.Diagnostics()) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", reg.Diagnostics())
	}
	if reg.Agents()[0].ID != "codex" || reg.Agents()[0].Spec.Name != "Custom Codex" || reg.Agents()[0].Origin.Kind != agent.OriginOverride {
		t.Fatalf("override did not replace codex in-place: %+v", reg.Agents()[0])
	}

	// 2. Broken overrides disable the agent and NEVER fall back to built-in.
	badCases := []struct {
		name string
		code string
	}{
		{"syntax", `export default { broken: ; }`},
		{"id_mismatch", `export default { apiVersion: 1, id: "other", name: "Other" };`},
		{"unknown_field", `export default { apiVersion: 1, id: "codex", name: "Codex", typo: true };`},
		{"bad_icon", `export default { apiVersion: 1, id: "codex", name: "Codex", icon: "builtin:missing" };`},
		{"abs_project", `export default { apiVersion: 1, id: "codex", name: "Codex", install: { project: "/abs", global: "~/.codex" } };`},
		{"forbidden_import", `import fs from "fs"; export default { apiVersion: 1, id: "codex", name: "Codex" };`},
	}
	for _, tc := range badCases {
		t.Run("bad_override_"+tc.name, func(t *testing.T) {
			d := t.TempDir()
			pDir := agent.PluginDir(d)
			if err := os.MkdirAll(pDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(pDir, "codex.js"), []byte(tc.code), 0o644); err != nil {
				t.Fatal(err)
			}
			r, err := agent.Load(ctx, d)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := r.Agent("codex"); ok {
				t.Fatalf("broken override %s must disable codex without falling back to built-in", tc.name)
			}
			if len(r.Diagnostics()) != 1 || r.Diagnostics()[0].AgentID != "codex" {
				t.Fatalf("expected 1 diagnostic for codex, got %+v", r.Diagnostics())
			}
		})
	}

	// 3. Invalid user filenames record diagnostic with empty AgentID.
	badFileDir := t.TempDir()
	_ = os.MkdirAll(agent.PluginDir(badFileDir), 0o755)
	_ = os.WriteFile(filepath.Join(agent.PluginDir(badFileDir), "universal.js"), []byte(overrideCode), 0o644)
	rBadFile, err := agent.Load(ctx, badFileDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(rBadFile.Diagnostics()) != 1 || rBadFile.Diagnostics()[0].AgentID != "" {
		t.Fatalf("expected 1 diagnostic with empty AgentID, got %+v", rBadFile.Diagnostics())
	}

	// 4. Infinite loop interruption (both top-level and inside hook) via RunContext timeout.
	fastExec, err := agent.NewExecutorWithOptions(jsrt.DefaultMemoryLimit, 150*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, topDiag := fastExec.Describe(ctx, agent.PluginSource{
		Name: "loop-top.js",
		Code: `while (true) {} export default { apiVersion: 1, id: "loopy", name: "Loopy" };`,
	})
	if topDiag == nil || !strings.Contains(strings.ToLower(topDiag.Message), "timed out") {
		t.Fatalf("expected timeout diagnostic on top-level loop, got %+v", topDiag)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("top-level infinite loop took too long to interrupt: %v", elapsed)
	}

	hookLoopSrc := agent.PluginSource{
		ID:   "hookloop",
		Name: "hookloop.js",
		Code: `export default { apiVersion: 1, id: "hookloop", name: "HookLoop", skills: { roots() { while (true) {} } } };`,
	}
	spec, diag := fastExec.Describe(ctx, hookLoopSrc)
	if diag != nil {
		t.Fatalf("Describe hookloop: %+v", diag)
	}
	_, hookDiag := fastExec.SkillsRoots(ctx, &agent.AgentDef{ID: spec.ID, Spec: spec, Source: hookLoopSrc}, agent.HostContext{Home: "/tmp", Cwd: "/tmp"})
	if hookDiag == nil || !strings.Contains(strings.ToLower(hookDiag.Message), "timed out") {
		t.Fatalf("expected timeout diagnostic on hook loop, got %+v", hookDiag)
	}

	// 5. Memory limit enforcement stops runaway allocation cleanly and leaves engine healthy.
	memExec, err := agent.NewExecutorWithOptions(4<<20, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	oomSrc := agent.PluginSource{
		ID:   "oom",
		Name: "oom.js",
		Code: `export default { apiVersion: 1, id: "oom", name: "OOM", skills: { roots() { const a = []; for (let i = 0; i < 1e7; i++) a.push("x".repeat(1024)); return []; } } };`,
	}
	oomSpec, oomSpecDiag := memExec.Describe(ctx, oomSrc)
	if oomSpecDiag != nil {
		t.Fatalf("Describe oom: %+v", oomSpecDiag)
	}
	_, oomDiag := memExec.SkillsRoots(ctx, &agent.AgentDef{ID: oomSpec.ID, Spec: oomSpec, Source: oomSrc}, agent.HostContext{Home: "/tmp", Cwd: "/tmp"})
	if oomDiag == nil || !strings.Contains(strings.ToLower(oomDiag.Message), "memory") {
		t.Fatalf("expected memory limit diagnostic, got %+v", oomDiag)
	}
	// Engine remains healthy after OOM.
	okSpec, okDiag := memExec.Describe(ctx, agent.PluginSource{
		Name: "healthy.js",
		Code: `export default { apiVersion: 1, id: "healthy", name: "Healthy" };`,
	})
	if okDiag != nil || okSpec.ID != "healthy" {
		t.Fatalf("engine unhealthy after OOM: spec=%+v diag=%+v", okSpec, okDiag)
	}
}

func TestAgentPluginsManagementLifecycle(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	srcDir := t.TempDir()

	makiV1 := `
import { defineAgent, standard } from "kitter";
export default defineAgent({
  apiVersion: 1,
  id: "maki",
  aliases: ["maki_cli"],
  name: "Maki v1",
  install: { project: ".maki/skills", global: "~/.maki/skills" },
  skills: standard.skills({
    project: [".maki/skills"],
    user: ["~/.maki/skills"],
    scan: { mode: "recursive", includeHidden: true, skipNodeModules: true, respectIgnoreFiles: false, includeRootManifest: true, maxDepth: 4 },
  }),
});
`
	makiFile := filepath.Join(srcDir, "agents", "custom-name.js")
	if err := os.MkdirAll(filepath.Dir(makiFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(makiFile, []byte(makiV1), 0o644); err != nil {
		t.Fatal(err)
	}

	input, err := agent.ParseSource(srcDir)
	if err != nil || input.Kind != agent.SourceLocal {
		t.Fatalf("ParseSource(%s) = (%+v, %v)", srcDir, input, err)
	}
	if gh, err := agent.ParseSource("https://github.com/what1f/kitter.git"); err != nil || gh.Kind != agent.SourceGithub || gh.Repo != "what1f/kitter" {
		t.Fatalf("ParseSource github = (%+v, %v)", gh, err)
	}

	exec, err := agent.NewExecutor()
	if err != nil {
		t.Fatal(err)
	}

	fetched, err := agent.Fetch(ctx, exec, dataDir, input)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	defer fetched.Close()
	if len(fetched.Candidates) != 1 || fetched.Candidates[0].ID != "maki" || fetched.Candidates[0].Status != agent.CandidateReady {
		t.Fatalf("unexpected candidates: %+v", fetched.Candidates)
	}

	if err := agent.Add(dataDir, fetched, []string{"maki"}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	// Verify camelCase agents.json written and plugin saved as maki.js.
	rawSettings, err := os.ReadFile(agent.SettingsPath(dataDir))
	if err != nil {
		t.Fatal(err)
	}
	var jsonMap map[string]any
	if err := json.Unmarshal(rawSettings, &jsonMap); err != nil {
		t.Fatal(err)
	}
	if _, ok := jsonMap["sources"]; !ok {
		t.Fatalf("agents.json missing camelCase sources field: %s", string(rawSettings))
	}

	// Move maki before codex, then disable and re-enable.
	if err := agent.Move(ctx, exec, dataDir, "maki", "codex", false); err != nil {
		t.Fatalf("Move: %v", err)
	}
	reg, err := agent.LoadWithExecutor(ctx, exec, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if reg.Agents()[0].ID != "maki" {
		t.Fatalf("expected maki first after Move, got %s", reg.Agents()[0].ID)
	}
	if id, ok := reg.Resolve("maki_cli"); !ok || id != "maki" {
		t.Fatalf("Resolve(maki_cli) = (%q, %v)", id, ok)
	}

	if err := agent.SetEnabled(ctx, exec, dataDir, "maki", false); err != nil {
		t.Fatalf("SetEnabled(false): %v", err)
	}
	reg, _ = agent.LoadWithExecutor(ctx, exec, dataDir)
	if reg.IsEnabled("maki") {
		t.Fatal("maki should be disabled")
	}
	if _, ok := reg.AgentAny("maki"); !ok {
		t.Fatal("disabled maki should remain in AllAgents")
	}

	// Update local source and Refresh.
	makiV2 := strings.Replace(makiV1, "Maki v1", "Maki v2", 1)
	if err := os.WriteFile(makiFile, []byte(makiV2), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := agent.Refresh(ctx, exec, dataDir, "maki")
	if err != nil || !changed {
		t.Fatalf("Refresh = (%v, %v), want (true, nil)", changed, err)
	}
	reg, _ = agent.LoadWithExecutor(ctx, exec, dataDir)
	def, _ := reg.AgentAny("maki")
	if def.Spec.Name != "Maki v2" {
		t.Fatalf("expected Maki v2 after refresh, got %q", def.Spec.Name)
	}

	// Remove cleans up maki.js and settings.
	if err := agent.Remove(dataDir, "maki"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	reg, _ = agent.LoadWithExecutor(ctx, exec, dataDir)
	if _, ok := reg.AgentAny("maki"); ok {
		t.Fatal("maki should be removed")
	}
}
