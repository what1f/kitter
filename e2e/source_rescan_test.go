package e2e

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	coresync "github.com/what1f/kitter/internal/core/sync"
	"github.com/what1f/kitter/internal/domain"
)

func TestSourceRescan_GitRepoAddsNewSkill_SelectiveImportAndGroupInheritance(t *testing.T) {
	ctx := context.Background()
	fx := newGitRepoFixture(t, "team/skills-repo.git")
	fx.writeSkill("skills/alpha", "alpha", "Alpha skill", "alpha v1")
	fx.writeSkill("skills/beta", "beta", "Beta skill", "beta v1")
	fx.commitAll("initial two skills")
	fx.push("main")

	svc, _ := newGitSourceService(t)
	repoURL := gitFileURL(fx.bare)

	// Initial scan: both alpha and beta are New; user selectively imports only alpha into group "team".
	sess, err := svc.ScanSource(ctx, "git", repoURL)
	if err != nil {
		t.Fatalf("ScanSource initial: %v", err)
	}
	if sess.Result.IsKnownSource {
		t.Fatalf("expected IsKnownSource=false on initial scan")
	}
	for _, c := range sess.Result.Candidates {
		if c.Status != domain.CandidateStatusNew {
			t.Fatalf("initial candidate %s status = %q, want new", c.Name, c.Status)
		}
	}
	sum, err := sess.Import([]string{"alpha"}, "team")
	_ = sess.Close()
	if err != nil {
		t.Fatalf("initial import: %v", err)
	}
	if sum.Added != 1 || sum.Skipped != 0 {
		t.Fatalf("initial import summary = %+v, want added=1 skipped=0", sum)
	}

	// Upstream adds a third skill "gamma" without modifying "alpha".
	fx.writeSkill("skills/gamma", "gamma", "Gamma skill", "gamma v1")
	fx.commitAll("add gamma skill")
	fx.push("main")

	// CheckSkillUpdates must discover gamma as PendingNewSkills while NOT flagging skipped beta.
	avail, err := svc.CheckSkillUpdates(ctx, nil)
	if err != nil {
		t.Fatalf("CheckSkillUpdates: %v", err)
	}
	if avail != 0 {
		t.Fatalf("expected 0 existing skill updates (alpha untouched), got %d", avail)
	}
	tracked := svc.ListTrackedSources()
	if len(tracked) != 1 {
		t.Fatalf("tracked sources = %d, want 1", len(tracked))
	}
	ts := tracked[0]
	if ts.GroupName != "team" {
		t.Fatalf("tracked GroupName = %q, want team", ts.GroupName)
	}
	if !reflect.DeepEqual(ts.PendingNewSkills, []string{"gamma"}) {
		t.Fatalf("PendingNewSkills = %v, want [gamma]", ts.PendingNewSkills)
	}

	// RescanSource classifies alpha=installed, beta=available (skipped), gamma=new, and inherits group "team".
	rescanSess, _, err := svc.RescanSource(ctx, ts.Key)
	if err != nil {
		t.Fatalf("RescanSource: %v", err)
	}
	if !rescanSess.Result.IsKnownSource {
		t.Fatalf("expected IsKnownSource=true on rescan")
	}
	if rescanSess.Result.DefaultGroupName != "team" {
		t.Fatalf("rescan DefaultGroupName = %q, want team", rescanSess.Result.DefaultGroupName)
	}
	gotStatus := make(map[string]domain.SourceCandidateStatus, len(rescanSess.Result.Candidates))
	for _, c := range rescanSess.Result.Candidates {
		gotStatus[c.Name] = c.Status
	}
	wantStatus := map[string]domain.SourceCandidateStatus{
		"alpha": domain.CandidateStatusInstalled,
		"beta":  domain.CandidateStatusAvailable,
		"gamma": domain.CandidateStatusNew,
	}
	if !reflect.DeepEqual(gotStatus, wantStatus) {
		t.Fatalf("candidate statuses = %v, want %v", gotStatus, wantStatus)
	}

	// ImportNew imports ONLY gamma (not previously skipped beta), into group "team".
	impSum, err := rescanSess.ImportNew(rescanSess.Result.DefaultGroupName)
	_ = rescanSess.Close()
	if err != nil {
		t.Fatalf("ImportNew: %v", err)
	}
	if impSum.Added != 1 || impSum.Skipped != 0 {
		t.Fatalf("ImportNew summary = %+v, want added=1 skipped=0", impSum)
	}

	skills, err := svc.ListSkills(ctx, "")
	if err != nil {
		t.Fatalf("ListSkills: %v", err)
	}
	var names []string
	groupByName := map[string]string{}
	groups := map[string]string{}
	for _, g := range svc.ListGroups() {
		groups[g.ID] = g.Name
	}
	for _, s := range skills {
		if s.Record.Origin.IsBuiltin() {
			continue
		}
		names = append(names, s.Record.Name)
		if s.Record.GroupID != nil {
			groupByName[s.Record.Name] = groups[*s.Record.GroupID]
		}
	}
	sort.Strings(names)
	if !reflect.DeepEqual(names, []string{"alpha", "gamma"}) {
		t.Fatalf("installed skills = %v, want [alpha gamma]", names)
	}
	if groupByName["gamma"] != "team" {
		t.Fatalf("gamma group = %q, want team", groupByName["gamma"])
	}
	if svc.PendingNewSkillCount() != 0 {
		t.Fatalf("expected 0 pending new skills after import, got %d", svc.PendingNewSkillCount())
	}

	// Deleting gamma must NOT resurrect it as New on rescan; it becomes Available.
	if res, err := svc.RemoveSkills(ctx, []string{"gamma"}); err != nil || res.Removed != 1 {
		t.Fatalf("RemoveSkills gamma: res=%+v err=%v", res, err)
	}
	rescan2, _, err := svc.RescanSource(ctx, ts.Key)
	if err != nil {
		t.Fatalf("RescanSource after delete: %v", err)
	}
	for _, c := range rescan2.Result.Candidates {
		if c.Name == "gamma" && c.Status != domain.CandidateStatusAvailable {
			t.Fatalf("deleted gamma status = %q, want available", c.Status)
		}
	}
	_ = rescan2.Close()

	// Deleting the last skill (alpha) stops tracking the abandoned source.
	if res, err := svc.RemoveSkills(ctx, []string{"alpha"}); err != nil || res.Removed != 1 {
		t.Fatalf("RemoveSkills alpha: res=%+v err=%v", res, err)
	}
	if got := svc.ListTrackedSources(); len(got) != 0 {
		t.Fatalf("expected 0 tracked sources after removing all skills, got %d", len(got))
	}
}

func TestSourceRescan_GitBranchSubpathScopePreserved(t *testing.T) {
	ctx := context.Background()
	fx := newGitRepoFixture(t, "org/monorepo.git")
	fx.writeSkill("skills/root-only", "root-only", "Root skill on main", "main")
	fx.commitAll("main root skill")
	fx.push("main")

	fx.git(fx.work, "checkout", "-q", "-b", "dev")
	fx.writeSkill("packages/ai/ai-one", "ai-one", "AI one", "ai1")
	fx.writeSkill("packages/other/other-one", "other-one", "Other skill", "other1")
	fx.commitAll("dev branch skills")
	fx.push("dev")

	configureGitURLRewrite(t, "https://gitlab.example.invalid/", fx.root)

	svc, _ := newGitSourceService(t)
	treeURL := "https://gitlab.example.invalid/org/monorepo/-/tree/dev/packages/ai"

	sess, err := svc.ScanSource(ctx, "git", treeURL)
	if err != nil {
		t.Fatalf("ScanSource tree URL: %v", err)
	}
	if _, err := sess.Import(nil, "ai-team"); err != nil {
		_ = sess.Close()
		t.Fatalf("Import tree URL: %v", err)
	}
	_ = sess.Close()

	// Add a new skill inside packages/ai AND another outside packages/ai on dev.
	fx.writeSkill("packages/ai/ai-two", "ai-two", "AI two", "ai2")
	fx.writeSkill("packages/other/other-two", "other-two", "Other two", "other2")
	fx.commitAll("add ai-two and other-two")
	fx.push("dev")

	if _, err := svc.CheckSkillUpdates(ctx, nil); err != nil {
		t.Fatalf("CheckSkillUpdates: %v", err)
	}
	tracked := svc.ListTrackedSources()
	if len(tracked) != 1 {
		t.Fatalf("tracked sources = %d, want 1", len(tracked))
	}
	// Only ai-two is inside dev + packages/ai scope (must NOT leak root-only or other-two).
	if !reflect.DeepEqual(tracked[0].PendingNewSkills, []string{"ai-two"}) {
		t.Fatalf("scoped PendingNewSkills = %v, want [ai-two]", tracked[0].PendingNewSkills)
	}

	rescanSess, _, err := svc.RescanSource(ctx, tracked[0].Key)
	if err != nil {
		t.Fatalf("RescanSource scoped: %v", err)
	}
	defer rescanSess.Close()
	var candNames []string
	for _, c := range rescanSess.Result.Candidates {
		candNames = append(candNames, c.Name)
	}
	sort.Strings(candNames)
	if !reflect.DeepEqual(candNames, []string{"ai-one", "ai-two"}) {
		t.Fatalf("scoped rescan candidates = %v, want [ai-one ai-two]", candNames)
	}
}

func TestSourceRescan_SingleSkillAndPinnedRefNotTracked(t *testing.T) {
	ctx := context.Background()
	fx := newGitRepoFixture(t, "team/pinned.git")
	fx.writeSkill("skills/one", "one", "Skill one", "v1")
	fx.writeSkill("skills/two", "two", "Skill two", "v1")
	sha := fx.commitAll("initial")
	fx.git(fx.work, "tag", "v1.0.0")
	fx.pushAll()

	baseURL := gitFileURL(fx.bare)
	cases := []struct {
		name  string
		input string
	}{
		{"single_skill_filter", baseURL + "#main@one"},
		{"pinned_tag", baseURL + "#refs/tags/v1.0.0"},
		{"pinned_commit", baseURL + "#" + sha},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := newGitSourceService(t)
			sess, err := svc.ScanSource(ctx, "git", tc.input)
			if err != nil {
				t.Fatalf("ScanSource(%s): %v", tc.input, err)
			}
			if sess.Result.RescanInput != "" {
				t.Fatalf("expected empty RescanInput for %s, got %q", tc.name, sess.Result.RescanInput)
			}
			if _, err := sess.Import(nil, ""); err != nil {
				_ = sess.Close()
				t.Fatalf("Import(%s): %v", tc.name, err)
			}
			_ = sess.Close()

			// Single-skill filter and pinned commit/tag must not be tracked as rescannable collection sources.
			if got := svc.ListTrackedSources(); len(got) != 0 {
				t.Fatalf("expected 0 tracked sources for %s, got %+v", tc.name, got)
			}
		})
	}
}

func TestSourceRescan_DismissPendingNewSkills(t *testing.T) {
	ctx := context.Background()
	fx := newGitRepoFixture(t, "team/dismiss.git")
	fx.writeSkill("skills/a", "a", "Skill A", "a")
	fx.commitAll("add a")
	fx.push("main")

	svc, _ := newGitSourceService(t)
	sess, err := svc.ScanSource(ctx, "git", gitFileURL(fx.bare))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Import(nil, ""); err != nil {
		t.Fatal(err)
	}
	_ = sess.Close()

	fx.writeSkill("skills/b", "b", "Skill B", "b")
	fx.commitAll("add b")
	fx.push("main")

	if _, err := svc.CheckSkillUpdates(ctx, nil); err != nil {
		t.Fatal(err)
	}
	tracked := svc.ListTrackedSources()
	if len(tracked) != 1 || !reflect.DeepEqual(tracked[0].PendingNewSkills, []string{"b"}) {
		t.Fatalf("expected pending [b], got %+v", tracked)
	}

	if err := svc.DismissSourceNewSkills(tracked[0].Key); err != nil {
		t.Fatalf("DismissSourceNewSkills: %v", err)
	}
	if svc.PendingNewSkillCount() != 0 {
		t.Fatalf("expected 0 pending after dismiss")
	}

	// Subsequent check with no upstream changes stays at 0 pending.
	if _, err := svc.CheckSkillUpdates(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if svc.PendingNewSkillCount() != 0 {
		t.Fatalf("expected 0 pending on repeat check after dismiss")
	}

	// Brand-new skill c IS discovered while dismissed b remains ignored.
	fx.writeSkill("skills/c", "c", "Skill C", "c")
	fx.commitAll("add c")
	fx.push("main")

	if _, err := svc.CheckSkillUpdates(ctx, nil); err != nil {
		t.Fatal(err)
	}
	tracked = svc.ListTrackedSources()
	if len(tracked) != 1 || !reflect.DeepEqual(tracked[0].PendingNewSkills, []string{"c"}) {
		t.Fatalf("expected pending [c], got %+v", tracked)
	}
}

func TestSourceRescan_LocalCollectionFolder(t *testing.T) {
	ctx := context.Background()
	collectionDir := t.TempDir()
	cliWriteSkill(t, collectionDir, "s1", "Local 1")
	cliWriteSkill(t, collectionDir, "s2", "Local 2")

	singleParent := t.TempDir()
	cliWriteSkill(t, singleParent, "solo", "Single root skill")
	singleDir := filepath.Join(singleParent, "solo")

	svc, _ := newGitSourceService(t)

	// Import single-skill directory: should NOT be tracked as a collection source.
	soloSess, err := svc.ScanSource(ctx, "local", singleDir)
	if err != nil {
		t.Fatal(err)
	}
	if soloSess.Result.RescanInput != "" {
		t.Fatalf("single skill local dir should have empty RescanInput, got %q", soloSess.Result.RescanInput)
	}
	if _, err := soloSess.Import(nil, ""); err != nil {
		t.Fatal(err)
	}
	_ = soloSess.Close()
	if got := svc.ListTrackedSources(); len(got) != 0 {
		t.Fatalf("expected 0 tracked sources for single-skill local dir, got %d", len(got))
	}

	// Import collection directory.
	colSess, err := svc.ScanSource(ctx, "local", collectionDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := colSess.Import([]string{"s1"}, "local-pack"); err != nil {
		t.Fatal(err)
	}
	_ = colSess.Close()

	// Add a 3rd skill folder on disk.
	cliWriteSkill(t, collectionDir, "s3", "Local 3")
	if _, err := svc.CheckSkillUpdates(ctx, nil); err != nil {
		t.Fatalf("CheckSkillUpdates local: %v", err)
	}
	tracked := svc.ListTrackedSources()
	if len(tracked) != 1 || !reflect.DeepEqual(tracked[0].PendingNewSkills, []string{"s3"}) {
		t.Fatalf("local tracked pending = %+v, want [s3]", tracked)
	}
}

func TestSourceRescan_CLICheckAndRescan(t *testing.T) {
	fx := newGitRepoFixture(t, "team/cli-repo.git")
	fx.writeSkill("skills/first", "first", "First skill", "v1")
	fx.writeSkill("skills/second", "second", "Second skill", "v1")
	fx.commitAll("initial")
	fx.push("main")

	cli, _, _ := newCLIRunner(t)
	repoURL := gitFileURL(fx.bare)

	// Add only "first" into group "myteam".
	cli.run("add", "git", repoURL, "--skill", "first", "--group", "myteam")

	// Upstream adds "third".
	fx.writeSkill("skills/third", "third", "Third skill", "v1")
	fx.commitAll("add third")
	fx.push("main")

	// `kitter check --json` reports new_skills_count=1 and new_sources with ["third"].
	var checkResp struct {
		Updates        int `json:"updates"`
		NewSkillsCount int `json:"new_skills_count"`
		NewSources     []struct {
			Label     string   `json:"label"`
			NewSkills []string `json:"new_skills"`
		} `json:"new_sources"`
	}
	cli.runJSON(&checkResp, "check", "--json")
	if checkResp.NewSkillsCount != 1 || len(checkResp.NewSources) != 1 ||
		!reflect.DeepEqual(checkResp.NewSources[0].NewSkills, []string{"third"}) {
		t.Fatalf("unexpected check JSON: %+v", checkResp)
	}

	// `kitter rescan --list --json` lists the tracked source.
	var listResp struct {
		Sources []domain.TrackedSource `json:"sources"`
	}
	cli.runJSON(&listResp, "rescan", "--list", "--json")
	if len(listResp.Sources) != 1 || !reflect.DeepEqual(listResp.Sources[0].PendingNewSkills, []string{"third"}) {
		t.Fatalf("unexpected rescan --list JSON: %+v", listResp)
	}

	// `kitter rescan --all --dry-run --json` previews without mutating.
	var dryResp struct {
		DryRun  bool `json:"dry_run"`
		Added   int  `json:"added"`
		Results []struct {
			New       []string `json:"new"`
			Available []string `json:"available"`
			Installed []string `json:"installed"`
		} `json:"results"`
	}
	cli.runJSON(&dryResp, "rescan", "--all", "--dry-run", "--json")
	if !dryResp.DryRun || dryResp.Added != 0 || len(dryResp.Results) != 1 ||
		!reflect.DeepEqual(dryResp.Results[0].New, []string{"third"}) ||
		!reflect.DeepEqual(dryResp.Results[0].Available, []string{"second"}) ||
		!reflect.DeepEqual(dryResp.Results[0].Installed, []string{"first"}) {
		t.Fatalf("unexpected dry-run JSON: %+v", dryResp)
	}

	// `kitter rescan --all --json` imports ONLY "third" (skips previously skipped "second").
	var applyResp struct {
		Added int `json:"added"`
	}
	cli.runJSON(&applyResp, "rescan", "--all", "--json")
	if applyResp.Added != 1 {
		t.Fatalf("expected added=1 from rescan --all, got %+v", applyResp)
	}

	// `kitter rescan myteam --include-skipped --json` pulls previously skipped "second".
	var incResp struct {
		Added int `json:"added"`
	}
	cli.runJSON(&incResp, "rescan", "myteam", "--include-skipped", "--json")
	if incResp.Added != 1 {
		t.Fatalf("expected added=1 from --include-skipped, got %+v", incResp)
	}

	// Upstream adds "fourth"; user dismisses via `kitter rescan --all --dismiss --json`.
	fx.writeSkill("skills/fourth", "fourth", "Fourth skill", "v1")
	fx.commitAll("add fourth")
	fx.push("main")
	cli.runJSON(&checkResp, "check", "--json")
	if checkResp.NewSkillsCount != 1 {
		t.Fatalf("expected 1 new skill (fourth), got %+v", checkResp)
	}
	var dismissResp struct {
		Dismissed int `json:"dismissed"`
	}
	cli.runJSON(&dismissResp, "rescan", "--all", "--dismiss", "--json")
	if dismissResp.Dismissed != 1 {
		t.Fatalf("expected dismissed=1, got %+v", dismissResp)
	}
	cli.runJSON(&checkResp, "check", "--json")
	if checkResp.NewSkillsCount != 0 {
		t.Fatalf("expected 0 new skills after dismiss, got %+v", checkResp)
	}
}

func TestSourceRescan_SyncBundleSanitizesLocalSources(t *testing.T) {
	ctx := context.Background()
	svc, _ := newGitSourceService(t)

	// Import one local collection folder and one file:// git repo.
	localDir := t.TempDir()
	cliWriteSkill(t, filepath.Join(localDir, "loc-a"), "loc-a", "Local A")
	locSess, err := svc.ScanSource(ctx, "local", localDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := locSess.Import(nil, ""); err != nil {
		t.Fatal(err)
	}
	_ = locSess.Close()

	fx := newGitRepoFixture(t, "team/local-git.git")
	fx.writeSkill("skills/git-a", "git-a", "Git A", "v1")
	fx.commitAll("init")
	fx.push("main")
	gitSess, err := svc.ScanSource(ctx, "git", gitFileURL(fx.bare))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gitSess.Import(nil, ""); err != nil {
		t.Fatal(err)
	}
	_ = gitSess.Close()

	outDir := t.TempDir()
	if _, err := coresync.PackBundle(svc.DataDir(), svc.Library().LibraryDir(), outDir, "test-device"); err != nil {
		t.Fatalf("PackBundle: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(outDir, "registry.json"))
	if err != nil {
		t.Fatalf("read bundled registry.json: %v", err)
	}
	var bundled struct {
		Sources map[string]domain.SkillSourceRecord `json:"sources"`
	}
	if err := json.Unmarshal(raw, &bundled); err != nil {
		t.Fatalf("unmarshal bundled registry.json: %v", err)
	}
	if len(bundled.Sources) != 0 {
		t.Fatalf("expected host-local sources to be omitted from sync bundle, got %+v", bundled.Sources)
	}
}

func TestSourceRescan_SameNameSkillsInDifferentScopesCoexist(t *testing.T) {
	ctx := context.Background()
	fx := newGitRepoFixture(t, "org/scoped-same-name.git")
	fx.writeSkill("pkg-a/helper", "helper", "Helper A", "body A")
	fx.writeSkill("pkg-b/helper", "helper", "Helper B", "body B")
	fx.commitAll("two helpers in different subpaths")
	fx.push("main")

	configureGitURLRewrite(t, "https://gitlab.example.invalid/", fx.root)
	svc, _ := newGitSourceService(t)

	sessA, err := svc.ScanSource(ctx, "git", "https://gitlab.example.invalid/org/scoped-same-name/-/tree/main/pkg-a")
	if err != nil {
		t.Fatalf("ScanSource pkg-a: %v", err)
	}
	sumA, err := sessA.Import(nil, "team-a")
	_ = sessA.Close()
	if err != nil || sumA.Added != 1 {
		t.Fatalf("Import pkg-a: sum=%+v err=%v", sumA, err)
	}

	sessB, err := svc.ScanSource(ctx, "git", "https://gitlab.example.invalid/org/scoped-same-name/-/tree/main/pkg-b")
	if err != nil {
		t.Fatalf("ScanSource pkg-b: %v", err)
	}
	if len(sessB.Result.Candidates) != 1 || sessB.Result.Candidates[0].Status != domain.CandidateStatusNew {
		t.Fatalf("expected pkg-b helper to be CandidateStatusNew, got %+v", sessB.Result.Candidates)
	}
	sumB, err := sessB.Import(nil, "team-b")
	_ = sessB.Close()
	if err != nil || sumB.Added != 1 {
		t.Fatalf("Import pkg-b: sum=%+v err=%v", sumB, err)
	}

	if tracked := svc.ListTrackedSources(); len(tracked) != 2 {
		t.Fatalf("expected 2 independent tracked sources for pkg-a and pkg-b, got %d", len(tracked))
	}
}

func TestSourceRescan_SetSourceCheckStateDoesNotOverwriteConcurrentDismissOrImport(t *testing.T) {
	ctx := context.Background()
	fx := newGitRepoFixture(t, "team/concurrent.git")
	fx.writeSkill("skills/a", "a", "Skill A", "a")
	fx.commitAll("init a")
	fx.push("main")

	svc, _ := newGitSourceService(t)
	sess, err := svc.ScanSource(ctx, "git", gitFileURL(fx.bare))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Import(nil, ""); err != nil {
		t.Fatal(err)
	}
	_ = sess.Close()

	fx.writeSkill("skills/b", "b", "Skill B", "b")
	revB := fx.commitAll("add b")
	fx.push("main")

	// First check discovers b; user dismisses b concurrently.
	if _, err := svc.CheckSkillUpdates(ctx, nil); err != nil {
		t.Fatal(err)
	}
	tracked := svc.ListTrackedSources()
	if len(tracked) != 1 {
		t.Fatalf("expected 1 tracked source, got %d", len(tracked))
	}
	ts := tracked[0]
	if err := svc.DismissSourceNewSkills(ts.Key); err != nil {
		t.Fatal(err)
	}

	// Simulate an older background scan trying to write stale PendingNewSkills=["b"] for revB.
	if err := svc.Library().SetSourceCheckState(ts.Key, revB, []string{"b"}, &ts); err != nil {
		t.Fatalf("SetSourceCheckState stale write: %v", err)
	}
	if svc.PendingNewSkillCount() != 0 {
		t.Fatalf("stale SetSourceCheckState resurrected dismissed skill b")
	}
}

func TestSourceRescan_MixedLegacyFallbackRefused(t *testing.T) {
	fx := newGitRepoFixture(t, "team/mixed-legacy.git")
	fx.writeSkill("skills/main-s", "main-s", "Main skill", "main")
	fx.commitAll("main commit")
	fx.git(fx.work, "tag", "v1.0.0")
	fx.push("main", "v1.0.0")

	svc, _ := newGitSourceService(t)
	// Simulate two legacy unscoped skills sharing the same source key where one is pinned to a tag.
	repoURL := gitFileURL(fx.bare)
	dirA := t.TempDir()
	cliWriteSkill(t, dirA, "main-s", "Main skill")
	dirB := t.TempDir()
	cliWriteSkill(t, dirB, "tag-s", "Tag skill")

	if _, err := svc.Library().Import(filepath.Join(dirA, "main-s"), domain.SkillRecord{
		Name: "main-s",
		Origin: domain.SkillOrigin{
			Type:     domain.OriginPlugin,
			SourceID: "git",
			Locator:  repoURL,
			Meta:     map[string]string{"repo_url": repoURL, "ref": "main", "ref_type": "branch"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Library().Import(filepath.Join(dirB, "tag-s"), domain.SkillRecord{
		Name: "tag-s",
		Origin: domain.SkillOrigin{
			Type:     domain.OriginPlugin,
			SourceID: "git",
			Locator:  repoURL,
			Meta:     map[string]string{"repo_url": repoURL, "ref": "v1.0.0", "ref_type": "tag"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if got := svc.ListTrackedSources(); len(got) != 0 {
		t.Fatalf("expected 0 tracked sources for mixed branch/tag legacy bucket, got %+v", got)
	}
}

func TestSourceRescan_LocalCollectionIgnoresBrokenSymlinkInNodeModules(t *testing.T) {
	ctx := context.Background()
	colDir := t.TempDir()
	cliWriteSkill(t, colDir, "ok-skill", "Valid skill")
	nmDir := filepath.Join(colDir, "node_modules", "pkg")
	if err := os.MkdirAll(nmDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/nonexistent/broken/target", filepath.Join(nmDir, "broken-link")); err != nil {
		t.Skipf("symlink creation unsupported: %v", err)
	}

	svc, _ := newGitSourceService(t)
	sess, err := svc.ScanSource(ctx, "local", colDir)
	if err != nil {
		t.Fatalf("ScanSource local collection with broken node_modules symlink failed: %v", err)
	}
	sum, err := sess.Import(nil, "local-ok")
	_ = sess.Close()
	if err != nil || sum.Added != 1 {
		t.Fatalf("Import local collection: sum=%+v err=%v", sum, err)
	}
}

func TestSourceRescan_RenamedSkillNotReclassifiedAsNew(t *testing.T) {
	ctx := context.Background()
	fx := newGitRepoFixture(t, "team/rename-test.git")
	fx.writeSkill("skills/alpha", "alpha", "Alpha skill", "v1")
	fx.commitAll("add alpha")
	fx.push("main")

	svc, _ := newGitSourceService(t)
	sess, err := svc.ScanSource(ctx, "git", gitFileURL(fx.bare))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Import(nil, "team"); err != nil {
		t.Fatal(err)
	}
	_ = sess.Close()

	if _, err := svc.RenameSkill("alpha", "alpha-custom"); err != nil {
		t.Fatalf("RenameSkill: %v", err)
	}

	fx.writeSkill("skills/beta", "beta", "Beta skill", "v1")
	fx.commitAll("add beta")
	fx.push("main")

	if _, err := svc.CheckSkillUpdates(ctx, nil); err != nil {
		t.Fatalf("CheckSkillUpdates: %v", err)
	}
	tracked := svc.ListTrackedSources()
	if len(tracked) != 1 || !reflect.DeepEqual(tracked[0].PendingNewSkills, []string{"beta"}) {
		t.Fatalf("expected only [beta] as pending new after renaming alpha, got %+v", tracked)
	}

	rescan, _, err := svc.RescanSource(ctx, tracked[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	defer rescan.Close()
	for _, c := range rescan.Result.Candidates {
		if c.Name == "alpha" && c.Status != domain.CandidateStatusInstalled {
			t.Fatalf("renamed alpha should remain CandidateStatusInstalled, got %q", c.Status)
		}
		if c.Name == "beta" && c.Status != domain.CandidateStatusNew {
			t.Fatalf("beta should be CandidateStatusNew, got %q", c.Status)
		}
	}
}

func TestSourceRescan_DeletedUpstreamSkillStillDiscoversNewSibling(t *testing.T) {
	ctx := context.Background()
	fx := newGitRepoFixture(t, "team/replace-skill.git")
	fx.writeSkill("skills/old-one", "old-one", "Old skill", "v1")
	fx.commitAll("add old-one")
	fx.push("main")

	svc, _ := newGitSourceService(t)
	sess, err := svc.ScanSource(ctx, "git", gitFileURL(fx.bare))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Import(nil, ""); err != nil {
		t.Fatal(err)
	}
	_ = sess.Close()

	// Remove old-one and add new-one in the exact same commit.
	if err := os.RemoveAll(filepath.Join(fx.work, "skills", "old-one")); err != nil {
		t.Fatal(err)
	}
	fx.writeSkill("skills/new-one", "new-one", "New skill", "v1")
	fx.commitAll("replace old-one with new-one")
	fx.push("main")

	// CheckSkillUpdates reports error for missing old-one, AND still discovers new-one.
	_, _ = svc.CheckSkillUpdates(ctx, nil)
	tracked := svc.ListTrackedSources()
	if len(tracked) != 1 || !reflect.DeepEqual(tracked[0].PendingNewSkills, []string{"new-one"}) {
		t.Fatalf("expected pending [new-one] even when old-one was deleted upstream, got %+v", tracked)
	}
}
