package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

type gitRepoFixture struct {
	t    *testing.T
	ctx  context.Context
	root string
	bare string
	work string
}

func newGitRepoFixture(t *testing.T, relBare string) *gitRepoFixture {
	t.Helper()
	if _, ok := platform.FindTool("git"); !ok {
		t.Skip("git not installed in test environment")
	}
	root := t.TempDir()
	bare := filepath.Join(root, filepath.FromSlash(relBare))
	work := filepath.Join(root, "work")
	if err := os.MkdirAll(filepath.Dir(bare), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	f := &gitRepoFixture{t: t, ctx: context.Background(), root: root, bare: bare, work: work}
	f.git(filepath.Dir(bare), "init", "--bare", "-q", "-b", "main", bare)
	f.git(root, "init", "-q", "-b", "main", work)
	f.git(work, "config", "user.name", "Kitter Test")
	f.git(work, "config", "user.email", "kitter-test@example.invalid")
	f.git(work, "remote", "add", "origin", bare)
	return f
}

func (f *gitRepoFixture) git(dir string, args ...string) string {
	f.t.Helper()
	res, err := platform.RunGit(f.ctx, dir, args...)
	if err != nil {
		f.t.Fatalf("git %s in %s: %v\nstdout: %s\nstderr: %s",
			strings.Join(args, " "), dir, err, res.StdoutString(), res.StderrString())
	}
	return strings.TrimSpace(res.StdoutString())
}

func (f *gitRepoFixture) writeSkill(relDir, name, desc, body string) {
	f.t.Helper()
	f.writeFile(relDir+"/SKILL.md", fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n%s\n", name, desc, body))
}

func (f *gitRepoFixture) writeFile(rel, content string) {
	f.t.Helper()
	p := filepath.Join(f.work, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *gitRepoFixture) commitAll(msg string) string {
	f.t.Helper()
	f.git(f.work, "add", "-A")
	f.git(f.work, "commit", "-q", "-m", msg)
	return f.git(f.work, "rev-parse", "HEAD")
}

func (f *gitRepoFixture) push(refspecs ...string) {
	f.t.Helper()
	args := append([]string{"push", "-q", "origin"}, refspecs...)
	f.git(f.work, args...)
}

func (f *gitRepoFixture) pushAll() {
	f.t.Helper()
	f.git(f.work, "push", "-q", "--all", "origin")
	f.git(f.work, "push", "-q", "--tags", "origin")
}

func gitFileURL(path string) string {
	slashed := filepath.ToSlash(path)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String()
}

func newGitSourceService(t *testing.T) (*core.Service, string) {
	t.Helper()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	home := filepath.Join(root, "home")
	for _, d := range []string{dataDir, home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := core.Open(dataDir, core.WithHomeDir(home))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	return svc, dataDir
}

// configureGitURLRewrite maps a synthetic HTTPS host prefix to a local directory
// through Git's url.<base>.insteadOf so custom-domain web URLs can be tested offline.
func configureGitURLRewrite(t *testing.T, httpsPrefix, localDir string) {
	t.Helper()
	emptyCfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(emptyCfg, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	base := gitFileURL(localDir) + "/"
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", emptyCfg)
	t.Setenv("GIT_CONFIG_PARAMETERS", "")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url."+base+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", httpsPrefix)
}

func scanGitSource(t *testing.T, svc *core.Service, input string) *core.SourceScanSession {
	t.Helper()
	sess, err := svc.ScanSource(context.Background(), "", input)
	if err != nil {
		t.Fatalf("ScanSource(%q): %v", input, err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess
}

func candidateNames(candidates []domain.SourceCandidate) []string {
	names := make([]string, 0, len(candidates))
	for _, c := range candidates {
		names = append(names, c.Name)
	}
	return names
}

func findCandidate(t *testing.T, candidates []domain.SourceCandidate, name string) domain.SourceCandidate {
	t.Helper()
	for _, c := range candidates {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("candidate %q not found in %v", name, candidateNames(candidates))
	return domain.SourceCandidate{}
}

func assertNames(t *testing.T, candidates []domain.SourceCandidate, want ...string) {
	t.Helper()
	got := candidateNames(candidates)
	if len(got) != len(want) {
		t.Fatalf("candidates = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("candidates = %v, want %v", got, want)
		}
	}
}

func readSkillMD(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		t.Fatalf("read SKILL.md in %s: %v", dir, err)
	}
	return string(data)
}

func TestGitSourceFileURLVariantsAndLocatorStability(t *testing.T) {
	f := newGitRepoFixture(t, "repo.git")
	f.writeSkill("skills/alpha", "alpha", "Alpha skill", "alpha body")
	f.writeSkill("skills/beta", "beta", "Beta skill", "beta body")
	mainCommit := f.commitAll("main initial")
	f.git(f.work, "tag", "v1")
	f.push("main", "v1")

	f.git(f.work, "checkout", "-q", "-b", "feature/v2")
	f.writeSkill("skills/gamma", "gamma", "Gamma skill", "gamma body")
	featureCommit := f.commitAll("feature v2")
	f.push("feature/v2")
	f.git(f.work, "checkout", "-q", "main")

	svc, _ := newGitSourceService(t)
	ctx := context.Background()
	fileURL := gitFileURL(f.bare)

	// Plain root URL keeps repoUrl/locator/meta.repo_url exactly as input.
	sess := scanGitSource(t, svc, fileURL)
	if sess.Result.Locator != fileURL {
		t.Fatalf("result locator = %q, want %q", sess.Result.Locator, fileURL)
	}
	if sess.Result.WebURL != "" {
		t.Fatalf("file:// webUrl = %q, want empty", sess.Result.WebURL)
	}
	assertNames(t, sess.Result.Candidates, "alpha", "beta")
	for _, c := range sess.Result.Candidates {
		if c.Locator != fileURL {
			t.Fatalf("candidate %s locator = %q, want %q", c.Name, c.Locator, fileURL)
		}
		if c.Meta["repo_url"] != fileURL {
			t.Fatalf("candidate %s meta repo_url = %q, want %q", c.Name, c.Meta["repo_url"], fileURL)
		}
		if c.Meta["commit"] != mainCommit {
			t.Fatalf("candidate %s meta commit = %q, want %q", c.Name, c.Meta["commit"], mainCommit)
		}
		if c.Meta["ref"] != "" {
			t.Fatalf("candidate %s unexpected meta ref %q", c.Name, c.Meta["ref"])
		}
	}

	summary, err := sess.Import([]string{"alpha"}, "FileURL")
	if err != nil || summary.Added != 1 || summary.Skipped != 0 {
		t.Fatalf("import alpha: summary=%+v err=%v", summary, err)
	}
	// Re-importing the same plain URL must keep the same IdentityKey and skip duplicates.
	sessAgain := scanGitSource(t, svc, fileURL)
	summaryAgain, err := sessAgain.Import([]string{"alpha"}, "FileURL")
	if err != nil || summaryAgain.Added != 0 || summaryAgain.Skipped != 1 {
		t.Fatalf("re-import alpha: summary=%+v err=%v", summaryAgain, err)
	}
	sk, err := svc.ResolveSkill(ctx, "alpha")
	if err != nil {
		t.Fatalf("ResolveSkill(alpha): %v", err)
	}
	if sk.Record.Origin.Locator != fileURL {
		t.Fatalf("stored origin locator = %q, want %q", sk.Record.Origin.Locator, fileURL)
	}
	if sk.Record.Origin.Meta["repo_url"] != fileURL {
		t.Fatalf("stored meta repo_url = %q, want %q", sk.Record.Origin.Meta["repo_url"], fileURL)
	}

	// Branch fragment (including slash in branch name). feature/v2 forks from main,
	// so it still contains alpha/beta plus the new gamma skill.
	sessBranch := scanGitSource(t, svc, fileURL+"#feature/v2")
	assertNames(t, sessBranch.Result.Candidates, "alpha", "beta", "gamma")
	gamma := findCandidate(t, sessBranch.Result.Candidates, "gamma")
	if gamma.Meta["ref"] != "feature/v2" {
		t.Fatalf("branch meta ref = %q, want feature/v2", gamma.Meta["ref"])
	}
	if gamma.Meta["commit"] != featureCommit {
		t.Fatalf("branch meta commit = %q, want %q", gamma.Meta["commit"], featureCommit)
	}

	// Tag fragment.
	sessTag := scanGitSource(t, svc, fileURL+"#v1")
	assertNames(t, sessTag.Result.Candidates, "alpha", "beta")
	alphaTag := findCandidate(t, sessTag.Result.Candidates, "alpha")
	if alphaTag.Meta["ref"] != "v1" {
		t.Fatalf("tag meta ref = %q, want v1", alphaTag.Meta["ref"])
	}

	// Commit OID fragment.
	sessCommit := scanGitSource(t, svc, fileURL+"#"+mainCommit)
	assertNames(t, sessCommit.Result.Candidates, "alpha", "beta")
	alphaCommit := findCandidate(t, sessCommit.Result.Candidates, "alpha")
	if alphaCommit.Meta["ref"] != mainCommit || alphaCommit.Meta["ref_type"] != "commit" {
		t.Fatalf("commit meta ref/ref_type = %q/%q, want %q/commit", alphaCommit.Meta["ref"], alphaCommit.Meta["ref_type"], mainCommit)
	}

	// Branch fragment with @skill filter.
	sessFilter := scanGitSource(t, svc, fileURL+"#feature/v2@gamma")
	assertNames(t, sessFilter.Result.Candidates, "gamma")

	// Native local .git path with #ref fragment (non-file://) must also parse and update cleanly.
	sessLocalRef, err := svc.ScanSource(ctx, "git", f.bare+"#feature/v2@gamma")
	if err != nil {
		t.Fatalf("ScanSource(local .git#ref): %v", err)
	}
	defer func() { _ = sessLocalRef.Close() }()
	assertNames(t, sessLocalRef.Result.Candidates, "gamma")
	if summary, err := sessLocalRef.Import([]string{"gamma"}, "LocalGit"); err != nil || summary.Added != 1 {
		t.Fatalf("import gamma from local .git#ref: summary=%+v err=%v", summary, err)
	}
	gammaLocal, err := svc.ResolveSkill(ctx, "gamma")
	if err != nil {
		t.Fatalf("ResolveSkill(gamma): %v", err)
	}
	if err := svc.UpdatePluginSkill(ctx, gammaLocal.Record.EffectiveStorageName(), false); err != nil {
		t.Fatalf("UpdatePluginSkill(local .git#ref): %v", err)
	}
}

func TestGitSourceSelfHostedGitLabWebURLs(t *testing.T) {
	f := newGitRepoFixture(t, "gitlab/team/subteam/repo.git")
	configureGitURLRewrite(t, "https://gitlab.corp.com/", filepath.Join(f.root, "gitlab"))

	f.writeSkill("packages/teams/core/skills/alpha", "alpha", "Alpha v1", "alpha v1 body")
	f.writeFile("packages/teams/core/skills/alpha/references/guide.md", "# Guide\n")
	f.writeSkill("packages/teams/core/skills/beta", "beta", "Beta v1", "beta v1 body")
	f.commitAll("main")

	f.git(f.work, "checkout", "-q", "-b", "feature/v2")
	f.writeSkill("packages/teams/core/skills/gamma", "gamma", "Gamma v1", "gamma v1 body")
	f.commitAll("feature/v2")

	f.git(f.work, "checkout", "-q", "-b", "dual", "main")
	f.writeSkill("packages/teams/core/skills/dual-skill", "dual-branch", "Dual branch", "branch body")
	f.commitAll("dual branch content")

	f.git(f.work, "checkout", "-q", "-b", "dual-tag-tmp", "main")
	f.writeSkill("packages/teams/core/skills/dual-skill", "dual-tag", "Dual tag", "tag body")
	f.commitAll("dual tag content")
	f.git(f.work, "tag", "dual")
	f.git(f.work, "checkout", "-q", "main")
	f.git(f.work, "branch", "-D", "dual-tag-tmp")
	f.pushAll()

	svc, _ := newGitSourceService(t)
	repoBase := "https://gitlab.corp.com/team/subteam/repo"

	// Main tree URL with multi-level subgroup.
	sess := scanGitSource(t, svc, repoBase+"/-/tree/main/packages/teams/core/skills")
	if sess.Result.Locator != repoBase+".git" {
		t.Fatalf("locator = %q, want %q", sess.Result.Locator, repoBase+".git")
	}
	if sess.Result.WebURL != repoBase {
		t.Fatalf("webUrl = %q, want %q", sess.Result.WebURL, repoBase)
	}
	if sess.Result.SourceLabel != "team/subteam/repo" {
		t.Fatalf("sourceLabel = %q, want team/subteam/repo", sess.Result.SourceLabel)
	}
	if sess.Result.DefaultGroupName != "repo" {
		t.Fatalf("defaultGroupName = %q, want repo", sess.Result.DefaultGroupName)
	}
	assertNames(t, sess.Result.Candidates, "alpha", "beta")
	alpha := findCandidate(t, sess.Result.Candidates, "alpha")
	if alpha.Meta["repo_url"] != repoBase+".git" {
		t.Fatalf("alpha meta repo_url = %q", alpha.Meta["repo_url"])
	}
	if alpha.Meta["ref"] != "main" || alpha.Meta["ref_type"] != "branch" {
		t.Fatalf("alpha meta ref/ref_type = %q/%q, want main/branch", alpha.Meta["ref"], alpha.Meta["ref_type"])
	}
	if alpha.Meta["subpath"] != "packages/teams/core/skills/alpha" {
		t.Fatalf("alpha meta subpath = %q", alpha.Meta["subpath"])
	}
	if alpha.Subpath != "packages/teams/core/skills/alpha" {
		t.Fatalf("alpha subpath = %q", alpha.Subpath)
	}

	// Branch name containing "/" is matched via ls-remote longest prefix (feature/v2, not feature).
	sessSlash := scanGitSource(t, svc, repoBase+"/-/tree/feature/v2/packages/teams/core/skills")
	assertNames(t, sessSlash.Result.Candidates, "alpha", "beta", "gamma")
	gamma := findCandidate(t, sessSlash.Result.Candidates, "gamma")
	if gamma.Meta["ref"] != "feature/v2" || gamma.Meta["ref_type"] != "branch" {
		t.Fatalf("slash branch ref/ref_type = %q/%q, want feature/v2/branch", gamma.Meta["ref"], gamma.Meta["ref_type"])
	}
	if gamma.Meta["subpath"] != "packages/teams/core/skills/gamma" {
		t.Fatalf("slash branch subpath = %q", gamma.Meta["subpath"])
	}

	// Encoded %2F branch name in URL.
	sessEncoded := scanGitSource(t, svc, repoBase+"/-/tree/feature%2Fv2/packages/teams/core/skills")
	assertNames(t, sessEncoded.Result.Candidates, "alpha", "beta", "gamma")
	encodedGamma := findCandidate(t, sessEncoded.Result.Candidates, "gamma")
	if encodedGamma.Meta["ref"] != "feature/v2" {
		t.Fatalf("encoded branch ref = %q, want feature/v2", encodedGamma.Meta["ref"])
	}

	// Same-name branch/tag priority: branch by default, tag when ref_type=tags, branch when ref_type=heads.
	sessDefault := scanGitSource(t, svc, repoBase+"/-/tree/dual/packages/teams/core/skills")
	dualBranch := findCandidate(t, sessDefault.Result.Candidates, "dual-branch")
	if dualBranch.Meta["ref_type"] != "branch" {
		t.Fatalf("default priority ref_type = %q, want branch", dualBranch.Meta["ref_type"])
	}

	sessTags := scanGitSource(t, svc, repoBase+"/-/tree/dual/packages/teams/core/skills?ref_type=tags")
	dualTag := findCandidate(t, sessTags.Result.Candidates, "dual-tag")
	if dualTag.Meta["ref_type"] != "tag" {
		t.Fatalf("ref_type=tags ref_type = %q, want tag", dualTag.Meta["ref_type"])
	}
	if summary, err := sessTags.Import([]string{"dual-tag"}, "Dual"); err != nil || summary.Added != 1 {
		t.Fatalf("import dual-tag: summary=%+v err=%v", summary, err)
	}
	dualRec, err := svc.ResolveSkill(context.Background(), "dual-tag")
	if err != nil {
		t.Fatalf("ResolveSkill(dual-tag): %v", err)
	}
	if checkRes, err := svc.CheckPluginSourceUpdate(context.Background(), dualRec.Record); err != nil || checkRes.Status != domain.SourceUpdateUpToDate {
		t.Fatalf("dual tag check update: res=%+v err=%v", checkRes, err)
	}

	sessHeads := scanGitSource(t, svc, repoBase+"/-/tree/dual/packages/teams/core/skills?ref_type=heads")
	findCandidate(t, sessHeads.Result.Candidates, "dual-branch")
	if sessHeads.Result.Candidates[0].Meta["ref_type"] != "branch" {
		t.Fatalf("ref_type=heads ref_type = %q, want branch", sessHeads.Result.Candidates[0].Meta["ref_type"])
	}

	// Blob link to SKILL.md resolves to the skill directory.
	sessBlob := scanGitSource(t, svc, repoBase+"/-/blob/main/packages/teams/core/skills/alpha/SKILL.md?ref_type=heads#L1")
	assertNames(t, sessBlob.Result.Candidates, "alpha")
	blobAlpha := findCandidate(t, sessBlob.Result.Candidates, "alpha")
	if blobAlpha.Meta["subpath"] != "packages/teams/core/skills/alpha" {
		t.Fatalf("blob SKILL.md meta subpath = %q", blobAlpha.Meta["subpath"])
	}
	if blobAlpha.Meta["ref"] != "main" || blobAlpha.Meta["ref_type"] != "branch" {
		t.Fatalf("blob ref/ref_type = %q/%q, want main/branch", blobAlpha.Meta["ref"], blobAlpha.Meta["ref_type"])
	}

	// Blob link to a nested reference file walks up to the enclosing SKILL.md directory.
	sessRefBlob := scanGitSource(t, svc, repoBase+"/-/blob/main/packages/teams/core/skills/alpha/references/guide.md")
	assertNames(t, sessRefBlob.Result.Candidates, "alpha")
	refBlobAlpha := findCandidate(t, sessRefBlob.Result.Candidates, "alpha")
	if refBlobAlpha.Meta["subpath"] != "packages/teams/core/skills/alpha" {
		t.Fatalf("blob reference meta subpath = %q", refBlobAlpha.Meta["subpath"])
	}

	// Anchor fragments on tree URLs are ignored and do not override the ref.
	sessAnchor := scanGitSource(t, svc, repoBase+"/-/tree/main/packages/teams/core/skills#readme")
	assertNames(t, sessAnchor.Result.Candidates, "alpha", "beta")
	if sessAnchor.Result.Candidates[0].Meta["ref"] != "main" {
		t.Fatalf("anchor URL ref = %q, want main", sessAnchor.Result.Candidates[0].Meta["ref"])
	}

	// Unsafe traversal subpath must be rejected before touching the filesystem.
	if _, err := svc.ScanSource(context.Background(), "", repoBase+"/-/tree/main/%2e%2e/secret"); err == nil {
		t.Fatalf("expected unsafe subpath error, got nil")
	} else if !strings.Contains(strings.ToLower(err.Error()), "unsafe") && !strings.Contains(strings.ToLower(err.Error()), "invalid") {
		t.Fatalf("unexpected unsafe subpath error: %v", err)
	}

	// Blob link to a root file without any enclosing SKILL.md must fail instead of scanning the entire repo.
	f.writeFile("README.md", "# Repo Readme\n")
	f.commitAll("add readme")
	f.push("main")
	if _, err := svc.ScanSource(context.Background(), "", repoBase+"/-/blob/main/README.md"); err == nil {
		t.Fatalf("expected error for blob README.md with no enclosing SKILL.md, got nil")
	}
	if _, err := svc.ScanSource(context.Background(), "", repoBase+"/-/blob/main/does-not-exist.md"); err == nil {
		t.Fatalf("expected error for non-existent blob path, got nil")
	}

	// Global longest prefix match across branches and tags: tag "release/v2" beats shorter branch "release".
	f.git(f.work, "checkout", "-q", "-b", "release", "main")
	f.writeSkill("packages/teams/core/skills/rel", "rel-branch", "Release branch", "branch body")
	f.commitAll("release branch")
	f.git(f.work, "checkout", "-q", "-b", "release-tag-tmp", "main")
	f.writeSkill("packages/teams/core/skills/rel", "rel-tag", "Release tag", "tag body")
	f.commitAll("release/v2 tag")
	f.git(f.work, "tag", "release/v2")
	f.git(f.work, "checkout", "-q", "main")
	f.git(f.work, "branch", "-D", "release-tag-tmp")
	f.pushAll()

	sessLongTag := scanGitSource(t, svc, repoBase+"/-/tree/release/v2/packages/teams/core/skills")
	relTag := findCandidate(t, sessLongTag.Result.Candidates, "rel-tag")
	if relTag.Meta["ref"] != "release/v2" || relTag.Meta["ref_type"] != "tag" {
		t.Fatalf("longest tag match ref/ref_type = %q/%q, want release/v2/tag", relTag.Meta["ref"], relTag.Meta["ref_type"])
	}

	// Explicit ref_type=tags must not silently fall back to a same-name branch when the tag does not exist.
	if _, err := svc.ScanSource(context.Background(), "", repoBase+"/-/tree/release/packages/teams/core/skills?ref_type=tags"); err == nil {
		t.Fatalf("expected error when ref_type=tags targets a non-existent tag shadowed by branch 'release'")
	}
}

func TestGitSourceUpdateLoopWithBranchSlashAndDeepSubdir(t *testing.T) {
	f := newGitRepoFixture(t, "gitlab/team/subteam/repo.git")
	configureGitURLRewrite(t, "https://gitlab.corp.com/", filepath.Join(f.root, "gitlab"))

	f.writeSkill("packages/teams/core/skills/alpha", "alpha", "Alpha v1", "alpha v1 body")
	f.commitAll("main")

	f.git(f.work, "checkout", "-q", "-b", "feature/v2")
	f.writeSkill("packages/teams/core/skills/gamma", "gamma", "Gamma v1", "gamma v1 body")
	f.commitAll("gamma v1")
	f.pushAll()

	svc, _ := newGitSourceService(t)
	ctx := context.Background()
	repoBase := "https://gitlab.corp.com/team/subteam/repo"

	sess := scanGitSource(t, svc, repoBase+"/-/tree/feature/v2/packages/teams/core/skills")
	assertNames(t, sess.Result.Candidates, "alpha", "gamma")
	summary, err := sess.Import([]string{"gamma"}, "TeamSkills")
	if err != nil || summary.Added != 1 {
		t.Fatalf("import gamma: summary=%+v err=%v", summary, err)
	}

	sk, err := svc.ResolveSkill(ctx, "gamma")
	if err != nil {
		t.Fatalf("ResolveSkill(gamma): %v", err)
	}
	rec := sk.Record
	identity := rec.IdentityKey()
	if rec.Origin.Locator != repoBase+".git" {
		t.Fatalf("origin locator = %q, want %q", rec.Origin.Locator, repoBase+".git")
	}
	if rec.Origin.WebURL != repoBase {
		t.Fatalf("origin webUrl = %q, want %q", rec.Origin.WebURL, repoBase)
	}
	if rec.Origin.Meta["ref"] != "feature/v2" || rec.Origin.Meta["ref_type"] != "branch" {
		t.Fatalf("origin meta ref/ref_type = %q/%q", rec.Origin.Meta["ref"], rec.Origin.Meta["ref_type"])
	}
	if rec.Origin.Meta["subpath"] != "packages/teams/core/skills/gamma" {
		t.Fatalf("origin meta subpath = %q", rec.Origin.Meta["subpath"])
	}

	checkRes, err := svc.CheckPluginSourceUpdate(ctx, rec)
	if err != nil || checkRes.Status != domain.SourceUpdateUpToDate {
		t.Fatalf("initial check update: res=%+v err=%v", checkRes, err)
	}

	// Advance the branch with a new commit touching the deep skill directory.
	f.writeSkill("packages/teams/core/skills/gamma", "gamma", "Gamma v2", "gamma v2 body")
	newCommit := f.commitAll("gamma v2")
	f.push("feature/v2")

	checkRes, err = svc.CheckPluginSourceUpdate(ctx, rec)
	if err != nil || checkRes.Status != domain.SourceUpdateAvailable {
		t.Fatalf("expected update_available after remote commit, got res=%+v err=%v", checkRes, err)
	}
	if checkRes.LatestRevision == "" {
		t.Fatalf("expected non-empty latest revision")
	}

	if err := svc.UpdatePluginSkill(ctx, rec.EffectiveStorageName(), false); err != nil {
		t.Fatalf("UpdatePluginSkill: %v", err)
	}
	updated, err := svc.ResolveSkill(ctx, "gamma")
	if err != nil {
		t.Fatalf("ResolveSkill after update: %v", err)
	}
	body := readSkillMD(t, updated.Path)
	if !strings.Contains(body, "Gamma v2") || !strings.Contains(body, "gamma v2 body") {
		t.Fatalf("updated SKILL.md missing v2 content:\n%s", body)
	}
	if updated.Record.IdentityKey() != identity {
		t.Fatalf("identity changed after update: got %q, want %q", updated.Record.IdentityKey(), identity)
	}
	if updated.Record.Origin.Meta["ref"] != "feature/v2" || updated.Record.Origin.Meta["ref_type"] != "branch" {
		t.Fatalf("ref lost after update: %+v", updated.Record.Origin.Meta)
	}
	if updated.Record.Origin.Meta["subpath"] != "packages/teams/core/skills/gamma" {
		t.Fatalf("subpath lost after update: %+v", updated.Record.Origin.Meta)
	}
	if updated.Record.Origin.Meta["commit"] != newCommit {
		t.Fatalf("updated commit = %q, want %q", updated.Record.Origin.Meta["commit"], newCommit)
	}

	checkRes, err = svc.CheckPluginSourceUpdate(ctx, updated.Record)
	if err != nil || checkRes.Status != domain.SourceUpdateUpToDate {
		t.Fatalf("post-update check update: res=%+v err=%v", checkRes, err)
	}
}

func TestGitSourceCommitOIDLockAndUpdate(t *testing.T) {
	f := newGitRepoFixture(t, "gitlab/team/sub/repo.git")
	configureGitURLRewrite(t, "https://gitlab.corp.com/", filepath.Join(f.root, "gitlab"))

	f.writeSkill("skills/locked", "locked-skill", "Locked v1", "locked v1 body")
	lockedCommit := f.commitAll("locked v1")
	f.pushAll()

	svc, _ := newGitSourceService(t)
	ctx := context.Background()
	fileURL := gitFileURL(f.bare)

	sess := scanGitSource(t, svc, fileURL+"#"+lockedCommit)
	assertNames(t, sess.Result.Candidates, "locked-skill")
	cand := findCandidate(t, sess.Result.Candidates, "locked-skill")
	if cand.Meta["ref"] != lockedCommit || cand.Meta["ref_type"] != "commit" {
		t.Fatalf("meta ref/ref_type = %q/%q, want %q/commit", cand.Meta["ref"], cand.Meta["ref_type"], lockedCommit)
	}
	summary, err := sess.Import([]string{"locked-skill"}, "Locked")
	if err != nil || summary.Added != 1 {
		t.Fatalf("import locked-skill: summary=%+v err=%v", summary, err)
	}
	sk, err := svc.ResolveSkill(ctx, "locked-skill")
	if err != nil {
		t.Fatalf("ResolveSkill: %v", err)
	}
	rec := sk.Record
	originalRevision := rec.Origin.Revision

	// Move main forward; the commit-locked record must stay locked.
	f.writeSkill("skills/locked", "locked-skill", "Locked v2", "locked v2 body")
	f.commitAll("locked v2")
	f.push("main")

	checkRes, err := svc.CheckPluginSourceUpdate(ctx, rec)
	if err != nil {
		t.Fatalf("CheckPluginSourceUpdate: %v", err)
	}
	if checkRes.Status != domain.SourceUpdateUpToDate {
		t.Fatalf("commit-locked check update status = %q, want up_to_date", checkRes.Status)
	}
	if checkRes.LatestRevision != originalRevision {
		t.Fatalf("commit-locked latestRevision = %q, want %q", checkRes.LatestRevision, originalRevision)
	}

	if err := svc.UpdatePluginSkill(ctx, rec.EffectiveStorageName(), false); err != nil {
		t.Fatalf("UpdatePluginSkill locked: %v", err)
	}
	updated, err := svc.ResolveSkill(ctx, "locked-skill")
	if err != nil {
		t.Fatalf("ResolveSkill after locked update: %v", err)
	}
	body := readSkillMD(t, updated.Path)
	if !strings.Contains(body, "locked v1 body") || strings.Contains(body, "locked v2 body") {
		t.Fatalf("commit-locked update should keep v1 content:\n%s", body)
	}
	if updated.Record.Origin.Meta["ref"] != lockedCommit || updated.Record.Origin.Meta["ref_type"] != "commit" {
		t.Fatalf("commit lock metadata lost after update: %+v", updated.Record.Origin.Meta)
	}
}

func TestGitSourceAnnotatedTagUpdateCheck(t *testing.T) {
	f := newGitRepoFixture(t, "gitlab/team/sub/annotated.git")
	configureGitURLRewrite(t, "https://gitlab.corp.com/", filepath.Join(f.root, "gitlab"))

	f.writeSkill("skills/tagskill", "tag-skill", "Tag v1", "tag v1 body")
	f.writeSkill("skills/legacy", "legacy-skill", "Legacy v1", "legacy v1 body")
	tagCommit := f.commitAll("tag v1")
	f.git(f.work, "tag", "-a", "v1", "-m", "annotated v1")
	f.git(f.work, "tag", "light")
	f.pushAll()

	svc, _ := newGitSourceService(t)
	ctx := context.Background()
	repoBase := "https://gitlab.corp.com/team/sub/annotated"
	fileURL := gitFileURL(f.bare)

	// Explicit ref_type=tags on an annotated tag: checkUpdate must compare against
	// the peeled commit SHA (matching rev-parse HEAD), not the tag object SHA.
	sess := scanGitSource(t, svc, repoBase+"/-/tree/v1/skills/tagskill?ref_type=tags")
	assertNames(t, sess.Result.Candidates, "tag-skill")
	cand := findCandidate(t, sess.Result.Candidates, "tag-skill")
	if cand.Meta["ref"] != "v1" || cand.Meta["ref_type"] != "tag" {
		t.Fatalf("meta ref/ref_type = %q/%q, want v1/tag", cand.Meta["ref"], cand.Meta["ref_type"])
	}
	if cand.Meta["commit"] != tagCommit {
		t.Fatalf("meta commit = %q, want %q", cand.Meta["commit"], tagCommit)
	}
	summary, err := sess.Import([]string{"tag-skill"}, "Tagged")
	if err != nil || summary.Added != 1 {
		t.Fatalf("import tag-skill: summary=%+v err=%v", summary, err)
	}
	sk, err := svc.ResolveSkill(ctx, "tag-skill")
	if err != nil {
		t.Fatalf("ResolveSkill(tag-skill): %v", err)
	}
	checkRes, err := svc.CheckPluginSourceUpdate(ctx, sk.Record)
	if err != nil {
		t.Fatalf("CheckPluginSourceUpdate(tag-skill): %v", err)
	}
	if checkRes.Status != domain.SourceUpdateUpToDate {
		t.Fatalf("annotated tag check update status = %q, want up_to_date (latest=%q)", checkRes.Status, checkRes.LatestRevision)
	}

	// Legacy record without ref_type (fragment ref): query heads and tags, prefer peeled tag.
	sessLegacy := scanGitSource(t, svc, fileURL+"#v1")
	assertNames(t, sessLegacy.Result.Candidates, "legacy-skill", "tag-skill")
	legacyCand := findCandidate(t, sessLegacy.Result.Candidates, "legacy-skill")
	if legacyCand.Meta["ref"] != "v1" || legacyCand.Meta["ref_type"] != "" {
		t.Fatalf("legacy meta ref/ref_type = %q/%q, want v1/empty", legacyCand.Meta["ref"], legacyCand.Meta["ref_type"])
	}
	if _, err := sessLegacy.Import([]string{"legacy-skill"}, "Tagged"); err != nil {
		t.Fatalf("import legacy-skill: %v", err)
	}
	legacySkill, err := svc.ResolveSkill(ctx, "legacy-skill")
	if err != nil {
		t.Fatalf("ResolveSkill(legacy-skill): %v", err)
	}
	checkRes, err = svc.CheckPluginSourceUpdate(ctx, legacySkill.Record)
	if err != nil {
		t.Fatalf("CheckPluginSourceUpdate(legacy-skill): %v", err)
	}
	if checkRes.Status != domain.SourceUpdateUpToDate {
		t.Fatalf("legacy annotated tag check update status = %q, want up_to_date (latest=%q)", checkRes.Status, checkRes.LatestRevision)
	}

	// Lightweight tag with ref_type=tags.
	sessLight := scanGitSource(t, svc, repoBase+"/-/tree/light/skills/legacy?ref_type=tags")
	assertNames(t, sessLight.Result.Candidates, "legacy-skill")
	if sessLight.Result.Candidates[0].Meta["ref_type"] != "tag" {
		t.Fatalf("lightweight tag ref_type = %q, want tag", sessLight.Result.Candidates[0].Meta["ref_type"])
	}

	// Advancing main must not mark tag-pinned skills as updatable.
	f.writeSkill("skills/tagskill", "tag-skill", "Tag v2", "tag v2 body")
	f.commitAll("main moves past tag")
	f.push("main")
	checkRes, err = svc.CheckPluginSourceUpdate(ctx, sk.Record)
	if err != nil {
		t.Fatalf("CheckPluginSourceUpdate(tag-skill) after main advance: %v", err)
	}
	if checkRes.Status != domain.SourceUpdateUpToDate {
		t.Fatalf("tag-pinned skill should stay up_to_date after main advance, got %q (latest=%q)", checkRes.Status, checkRes.LatestRevision)
	}
	if err := svc.UpdatePluginSkill(ctx, sk.Record.EffectiveStorageName(), false); err != nil {
		t.Fatalf("UpdatePluginSkill(tag-skill): %v", err)
	}
	updatedTag, err := svc.ResolveSkill(ctx, "tag-skill")
	if err != nil {
		t.Fatalf("ResolveSkill(tag-skill) after update: %v", err)
	}
	body := readSkillMD(t, updatedTag.Path)
	if !strings.Contains(body, "tag v1 body") || strings.Contains(body, "tag v2 body") {
		t.Fatalf("tag-pinned update should keep v1 content:\n%s", body)
	}
	if updatedTag.Record.Origin.Meta["ref"] != "v1" || updatedTag.Record.Origin.Meta["ref_type"] != "tag" {
		t.Fatalf("tag metadata lost after update: %+v", updatedTag.Record.Origin.Meta)
	}

	// Root-level skill (empty subpath) under an annotated tag directly proves selectRemoteCommit
	// uses the peeled commit SHA rather than relying on subpath tree-OID fallback.
	fRoot := newGitRepoFixture(t, "gitlab/team/sub/root-annotated.git")
	configureGitURLRewrite(t, "https://gitlab.corp.com/", filepath.Join(fRoot.root, "gitlab"))
	fRoot.writeSkill(".", "root-tag-skill", "Root Tag v1", "root tag v1 body")
	rootCommit := fRoot.commitAll("root tag v1")
	fRoot.git(fRoot.work, "tag", "-a", "v1", "-m", "annotated root v1")
	fRoot.pushAll()

	rootRepoBase := "https://gitlab.corp.com/team/sub/root-annotated"
	sessRootTag := scanGitSource(t, svc, rootRepoBase+"/-/tree/v1?ref_type=tags")
	assertNames(t, sessRootTag.Result.Candidates, "root-tag-skill")
	rootCand := findCandidate(t, sessRootTag.Result.Candidates, "root-tag-skill")
	if rootCand.Subpath != "" || rootCand.Meta["commit"] != rootCommit {
		t.Fatalf("root tag candidate subpath=%q commit=%q, want empty/%q", rootCand.Subpath, rootCand.Meta["commit"], rootCommit)
	}
	if summary, err := sessRootTag.Import([]string{"root-tag-skill"}, "RootTagged"); err != nil || summary.Added != 1 {
		t.Fatalf("import root-tag-skill: summary=%+v err=%v", summary, err)
	}
	rootSkill, err := svc.ResolveSkill(ctx, "root-tag-skill")
	if err != nil {
		t.Fatalf("ResolveSkill(root-tag-skill): %v", err)
	}
	checkRes, err = svc.CheckPluginSourceUpdate(ctx, rootSkill.Record)
	if err != nil {
		t.Fatalf("CheckPluginSourceUpdate(root-tag-skill): %v", err)
	}
	if checkRes.Status != domain.SourceUpdateUpToDate || checkRes.LatestRevision != rootCommit {
		t.Fatalf("root annotated tag check update = %+v, want up_to_date with commit %q", checkRes, rootCommit)
	}

	// ls-remote failures must surface as errors, not "remote ref not found".
	bad := sk.Record
	bad.Origin.Meta = map[string]string{}
	for k, v := range sk.Record.Origin.Meta {
		bad.Origin.Meta[k] = v
	}
	bad.Origin.Meta["repo_url"] = gitFileURL(filepath.Join(t.TempDir(), "missing.git"))
	checkRes, err = svc.CheckPluginSourceUpdate(ctx, bad)
	if err != nil {
		t.Fatalf("CheckPluginSourceUpdate(bad repo): %v", err)
	}
	if checkRes.Status != domain.SourceUpdateError {
		t.Fatalf("bad repo status = %q, want error", checkRes.Status)
	}
	if checkRes.Error == "" || strings.Contains(strings.ToLower(checkRes.Error), "remote ref not found") {
		t.Fatalf("bad repo error should pass through git failure, got %q", checkRes.Error)
	}
}

func TestGitSourceRefetchPayloadValidationAndMatch(t *testing.T) {
	svc, _ := newGitSourceService(t)
	reg := svc.SourceRegistry()
	if reg == nil {
		t.Fatal("source registry not initialized")
	}
	def, ok := reg.Get("git")
	if !ok {
		t.Fatal("git source plugin not loaded")
	}
	if def.Spec.Name != "Git / skills.sh" {
		t.Fatalf("name = %q, want Git / skills.sh", def.Spec.Name)
	}
	wantDesc := "Fetch skills from GitHub, GitLab (including self-hosted), any Git URL, or skills.sh."
	if def.Spec.Description != wantDesc {
		t.Fatalf("description = %q, want %q", def.Spec.Description, wantDesc)
	}
	if def.Spec.Input.Placeholder != "owner/repo, GitHub/GitLab URL, or Git URL" {
		t.Fatalf("placeholder = %q", def.Spec.Input.Placeholder)
	}

	ctx := context.Background()
	matches := []string{
		"owner/repo",
		"owner/repo@skill",
		"https://github.com/acme/tools",
		"https://github.com/acme/tools/tree/main/skills",
		"https://github.com/acme/tools/blob/main/skills/demo/SKILL.md",
		"https://gitlab.corp.com/team/subteam/repo",
		"https://gitlab.corp.com/team/subteam/repo/-/tree/main/skills",
		"https://gitlab.corp.com/team/subteam/repo/-/blob/main/skills/demo/SKILL.md?ref_type=heads",
		"https://gitlab.corp.com:8443/team/sub/repo",
		"git@gitlab.corp.com:team/repo.git",
		"ssh://git@gitlab.corp.com:2222/team/repo.git",
		"file:///tmp/repo.git",
		"skills.sh/acme/tools",
	}
	for _, input := range matches {
		matchedDef, matched, err := reg.Match(ctx, input)
		if err != nil {
			t.Fatalf("Match(%q): %v", input, err)
		}
		if !matched || matchedDef.ID != "git" {
			t.Errorf("Match(%q) = (%v, %q), want (true, \"git\")", input, matched, matchedDef.ID)
		}
	}
	nonMatches := []string{
		"",
		"not a repo",
		`{"__kitter_git_refetch":true,"repoUrl":"https://example.com/repo.git"}`,
	}
	for _, input := range nonMatches {
		_, matched, err := reg.Match(ctx, input)
		if err != nil {
			t.Fatalf("Match(%q): %v", input, err)
		}
		if matched {
			t.Errorf("Match(%q) = true, want false", input)
		}
	}

	// Structured refetch payloads must reject unsafe subpaths before joining paths.
	payload := `{"__kitter_git_refetch":true,"repoUrl":"file:///tmp/repo.git","ref":"main","subpath":"../escape"}`
	if _, err := svc.ScanSource(ctx, "git", payload); err == nil {
		t.Fatal("expected unsafe refetch subpath to be rejected")
	} else if !strings.Contains(strings.ToLower(err.Error()), "unsafe") {
		t.Fatalf("unexpected refetch error: %v", err)
	}
}

func TestCLIAddGitlabAlias(t *testing.T) {
	f := newGitRepoFixture(t, "repo.git")
	f.writeSkill("skills/cli-skill", "cli-skill", "CLI skill", "cli body")
	f.commitAll("cli skill")
	f.push("main")

	cli := newIsolatedCLI(t)
	var result struct {
		Source  string `json:"source"`
		Added   int    `json:"added"`
		Skipped int    `json:"skipped"`
	}
	cli.runJSON(&result, "add", "gitlab", gitFileURL(f.bare), "--json")
	if result.Source != "git" || result.Added != 1 || result.Skipped != 0 {
		t.Fatalf("unexpected add gitlab JSON result: %+v", result)
	}

	help := cli.run("add", "gitlab", "--help")
	if !strings.Contains(help, "kitter add gitlab <url>") {
		t.Fatalf("add help missing gitlab example:\n%s", help)
	}

	// Second import from the same root URL is skipped, preserving identity.
	var second struct {
		Added   int `json:"added"`
		Skipped int `json:"skipped"`
	}
	raw := cli.run("add", "gitlab", gitFileURL(f.bare), "--json")
	if err := json.Unmarshal([]byte(raw), &second); err != nil {
		t.Fatalf("unmarshal second run: %v\n%s", err, raw)
	}
	if second.Added != 0 || second.Skipped != 1 {
		t.Fatalf("second add gitlab expected skipped=1, got %+v", second)
	}
}
