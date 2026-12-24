package e2e

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/domain"
)

var (
	sharedKitterBinOnce sync.Once
	sharedKitterBinPath string
	sharedKitterBinErr  error
)

func buildSharedKitterBinary(t *testing.T) string {
	t.Helper()
	sharedKitterBinOnce.Do(func() {
		repoRoot, err := filepath.Abs("..")
		if err != nil {
			sharedKitterBinErr = err
			return
		}
		tmpDir, err := os.MkdirTemp("", "kitter-e2e-bin-*")
		if err != nil {
			sharedKitterBinErr = err
			return
		}
		binName := "kitter"
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
		binPath := filepath.Join(tmpDir, binName)
		cmd := exec.Command("go", "build", "-o", binPath, "./cmd/kitter")
		cmd.Dir = repoRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			sharedKitterBinErr = &binBuildError{err: err, out: string(out)}
			return
		}
		sharedKitterBinPath = binPath
	})
	if sharedKitterBinErr != nil {
		t.Fatalf("build cmd/kitter: %v", sharedKitterBinErr)
	}
	return sharedKitterBinPath
}

type binBuildError struct {
	err error
	out string
}

func (e *binBuildError) Error() string { return e.err.Error() + "\n" + e.out }

type isolatedCLI struct {
	t           *testing.T
	binPath     string
	dataDir     string
	userHome    string
	secretsFile string
	env         []string
}

func newIsolatedCLI(t *testing.T) *isolatedCLI {
	t.Helper()
	binPath := buildSharedKitterBinary(t)
	root := t.TempDir()
	dataDir := filepath.Join(root, "kitter-data")
	userHome := filepath.Join(root, "user-home")
	secretsFile := filepath.Join(root, "secrets.json")
	for _, d := range []string{dataDir, userHome} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	env := make([]string, 0, len(os.Environ())+10)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "KITTER_HOME=") ||
			strings.HasPrefix(kv, "KITTER_DATA_DIR=") ||
			strings.HasPrefix(kv, "KITTER_USER_HOME=") ||
			strings.HasPrefix(kv, "KITTER_SECRETS_FILE=") ||
			strings.HasPrefix(kv, "LC_ALL=") ||
			strings.HasPrefix(kv, "LANG=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env,
		"KITTER_HOME="+dataDir,
		"KITTER_DATA_DIR="+dataDir,
		"KITTER_USER_HOME="+userHome,
		"KITTER_SECRETS_FILE="+secretsFile,
		"LC_ALL=en_US.UTF-8",
		"LANG=en_US.UTF-8",
		"GIT_AUTHOR_NAME=Kitter E2E",
		"GIT_AUTHOR_EMAIL=e2e@kitter.local",
		"GIT_COMMITTER_NAME=Kitter E2E",
		"GIT_COMMITTER_EMAIL=e2e@kitter.local",
	)

	return &isolatedCLI{
		t:           t,
		binPath:     binPath,
		dataDir:     dataDir,
		userHome:    userHome,
		secretsFile: secretsFile,
		env:         env,
	}
}

func (c *isolatedCLI) exec(args ...string) (string, string, error) {
	cmd := exec.Command(c.binPath, args...)
	cmd.Env = c.env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func (c *isolatedCLI) run(args ...string) string {
	c.t.Helper()
	stdout, stderr, err := c.exec(args...)
	if err != nil {
		c.t.Fatalf("kitter %s failed: %v\nstdout:\n%s\nstderr:\n%s",
			strings.Join(args, " "), err, stdout, stderr)
	}
	return stdout
}

func (c *isolatedCLI) runJSON(dst any, args ...string) {
	c.t.Helper()
	raw := c.run(args...)
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		c.t.Fatalf("unmarshal JSON from `kitter %s`: %v\nraw:\n%s", strings.Join(args, " "), err, raw)
	}
}

func (c *isolatedCLI) runExpectError(args ...string) (string, string) {
	c.t.Helper()
	stdout, stderr, err := c.exec(args...)
	if err == nil {
		c.t.Fatalf("expected `kitter %s` to fail, but it succeeded\nstdout:\n%s\nstderr:\n%s",
			strings.Join(args, " "), stdout, stderr)
	}
	return stdout, stderr
}

func writeSkillBody(t *testing.T, skillDir, name, description, body string) {
	t.Helper()
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", skillDir, err)
	}
	content := "---\nname: " + name + "\ndescription: " + description + "\n---\n\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
}

func runGitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Kitter E2E",
		"GIT_AUTHOR_EMAIL=e2e@kitter.local",
		"GIT_COMMITTER_NAME=Kitter E2E",
		"GIT_COMMITTER_EMAIL=e2e@kitter.local",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s (dir=%s) failed: %v\n%s", strings.Join(args, " "), dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeZipArchive(t *testing.T, zipPath string, entries map[string]string) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("create zip %s: %v", zipPath, err)
	}
	zw := zip.NewWriter(f)
	for name, body := range entries {
		w, err := zw.CreateHeader(&zip.FileHeader{
			Name:   name,
			Method: zip.Deflate,
		})
		if err != nil {
			t.Fatalf("zip entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close zip file: %v", err)
	}
}

type cliErrEnvelope struct {
	OK      bool           `json:"ok"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details"`
}

func parseErrEnvelope(t *testing.T, stderr string) cliErrEnvelope {
	t.Helper()
	var env cliErrEnvelope
	if err := json.Unmarshal([]byte(stderr), &env); err != nil {
		t.Fatalf("unmarshal stderr error JSON: %v\nstderr:\n%s", err, stderr)
	}
	return env
}

// TestE2ECopyModeAndLocalModGuard exercises independent local import, --copy --dry-run,
// real copy deployment, LOCAL_MODIFIED guard on uninstall, --force override, and TARGET_CONFLICT.
func TestE2ECopyModeAndLocalModGuard(t *testing.T) {
	cli := newIsolatedCLI(t)
	work := t.TempDir()

	srcRoot := filepath.Join(work, "local-src")
	srcSkill := filepath.Join(srcRoot, "copy-guard")
	writeSkillBody(t, srcSkill, "copy-guard", "Copy mode guard skill", "Original body")

	// 1. `kitter add local <dir>` creates an independent copy in central library (NOT a symlink).
	var addOut struct {
		Source  string `json:"source"`
		Added   int    `json:"added"`
		Skipped int    `json:"skipped"`
	}
	cli.runJSON(&addOut, "add", "local", srcRoot, "--json")
	if addOut.Added != 1 {
		t.Fatalf("expected added=1, got %+v", addOut)
	}

	libSkillDir := filepath.Join(cli.dataDir, "skills", "copy-guard")
	libInfo, err := os.Lstat(libSkillDir)
	if err != nil {
		t.Fatalf("lstat library skill %s: %v", libSkillDir, err)
	}
	if libInfo.Mode()&os.ModeSymlink != 0 || !libInfo.IsDir() {
		t.Fatalf("library skill must be an independent directory, got mode=%v", libInfo.Mode())
	}
	// Mutating the original source dir must not mutate the library copy.
	writeSkillBody(t, srcSkill, "copy-guard", "Copy mode guard skill", "Mutated upstream source")
	libBytes, err := os.ReadFile(filepath.Join(libSkillDir, "SKILL.md"))
	if err != nil {
		t.Fatalf("read library SKILL.md: %v", err)
	}
	if !strings.Contains(string(libBytes), "Original body") {
		t.Fatalf("library copy was mutated by source edit: %s", string(libBytes))
	}

	// 2. `kitter install ... --copy --dry-run --json` plans a copy and leaves disk untouched.
	projDir := filepath.Join(work, "project")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	deployedDir := filepath.Join(projDir, ".agents", "skills", "copy-guard")

	var dryOut struct {
		OK      bool   `json:"ok"`
		DryRun  bool   `json:"dry_run"`
		Command string `json:"command"`
		Actions []struct {
			Op     string `json:"op"`
			Target string `json:"target"`
			Detail string `json:"detail"`
		} `json:"actions"`
	}
	cli.runJSON(&dryOut, "install", "copy-guard", "--project", projDir, "--target", "universal", "--copy", "--dry-run", "--json")
	if !dryOut.OK || !dryOut.DryRun || dryOut.Command != "install" || len(dryOut.Actions) == 0 {
		t.Fatalf("unexpected dry-run envelope: %+v", dryOut)
	}
	foundCopyPlan := false
	for _, act := range dryOut.Actions {
		if strings.Contains(strings.ToLower(act.Op+" "+act.Detail), "copy") && strings.HasSuffix(act.Target, "copy-guard") {
			foundCopyPlan = true
		}
	}
	if !foundCopyPlan {
		t.Fatalf("expected planned copy action for copy-guard, got: %+v", dryOut.Actions)
	}
	if _, err := os.Lstat(deployedDir); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not create deployed path %s (err=%v)", deployedDir, err)
	}

	// 3. Real `--copy` install creates a real directory (not symlink) with SKILL.md.
	cli.run("install", "copy-guard", "--project", projDir, "--target", "universal", "--copy", "--json")
	depInfo, err := os.Lstat(deployedDir)
	if err != nil {
		t.Fatalf("lstat deployed copy %s: %v", deployedDir, err)
	}
	if depInfo.Mode()&os.ModeSymlink != 0 || !depInfo.IsDir() {
		t.Fatalf("deployed copy must be a real directory, got mode=%v", depInfo.Mode())
	}
	deployedManifest := filepath.Join(deployedDir, "SKILL.md")
	if _, err := os.Stat(deployedManifest); err != nil {
		t.Fatalf("deployed copy missing SKILL.md: %v", err)
	}

	// 4. Edit SKILL.md in deployed copy -> uninstall without --force must fail with LOCAL_MODIFIED.
	if err := os.WriteFile(deployedManifest, append(libBytes, []byte("\nLocal project edit.\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr := cli.runExpectError("uninstall", "copy-guard", "--project", projDir, "--target", "universal", "--json")
	modEnv := parseErrEnvelope(t, stderr)
	if modEnv.OK || modEnv.Code != string(domain.CodeLocalModified) {
		t.Fatalf("expected ok=false code=LOCAL_MODIFIED, got %+v", modEnv)
	}
	rawPaths, ok := modEnv.Details["paths"].([]any)
	if !ok || len(rawPaths) == 0 {
		t.Fatalf("expected non-empty details.paths in LOCAL_MODIFIED error, got %+v", modEnv.Details)
	}
	foundModPath := false
	for _, p := range rawPaths {
		if ps, ok := p.(string); ok && strings.Contains(ps, "copy-guard") {
			foundModPath = true
		}
	}
	if !foundModPath {
		t.Fatalf("details.paths %v does not reference modified copy-guard path", rawPaths)
	}
	if _, err := os.Stat(deployedManifest); err != nil {
		t.Fatalf("modified copy must NOT be deleted when LOCAL_MODIFIED blocks uninstall: %v", err)
	}

	// 5. Uninstall with --force succeeds and deletes the copy.
	cli.run("uninstall", "copy-guard", "--project", projDir, "--target", "universal", "--force", "--json")
	if _, err := os.Lstat(deployedDir); !os.IsNotExist(err) {
		t.Fatalf("expected %s to be removed after --force uninstall, err=%v", deployedDir, err)
	}

	// 6. Pre-create unmanaged dir at target -> install fails with TARGET_CONFLICT and details.conflicts.
	writeSkillBody(t, deployedDir, "copy-guard", "Unmanaged pre-existing skill", "Do not overwrite")
	_, conflictStderr := cli.runExpectError("install", "copy-guard", "--project", projDir, "--target", "universal", "--copy", "--json")
	confEnv := parseErrEnvelope(t, conflictStderr)
	if confEnv.OK || confEnv.Code != string(domain.CodeTargetConflict) {
		t.Fatalf("expected ok=false code=TARGET_CONFLICT, got %+v", confEnv)
	}
	rawConflicts, ok := confEnv.Details["conflicts"].([]any)
	if !ok || len(rawConflicts) == 0 {
		t.Fatalf("expected non-empty details.conflicts in TARGET_CONFLICT error, got %+v", confEnv.Details)
	}
}

// TestE2ECLISkillsRootIsolation verifies `--skills-root` operates directly on an external skills folder
// without dropping any Kitter metadata files inside it.
func TestE2ECLISkillsRootIsolation(t *testing.T) {
	cli := newIsolatedCLI(t)
	work := t.TempDir()

	extDir := filepath.Join(work, "external-skills")
	writeSkillBody(t, filepath.Join(extDir, "ext-alpha"), "ext-alpha", "Pre-existing external skill", "Alpha body")

	anotherSrc := filepath.Join(work, "import-src")
	writeSkillBody(t, filepath.Join(anotherSrc, "ext-beta"), "ext-beta", "Imported into external root", "Beta body")

	var before []namedSkillRow
	cli.runJSON(&before, "--skills-root", extDir, "--json", "list")
	if !hasSkillName(before, "ext-alpha") {
		t.Fatalf("expected ext-alpha in --skills-root list, got %+v", before)
	}

	cli.run("--skills-root", extDir, "add", "local", anotherSrc)

	var after []namedSkillRow
	cli.runJSON(&after, "--skills-root", extDir, "--json", "list")
	if !hasSkillName(after, "ext-alpha") || !hasSkillName(after, "ext-beta") {
		t.Fatalf("expected both ext-alpha and ext-beta in --skills-root list, got %+v", after)
	}
	if _, err := os.Stat(filepath.Join(extDir, "ext-beta", "SKILL.md")); err != nil {
		t.Fatalf("expected ext-beta written into external skills root: %v", err)
	}

	// External skills dir must contain ZERO Kitter metadata files.
	forbidden := []string{
		"config.json",
		"registry.json",
		"deployments.json",
		"sync.json",
		"sources.json",
		"tags.json",
		"presets.json",
	}
	for _, meta := range forbidden {
		if _, err := os.Lstat(filepath.Join(extDir, meta)); !os.IsNotExist(err) {
			t.Fatalf("external skills root must not contain Kitter metadata file %q", meta)
		}
	}
}

type namedSkillRow struct {
	Name string `json:"name"`
}

func hasSkillName(rows []namedSkillRow, want string) bool {
	for _, r := range rows {
		if r.Name == want {
			return true
		}
	}
	return false
}

// TestE2ESourcePluginsLifecycle tests built-in archive (valid + Zip Slip), git (monorepo subdir updates),
// existing (unmanaged agent skill discovery), and user JS custom Source plugin lifecycle.
func TestE2ESourcePluginsLifecycle(t *testing.T) {
	cli := newIsolatedCLI(t)
	work := t.TempDir()
	ctx := context.Background()

	// --- 1. Built-in `archive` plugin: valid .skill ZIP + malicious Zip Slip rejection ---
	validArchive := filepath.Join(work, "bundle.skill")
	writeZipArchive(t, validArchive, map[string]string{
		"zipped-skill/SKILL.md": "---\nname: zipped-skill\ndescription: Imported from archive\n---\n\nZip body.\n",
	})
	var archOut struct {
		Source string `json:"source"`
		Added  int    `json:"added"`
	}
	cli.runJSON(&archOut, "add", "archive", validArchive, "--json")
	if archOut.Source != "archive" || archOut.Added != 1 {
		t.Fatalf("expected archive import added=1, got %+v", archOut)
	}
	if _, err := os.Stat(filepath.Join(cli.dataDir, "skills", "zipped-skill", "SKILL.md")); err != nil {
		t.Fatalf("zipped-skill missing in library: %v", err)
	}

	slipArchive := filepath.Join(work, "zipslip.skill")
	writeZipArchive(t, slipArchive, map[string]string{
		"../escape.txt":         "pwned",
		"evil-skill/SKILL.md":   "---\nname: evil-skill\ndescription: Evil\n---\n\nBody.\n",
	})
	cli.runExpectError("add", "archive", slipArchive, "--json")
	if _, err := os.Stat(filepath.Join(cli.dataDir, "skills", "evil-skill")); !os.IsNotExist(err) {
		t.Fatalf("Zip Slip archive must not import skills")
	}

	// --- 2. Built-in `git` plugin: local bare monorepo subdir update accuracy ---
	bareRepo := filepath.Join(work, "monorepo.git")
	if err := os.MkdirAll(bareRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, bareRepo, "init", "--bare", "-b", "main")

	cloneDir := filepath.Join(work, "mono-work")
	runGitCmd(t, work, "clone", bareRepo, cloneDir)
	writeSkillBody(t, filepath.Join(cloneDir, "skills", "alpha"), "alpha", "Alpha monorepo skill", "Alpha v1")
	writeSkillBody(t, filepath.Join(cloneDir, "skills", "beta"), "beta", "Beta monorepo skill", "Beta v1")
	runGitCmd(t, cloneDir, "add", ".")
	runGitCmd(t, cloneDir, "commit", "-m", "initial monorepo skills")
	runGitCmd(t, cloneDir, "push", "-u", "origin", "main")

	var gitAddOut struct {
		Source string `json:"source"`
		Added  int    `json:"added"`
	}
	cli.runJSON(&gitAddOut, "add", "git", bareRepo, "--json")
	if gitAddOut.Source != "git" || gitAddOut.Added != 2 {
		t.Fatalf("expected git monorepo import added=2, got %+v", gitAddOut)
	}

	// Commit a change ONLY to skills/beta.
	writeSkillBody(t, filepath.Join(cloneDir, "skills", "beta"), "beta", "Beta monorepo skill", "Beta v2 updated")
	runGitCmd(t, cloneDir, "add", "skills/beta/SKILL.md")
	runGitCmd(t, cloneDir, "commit", "-m", "update beta only")
	runGitCmd(t, cloneDir, "push", "origin", "main")

	svc, err := core.Open(cli.dataDir, core.WithHomeDir(cli.userHome))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	avail, err := svc.CheckSkillUpdates(ctx, nil)
	if err != nil {
		t.Fatalf("CheckSkillUpdates: %v", err)
	}
	if avail != 1 {
		t.Fatalf("expected exactly 1 skill update available (beta only), got %d", avail)
	}
	summaries, err := svc.ListSkills(ctx, "")
	if err != nil {
		t.Fatalf("ListSkills: %v", err)
	}
	updateState := map[string]bool{}
	for _, s := range summaries {
		updateState[s.Record.Name] = s.Record.UpdateAvailable
	}
	if !updateState["beta"] {
		t.Fatalf("expected beta UpdateAvailable=true, got state=%v", updateState)
	}
	if updateState["alpha"] {
		t.Fatalf("expected alpha UpdateAvailable=false (unchanged subdir), got state=%v", updateState)
	}

	// --- 3. Built-in `existing` plugin: discover and import unmanaged agent skill ---
	unmanagedDir := filepath.Join(cli.userHome, ".agents", "skills", "preinstalled-skill")
	writeSkillBody(t, unmanagedDir, "preinstalled-skill", "Unmanaged global agent skill", "Preinstalled body")

	sess, err := svc.ScanSource(ctx, "existing", "")
	if err != nil {
		t.Fatalf("ScanSource(existing): %v", err)
	}
	defer func() { _ = sess.Close() }()

	foundPreinstalled := false
	for _, cand := range sess.Result.Candidates {
		if cand.Name == "preinstalled-skill" {
			foundPreinstalled = true
		}
	}
	if !foundPreinstalled {
		t.Fatalf("expected existing plugin to discover preinstalled-skill, got %+v", sess.Result.Candidates)
	}
	impSummary, err := sess.Import([]string{"preinstalled-skill"}, "")
	if err != nil {
		t.Fatalf("import existing skill: %v", err)
	}
	if impSummary.Added != 1 {
		t.Fatalf("expected existing import added=1, got %+v", impSummary)
	}
	if _, err := os.Stat(filepath.Join(cli.dataDir, "skills", "preinstalled-skill", "SKILL.md")); err != nil {
		t.Fatalf("preinstalled-skill missing in library after import: %v", err)
	}

	// --- 4. Custom user JS Source plugin: add, list, disable, enable, remove ---
	customPluginPath := filepath.Join(work, "custom-e2e.js")
	customPluginCode := `import { defineSource } from "kitter-source";
export default defineSource({
  apiVersion: 1,
  id: "custom-e2e-source",
  name: "Custom E2E Source",
  description: "Minimal user source plugin for E2E verification.",
  input: { kind: "address", label: "Custom URL" },
  supportsUpdate: false,
  match(input) { return String(input || "").startsWith("custom-e2e://"); },
  fetch(ctx, input) {
    return { sourceLabel: "Custom E2E", defaultGroupName: "Custom", locator: input, candidates: [] };
  },
  checkUpdate() { return { status: "unsupported" }; },
});
`
	if err := os.WriteFile(customPluginPath, []byte(customPluginCode), 0o644); err != nil {
		t.Fatal(err)
	}

	cli.run("sources", "add", customPluginPath, "--json")

	findSource := func(id string) (domain.SourcePluginDescriptor, bool) {
		var out struct {
			Sources []domain.SourcePluginDescriptor `json:"sources"`
		}
		cli.runJSON(&out, "sources", "list", "--json")
		for _, s := range out.Sources {
			if s.ID == id {
				return s, true
			}
		}
		return domain.SourcePluginDescriptor{}, false
	}

	desc, ok := findSource("custom-e2e-source")
	if !ok || desc.Builtin || !desc.Enabled {
		t.Fatalf("expected enabled user source custom-e2e-source, got found=%v desc=%+v", ok, desc)
	}

	cli.run("sources", "disable", "custom-e2e-source", "--json")
	if desc, ok = findSource("custom-e2e-source"); !ok || desc.Enabled {
		t.Fatalf("expected custom-e2e-source disabled, got found=%v desc=%+v", ok, desc)
	}

	cli.run("sources", "enable", "custom-e2e-source", "--json")
	if desc, ok = findSource("custom-e2e-source"); !ok || !desc.Enabled {
		t.Fatalf("expected custom-e2e-source re-enabled, got found=%v desc=%+v", ok, desc)
	}

	cli.run("sources", "remove", "custom-e2e-source", "--json")
	if _, ok = findSource("custom-e2e-source"); ok {
		t.Fatalf("expected custom-e2e-source removed from sources list")
	}
}

// TestE2ESyncPluginTwoDevicesMergeAndConflict exercises two isolated Kitter devices syncing
// via built-in git-sync against a local bare Git repo: initial sync, concurrent non-blocking
// merge + conflict detection, conflict resolution (--choice both), snapshots, versions, and restore.
func TestE2ESyncPluginTwoDevicesMergeAndConflict(t *testing.T) {
	work := t.TempDir()
	bareSyncRepo := filepath.Join(work, "sync-remote.git")
	if err := os.MkdirAll(bareSyncRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, bareSyncRepo, "init", "--bare", "-b", "main")

	devA := newIsolatedCLI(t)
	devB := newIsolatedCLI(t)

	// Connect both devices to the shared bare Git remote.
	devA.run("sync", "device", "DeviceA")
	devB.run("sync", "device", "DeviceB")
	devA.run("sync", "connect", "git-sync", "--remote", bareSyncRepo, "--branch", "main", "--json")
	devB.run("sync", "connect", "git-sync", "--remote", bareSyncRepo, "--branch", "main", "--json")

	// Device A adds skill-one & skill-two and syncs.
	srcAB := filepath.Join(work, "src-ab")
	writeSkillBody(t, filepath.Join(srcAB, "skill-one"), "skill-one", "First synced skill", "Shared v1")
	writeSkillBody(t, filepath.Join(srcAB, "skill-two"), "skill-two", "Second synced skill", "Two v1")
	devA.run("add", "local", srcAB)
	devA.run("sync", "now", "--json")

	// Device B syncs and receives both skills.
	devB.run("sync", "now", "--json")
	listNames := func(c *isolatedCLI) map[string]bool {
		var rows []struct {
			Name string `json:"name"`
		}
		c.runJSON(&rows, "list", "--json")
		out := make(map[string]bool, len(rows))
		for _, r := range rows {
			out[r.Name] = true
		}
		return out
	}

	bSkills := listNames(devB)
	if !bSkills["skill-one"] || !bSkills["skill-two"] {
		t.Fatalf("expected Device B to receive skill-one and skill-two, got %v", bSkills)
	}

	// Simulate concurrent edits:
	// Device A modifies skill-one and syncs.
	writeSkillBody(t, filepath.Join(devA.dataDir, "skills", "skill-one"), "skill-one", "First synced skill", "Device A concurrent edit")
	devA.run("sync", "now", "--json")

	// Device B modifies skill-one differently AND adds skill-three, then syncs.
	writeSkillBody(t, filepath.Join(devB.dataDir, "skills", "skill-one"), "skill-one", "First synced skill", "Device B concurrent edit")
	srcThree := filepath.Join(work, "src-three")
	writeSkillBody(t, filepath.Join(srcThree, "skill-three"), "skill-three", "Third skill added during conflict", "Three v1")
	devB.run("add", "local", srcThree)
	devB.run("sync", "now", "--json")

	// Verify skill-three synced without blocking (Device A receives skill-three on sync).
	devA.run("sync", "now", "--json")
	if aSkills := listNames(devA); !aSkills["skill-three"] {
		t.Fatalf("expected skill-three to sync to Device A without being blocked by skill-one conflict, got %v", aSkills)
	}

	// Verify skill-one conflict is reported on Device B and local version is preserved.
	var conflicts []domain.SyncConflict
	devB.runJSON(&conflicts, "sync", "conflicts", "--json")
	if len(conflicts) != 1 || conflicts[0].StorageName != "skill-one" {
		t.Fatalf("expected 1 conflict for skill-one on Device B, got %+v", conflicts)
	}
	localContent, err := os.ReadFile(filepath.Join(devB.dataDir, "skills", "skill-one", "SKILL.md"))
	if err != nil {
		t.Fatalf("read Device B local skill-one: %v", err)
	}
	if !strings.Contains(string(localContent), "Device B concurrent edit") {
		t.Fatalf("Device B local version was not preserved: %s", string(localContent))
	}

	// Device B resolves conflict with --choice both -> local + -remote both exist, conflicts empty.
	devB.run("sync", "resolve", "skill-one", "--choice", "both", "--json")

	var afterConflicts []domain.SyncConflict
	devB.runJSON(&afterConflicts, "sync", "conflicts", "--json")
	if len(afterConflicts) != 0 {
		t.Fatalf("expected empty conflicts list after resolve, got %+v", afterConflicts)
	}
	bSkillsAfterResolve := listNames(devB)
	if !bSkillsAfterResolve["skill-one"] {
		t.Fatalf("expected local skill-one to remain after --choice both, got %v", bSkillsAfterResolve)
	}
	remoteCopyName := ""
	for name := range bSkillsAfterResolve {
		if strings.HasPrefix(name, "skill-one-remote") {
			remoteCopyName = name
			break
		}
	}
	if remoteCopyName == "" {
		t.Fatalf("expected a skill-one-remote* copy after --choice both, got %v", bSkillsAfterResolve)
	}
	remoteContent, err := os.ReadFile(filepath.Join(devB.dataDir, "skills", remoteCopyName, "SKILL.md"))
	if err != nil {
		t.Fatalf("read %s SKILL.md: %v", remoteCopyName, err)
	}
	if !strings.Contains(string(remoteContent), "Device A concurrent edit") {
		t.Fatalf("expected remote copy to hold Device A edit, got: %s", string(remoteContent))
	}

	// Create snapshot -> list versions -> delete skill-two -> restore version -> verify restored.
	devB.run("sync", "snapshot", "before change", "--json")

	var versions []domain.SyncSnapshot
	devB.runJSON(&versions, "sync", "versions", "--json")
	targetVersionID := ""
	for _, v := range versions {
		if strings.Contains(v.Message, "before change") {
			targetVersionID = v.ID
			break
		}
	}
	if targetVersionID == "" {
		t.Fatalf("expected snapshot with message 'before change' in versions, got %+v", versions)
	}

	devB.run("remove", "skill-two", "--json")
	if bSkillsDeleted := listNames(devB); bSkillsDeleted["skill-two"] {
		t.Fatalf("expected skill-two removed before restore, got %v", bSkillsDeleted)
	}

	devB.run("sync", "restore", targetVersionID, "--json")
	if bSkillsRestored := listNames(devB); !bSkillsRestored["skill-two"] {
		t.Fatalf("expected skill-two restored from snapshot %s, got %v", targetVersionID, bSkillsRestored)
	}
	if _, err := os.Stat(filepath.Join(devB.dataDir, "skills", "skill-two", "SKILL.md")); err != nil {
		t.Fatalf("restored skill-two SKILL.md missing on disk: %v", err)
	}
}

// TestExecHelperProcess acts as a cross-platform subprocess target invoked by
// TestE2ESourcePluginLocalExec via os.Executable().
func TestExecHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	var args []string
	for i, a := range os.Args {
		if a == "--" {
			args = os.Args[i+1:]
			break
		}
	}
	if len(args) == 0 {
		os.Exit(2)
	}
	switch args[0] {
	case "fetch":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: fetch <revFile> <outDir>")
			os.Exit(2)
		}
		revBytes, err := os.ReadFile(args[1])
		if err != nil {
			fmt.Fprintf(os.Stderr, "read rev: %v\n", err)
			os.Exit(3)
		}
		rev := strings.TrimSpace(string(revBytes))
		stdinBytes, _ := io.ReadAll(os.Stdin)
		skillDir := filepath.Join(args[2], "exec-generated-skill")
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "mkdir: %v\n", err)
			os.Exit(4)
		}
		content := fmt.Sprintf("---\nname: exec-generated-skill\ndescription: Generated by local exec (%s)\n---\n\n# Exec Skill\n\nrev=%s tag=%s stdin=%s\n",
			rev, rev, os.Getenv("KITTER_EXEC_TAG"), strings.TrimSpace(string(stdinBytes)))
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write skill: %v\n", err)
			os.Exit(5)
		}
		fmt.Print(rev)
		os.Exit(0)
	case "version":
		if len(args) < 2 {
			os.Exit(2)
		}
		revBytes, err := os.ReadFile(args[1])
		if err != nil {
			fmt.Fprintf(os.Stderr, "read rev: %v\n", err)
			os.Exit(3)
		}
		fmt.Print(strings.TrimSpace(string(revBytes)))
		os.Exit(0)
	case "fail":
		fmt.Fprint(os.Stderr, "simulated non-zero failure")
		os.Exit(7)
	default:
		os.Exit(2)
	}
}

// TestE2ESourcePluginLocalExec exercises ctx.exec.which and ctx.exec.run inside a custom
// JS Source plugin end-to-end: fetch -> import -> checkUpdate -> update, plus non-zero exit
// handling and AllowIO=false enforcement during match().
func TestE2ESourcePluginLocalExec(t *testing.T) {
	work := t.TempDir()
	home := filepath.Join(work, "home")
	dataDir := filepath.Join(work, "data")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}

	selfExe, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test executable: %v", err)
	}
	revFile := filepath.Join(work, "upstream-rev.txt")
	if err := os.WriteFile(revFile, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}

	exeJSON, _ := json.Marshal(selfExe)
	revFileJSON, _ := json.Marshal(revFile)

	pluginPath := filepath.Join(work, "exec-source.js")
	pluginCode := fmt.Sprintf(`import { defineSource } from "kitter-source";
const HELPER = %s;
const REV_FILE = %s;

export default defineSource({
  apiVersion: 1,
  id: "exec-skill-source",
  name: "Exec Skill Source",
  description: "Fetches skills via a local CLI command.",
  input: { kind: "address", label: "Spec" },
  supportsUpdate: true,

  match(input) {
    return String(input || "").startsWith("exec-test://");
  },

  fetch(ctx, input) {
    const gitBin = ctx.exec.which("git");
    if (!gitBin) {
      throw new Error("expected ctx.exec.which('git') to locate git");
    }
    const missingBin = ctx.exec.which("kitter-nonexistent-binary-xyz-999");
    if (missingBin !== "") {
      throw new Error("expected empty string for missing binary, got: " + missingBin);
    }

    const failRes = ctx.exec.run({
      command: HELPER,
      args: ["-test.run=^TestExecHelperProcess$", "--", "fail"],
      env: { GO_WANT_HELPER_PROCESS: "1" },
    });
    if (failRes.ok || failRes.exitCode !== 7 || !failRes.stderr.includes("simulated non-zero failure")) {
      throw new Error("unexpected non-zero exec result: " + JSON.stringify(failRes));
    }

    const outDir = ctx.path.join(ctx.stagingDir, "out");
    ctx.fs.mkdir(outDir);
    const res = ctx.exec.run(
      HELPER,
      ["-test.run=^TestExecHelperProcess$", "--", "fetch", REV_FILE, outDir],
      {
        cwd: ctx.stagingDir,
        env: { GO_WANT_HELPER_PROCESS: "1", KITTER_EXEC_TAG: "alpha" },
        stdin: "hello-from-plugin",
        timeoutMs: 15000,
      },
    );
    if (!res.ok) {
      throw new Error("helper fetch failed: " + res.stderr);
    }
    const rev = res.stdout.trim();
    const discovered = ctx.skills.discover(outDir);
    return {
      sourceLabel: "Exec CLI",
      defaultGroupName: "ExecCLI",
      locator: input,
      revision: rev,
      candidates: discovered.map((s) => ({
        name: s.name,
        description: s.description,
        subpath: s.subpath,
        dir: s.dir,
        locator: input,
        revision: rev,
      })),
    };
  },

  checkUpdate(ctx, skill) {
    const res = ctx.exec.run(
      HELPER,
      ["-test.run=^TestExecHelperProcess$", "--", "version", REV_FILE],
      { env: { GO_WANT_HELPER_PROCESS: "1" } },
    );
    if (!res.ok) {
      return { status: "error", error: res.stderr };
    }
    const latest = res.stdout.trim();
    if (skill.revision && latest === skill.revision) {
      return { status: "up_to_date", latestRevision: latest };
    }
    return { status: "update_available", latestRevision: latest };
  },
});
`, string(exeJSON), string(revFileJSON))
	if err := os.WriteFile(pluginPath, []byte(pluginCode), 0o644); err != nil {
		t.Fatal(err)
	}

	svc, err := core.Open(dataDir, core.WithHomeDir(home))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	ctx := context.Background()

	desc, err := svc.AddSourceFromLocal(ctx, pluginPath)
	if err != nil {
		t.Fatalf("AddSourceFromLocal: %v", err)
	}
	if desc.ID != "exec-skill-source" {
		t.Fatalf("unexpected descriptor ID: %+v", desc)
	}

	// Scan via auto-match and import into library.
	sess, err := svc.ScanSource(ctx, "", "exec-test://demo")
	if err != nil {
		t.Fatalf("ScanSource: %v", err)
	}
	defer func() { _ = sess.Close() }()

	if len(sess.Result.Candidates) != 1 || sess.Result.Candidates[0].Name != "exec-generated-skill" {
		t.Fatalf("unexpected candidates: %+v", sess.Result.Candidates)
	}
	summary, err := sess.Import(nil, "")
	if err != nil || summary.Added != 1 {
		t.Fatalf("Import failed: summary=%+v err=%v", summary, err)
	}

	skillMD := filepath.Join(dataDir, "skills", "exec-generated-skill", "SKILL.md")
	bodyV1, err := os.ReadFile(skillMD)
	if err != nil {
		t.Fatalf("read imported SKILL.md: %v", err)
	}
	if !strings.Contains(string(bodyV1), "rev=v1 tag=alpha stdin=hello-from-plugin") {
		t.Fatalf("unexpected v1 SKILL.md content: %s", string(bodyV1))
	}

	// Verify update check reports up_to_date, then update_available after upstream changes, then update succeeds.
	sk, err := svc.ResolveSkill(ctx, "exec-generated-skill")
	if err != nil {
		t.Fatalf("ResolveSkill: %v", err)
	}
	rec := sk.Record
	checkRes, err := svc.CheckPluginSourceUpdate(ctx, rec)
	if err != nil || checkRes.Status != domain.SourceUpdateUpToDate {
		t.Fatalf("expected up_to_date, got res=%+v err=%v", checkRes, err)
	}

	if err := os.WriteFile(revFile, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	checkRes, err = svc.CheckPluginSourceUpdate(ctx, rec)
	if err != nil || checkRes.Status != domain.SourceUpdateAvailable || checkRes.LatestRevision != "v2" {
		t.Fatalf("expected update_available(v2), got res=%+v err=%v", checkRes, err)
	}

	if err := svc.UpdatePluginSkill(ctx, rec.EffectiveStorageName(), false); err != nil {
		t.Fatalf("UpdatePluginSkill: %v", err)
	}
	bodyV2, err := os.ReadFile(skillMD)
	if err != nil {
		t.Fatalf("read updated SKILL.md: %v", err)
	}
	if !strings.Contains(string(bodyV2), "rev=v2 tag=alpha stdin=hello-from-plugin") {
		t.Fatalf("unexpected v2 SKILL.md content: %s", string(bodyV2))
	}

	// Verify AllowIO=false blocks execRun during match().
	badMatchPath := filepath.Join(work, "bad-match.js")
	badMatchCode := `import { defineSource } from "kitter-source";
import { execRun } from "kitter-cap";
export default defineSource({
  apiVersion: 1,
  id: "bad-match-exec",
  name: "Bad Match",
  input: { kind: "address" },
  match(input) {
    execRun({ command: "git", args: ["--version"] });
    return true;
  },
  fetch() { return { candidates: [] }; },
});
`
	if err := os.WriteFile(badMatchPath, []byte(badMatchCode), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddSourceFromLocal(ctx, badMatchPath); err != nil {
		t.Fatalf("AddSourceFromLocal(bad-match): %v", err)
	}
	if _, err := svc.ScanSource(ctx, "", "anything://bad-match"); err == nil {
		t.Fatalf("expected execRun during match() to be denied")
	}
}
