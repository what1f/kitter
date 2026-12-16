package e2e_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

func TestPlatformPathsAndLocationFlow(t *testing.T) {
	tmp := t.TempDir()

	// 1. UserHome respects KITTER_USER_HOME.
	fakeHome := filepath.Join(tmp, "home")
	t.Setenv("KITTER_USER_HOME", fakeHome)
	gotHome, err := platform.UserHome()
	if err != nil {
		t.Fatalf("UserHome: %v", err)
	}
	if gotHome != fakeHome {
		t.Fatalf("UserHome = %q, want %q", gotHome, fakeHome)
	}

	// 2. KITTER_HOME overrides ResolveDataDir immediately.
	envData := filepath.Join(tmp, "env-data")
	t.Setenv("KITTER_HOME", envData)
	if got := platform.ResolveDataDir(); got != envData {
		t.Fatalf("ResolveDataDir with KITTER_HOME = %q, want %q", got, envData)
	}

	// 3. location.json redirects DefaultDataDir -> customDir and clears when reset to default.
	t.Setenv("KITTER_HOME", "")
	platform.ResetDataDirCache()
	t.Cleanup(platform.ResetDataDirCache)

	defaultDir := platform.DefaultDataDir()
	customDir := filepath.Join(tmp, "custom-data")
	if err := platform.EnsureDir(customDir); err != nil {
		t.Fatalf("EnsureDir: %v", err)
	}
	if err := platform.WriteLocation(defaultDir, customDir); err != nil {
		t.Fatalf("WriteLocation(custom): %v", err)
	}
	readLoc, err := platform.ReadLocation(defaultDir)
	if err != nil {
		t.Fatalf("ReadLocation: %v", err)
	}
	if readLoc != customDir {
		t.Fatalf("ReadLocation = %q, want %q", readLoc, customDir)
	}
	if got := platform.ResolveDataDir(); got != customDir {
		t.Fatalf("ResolveDataDir via location.json = %q, want %q", got, customDir)
	}

	// Resetting location back to default removes location.json.
	if err := platform.WriteLocation(defaultDir, defaultDir); err != nil {
		t.Fatalf("WriteLocation(default): %v", err)
	}
	if loc, err := platform.ReadLocation(defaultDir); err != nil || loc != "" {
		t.Fatalf("ReadLocation after reset = (%q, %v), want (\"\", nil)", loc, err)
	}
	platform.ResetDataDirCache()
	if got := platform.ResolveDataDir(); got != defaultDir {
		t.Fatalf("ResolveDataDir after reset = %q, want %q", got, defaultDir)
	}

	// 4. ExpandPathTemplate handles env vars, defaults, ~, and relative base.
	testHome := filepath.Join(tmp, "home-u")
	testBase := filepath.Join(tmp, "base")
	testCodex := filepath.Join(tmp, "opt-codex")
	envMap := map[string]string{
		"CODEX_HOME": testCodex,
		"PI_DIR":     "~/custom",
		"EMPTY_VAR":  "",
	}
	lookup := func(k string) (string, bool) {
		v, ok := envMap[k]
		return v, ok
	}
	missingWant := filepath.FromSlash("/x")
	if runtime.GOOS == "windows" {
		missingWant = filepath.Join(testBase, "x")
	}
	cases := []struct {
		tmpl string
		want string
	}{
		{"~/.cursor/skills", filepath.Join(testHome, ".cursor", "skills")},
		{"~", testHome},
		{".pi/skills", filepath.Join(testBase, ".pi", "skills")},
		{"${env:UNSET:-~/.codex}/skills", filepath.Join(testHome, ".codex", "skills")},
		{"${env:EMPTY_VAR:-~/.codex}/skills", filepath.Join(testHome, ".codex", "skills")},
		{"${env:CODEX_HOME:-~/.codex}/skills", filepath.Join(testCodex, "skills")},
		{"${env:PI_DIR:-~/.pi/agent}", filepath.Join(testHome, "custom")},
		{"${env:MISSING}/x", missingWant},
	}
	for _, tc := range cases {
		got := platform.ExpandPathTemplateWithEnv(tc.tmpl, testHome, testBase, lookup)
		if got != tc.want {
			t.Errorf("ExpandPathTemplate(%q) = %q, want %q", tc.tmpl, got, tc.want)
		}
	}

	// 5. FindRepoRoot discovers .git directories and .git worktree files.
	repoDir := filepath.Join(tmp, "repo")
	nested := filepath.Join(repoDir, "a", "b")
	if err := platform.EnsureDir(filepath.Join(repoDir, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := platform.EnsureDir(nested); err != nil {
		t.Fatal(err)
	}
	if root, ok := platform.FindRepoRoot(nested); !ok || !platform.SamePath(root, repoDir) {
		t.Fatalf("FindRepoRoot(dir) = (%q, %v), want %q", root, ok, repoDir)
	}

	wtDir := filepath.Join(tmp, "worktree")
	wtNested := filepath.Join(wtDir, "sub")
	if err := platform.EnsureDir(wtNested); err != nil {
		t.Fatal(err)
	}
	if err := platform.AtomicWriteFile(filepath.Join(wtDir, ".git"), []byte("gitdir: ../repo/.git/worktrees/wt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if root, ok := platform.FindRepoRoot(wtNested); !ok || !platform.SamePath(root, wtDir) {
		t.Fatalf("FindRepoRoot(worktree) = (%q, %v), want %q", root, ok, wtDir)
	}
}

func TestPlatformDirLinksAtomicJSONCopyAndHash(t *testing.T) {
	tmp := t.TempDir()

	// 1. Cross-directory link lifecycle without touching target contents.
	target := filepath.Join(tmp, "library", "demo-skill")
	link := filepath.Join(tmp, "project", ".agents", "skills", "demo-skill")
	if err := platform.EnsureDir(target); err != nil {
		t.Fatal(err)
	}
	canary := filepath.Join(target, "SKILL.md")
	if err := platform.AtomicWriteFile(canary, []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := platform.CreateDirLink(target, link); err != nil {
		t.Fatalf("CreateDirLink: %v", err)
	}
	isLink, err := platform.IsDirLink(link)
	if err != nil || !isLink {
		t.Fatalf("IsDirLink(link) = (%v, %v), want (true, nil)", isLink, err)
	}
	resolved, err := platform.ReadDirLink(link)
	if err != nil {
		t.Fatalf("ReadDirLink: %v", err)
	}
	if !platform.SamePath(resolved, target) {
		t.Fatalf("ReadDirLink = %q, want same path as %q", resolved, target)
	}
	if err := platform.RemoveDirLink(link); err != nil {
		t.Fatalf("RemoveDirLink: %v", err)
	}
	if isLink, err := platform.IsDirLink(link); err != nil || isLink {
		t.Fatalf("IsDirLink after remove = (%v, %v), want (false, nil)", isLink, err)
	}
	if data, err := os.ReadFile(canary); err != nil || string(data) != "# demo\n" {
		t.Fatalf("target canary damaged after RemoveDirLink: (%q, %v)", string(data), err)
	}

	// Ordinary directories are never treated as links or deleted by RemoveDirLink.
	ordinary := filepath.Join(tmp, "ordinary")
	if err := platform.EnsureDir(ordinary); err != nil {
		t.Fatal(err)
	}
	if isLink, err := platform.IsDirLink(ordinary); err != nil || isLink {
		t.Fatalf("IsDirLink(ordinary) = (%v, %v), want (false, nil)", isLink, err)
	}
	if err := platform.RemoveDirLink(ordinary); !errors.Is(err, platform.ErrNotDirLink) {
		t.Fatalf("RemoveDirLink(ordinary) = %v, want ErrNotDirLink", err)
	}

	// 2. Atomic JSON round-trip.
	cfgPath := filepath.Join(tmp, "data", "config.json")
	wantCfg := domain.DefaultAppConfig(filepath.Join(tmp, "data", "skills"))
	wantCfg.Language = domain.LanguageZhCN
	wantCfg.Theme = domain.ThemeModeDark
	if err := platform.SaveJSON(cfgPath, wantCfg); err != nil {
		t.Fatalf("SaveJSON: %v", err)
	}
	var gotCfg domain.AppConfig
	if err := platform.LoadJSON(cfgPath, &gotCfg); err != nil {
		t.Fatalf("LoadJSON: %v", err)
	}
	if gotCfg.Language != wantCfg.Language || gotCfg.Theme != wantCfg.Theme || gotCfg.LibraryDir != wantCfg.LibraryDir {
		t.Fatalf("LoadJSON mismatch: got %+v, want %+v", gotCfg, wantCfg)
	}

	// 3. CopyDirRecursive + HashDirSHA256 determinism & cycle protection.
	srcDir := filepath.Join(tmp, "tree-src")
	if err := platform.EnsureDir(filepath.Join(srcDir, "nested", "empty")); err != nil {
		t.Fatal(err)
	}
	if err := platform.AtomicWriteFile(filepath.Join(srcDir, "nested", "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash1, err := platform.HashDirSHA256(srcDir)
	if err != nil {
		t.Fatalf("HashDirSHA256(src): %v", err)
	}

	dstDir := filepath.Join(tmp, "tree-dst")
	if err := platform.CopyDirRecursive(srcDir, dstDir); err != nil {
		t.Fatalf("CopyDirRecursive: %v", err)
	}
	hash2, err := platform.HashDirSHA256(dstDir)
	if err != nil {
		t.Fatalf("HashDirSHA256(dst): %v", err)
	}
	if hash1 != hash2 {
		t.Fatalf("hash mismatch across copy: %s != %s", hash1, hash2)
	}

	// Mutating file content changes the hash.
	if err := platform.AtomicWriteFile(filepath.Join(dstDir, "nested", "a.txt"), []byte("world"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash3, err := platform.HashDirSHA256(dstDir)
	if err != nil {
		t.Fatal(err)
	}
	if hash3 == hash1 {
		t.Fatalf("HashDirSHA256 did not change after file edit")
	}

	// Symlink cycle detection prevents infinite recursion.
	cycleDir := filepath.Join(tmp, "cycle-src")
	if err := platform.EnsureDir(cycleDir); err != nil {
		t.Fatal(err)
	}
	if err := platform.CreateDirLink(cycleDir, filepath.Join(cycleDir, "loop")); err != nil {
		t.Fatal(err)
	}
	if err := platform.CopyDirRecursive(cycleDir, filepath.Join(tmp, "cycle-dst")); err == nil {
		t.Fatalf("CopyDirRecursive should fail on symlink cycle")
	}

	// 4. EnsureValidTempDir recovers when TMPDIR points to an invalid path (child of regular file).
	blocker := filepath.Join(tmp, "not-a-dir")
	if err := platform.AtomicWriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", filepath.Join(blocker, "broken-tmp"))
	validTmp, err := platform.EnsureValidTempDir()
	if err != nil {
		t.Fatalf("EnsureValidTempDir: %v", err)
	}
	if validTmp == "" || strings.HasPrefix(validTmp, blocker) {
		t.Fatalf("EnsureValidTempDir returned invalid dir %q", validTmp)
	}
}

func TestPlatformExecAndGitSafety(t *testing.T) {
	if _, ok := platform.FindTool("git"); !ok {
		t.Skip("git not installed in test environment")
	}

	tmp := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Initialize a real git repo and make a commit whose message contains shell metacharacters.
	// If any shell interpolation occurred, $(exit 1) or backticks would execute or mutate the message.
	if _, err := platform.RunGit(ctx, tmp, "init", "-q", "-b", "main"); err != nil {
		t.Fatalf("git init: %v", err)
	}
	if err := platform.AtomicWriteFile(filepath.Join(tmp, "README.md"), []byte("kitter\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := platform.RunGit(ctx, tmp, "add", "."); err != nil {
		t.Fatalf("git add: %v", err)
	}
	literalMsg := "safe $(echo injected) `uname` ; msg"
	if _, err := platform.RunGit(ctx, tmp,
		"-c", "user.name=KitterTest",
		"-c", "user.email=test@example.invalid",
		"commit", "-qm", literalMsg,
	); err != nil {
		t.Fatalf("git commit: %v", err)
	}
	res, err := platform.RunGit(ctx, tmp, "log", "-1", "--pretty=%s")
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	if res.StdoutString() != literalMsg {
		t.Fatalf("git commit message = %q, want %q", res.StdoutString(), literalMsg)
	}

	// RunCommand honors context cancellation.
	canceledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, err := platform.RunCommand(canceledCtx, tmp, 0, "git", "--version"); !errors.Is(err, domain.ErrCanceled) {
		t.Fatalf("RunCommand with canceled ctx err = %v, want domain.ErrCanceled", err)
	}
}

func TestI18nLocaleCoverageAndFallback(t *testing.T) {
	enKeys := i18n.Keys(domain.LanguageEn)
	zhKeys := i18n.Keys(domain.LanguageZhCN)
	if len(enKeys) == 0 || len(zhKeys) == 0 {
		t.Fatalf("expected non-empty locale catalogs, got en=%d zh=%d", len(enKeys), len(zhKeys))
	}

	// Verify 100% key parity between en.yml and zh-CN.yml.
	for _, k := range enKeys {
		if !i18n.HasKey(domain.LanguageZhCN, k) {
			t.Errorf("key %q present in en.yml but missing in zh-CN.yml", k)
		}
	}
	for _, k := range zhKeys {
		if !i18n.HasKey(domain.LanguageEn, k) {
			t.Errorf("key %q present in zh-CN.yml but missing in en.yml", k)
		}
	}

	// Verify nested flattened keys, interpolation (kv pairs & map), plurals, and fallback.
	prevLang := i18n.CurrentLanguage()
	t.Cleanup(func() { i18n.SetLanguage(prevLang) })

	i18n.SetLanguage(domain.LanguageEn)
	if got := i18n.CurrentLanguage(); got != domain.LanguageEn {
		t.Fatalf("CurrentLanguage = %q, want %q", got, domain.LanguageEn)
	}
	if got := i18n.T("errors.skill_yaml_readonly"); got == "errors.skill_yaml_readonly" || got == "" {
		t.Fatalf("expected flattened key errors.skill_yaml_readonly, got %q", got)
	}
	gotEn := i18n.T("cli.update_done", "version", "2.0.0", "path", "/usr/local/bin/kitter")
	if gotEn != "Updated to 2.0.0: /usr/local/bin/kitter" {
		t.Fatalf("T(en, kv) = %q", gotEn)
	}
	gotEnMap := i18n.T("cli.update_done", map[string]any{"version": "2.0.0", "path": "/bin/kitter"})
	if gotEnMap != "Updated to 2.0.0: /bin/kitter" {
		t.Fatalf("T(en, map) = %q", gotEnMap)
	}
	if got := i18n.TN("add.added_skills", 1); got != "Added 1 skill" {
		t.Fatalf("TN(en, 1) = %q", got)
	}
	if got := i18n.TN("add.added_skills", 3); got != "Added 3 skills" {
		t.Fatalf("TN(en, 3) = %q", got)
	}

	i18n.SetLanguage(domain.LanguageZhCN)
	if got := i18n.CurrentLanguage(); got != domain.LanguageZhCN {
		t.Fatalf("CurrentLanguage = %q, want %q", got, domain.LanguageZhCN)
	}
	gotZh := i18n.T("errors.crash_message")
	if gotZh != "Kitter 遇到问题。请重新打开后再试。" {
		t.Fatalf("T(zh-CN, errors.crash_message) = %q", gotZh)
	}

	// Missing key falls back to key itself.
	if got := i18n.T("nonexistent.translation.key"); got != "nonexistent.translation.key" {
		t.Fatalf("missing key fallback = %q", got)
	}

	// Locale detection from env & BCP-47 variants.
	for _, loc := range []string{"zh-CN", "zh-Hans-CN", "zh_TW.UTF-8", "ZH-hant"} {
		if got := i18n.LanguageFromLocale(loc); got != domain.LanguageZhCN {
			t.Errorf("LanguageFromLocale(%q) = %q, want zh_cn", loc, got)
		}
	}
	for _, loc := range []string{"en-US", "ja-JP", "C", ""} {
		if got := i18n.LanguageFromLocale(loc); got != domain.LanguageEn {
			t.Errorf("LanguageFromLocale(%q) = %q, want en", loc, got)
		}
	}
	t.Setenv("LC_ALL", "zh_CN.UTF-8")
	if got := i18n.DetectSystemLanguage(); got != domain.LanguageZhCN {
		t.Fatalf("DetectSystemLanguage(zh_CN.UTF-8) = %q, want zh_cn", got)
	}
	t.Setenv("LC_ALL", "en_US.UTF-8")
	if got := i18n.DetectSystemLanguage(); got != domain.LanguageEn {
		t.Fatalf("DetectSystemLanguage(en_US.UTF-8) = %q, want en", got)
	}
}
