package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type cliRunner struct {
	t       *testing.T
	binPath string
	env     []string
}

func newCLIRunner(t *testing.T) (*cliRunner, string, string) {
	t.Helper()
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	binName := "kitter"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), binName)
	buildCmd := exec.Command("go", "build", "-o", binPath, "./cmd/kitter")
	buildCmd.Dir = repoRoot
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build cmd/kitter failed: %v\n%s", err, out)
	}

	root := t.TempDir()
	kitterHome := filepath.Join(root, "kitter-home")
	userHome := filepath.Join(root, "user-home")
	if err := os.MkdirAll(kitterHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(userHome, 0o755); err != nil {
		t.Fatal(err)
	}

	env := make([]string, 0, len(os.Environ())+4)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "KITTER_HOME=") ||
			strings.HasPrefix(kv, "KITTER_USER_HOME=") ||
			strings.HasPrefix(kv, "LC_ALL=") ||
			strings.HasPrefix(kv, "LANG=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env,
		"KITTER_HOME="+kitterHome,
		"KITTER_USER_HOME="+userHome,
		"LC_ALL=en_US.UTF-8",
		"LANG=en_US.UTF-8",
	)

	return &cliRunner{t: t, binPath: binPath, env: env}, kitterHome, userHome
}

func (r *cliRunner) run(args ...string) string {
	r.t.Helper()
	cmd := exec.Command(r.binPath, args...)
	cmd.Env = r.env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		r.t.Fatalf("kitter %s failed: %v\nstdout:\n%s\nstderr:\n%s",
			strings.Join(args, " "), err, stdout.String(), stderr.String())
	}
	return stdout.String()
}

func (r *cliRunner) runJSON(dst any, args ...string) {
	r.t.Helper()
	raw := r.run(args...)
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		r.t.Fatalf("unmarshal JSON from `kitter %s`: %v\nraw:\n%s", strings.Join(args, " "), err, raw)
	}
}

func cliWriteSkill(t *testing.T, dir, name, description string) {
	t.Helper()
	skillDir := filepath.Join(dir, name)
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: " + name + "\ndescription: " + description + "\n---\n\n# " + name + "\n\nSkill body.\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestCLIZeroMyGoDependency verifies the standalone CLI binary imports zero
// MyGO, app, or UI packages.
func TestCLIZeroMyGoDependency(t *testing.T) {
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "list", "-deps", "./cmd/kitter")
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps ./cmd/kitter failed: %v\n%s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		dep := strings.TrimSpace(line)
		if dep == "" {
			continue
		}
		if strings.Contains(dep, "github.com/egoist/mygo") ||
			strings.HasPrefix(dep, "github.com/what1f/kitter/internal/app") ||
			strings.HasPrefix(dep, "github.com/what1f/kitter/internal/ui") {
			t.Fatalf("forbidden CLI dependency detected: %s", dep)
		}
	}
}

// TestCLIEndToEndWorkflow compiles cmd/kitter and exercises the full CLI command
// surface in an isolated KITTER_HOME + KITTER_USER_HOME environment.
func TestCLIEndToEndWorkflow(t *testing.T) {
	cli, kitterHome, _ := newCLIRunner(t)

	// 1. Version, location, and initial skill list (must contain built-in $kitter).
	verOut := strings.TrimSpace(cli.run("--version"))
	if !strings.HasPrefix(verOut, "kitter ") {
		t.Fatalf("unexpected --version output: %q", verOut)
	}
	var locOut struct {
		DataDir string `json:"data_dir"`
	}
	cli.runJSON(&locOut, "location", "--json")
	if filepath.Clean(locOut.DataDir) != filepath.Clean(kitterHome) {
		t.Fatalf("location data_dir = %q, want %q", locOut.DataDir, kitterHome)
	}

	type skillRow struct {
		ID                string   `json:"id"`
		Name              string   `json:"name"`
		Description       string   `json:"description"`
		CustomDescription *string  `json:"custom_description"`
		Group             *string  `json:"group"`
		Tags              []string `json:"tags"`
		ManualOnly        bool     `json:"manual_only"`
	}
	var initialSkills []skillRow
	cli.runJSON(&initialSkills, "list", "--json")
	foundBuiltin := false
	for _, s := range initialSkills {
		if s.ID == "_kitter-builtin" && s.Name == "kitter" {
			foundBuiltin = true
			break
		}
	}
	if !foundBuiltin {
		t.Fatalf("expected built-in $kitter skill in `kitter list --json`, got: %+v", initialSkills)
	}

	// 2. Add local skill -> describe -> trigger -> install -> effective -> uninstall.
	srcRoot := filepath.Join(t.TempDir(), "local-skills")
	cliWriteSkill(t, srcRoot, "alpha-skill", "Original alpha description")
	cliWriteSkill(t, srcRoot, "beta-skill", "Original beta description")

	cli.run("add", "local", srcRoot, "--copy")
	cli.run("describe", "alpha-skill", "Custom alpha summary")

	var shown skillRow
	cli.runJSON(&shown, "show", "alpha-skill", "--json")
	if shown.Description != "Custom alpha summary" {
		t.Fatalf("describe did not update description: got %q", shown.Description)
	}

	var trigOut struct {
		Mode       string `json:"mode"`
		ManualOnly bool   `json:"manual_only"`
	}
	cli.runJSON(&trigOut, "trigger", "alpha-skill", "manual", "--json")
	if trigOut.Mode != "manual" || !trigOut.ManualOnly {
		t.Fatalf("unexpected trigger output: %+v", trigOut)
	}
	cli.runJSON(&trigOut, "trigger", "alpha-skill", "follow", "--json")
	if trigOut.Mode != "follow_skill" || trigOut.ManualOnly {
		t.Fatalf("unexpected trigger reset output: %+v", trigOut)
	}

	projectDir := filepath.Join(t.TempDir(), "demo-project")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cli.run("install", "alpha-skill", "--project", projectDir, "--target", "universal")

	var projectsOut []struct {
		Path   string `json:"path"`
		Skills int    `json:"skills"`
	}
	cli.runJSON(&projectsOut, "projects", "--json")
	if len(projectsOut) == 0 {
		t.Fatalf("expected installed project to be recorded in `kitter projects --json`")
	}

	var effOut struct {
		Scope  string `json:"scope"`
		Path   string `json:"path"`
		Agents []struct {
			AgentID string `json:"agent_id"`
			Skills  []struct {
				Name    string `json:"name"`
				Managed bool   `json:"managed"`
			} `json:"skills"`
		} `json:"agents"`
	}
	cli.runJSON(&effOut, "effective", "--project", projectDir, "--json")
	if effOut.Scope != "project" || len(effOut.Agents) == 0 {
		t.Fatalf("unexpected effective output: scope=%q agents=%d", effOut.Scope, len(effOut.Agents))
	}
	discoveredAlpha := false
	for _, ag := range effOut.Agents {
		for _, sk := range ag.Skills {
			if sk.Name == "alpha-skill" && sk.Managed {
				discoveredAlpha = true
				break
			}
		}
	}
	if !discoveredAlpha {
		t.Fatalf("expected alpha-skill to be discovered as managed in `kitter effective --project --json`")
	}

	// 3. Preset lifecycle: create -> add -> file set -> install -> sync -> status -> uninstall.
	presetProj := filepath.Join(t.TempDir(), "preset-project")
	if err := os.MkdirAll(presetProj, 0o755); err != nil {
		t.Fatal(err)
	}
	cli.run("preset", "create", "core-kit")
	cli.run("preset", "add", "core-kit", "beta-skill")

	fileSrc := filepath.Join(t.TempDir(), "rules.txt")
	if err := os.WriteFile(fileSrc, []byte("rule-v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cli.run("preset", "file", "set", "core-kit", "docs/rules.txt", fileSrc)

	var presetFiles []string
	cli.runJSON(&presetFiles, "preset", "file", "list", "core-kit", "--json")
	if len(presetFiles) != 1 || presetFiles[0] != "docs/rules.txt" {
		t.Fatalf("preset file list = %v, want [docs/rules.txt]", presetFiles)
	}

	cli.run("preset", "install", "core-kit", "--project", presetProj, "--target", "universal")
	installedFile := filepath.Join(presetProj, "docs", "rules.txt")
	gotBytes, err := os.ReadFile(installedFile)
	if err != nil || string(gotBytes) != "rule-v1\n" {
		t.Fatalf("preset installed file = %q (err=%v), want rule-v1", string(gotBytes), err)
	}

	// Update preset file and sync into project.
	if err := os.WriteFile(fileSrc, []byte("rule-v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cli.run("preset", "file", "set", "core-kit", "docs/rules.txt", fileSrc)
	cli.run("preset", "sync", "core-kit", "--project", presetProj)
	gotBytes, err = os.ReadFile(installedFile)
	if err != nil || string(gotBytes) != "rule-v2\n" {
		t.Fatalf("preset synced file = %q (err=%v), want rule-v2", string(gotBytes), err)
	}

	var statusOut []struct {
		Preset string `json:"preset"`
		Status struct {
			HasPendingChanges bool `json:"has_pending_changes"`
		} `json:"status"`
	}
	cli.runJSON(&statusOut, "preset", "status", "core-kit", "--project", presetProj, "--json")
	if len(statusOut) != 1 || statusOut[0].Status.HasPendingChanges {
		t.Fatalf("expected clean preset status after sync, got: %+v", statusOut)
	}

	// 4. Agents plugin inspection & toggle.
	var agentsRes struct {
		Agents []struct {
			ID      string `json:"id"`
			Enabled bool   `json:"enabled"`
		} `json:"agents"`
		PluginDir   string `json:"pluginDir"`
		Diagnostics []any  `json:"diagnostics"`
	}
	cli.runJSON(&agentsRes, "agents", "--json")
	if len(agentsRes.Agents) == 0 || len(agentsRes.Diagnostics) != 0 {
		t.Fatalf("unexpected `kitter agents --json`: agents=%d diags=%d", len(agentsRes.Agents), len(agentsRes.Diagnostics))
	}
	firstAgentID := agentsRes.Agents[0].ID
	cli.run("agents", "disable", firstAgentID)
	cli.run("agents", "enable", firstAgentID)

	// 5. Themes: list, check liquid_glass, create/use/icons/remove.
	var themeList struct {
		Active string `json:"active"`
		Themes []struct {
			ID string `json:"id"`
		} `json:"themes"`
	}
	cli.runJSON(&themeList, "theme", "--json")
	if themeList.Active != "standard" || len(themeList.Themes) < 2 {
		t.Fatalf("unexpected `kitter theme --json`: %+v", themeList)
	}

	var themeCheck struct {
		ID       string   `json:"id"`
		Error    *string  `json:"error"`
		Problems []string `json:"problems"`
	}
	cli.runJSON(&themeCheck, "theme", "check", "liquid_glass", "--json")
	if themeCheck.Error != nil || len(themeCheck.Problems) != 0 {
		t.Fatalf("liquid_glass check reported issues: %+v", themeCheck)
	}
	cli.run("theme", "create", "cli_custom", "--from", "standard", "--name", "CLI Custom")
	cli.run("theme", "use", "cli_custom")
	cli.run("theme", "remove", "cli_custom")

	// 6. Groups & Tags.
	cli.run("group", "create", "Backend")
	cli.run("group", "assign", "Backend", "alpha-skill")
	var groupsOut []struct {
		Name   string `json:"name"`
		Skills int    `json:"skills"`
	}
	cli.runJSON(&groupsOut, "group", "list", "--json")
	if len(groupsOut) != 1 || groupsOut[0].Name != "Backend" || groupsOut[0].Skills != 1 {
		t.Fatalf("unexpected group list: %+v", groupsOut)
	}

	cli.run("tag", "create", "core")
	cli.run("tag", "assign", "core", "alpha-skill")
	var taggedSkills []skillRow
	cli.runJSON(&taggedSkills, "list", "--tag", "core", "--json")
	if len(taggedSkills) != 1 || taggedSkills[0].Name != "alpha-skill" {
		t.Fatalf("unexpected `kitter list --tag core --json`: %+v", taggedSkills)
	}
	cli.run("tag", "unassign", "core", "alpha-skill")
	cli.run("tag", "delete", "core")
	cli.run("group", "delete", "Backend")

	// 7. Adopt unmanaged skill from a fresh project root.
	adoptRoot := filepath.Join(t.TempDir(), "adopt-project")
	cliWriteSkill(t, filepath.Join(adoptRoot, ".agents", "skills"), "unmanaged-skill", "Found via adopt")
	var adoptScan []struct {
		Name       string `json:"name"`
		Selectable bool   `json:"selectable"`
	}
	cli.runJSON(&adoptScan, "adopt", adoptRoot, "--json")
	if len(adoptScan) != 1 || adoptScan[0].Name != "unmanaged-skill" || !adoptScan[0].Selectable {
		t.Fatalf("unexpected adopt scan: %+v", adoptScan)
	}
	var adoptRes struct {
		Adopted []struct {
			StorageName string `json:"StorageName"`
		} `json:"adopted"`
		Failures []string `json:"failures"`
	}
	cli.runJSON(&adoptRes, "adopt", adoptRoot, "--all", "--json")
	if len(adoptRes.Adopted) != 1 || len(adoptRes.Failures) != 0 {
		t.Fatalf("unexpected adopt result: %+v", adoptRes)
	}

	// 8. Uninstall & cleanup verification.
	cli.run("uninstall", "alpha-skill", "--project", projectDir)
	cli.run("preset", "uninstall", "core-kit", "--project", presetProj)
	cli.run("preset", "delete", "core-kit")
}
