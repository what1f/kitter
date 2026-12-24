package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

func bindWriteSkill(t *testing.T, dir, name, description, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	content := "---\nname: " + name + "\ndescription: " + description + "\n---\n\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write SKILL.md in %s: %v", dir, err)
	}
}

func bindInitRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir repo %s: %v", dir, err)
	}
	runGitCmd(t, dir, "init", "-b", "main")
}

func bindCommitAll(t *testing.T, dir, msg string) {
	t.Helper()
	runGitCmd(t, dir, "add", ".")
	runGitCmd(t, dir, "commit", "-m", msg)
}

func bindReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func bindImportLocal(t *testing.T, svc *core.Service, root string) {
	t.Helper()
	sum, err := svc.ImportSource(context.Background(), core.ImportSourceRequest{
		Kind:     "local",
		Target:   root,
		CopyMode: true,
	})
	if err != nil {
		t.Fatalf("ImportSource(local %s): %v", root, err)
	}
	if sum.Added == 0 {
		t.Fatalf("expected local skills added from %s, got %+v", root, sum)
	}
}

func bindSummary(t *testing.T, svc *core.Service, selector string) domain.SkillSummary {
	t.Helper()
	sk, err := svc.ResolveSkill(context.Background(), selector)
	if err != nil {
		t.Fatalf("ResolveSkill(%s): %v", selector, err)
	}
	return sk
}

func TestCanBindGitRepoEligibility(t *testing.T) {
	cases := []struct {
		name   string
		origin domain.SkillOrigin
		want   bool
	}{
		{"local", domain.SkillOrigin{Type: domain.OriginLocal, Path: "/tmp/a"}, true},
		{"unknown", domain.SkillOrigin{Type: domain.OriginUnknown}, true},
		{"plugin-local", domain.SkillOrigin{Type: domain.OriginPlugin, SourceID: "local"}, true},
		{"plugin-existing", domain.SkillOrigin{Type: domain.OriginPlugin, SourceID: "existing"}, true},
		{"plugin-archive", domain.SkillOrigin{Type: domain.OriginPlugin, SourceID: "archive"}, true},
		{"builtin", domain.SkillOrigin{Type: domain.OriginBuiltin}, false},
		{"git", domain.SkillOrigin{Type: domain.OriginGit, Repository: "a/b"}, false},
		{"npx", domain.SkillOrigin{Type: domain.OriginNpx, Repository: "a/b"}, false},
		{"claude", domain.SkillOrigin{Type: domain.OriginClaudeMarketplace, Plugin: "p"}, false},
		{"plugin-git", domain.SkillOrigin{Type: domain.OriginPlugin, SourceID: "git"}, false},
		{"plugin-claude", domain.SkillOrigin{Type: domain.OriginPlugin, SourceID: "claude-plugin"}, false},
		{"plugin-other", domain.SkillOrigin{Type: domain.OriginPlugin, SourceID: "custom"}, false},
	}
	for _, tc := range cases {
		rec := domain.SkillRecord{Name: "demo", Origin: tc.origin}
		if got := domain.CanBindGitRepo(rec); got != tc.want {
			t.Errorf("%s: domain.CanBindGitRepo = %v, want %v", tc.name, got, tc.want)
		}
		if got := core.CanBindGitRepo(rec); got != tc.want {
			t.Errorf("%s: core.CanBindGitRepo = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestBindGitCoreLifecycle(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	homeDir := filepath.Join(root, "home")
	for _, d := range []string{dataDir, homeDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := core.Open(dataDir, core.WithHomeDir(homeDir))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}

	srcRoot := filepath.Join(root, "local-src")
	bindWriteSkill(t, filepath.Join(srcRoot, "alpha"), "alpha", "Alpha skill", "Alpha v1 body")
	bindWriteSkill(t, filepath.Join(srcRoot, "beta"), "beta", "Beta skill", "Beta local modified body")
	if err := os.WriteFile(filepath.Join(srcRoot, "beta", "local-note.txt"), []byte("keep me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bindImportLocal(t, svc, srcRoot)

	repo := filepath.Join(root, "repo")
	bindInitRepo(t, repo)
	bindWriteSkill(t, filepath.Join(repo, "skills", "alpha"), "alpha", "Alpha skill", "Alpha v1 body")
	bindWriteSkill(t, filepath.Join(repo, "skills", "beta"), "beta", "Beta skill", "Beta remote v1 body")
	bindCommitAll(t, repo, "initial skills")

	// --- identical content: bind sets commit/revision and is up to date ---
	res, err := svc.BindGitRepo(ctx, "alpha", core.BindGitRequest{RepoURL: repo})
	if err != nil {
		t.Fatalf("BindGitRepo(alpha): %v", err)
	}
	if res.UpdateAvailable {
		t.Fatalf("alpha should be up to date after binding identical content")
	}
	origin := res.Record.Origin
	if origin.Type != domain.OriginPlugin || origin.SourceID != "git" {
		t.Fatalf("unexpected alpha origin: %+v", origin)
	}
	if origin.Locator != filepath.Clean(repo) || origin.Meta["repo_url"] != filepath.Clean(repo) {
		t.Fatalf("unexpected alpha locator/repo_url: locator=%q meta=%+v", origin.Locator, origin.Meta)
	}
	if origin.Meta["subpath"] != "skills/alpha" {
		t.Fatalf("alpha meta subpath = %q, want skills/alpha", origin.Meta["subpath"])
	}
	if origin.Meta["commit"] == "" || origin.Revision == "" {
		t.Fatalf("expected commit and revision for identical binding, meta=%+v rev=%q", origin.Meta, origin.Revision)
	}
	if _, has := origin.Meta["remote_skill_name"]; has {
		t.Fatalf("remote_skill_name should be omitted when names match: %+v", origin.Meta)
	}
	alphaLibDir := filepath.Join(dataDir, "skills", res.Record.EffectiveStorageName())
	if !strings.Contains(bindReadFile(t, filepath.Join(alphaLibDir, "SKILL.md")), "Alpha v1 body") {
		t.Fatalf("alpha library content unexpectedly changed")
	}
	avail, err := svc.CheckSkillUpdates(ctx, nil)
	if err != nil {
		t.Fatalf("CheckSkillUpdates after identical bind: %v", err)
	}
	if avail != 0 {
		t.Fatalf("expected 0 updates after identical bind, got %d", avail)
	}
	if bindSummary(t, svc, "alpha").Record.UpdateAvailable {
		t.Fatalf("alpha UpdateAvailable should stay false")
	}

	// --- differing content: bind marks update available without overwriting local files ---
	resBeta, err := svc.BindGitRepo(ctx, "beta", core.BindGitRequest{RepoURL: repo})
	if err != nil {
		t.Fatalf("BindGitRepo(beta): %v", err)
	}
	if !resBeta.UpdateAvailable || !resBeta.Record.UpdateAvailable {
		t.Fatalf("beta should report update available after binding differing content")
	}
	if resBeta.Record.Origin.Revision != "" {
		t.Fatalf("beta revision should be empty when content differs, got %q", resBeta.Record.Origin.Revision)
	}
	if _, has := resBeta.Record.Origin.Meta["commit"]; has {
		t.Fatalf("beta meta must not contain commit when content differs: %+v", resBeta.Record.Origin.Meta)
	}
	if resBeta.Record.Origin.Meta["subpath"] != "skills/beta" || resBeta.Record.Origin.Meta["repo_url"] != filepath.Clean(repo) {
		t.Fatalf("beta meta missing required fields: %+v", resBeta.Record.Origin.Meta)
	}
	betaLibDir := filepath.Join(dataDir, "skills", resBeta.Record.EffectiveStorageName())
	if !strings.Contains(bindReadFile(t, filepath.Join(betaLibDir, "SKILL.md")), "Beta local modified body") {
		t.Fatalf("binding must not overwrite local beta files")
	}
	if bindReadFile(t, filepath.Join(betaLibDir, "local-note.txt")) != "keep me\n" {
		t.Fatalf("local extra file was not preserved")
	}

	avail, err = svc.CheckSkillUpdates(ctx, nil)
	if err != nil {
		t.Fatalf("CheckSkillUpdates(differing): %v", err)
	}
	if avail != 1 {
		t.Fatalf("expected 1 available update after differing bind, got %d", avail)
	}
	if !bindSummary(t, svc, "beta").Record.UpdateAvailable {
		t.Fatalf("beta UpdateAvailable must remain true after check")
	}

	if err := svc.UpdateSkill(ctx, "beta", false); err != nil {
		t.Fatalf("UpdateSkill(beta): %v", err)
	}
	if !strings.Contains(bindReadFile(t, filepath.Join(betaLibDir, "SKILL.md")), "Beta remote v1 body") {
		t.Fatalf("beta was not updated to remote content")
	}
	if bindSummary(t, svc, "beta").Record.UpdateAvailable {
		t.Fatalf("beta UpdateAvailable should be false after update")
	}
	avail, err = svc.CheckSkillUpdates(ctx, nil)
	if err != nil || avail != 0 {
		t.Fatalf("CheckSkillUpdates after update = (%d, %v), want (0, nil)", avail, err)
	}

	// --- duplicate binding conflict ---
	dupRoot := filepath.Join(root, "dup-src")
	bindWriteSkill(t, filepath.Join(dupRoot, "mycopy"), "mycopy", "Copy skill", "anything")
	bindImportLocal(t, svc, dupRoot)
	if _, err := svc.BindGitRepo(ctx, "mycopy", core.BindGitRequest{RepoURL: repo, SkillName: "beta"}); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists for duplicate repository skill, got %v", err)
	}

	// --- registry sources updated and old source entries cleaned ---
	reg := bindReadRegistry(t, dataDir)
	gitKey := "plugin:git:" + filepath.Clean(repo)
	gitSrc, ok := reg.Sources[gitKey]
	if !ok {
		t.Fatalf("repo git source %q missing from registry sources: %+v", gitKey, reg.Sources)
	}
	if !containsStr(gitSrc.AddedSkills, "alpha") || !containsStr(gitSrc.AddedSkills, "beta") {
		t.Fatalf("git source AddedSkills = %v, want alpha and beta", gitSrc.AddedSkills)
	}
	for key, src := range reg.Sources {
		if key == gitKey {
			continue
		}
		for _, name := range src.AddedSkills {
			if name == "alpha" || name == "beta" {
				t.Fatalf("old source %q still lists %q in AddedSkills", key, name)
			}
		}
	}
}

func TestBindGitMonorepoCandidatesAndFilter(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	homeDir := filepath.Join(root, "home")
	for _, d := range []string{dataDir, homeDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := core.Open(dataDir, core.WithHomeDir(homeDir))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}

	repo := filepath.Join(root, "mono")
	bindInitRepo(t, repo)
	bindWriteSkill(t, filepath.Join(repo, "skills", "red"), "red", "Red skill", "Red body")
	bindWriteSkill(t, filepath.Join(repo, "skills", "blue"), "blue", "Blue skill", "Blue body")
	bindWriteSkill(t, filepath.Join(repo, "skills", "nested", "deep"), "deep", "Deep skill", "Deep body")
	bindCommitAll(t, repo, "initial monorepo")

	srcRoot := filepath.Join(root, "local")
	bindWriteSkill(t, filepath.Join(srcRoot, "green"), "green", "Green local", "Green body")
	bindWriteSkill(t, filepath.Join(srcRoot, "red"), "red", "Red skill", "Red body")
	bindImportLocal(t, svc, srcRoot)

	// Ambiguous: multiple candidates and local name matches none.
	_, err = svc.BindGitRepo(ctx, "green", core.BindGitRequest{RepoURL: repo})
	var amb *core.BindGitCandidatesError
	if !errors.As(err, &amb) {
		t.Fatalf("expected *BindGitCandidatesError, got %v", err)
	}
	if len(amb.Candidates) != 3 {
		t.Fatalf("expected 3 candidates, got %+v", amb.Candidates)
	}
	msg := err.Error()
	for _, want := range []string{"red", "blue", "deep", "skills/red", "skills/blue", "skills/nested/deep", "--skill", "--subpath"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("ambiguous error missing %q: %s", want, msg)
		}
	}

	// Explicit --skill narrows selection and records remote name.
	res, err := svc.BindGitRepo(ctx, "green", core.BindGitRequest{RepoURL: repo, SkillName: "blue"})
	if err != nil {
		t.Fatalf("BindGitRepo(green --skill blue): %v", err)
	}
	if res.MatchedSkillName != "blue" || res.MatchedSubpath != "skills/blue" {
		t.Fatalf("unexpected matched candidate: %+v", res)
	}
	if res.Record.Origin.Meta["remote_skill_name"] != "blue" {
		t.Fatalf("expected remote_skill_name=blue for custom local name, meta=%+v", res.Record.Origin.Meta)
	}
	if res.Record.Name != "green" || res.Record.Origin.Meta["subpath"] != "skills/blue" {
		t.Fatalf("bind should preserve local name and record subpath: name=%q meta=%+v", res.Record.Name, res.Record.Origin.Meta)
	}

	// Unique same-name match auto-selects.
	resRed, err := svc.BindGitRepo(ctx, "red", core.BindGitRequest{RepoURL: repo})
	if err != nil {
		t.Fatalf("BindGitRepo(red auto match): %v", err)
	}
	if resRed.MatchedSkillName != "red" || resRed.MatchedSubpath != "skills/red" {
		t.Fatalf("expected auto match red, got %+v", resRed)
	}
	if resRed.UpdateAvailable {
		t.Fatalf("identical red content should not report update")
	}

	// Subpath narrows to a single nested candidate.
	deepRoot := filepath.Join(root, "deep-src")
	bindWriteSkill(t, filepath.Join(deepRoot, "deep"), "deep", "Deep skill", "Deep body")
	bindImportLocal(t, svc, deepRoot)
	resDeep, err := svc.BindGitRepo(ctx, "deep", core.BindGitRequest{RepoURL: repo, Subpath: "skills/nested"})
	if err != nil {
		t.Fatalf("BindGitRepo(deep --subpath): %v", err)
	}
	if resDeep.MatchedSubpath != "skills/nested/deep" || resDeep.Record.Origin.Meta["subpath"] != "skills/nested/deep" {
		t.Fatalf("unexpected nested match: %+v", resDeep)
	}
	if resDeep.UpdateAvailable {
		t.Fatalf("identical deep content should not report update")
	}
}

func TestBindGitNonGitHubRefSubpathUpdate(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	homeDir := filepath.Join(root, "home")
	for _, d := range []string{dataDir, homeDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := core.Open(dataDir, core.WithHomeDir(homeDir))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}

	repo := filepath.Join(root, "gitlab-clone")
	bindInitRepo(t, repo)
	bindWriteSkill(t, filepath.Join(repo, "packages", "skills", "gamma"), "gamma", "Gamma skill", "Gamma v1 on main")
	bindCommitAll(t, repo, "gamma v1")

	runGitCmd(t, repo, "checkout", "-b", "feature/x")
	bindWriteSkill(t, filepath.Join(repo, "packages", "skills", "gamma"), "gamma", "Gamma skill", "Gamma v2 on feature")
	bindCommitAll(t, repo, "gamma v2 feature")
	runGitCmd(t, repo, "checkout", "main")

	srcRoot := filepath.Join(root, "local-src")
	bindWriteSkill(t, filepath.Join(srcRoot, "gamma"), "gamma", "Gamma skill", "Gamma v2 on feature")
	bindImportLocal(t, svc, srcRoot)

	res, err := svc.BindGitRepo(ctx, "gamma", core.BindGitRequest{
		RepoURL: repo,
		Ref:     "feature/x",
		Subpath: "packages/skills",
	})
	if err != nil {
		t.Fatalf("BindGitRepo(ref+subpath): %v", err)
	}
	meta := res.Record.Origin.Meta
	if meta["ref"] != "feature/x" || meta["subpath"] != "packages/skills/gamma" {
		t.Fatalf("unexpected ref/subpath meta: %+v", meta)
	}
	if meta["repo_url"] != filepath.Clean(repo) {
		t.Fatalf("unexpected repo_url: %+v", meta)
	}
	if res.UpdateAvailable || res.Record.Origin.Revision == "" {
		t.Fatalf("identical feature ref content should match: res=%+v meta=%+v", res, meta)
	}

	avail, err := svc.CheckSkillUpdates(ctx, nil)
	if err != nil || avail != 0 {
		t.Fatalf("CheckSkillUpdates initial = (%d, %v), want (0, nil)", avail, err)
	}

	// Advance the non-default branch only.
	runGitCmd(t, repo, "checkout", "feature/x")
	bindWriteSkill(t, filepath.Join(repo, "packages", "skills", "gamma"), "gamma", "Gamma skill", "Gamma v3 on feature")
	bindCommitAll(t, repo, "gamma v3 feature")
	runGitCmd(t, repo, "checkout", "main")

	avail, err = svc.CheckSkillUpdates(ctx, nil)
	if err != nil || avail != 1 {
		t.Fatalf("CheckSkillUpdates after branch update = (%d, %v), want (1, nil)", avail, err)
	}
	if !bindSummary(t, svc, "gamma").Record.UpdateAvailable {
		t.Fatalf("gamma should be marked update available after branch commit")
	}

	if err := svc.UpdateSkill(ctx, "gamma", false); err != nil {
		t.Fatalf("UpdateSkill(gamma): %v", err)
	}
	gammaDir := filepath.Join(dataDir, "skills", res.Record.EffectiveStorageName())
	if !strings.Contains(bindReadFile(t, filepath.Join(gammaDir, "SKILL.md")), "Gamma v3 on feature") {
		t.Fatalf("gamma not updated from non-default branch/subpath")
	}
	updated := bindSummary(t, svc, "gamma")
	if updated.Record.UpdateAvailable {
		t.Fatalf("gamma UpdateAvailable should be false after update")
	}
	if updated.Record.Origin.Meta["ref"] != "feature/x" || updated.Record.Origin.Meta["subpath"] != "packages/skills/gamma" {
		t.Fatalf("update lost ref/subpath metadata: %+v", updated.Record.Origin.Meta)
	}
	avail, err = svc.CheckSkillUpdates(ctx, nil)
	if err != nil || avail != 0 {
		t.Fatalf("CheckSkillUpdates after update = (%d, %v), want (0, nil)", avail, err)
	}
}

func TestBindGitPreservesMetadataTriggerAndMaterializesLink(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	homeDir := filepath.Join(root, "home")
	for _, d := range []string{dataDir, homeDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := core.Open(dataDir, core.WithHomeDir(homeDir))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}

	// Repository with a root-level skill whose remote name differs from the local display name.
	repo := filepath.Join(root, "root-repo")
	bindInitRepo(t, repo)
	bindWriteSkill(t, repo, "remote-name", "Remote root skill", "Remote root v1")
	bindCommitAll(t, repo, "root skill v1")

	srcRoot := filepath.Join(root, "local-src")
	bindWriteSkill(t, filepath.Join(srcRoot, "remote-name"), "remote-name", "Remote root skill", "Remote root v1")
	bindImportLocal(t, svc, srcRoot)
	rec := bindSummary(t, svc, "remote-name").Record
	storage := rec.EffectiveStorageName()
	if _, err := svc.RenameSkill("id:"+storage, "custom-local"); err != nil {
		t.Fatalf("RenameSkill: %v", err)
	}
	if err := svc.DescribeSkillByStorage(storage, stringPtr("Custom local description")); err != nil {
		t.Fatalf("DescribeSkillByStorage: %v", err)
	}
	grp, err := svc.CreateGroup("Bound Group")
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	if err := svc.AssignGroupByStorage([]string{storage}, &grp.ID); err != nil {
		t.Fatalf("AssignGroupByStorage: %v", err)
	}
	if err := svc.SetTriggerModeByStorage(storage, domain.TriggerManual); err != nil {
		t.Fatalf("SetTriggerModeByStorage: %v", err)
	}
	tagStore := svc.TagStore()
	tagID, err := tagStore.Skills.Add("bound-tag", nil)
	if err != nil {
		t.Fatalf("add tag: %v", err)
	}
	tagStore.Skills.Assign(storage, tagID)
	if err := tagStore.Save(); err != nil {
		t.Fatalf("save tags: %v", err)
	}

	lib := svc.Library()
	libDir := lib.LibraryDir()
	libSkillPath := filepath.Join(libDir, storage)
	oldRec := bindSummary(t, svc, "custom-local").Record
	if err := lib.SetAdoptedSource(storage, domain.AdoptedSource{Source: "/tmp/adopted-source"}); err != nil {
		t.Fatalf("SetAdoptedSource: %v", err)
	}
	if err := lib.SetRemoteSkillSource(oldRec.IdentityKey(), domain.RemoteSkill{Repo: "old/repo", Ref: "main"}); err != nil {
		t.Fatalf("SetRemoteSkillSource: %v", err)
	}

	// Simulate a historical library symlink pointing to an external source directory.
	externalDir := filepath.Join(root, "external-linked-skill")
	if err := platform.CopyDirRecursive(libSkillPath, externalDir); err != nil {
		t.Fatalf("copy external skill: %v", err)
	}
	if err := os.RemoveAll(libSkillPath); err != nil {
		t.Fatalf("remove library copy: %v", err)
	}
	if err := platform.CreateDirLink(externalDir, libSkillPath); err != nil {
		t.Fatalf("CreateDirLink: %v", err)
	}
	if !lib.IsLinkedSource(storage) {
		t.Fatalf("expected library skill to be a directory link before binding")
	}
	projDir := filepath.Join(root, "project")
	projLink := filepath.Join(projDir, ".agents", "skills", "custom-local")
	if err := platform.CreateDirLink(libSkillPath, projLink); err != nil {
		t.Fatalf("CreateDirLink(project): %v", err)
	}

	res, err := svc.BindGitRepo(ctx, "id:"+storage, core.BindGitRequest{RepoURL: repo})
	if err != nil {
		t.Fatalf("BindGitRepo(custom root): %v", err)
	}
	origin := res.Record.Origin
	if origin.Meta["remote_skill_name"] != "remote-name" {
		t.Fatalf("expected remote_skill_name=remote-name, meta=%+v", origin.Meta)
	}
	if _, has := origin.Meta["subpath"]; has {
		t.Fatalf("root skill should not set subpath meta, got %+v", origin.Meta)
	}
	if origin.Meta["commit"] == "" || res.UpdateAvailable {
		t.Fatalf("trigger override hash should match original remote content: res=%+v meta=%+v", res, origin.Meta)
	}
	if res.Record.Name != "custom-local" || res.Record.StorageName != storage {
		t.Fatalf("bind changed identity fields: name=%q storage=%q", res.Record.Name, res.Record.StorageName)
	}
	if res.Record.CustomDescription == nil || *res.Record.CustomDescription != "Custom local description" {
		t.Fatalf("custom description lost: %+v", res.Record.CustomDescription)
	}
	if res.Record.GroupID == nil || *res.Record.GroupID != grp.ID {
		t.Fatalf("group lost: %+v", res.Record.GroupID)
	}
	info, err := os.Lstat(libSkillPath)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		t.Fatalf("library entry was not materialized into a directory: info=%v err=%v", info, err)
	}
	if bindReadFile(t, filepath.Join(externalDir, "SKILL.md")) == "" {
		t.Fatalf("external link target was modified/removed")
	}
	if lib.TriggerMode(storage) != domain.TriggerManual {
		t.Fatalf("trigger mode lost after bind")
	}
	if _, ok := lib.TriggerSource(storage); !ok {
		t.Fatalf("trigger override source lost after bind")
	}
	if !strings.Contains(bindReadFile(t, filepath.Join(libSkillPath, "SKILL.md")), "disable-model-invocation: true") {
		t.Fatalf("rendered trigger override was not preserved in materialized copy")
	}
	if resolved, err := platform.ReadDirLink(projLink); err != nil || resolved == "" {
		t.Fatalf("project installation link broken after bind: resolved=%q err=%v", resolved, err)
	}
	if !strings.Contains(bindReadFile(t, filepath.Join(projLink, "SKILL.md")), "disable-model-invocation: true") {
		t.Fatalf("project link no longer reads materialized library skill")
	}
	assignedTags := svc.TagStore().Skills.AssignedTags(storage)
	hasTag := false
	for _, tg := range assignedTags {
		if tg.ID == tagID {
			hasTag = true
		}
	}
	if !hasTag {
		t.Fatalf("tag assignment lost after bind: %+v", assignedTags)
	}

	reg := bindReadRegistry(t, dataDir)
	if _, exists := reg.AdoptedSources[storage]; exists {
		t.Fatalf("AdoptedSources[%q] should be cleaned after bind", storage)
	}
	if _, exists := reg.RemoteSkillSources[oldRec.IdentityKey()]; exists {
		t.Fatalf("RemoteSkillSources[%q] should be cleaned after bind", oldRec.IdentityKey())
	}

	// Remote root update still matches by remote_skill_name after local rename.
	bindWriteSkill(t, repo, "remote-name", "Remote root skill", "Remote root v2")
	bindCommitAll(t, repo, "root skill v2")
	avail, err := svc.CheckSkillUpdates(ctx, nil)
	if err != nil || avail != 1 {
		t.Fatalf("CheckSkillUpdates root update = (%d, %v), want (1, nil)", avail, err)
	}
	if err := svc.UpdateSkill(ctx, "id:"+storage, false); err != nil {
		t.Fatalf("UpdateSkill(custom root): %v", err)
	}
	updatedDir := filepath.Join(libDir, storage)
	if !strings.Contains(bindReadFile(t, filepath.Join(updatedDir, "SKILL.md")), "Remote root v2") {
		t.Fatalf("root skill did not update by remote_skill_name")
	}
	if !strings.Contains(bindReadFile(t, filepath.Join(updatedDir, "SKILL.md")), "disable-model-invocation: true") {
		t.Fatalf("trigger override was not reapplied after update")
	}
	updated := bindSummary(t, svc, "id:"+storage)
	if updated.Record.Origin.Meta["remote_skill_name"] != "remote-name" {
		t.Fatalf("remote_skill_name lost after update: %+v", updated.Record.Origin.Meta)
	}
	if updated.Record.CustomDescription == nil || *updated.Record.CustomDescription != "Custom local description" {
		t.Fatalf("custom description lost after update")
	}
	if updated.Record.UpdateAvailable {
		t.Fatalf("UpdateAvailable should be false after root update")
	}
}

func TestAppStoreBindGit(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	homeDir := filepath.Join(root, "home")
	repo := filepath.Join(root, "repo")
	for _, d := range []string{dataDir, homeDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bindInitRepo(t, repo)
	bindWriteSkill(t, filepath.Join(repo, "skills", "app-skill"), "app-skill", "App skill", "App body v1")
	bindCommitAll(t, repo, "app skill")

	srcRoot := filepath.Join(root, "local-src")
	bindWriteSkill(t, filepath.Join(srcRoot, "app-skill"), "app-skill", "App skill", "App body local")
	store, err := app.Open(dataDir, app.WithHomeDir(homeDir), app.WithDirOpener(func(string) error { return nil }))
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer store.Close()
	if err := <-store.Skills.AddFromLocal(srcRoot, nil, "", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal: %v", err)
	}
	var storage string
	for _, it := range store.Skills.Items.Peek() {
		if it.Record.Name == "app-skill" {
			storage = it.Record.EffectiveStorageName()
		}
	}
	if storage == "" {
		t.Fatalf("app-skill not found in store items")
	}
	store.Skills.Select(storage)
	detail := store.Skills.SelectedDetail.Peek()
	if detail == nil || !detail.CanBindGit {
		t.Fatalf("expected CanBindGit=true for local skill, got %+v", detail)
	}
	store.Skills.Select(domain.BuiltinSkillStorage)
	if d := store.Skills.SelectedDetail.Peek(); d == nil || d.CanBindGit {
		t.Fatalf("builtin skill should not be bindable: %+v", d)
	}

	sess, err := store.Skills.ScanBindGitRepo(ctx, "id:"+storage, app.BindGitRequest{RepoURL: repo})
	if err != nil {
		t.Fatalf("ScanBindGitRepo: %v", err)
	}
	cand, ok := sess.AutoMatch()
	if !ok {
		t.Fatalf("expected AutoMatch for single candidate: %+v", sess.Candidates())
	}
	out := <-sess.Bind(ctx, cand)
	if out.Err != nil {
		t.Fatalf("bind failed: %v", out.Err)
	}
	if !out.Result.UpdateAvailable {
		t.Fatalf("expected update available for differing local content")
	}
	_ = sess.Close()
	store.Skills.Select(storage)
	detail = store.Skills.SelectedDetail.Peek()
	if detail == nil {
		t.Fatalf("detail missing after bind refresh")
	}
	if detail.Summary.Record.Origin.Type != domain.OriginPlugin || detail.Summary.Record.Origin.SourceID != "git" {
		t.Fatalf("store detail not refreshed with git origin: %+v", detail.Summary.Record.Origin)
	}
	if detail.CanBindGit {
		t.Fatalf("bound skill should no longer be bindable")
	}
	if !detail.Summary.Record.UpdateAvailable {
		t.Fatalf("store detail UpdateAvailable should be true")
	}
}

func TestCLIBindGitCommand(t *testing.T) {
	cli := newIsolatedCLI(t)
	work := t.TempDir()

	repo := filepath.Join(work, "cli-repo")
	bindInitRepo(t, repo)
	bindWriteSkill(t, filepath.Join(repo, "skills", "red"), "red", "Red repo skill", "Shared red body")
	bindWriteSkill(t, filepath.Join(repo, "skills", "blue"), "blue", "Blue repo skill", "Blue repo body")
	bindWriteSkill(t, filepath.Join(repo, "skills", "arch"), "arch", "Archive repo skill", "Archive body")
	bindCommitAll(t, repo, "cli repo skills")

	srcRoot := filepath.Join(work, "local-src")
	bindWriteSkill(t, filepath.Join(srcRoot, "red"), "red", "Red repo skill", "Shared red body")
	bindWriteSkill(t, filepath.Join(srcRoot, "green"), "green", "Green local skill", "Green body")
	cli.run("add", "local", srcRoot, "--copy")

	// --help
	helpOut := cli.run("bind", "--help")
	if !strings.Contains(helpOut, "kitter bind <skill> <repo>") || !strings.Contains(helpOut, "--subpath") {
		t.Fatalf("unexpected bind --help output:\n%s", helpOut)
	}

	// Ambiguous candidates produce an explicit error with names, subpaths, and hints.
	_, stderr, err := cli.exec("bind", "green", repo)
	if err == nil {
		t.Fatalf("expected ambiguous bind to fail")
	}
	for _, want := range []string{"red", "blue", "arch", "skills/red", "skills/blue", "--skill", "--subpath"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("ambiguous stderr missing %q:\n%s", want, stderr)
		}
	}

	// JSON bind with auto same-name match.
	var bindOut struct {
		ID              string             `json:"id"`
		Name            string             `json:"name"`
		Origin          domain.SkillOrigin `json:"origin"`
		UpdateAvailable bool               `json:"update_available"`
		MatchedSubpath  string             `json:"matched_subpath"`
	}
	cli.runJSON(&bindOut, "bind", "red", repo, "--json")
	if bindOut.Name != "red" || !strings.HasPrefix(bindOut.ID, "id:") {
		t.Fatalf("unexpected bind JSON identity: %+v", bindOut)
	}
	if bindOut.Origin.Type != domain.OriginPlugin || bindOut.Origin.SourceID != "git" {
		t.Fatalf("unexpected bind origin: %+v", bindOut.Origin)
	}
	if bindOut.Origin.Meta["subpath"] != "skills/red" || bindOut.Origin.Locator != filepath.Clean(repo) {
		t.Fatalf("unexpected bind origin meta/locator: %+v", bindOut.Origin)
	}
	if bindOut.UpdateAvailable || bindOut.MatchedSubpath != "skills/red" {
		t.Fatalf("expected up-to-date red at skills/red, got %+v", bindOut)
	}

	// kitter show renders the bound Git source summary (not "unknown").
	showOut := cli.run("show", "red")
	if !strings.Contains(showOut, "git:"+filepath.Clean(repo)) || !strings.Contains(showOut, "skills/red") {
		t.Fatalf("kitter show did not display git origin:\n%s", showOut)
	}
	if strings.Contains(showOut, "source: unknown") {
		t.Fatalf("kitter show fell back to unknown origin:\n%s", showOut)
	}

	// Explicit --skill binds a differently named local skill and reports update available.
	var blueOut struct {
		Origin          domain.SkillOrigin `json:"origin"`
		UpdateAvailable bool               `json:"update_available"`
		MatchedSubpath  string             `json:"matched_subpath"`
	}
	cli.runJSON(&blueOut, "bind", "green", repo, "--skill", "blue", "--json")
	if !blueOut.UpdateAvailable || blueOut.MatchedSubpath != "skills/blue" {
		t.Fatalf("unexpected --skill bind result: %+v", blueOut)
	}
	if blueOut.Origin.Meta["remote_skill_name"] != "blue" {
		t.Fatalf("expected remote_skill_name=blue, got %+v", blueOut.Origin.Meta)
	}

	// Builtin skill cannot be bound.
	_, errStderr, err := cli.exec("bind", "kitter", repo, "--json")
	if err == nil {
		t.Fatalf("expected binding builtin skill to fail")
	}
	if !strings.Contains(errStderr, "cannot be bound") {
		t.Fatalf("unexpected builtin bind error:\n%s", errStderr)
	}

	// Archive-sourced plugin skill is eligible and can be bound.
	zipPath := filepath.Join(work, "arch.skill")
	writeZipArchive(t, zipPath, map[string]string{
		"arch/SKILL.md": "---\nname: arch\ndescription: Archive repo skill\n---\n\nArchive body\n",
	})
	cli.run("add", "archive", zipPath)
	var archBind struct {
		Origin          domain.SkillOrigin `json:"origin"`
		UpdateAvailable bool               `json:"update_available"`
		MatchedSubpath  string             `json:"matched_subpath"`
	}
	cli.runJSON(&archBind, "bind", "arch", repo, "--json")
	if archBind.Origin.SourceID != "git" || archBind.Origin.Meta["subpath"] != "skills/arch" {
		t.Fatalf("unexpected archive bind origin: %+v", archBind.Origin)
	}
	if archBind.UpdateAvailable || archBind.MatchedSubpath != "skills/arch" {
		t.Fatalf("expected archive content to match repo skill, got %+v", archBind)
	}
}

type bindRegistryJSON struct {
	Sources map[string]struct {
		AddedSkills []string `json:"added_skills"`
	} `json:"sources"`
	AdoptedSources     map[string]any `json:"adopted_sources"`
	RemoteSkillSources map[string]any `json:"remote_skill_sources"`
}

func bindReadRegistry(t *testing.T, dataDir string) bindRegistryJSON {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dataDir, "registry.json"))
	if err != nil {
		t.Fatalf("read registry.json: %v", err)
	}
	var reg bindRegistryJSON
	if err := json.Unmarshal(raw, &reg); err != nil {
		t.Fatalf("unmarshal registry.json: %v", err)
	}
	return reg
}

func containsStr(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func stringPtr(s string) *string { return &s }

func TestBindGitSecurityTagAndLocalAddRegression(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	homeDir := filepath.Join(root, "home")
	for _, d := range []string{dataDir, homeDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := core.Open(dataDir, core.WithHomeDir(homeDir))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}

	// 1. Plain local directory auto-detection must still match the "local" plugin, not "git".
	plainLocal := filepath.Join(root, "plain-local-skill")
	bindWriteSkill(t, plainLocal, "plain-local", "Plain local skill", "Local content")
	scanSess, err := svc.ScanSource(ctx, "", plainLocal)
	if err != nil {
		t.Fatalf("ScanSource(auto, plain local dir): %v", err)
	}
	defer func() { _ = scanSess.Close() }()
	if scanSess.Result.SourceID != "local" {
		t.Fatalf("auto-matched source for plain local dir = %q, want local", scanSess.Result.SourceID)
	}
	if _, err := scanSess.Import(nil, ""); err != nil {
		t.Fatalf("Import(plain local): %v", err)
	}

	// 2. Reject Git flag injection and subpath traversal early.
	for _, tc := range []struct {
		name string
		req  core.BindGitRequest
	}{
		{"dash-repo", core.BindGitRequest{RepoURL: "--upload-pack=touch-pwned.git"}},
		{"dash-ref", core.BindGitRequest{RepoURL: "owner/repo", Ref: "--evil"}},
		{"traversal-subpath", core.BindGitRequest{RepoURL: "owner/repo", Subpath: "../escape"}},
		{"abs-subpath", core.BindGitRequest{RepoURL: "owner/repo", Subpath: "/etc/passwd"}},
	} {
		if _, err := svc.BindGitRepo(ctx, "plain-local", tc.req); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("%s: expected ErrInvalidArgument, got %v", tc.name, err)
		}
	}

	// 3. Annotated tag binding and subsequent checkUpdate must succeed without "remote ref not found".
	tagRepo := filepath.Join(root, "tag-repo")
	bindInitRepo(t, tagRepo)
	bindWriteSkill(t, filepath.Join(tagRepo, "skills", "tagged"), "tagged", "Tagged skill", "Tag v1 body")
	bindCommitAll(t, tagRepo, "release v1")
	runGitCmd(t, tagRepo, "tag", "-a", "v1.0.0", "-m", "annotated v1.0.0")

	tagLocal := filepath.Join(root, "tag-local")
	bindWriteSkill(t, filepath.Join(tagLocal, "tagged"), "tagged", "Tagged skill", "Tag v1 body")
	bindImportLocal(t, svc, tagLocal)

	res, err := svc.BindGitRepo(ctx, "tagged", core.BindGitRequest{RepoURL: tagRepo, Ref: "v1.0.0"})
	if err != nil {
		t.Fatalf("BindGitRepo(annotated tag): %v", err)
	}
	if res.UpdateAvailable {
		t.Fatalf("annotated tag binding with identical content should be up to date")
	}
	chk, err := svc.CheckPluginSourceUpdate(ctx, res.Record)
	if err != nil {
		t.Fatalf("CheckPluginSourceUpdate(annotated tag): %v", err)
	}
	if chk.Status != domain.SourceUpdateUpToDate {
		t.Fatalf("CheckPluginSourceUpdate(annotated tag) status = %q (err=%q), want up_to_date", chk.Status, chk.Error)
	}

	// 4. Conflict detection must also catch legacy OriginGit skills targeting the same repo/subpath.
	legacyDir := filepath.Join(root, "legacy-git-src")
	bindWriteSkill(t, filepath.Join(legacyDir, "legacy-one"), "legacy-one", "Legacy git skill", "Body")
	sub := "skills/tagged"
	if _, err := svc.Library().Import(filepath.Join(legacyDir, "legacy-one"), domain.SkillRecord{
		Name: "legacy-one",
		Origin: domain.SkillOrigin{
			Type:       domain.OriginGit,
			Repository: filepath.Clean(tagRepo),
			Subdir:     &sub,
		},
	}); err != nil {
		t.Fatalf("Library.Import(legacy git): %v", err)
	}
	if err := svc.Library().SetRemoteSkillSource(
		domain.SkillRecord{
			Name: "legacy-one",
			Origin: domain.SkillOrigin{
				Type:       domain.OriginGit,
				Repository: filepath.Clean(tagRepo),
				Subdir:     &sub,
			},
		}.IdentityKey(),
		domain.RemoteSkill{Repo: filepath.Clean(tagRepo), Subdir: sub},
	); err != nil {
		t.Fatalf("SetRemoteSkillSource: %v", err)
	}
	if _, err := svc.BindGitRepo(ctx, "plain-local", core.BindGitRequest{RepoURL: tagRepo, SkillName: "tagged"}); !errors.Is(err, domain.ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists against legacy OriginGit conflict, got %v", err)
	}
}
