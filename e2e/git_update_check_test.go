package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/domain"
)

func (c *isolatedCLI) execInDir(dir string, args ...string) (string, string, error) {
	cmd := exec.Command(c.binPath, args...)
	cmd.Dir = dir
	cmd.Env = c.env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func (c *isolatedCLI) runInDir(dir string, args ...string) string {
	c.t.Helper()
	stdout, stderr, err := c.execInDir(dir, args...)
	if err != nil {
		c.t.Fatalf("kitter %s (dir=%s) failed: %v\nstdout:\n%s\nstderr:\n%s",
			strings.Join(args, " "), dir, err, stdout, stderr)
	}
	return stdout
}

func (c *isolatedCLI) runJSONInDir(dir string, dst any, args ...string) {
	c.t.Helper()
	raw := c.runInDir(dir, args...)
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		c.t.Fatalf("unmarshal JSON from `kitter %s`: %v\nraw:\n%s", strings.Join(args, " "), err, raw)
	}
}

func mkdirTestDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
}

func initBareRepoWithClone(t *testing.T, parent, name string) (string, string) {
	t.Helper()
	bareDir := filepath.Join(parent, name)
	mkdirTestDir(t, bareDir)
	runGitCmd(t, bareDir, "init", "--bare", "-b", "main")
	cloneDir := filepath.Join(parent, name+"-work")
	runGitCmd(t, parent, "clone", bareDir, cloneDir)
	return bareDir, cloneDir
}

func commitAllAndPush(t *testing.T, cloneDir, message string) {
	t.Helper()
	runGitCmd(t, cloneDir, "add", "-A")
	runGitCmd(t, cloneDir, "commit", "-m", message)
	runGitCmd(t, cloneDir, "push", "origin", "main")
}

type gitSkillListRow struct {
	Name            string `json:"name"`
	UpdateAvailable bool   `json:"update_available"`
}

func listSkillStates(t *testing.T, cli *isolatedCLI) map[string]bool {
	t.Helper()
	var rows []gitSkillListRow
	cli.runJSON(&rows, "list", "--json")
	states := make(map[string]bool, len(rows))
	for _, row := range rows {
		states[row.Name] = row.UpdateAvailable
	}
	return states
}

// TestE2EGitRelativePathsAndDeletedSkillUpdates covers:
//   - relative, existing-name, `~/`, and `../` local Git imports in `kitter add git`
//   - deleted/moved SKILL.md detection for both subdir and root skills in git.js checkUpdate
//   - partial check failures still persisting successful results and surfacing non-zero CLI errors
func TestE2EGitRelativePathsAndDeletedSkillUpdates(t *testing.T) {
	cli := newIsolatedCLI(t)
	work := t.TempDir()

	// 1. Import via ./repo.git, existing relative repo.git, ~/repo.git, and ../repo.git.
	_, monoWork := initBareRepoWithClone(t, work, "monorepo.git")
	writeSkillBody(t, filepath.Join(monoWork, "skills", "alpha"), "alpha", "Alpha skill", "Alpha v1")
	writeSkillBody(t, filepath.Join(monoWork, "skills", "beta"), "beta", "Beta skill", "Beta v1")
	commitAllAndPush(t, monoWork, "initial monorepo skills")

	var addOut struct {
		Source string `json:"source"`
		Added  int    `json:"added"`
	}
	cli.runJSONInDir(work, &addOut, "add", "git", "./monorepo.git", "--json")
	if addOut.Source != "git" || addOut.Added != 2 {
		t.Fatalf("expected ./monorepo.git added=2, got %+v", addOut)
	}

	_, namedWork := initBareRepoWithClone(t, work, "named-repo.git")
	writeSkillBody(t, filepath.Join(namedWork, "skills", "named"), "named", "Named skill", "Named v1")
	commitAllAndPush(t, namedWork, "named skill")
	cli.runJSONInDir(work, &addOut, "add", "git", "named-repo.git", "--json")
	if addOut.Added != 1 {
		t.Fatalf("expected existing relative named-repo.git added=1, got %+v", addOut)
	}

	homeBare := filepath.Join(cli.userHome, "home-repo.git")
	mkdirTestDir(t, homeBare)
	runGitCmd(t, homeBare, "init", "--bare", "-b", "main")
	homeWork := filepath.Join(work, "home-work")
	runGitCmd(t, work, "clone", homeBare, homeWork)
	writeSkillBody(t, homeWork, "home-skill", "Home skill", "Home v1")
	commitAllAndPush(t, homeWork, "home skill")
	cli.runJSONInDir(work, &addOut, "add", "git", "~/home-repo.git", "--json")
	if addOut.Added != 1 {
		t.Fatalf("expected ~/home-repo.git added=1, got %+v", addOut)
	}

	_, parentWork := initBareRepoWithClone(t, work, "parent-repo.git")
	writeSkillBody(t, parentWork, "parent-skill", "Parent skill", "Parent v1")
	commitAllAndPush(t, parentWork, "parent skill")
	nested := filepath.Join(work, "nested")
	mkdirTestDir(t, nested)
	cli.runJSONInDir(nested, &addOut, "add", "git", "../parent-repo.git", "--json")
	if addOut.Added != 1 {
		t.Fatalf("expected ../parent-repo.git added=1, got %+v", addOut)
	}

	states := listSkillStates(t, cli)
	for _, name := range []string{"alpha", "beta", "named", "home-skill", "parent-skill"} {
		if _, ok := states[name]; !ok {
			t.Fatalf("expected skill %q in library, got states=%v", name, states)
		}
	}

	// 2. Make beta detect an update first so we can verify failures clear stale UpdateAvailable.
	writeSkillBody(t, filepath.Join(monoWork, "skills", "beta"), "beta", "Beta skill", "Beta v2")
	commitAllAndPush(t, monoWork, "update beta")

	var checkOut struct {
		Updates  int      `json:"updates"`
		Failures []string `json:"failures"`
	}
	cli.runJSON(&checkOut, "check", "--json")
	if checkOut.Updates != 1 || len(checkOut.Failures) != 0 {
		t.Fatalf("expected 1 update and no failures, got %+v", checkOut)
	}
	states = listSkillStates(t, cli)
	if !states["beta"] || states["alpha"] {
		t.Fatalf("expected beta update=true and alpha update=false, got %v", states)
	}

	// 3. Update alpha, delete beta SKILL.md, and replace root SKILL.md with a directory.
	writeSkillBody(t, filepath.Join(monoWork, "skills", "alpha"), "alpha", "Alpha skill", "Alpha v2")
	if err := os.Remove(filepath.Join(monoWork, "skills", "beta", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	commitAllAndPush(t, monoWork, "update alpha and delete beta SKILL.md")

	if err := os.Remove(filepath.Join(homeWork, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(homeWork, "SKILL.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(homeWork, "SKILL.md", "inner.txt"), []byte("not a skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	commitAllAndPush(t, homeWork, "replace root SKILL.md with directory")

	// --json: keep updates count, include failure details, exit non-zero.
	stdout, stderr, err := cli.exec("check", "--json")
	if err == nil {
		t.Fatalf("expected check --json to fail on partial check errors\nstdout:\n%s", stdout)
	}
	checkOut = struct {
		Updates  int      `json:"updates"`
		Failures []string `json:"failures"`
	}{}
	if err := json.Unmarshal([]byte(stdout), &checkOut); err != nil {
		t.Fatalf("decode check --json stdout: %v\nraw:\n%s", err, stdout)
	}
	if checkOut.Updates != 1 {
		t.Fatalf("expected updates=1 (alpha only), got %+v", checkOut)
	}
	joinedFailures := strings.Join(checkOut.Failures, "; ")
	for _, want := range []string{"beta", "home-skill", "SKILL.md"} {
		if !strings.Contains(joinedFailures, want) {
			t.Fatalf("expected failures to mention %q, got %q", want, joinedFailures)
		}
	}
	if !strings.Contains(stderr, "beta") {
		t.Fatalf("expected stderr error envelope to mention beta, got:\n%s", stderr)
	}

	// Successful result persisted and errored skill clears a previously true flag.
	states = listSkillStates(t, cli)
	if !states["alpha"] {
		t.Fatalf("expected alpha UpdateAvailable=true after partial check, got %v", states)
	}
	if states["beta"] || states["home-skill"] {
		t.Fatalf("expected failed skills UpdateAvailable=false, got %v", states)
	}

	// Plain output: report update count and failure details, exit non-zero.
	stdout, stderr, err = cli.exec("check")
	if err == nil {
		t.Fatalf("expected plain check to fail on partial check errors\nstdout:\n%s", stdout)
	}
	if !strings.Contains(stdout, "1") || !strings.Contains(stdout, "skill") {
		t.Fatalf("expected update count on stdout, got %q", stdout)
	}
	if !strings.Contains(stderr, "beta") || !strings.Contains(stderr, "SKILL.md") {
		t.Fatalf("expected failure details on stderr, got:\n%s", stderr)
	}

	// 4. Update alpha, then check again: no updates are available but check errors remain.
	cli.run("update", "alpha")
	states = listSkillStates(t, cli)
	if states["alpha"] {
		t.Fatalf("expected alpha UpdateAvailable=false after update, got %v", states)
	}
	stdout, _, err = cli.exec("check", "--json")
	if err == nil {
		t.Fatalf("expected check --json to fail when all remaining checks fail\nstdout:\n%s", stdout)
	}
	checkOut = struct {
		Updates  int      `json:"updates"`
		Failures []string `json:"failures"`
	}{}
	if err := json.Unmarshal([]byte(stdout), &checkOut); err != nil {
		t.Fatalf("decode check --json stdout: %v\nraw:\n%s", err, stdout)
	}
	if checkOut.Updates != 0 || len(checkOut.Failures) == 0 {
		t.Fatalf("expected updates=0 with failures, got %+v", checkOut)
	}
	joinedFailures = strings.Join(checkOut.Failures, "; ")
	if !strings.Contains(joinedFailures, "beta") || !strings.Contains(joinedFailures, "home-skill") {
		t.Fatalf("expected failures to mention beta and home-skill, got %q", joinedFailures)
	}
	stdout, stderr, err = cli.exec("check")
	if err == nil {
		t.Fatalf("expected plain check to fail when no updates are available but checks fail\nstdout:\n%s", stdout)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Fatalf("expected no update count output when updates=0, got %q", stdout)
	}
	if !strings.Contains(stderr, "beta") {
		t.Fatalf("expected beta failure on stderr, got:\n%s", stderr)
	}
}

// TestE2EAppCheckUpdatesRefreshesOnPartialFailure verifies SkillsStore.CheckUpdates
// reports the partial failure while still refreshing UI state with successful results.
func TestE2EAppCheckUpdatesRefreshesOnPartialFailure(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	homeDir := filepath.Join(root, "home")
	work := filepath.Join(root, "work")
	mkdirTestDir(t, homeDir)
	mkdirTestDir(t, work)

	bare, clone := initBareRepoWithClone(t, work, "app-repo.git")
	writeSkillBody(t, filepath.Join(clone, "skills", "alpha"), "alpha", "Alpha skill", "Alpha v1")
	writeSkillBody(t, filepath.Join(clone, "skills", "beta"), "beta", "Beta skill", "Beta v1")
	commitAllAndPush(t, clone, "initial")

	store, err := app.Open(dataDir,
		app.WithHomeDir(homeDir),
		app.WithCurrentVersion("0.1.0"),
		app.WithDirOpener(func(string) error { return nil }),
	)
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	sess, err := store.Sources.ScanSource(ctx, "git", bare)
	if err != nil {
		t.Fatalf("ScanSource: %v", err)
	}
	if err := <-sess.Import(nil, ""); err != nil {
		t.Fatalf("Import: %v", err)
	}
	_ = sess.Close()

	writeSkillBody(t, filepath.Join(clone, "skills", "alpha"), "alpha", "Alpha skill", "Alpha v2")
	if err := os.Remove(filepath.Join(clone, "skills", "beta", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	commitAllAndPush(t, clone, "update alpha and delete beta SKILL.md")

	checkErr := <-store.Skills.CheckUpdates()
	if checkErr == nil {
		t.Fatalf("expected CheckUpdates to return partial failure error")
	}
	if !strings.Contains(checkErr.Error(), "beta") || !strings.Contains(checkErr.Error(), "SKILL.md") {
		t.Fatalf("unexpected CheckUpdates error: %v", checkErr)
	}
	states := map[string]bool{}
	for _, sk := range store.Skills.Items.Peek() {
		states[sk.Record.Name] = sk.Record.UpdateAvailable
	}
	if !states["alpha"] {
		t.Fatalf("expected refreshed UI state to show alpha update, got %v", states)
	}
	if states["beta"] {
		t.Fatalf("expected beta update flag false, got %v", states)
	}
	if lastErr := store.Skills.LastError.Peek(); !strings.Contains(lastErr, "beta") {
		t.Fatalf("expected LastError to surface failure, got %q", lastErr)
	}
}

// TestE2ELegacyGitUpdateRequiresOriginalSkillLocation verifies legacy OriginGit updates
// fail with ErrNotFound instead of substituting unrelated skills, and check results do not
// leave deleted original locations marked as update available.
func TestE2ELegacyGitUpdateRequiresOriginalSkillLocation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	mkdirTestDir(t, work)

	rootBare, rootWork := initBareRepoWithClone(t, work, "root-repo.git")
	writeSkillBody(t, rootWork, "legacy-root", "Root skill", "Root v1")
	commitAllAndPush(t, rootWork, "root skill")

	subBare, subWork := initBareRepoWithClone(t, work, "sub-repo.git")
	writeSkillBody(t, filepath.Join(subWork, "skills", "keep"), "keep", "Keep skill", "Keep v1")
	writeSkillBody(t, filepath.Join(subWork, "skills", "gone"), "gone", "Gone skill", "Gone v1")
	commitAllAndPush(t, subWork, "sub skills")

	lib, err := library.Open(filepath.Join(root, "data"))
	if err != nil {
		t.Fatalf("library.Open: %v", err)
	}
	for _, bare := range []string{rootBare, subBare} {
		scan, err := source.ScanGit(ctx, bare, nil)
		if err != nil {
			t.Fatalf("ScanGit(%s): %v", bare, err)
		}
		if _, err := scan.ImportAll(lib, "legacy", domain.LocalInstallCopy); err != nil {
			_ = scan.Close()
			t.Fatalf("ImportAll: %v", err)
		}
		_ = scan.Close()
	}

	// Delete the root SKILL.md and add an unrelated subdir skill.
	if err := os.Remove(filepath.Join(rootWork, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	writeSkillBody(t, filepath.Join(rootWork, "skills", "other"), "other", "Other skill", "Other v1")
	commitAllAndPush(t, rootWork, "replace root skill with other")

	// Update keep and remove the gone subdirectory entirely.
	writeSkillBody(t, filepath.Join(subWork, "skills", "keep"), "keep", "Keep skill", "Keep v2")
	if err := os.RemoveAll(filepath.Join(subWork, "skills", "gone")); err != nil {
		t.Fatal(err)
	}
	commitAllAndPush(t, subWork, "update keep and delete gone")

	avail, err := source.CheckUpdates(ctx, lib, nil)
	if err == nil {
		t.Fatalf("expected CheckUpdates to surface missing SKILL.md errors, got nil")
	}
	if !strings.Contains(err.Error(), "legacy-root") || !strings.Contains(err.Error(), "gone") {
		t.Fatalf("expected CheckUpdates error to mention legacy-root and gone, got %v", err)
	}
	if avail != 1 {
		t.Fatalf("expected exactly 1 available update (keep), got %d", avail)
	}
	state := map[string]bool{}
	for _, name := range []string{"legacy-root", "keep", "gone"} {
		rec, err := lib.Record(name)
		if err != nil {
			t.Fatalf("Record(%s): %v", name, err)
		}
		state[name] = rec.UpdateAvailable
	}
	if state["legacy-root"] {
		t.Fatalf("deleted root skill must not report update available")
	}
	if state["gone"] {
		t.Fatalf("deleted subdir skill must not report update available")
	}
	if !state["keep"] {
		t.Fatalf("expected keep to report update available, got %v", state)
	}

	for _, name := range []string{"legacy-root", "gone"} {
		rec, err := lib.Record(name)
		if err != nil {
			t.Fatalf("Record(%s): %v", name, err)
		}
		if err := source.UpdateSkillByStorage(ctx, lib, rec.EffectiveStorageName()); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("expected ErrNotFound updating %s, got %v", name, err)
		}
	}
	rootMD, err := os.ReadFile(filepath.Join(lib.LibraryDir(), "legacy-root", "SKILL.md"))
	if err != nil || !strings.Contains(string(rootMD), "Root v1") {
		t.Fatalf("legacy-root library content changed unexpectedly: %q (err=%v)", string(rootMD), err)
	}

	keepRec, err := lib.Record("keep")
	if err != nil {
		t.Fatalf("Record(keep): %v", err)
	}
	if err := source.UpdateSkillByStorage(ctx, lib, keepRec.EffectiveStorageName()); err != nil {
		t.Fatalf("UpdateSkillByStorage(keep): %v", err)
	}
	keepMD, err := os.ReadFile(filepath.Join(lib.LibraryDir(), "keep", "SKILL.md"))
	if err != nil || !strings.Contains(string(keepMD), "Keep v2") {
		t.Fatalf("expected keep updated to v2, got %q (err=%v)", string(keepMD), err)
	}

	// Removing the legacy remote repository must surface an error via source.CheckUpdates
	// instead of silently succeeding.
	if err := os.RemoveAll(subBare); err != nil {
		t.Fatal(err)
	}
	if _, err := source.CheckUpdates(ctx, lib, nil); err == nil || !strings.Contains(err.Error(), "keep") {
		t.Fatalf("expected legacy remote ls-remote failure to mention keep, got %v", err)
	}
}

// TestE2EGitCheckUpdateNonASCIISubpath verifies git.js checkUpdate handles non-ASCII
// (e.g. Chinese) subpath names without tripping over Git's default path quoting.
func TestE2EGitCheckUpdateNonASCIISubpath(t *testing.T) {
	cli := newIsolatedCLI(t)
	work := t.TempDir()

	_, repoWork := initBareRepoWithClone(t, work, "unicode-repo.git")
	writeSkillBody(t, filepath.Join(repoWork, "skills", "中文技能"), "cn-skill", "Chinese path skill", "v1")
	commitAllAndPush(t, repoWork, "initial unicode skill")

	var addOut struct {
		Added int `json:"added"`
	}
	cli.runJSONInDir(work, &addOut, "add", "git", "./unicode-repo.git", "--json")
	if addOut.Added != 1 {
		t.Fatalf("expected added=1, got %+v", addOut)
	}

	writeSkillBody(t, filepath.Join(repoWork, "skills", "中文技能"), "cn-skill", "Chinese path skill", "v2")
	commitAllAndPush(t, repoWork, "update unicode skill")

	var checkOut struct {
		Updates  int      `json:"updates"`
		Failures []string `json:"failures"`
	}
	cli.runJSON(&checkOut, "check", "--json")
	if checkOut.Updates != 1 || len(checkOut.Failures) != 0 {
		t.Fatalf("expected unicode subpath update_available=1 with no failures, got %+v", checkOut)
	}
}

func TestE2EGitCheckUpdateTreeFailures(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Git 包装脚本需要 POSIX shell")
	}
	cli := newIsolatedCLI(t)
	work := t.TempDir()
	_, repo := initBareRepoWithClone(t, work, "root.git")
	writeSkillBody(t, repo, "root-skill", "Root skill", "v1")
	commitAllAndPush(t, repo, "add root skill")
	cli.runInDir(work, "add", "git", "./root.git", "--json")
	if err := os.Remove(filepath.Join(repo, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	commitAllAndPush(t, repo, "delete root skill")

	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	cli.env = append(cli.env, "PATH="+work+":"+os.Getenv("PATH"))
	for _, tc := range []struct{ arg, want string }{
		{"clone", "forced clone failure"},
		{"ls-tree", "forced ls-tree failure"},
		{"--filter=blob:none", "SKILL.md not found at original location"},
	} {
		t.Run(tc.arg, func(t *testing.T) {
			script := `#!/bin/sh
for arg in "$@"; do
  if [ "$arg" = "` + tc.arg + `" ]; then
    echo "forced ` + tc.arg + ` failure" >&2
    exit 1
  fi
done
exec "` + git + `" "$@"
`
			if err := os.WriteFile(filepath.Join(work, "git"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			stdout, stderr, err := cli.exec("check", "--json")
			var result struct {
				Updates  int      `json:"updates"`
				Failures []string `json:"failures"`
			}
			if err == nil || json.Unmarshal([]byte(stdout), &result) != nil || result.Updates != 0 ||
				len(result.Failures) != 1 || !strings.Contains(result.Failures[0], tc.want) {
				t.Fatalf("expected check to fail with %q, got %v\nstdout: %s\nstderr: %s", tc.want, err, stdout, stderr)
			}
		})
	}
}
