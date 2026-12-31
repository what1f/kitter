package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNormalizeAddInputGitLocalPaths(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	home := filepath.Join(root, "home")
	for _, dir := range []string{
		work,
		home,
		filepath.Join(work, "repo.git"),
		filepath.Join(work, "plain-repo"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("KITTER_USER_HOME", home)
	t.Chdir(work)

	abs := func(parts ...string) string {
		return filepath.Clean(filepath.Join(parts...))
	}

	cases := []struct {
		name     string
		sourceID string
		raw      string
		want     string
	}{
		{name: "dot slash", sourceID: "git", raw: "./repo.git", want: abs(work, "repo.git")},
		{name: "dot slash with ref", sourceID: "git", raw: "./repo.git#main", want: abs(work, "repo.git") + "#main"},
		{name: "dot slash missing with ref", sourceID: "git", raw: "./missing.git#main", want: abs(work, "missing.git") + "#main"},
		{name: "parent slash with ref and skill", sourceID: "git", raw: "../work/repo.git#v1@skill", want: abs(work, "repo.git") + "#v1@skill"},
		{name: "existing bare name", sourceID: "git", raw: "repo.git", want: abs(work, "repo.git")},
		{name: "existing local dir name", sourceID: "git", raw: "plain-repo", want: abs(work, "plain-repo")},
		{name: "missing bare name", sourceID: "git", raw: "missing-repo.git", want: "missing-repo.git"},
		{name: "owner/repo shorthand", sourceID: "git", raw: "owner/repo", want: "owner/repo"},
		{name: "owner/repo skill shorthand", sourceID: "git", raw: "owner/repo@skill", want: "owner/repo@skill"},
		{name: "owner/repo.git shorthand", sourceID: "git", raw: "owner/repo.git", want: "owner/repo.git"},
		{name: "owner/repo ref shorthand", sourceID: "git", raw: "owner/repo#main", want: "owner/repo#main"},
		{name: "https url", sourceID: "git", raw: "https://github.com/o/r.git", want: "https://github.com/o/r.git"},
		{name: "https url with ref", sourceID: "git", raw: "https://github.com/o/r.git#main", want: "https://github.com/o/r.git#main"},
		{name: "ssh git url", sourceID: "git", raw: "git@github.com:o/r.git", want: "git@github.com:o/r.git"},
		{name: "ssh git url with ref", sourceID: "git", raw: "git@github.com:o/r.git#main", want: "git@github.com:o/r.git#main"},
		{name: "file url", sourceID: "git", raw: "file:///tmp/repo.git", want: "file:///tmp/repo.git"},
		{name: "file url with ref", sourceID: "git", raw: "file:///tmp/repo.git#main", want: "file:///tmp/repo.git#main"},
		{name: "skills.sh", sourceID: "git", raw: "skills.sh/o/r", want: "skills.sh/o/r"},
		{name: "skills.sh with ref", sourceID: "git", raw: "skills.sh/o/r#main", want: "skills.sh/o/r#main"},
		{name: "github prefix", sourceID: "git", raw: "github:o/r", want: "github:o/r"},
		{name: "tilde bare", sourceID: "git", raw: "~/repo.git", want: abs(home, "repo.git")},
		{name: "tilde with ref", sourceID: "git", raw: "~/home-repo.git#main", want: abs(home, "home-repo.git") + "#main"},
		{name: "tilde backslash", sourceID: "git", raw: `~\repo.git`, want: abs(home, "repo.git")},
		{name: "trimmed input", sourceID: "git", raw: "  ./repo.git#main  ", want: abs(work, "repo.git") + "#main"},
		{name: "auto local with ref", sourceID: "", raw: "./repo.git#main", want: abs(work, "repo.git") + "#main"},
		{name: "auto tilde with ref", sourceID: "", raw: "~/home-repo.git#main", want: abs(home, "home-repo.git") + "#main"},
		{name: "auto shorthand with ref", sourceID: "", raw: "owner/repo#main", want: "owner/repo#main"},
		{name: "auto url with ref", sourceID: "", raw: "https://github.com/o/r.git#main", want: "https://github.com/o/r.git#main"},
		{name: "local source unchanged behavior", sourceID: "local", raw: "./repo.git", want: abs(work, "repo.git")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeAddInput(tc.sourceID, tc.raw); got != tc.want {
				t.Fatalf("normalizeAddInput(%q, %q) = %q, want %q", tc.sourceID, tc.raw, got, tc.want)
			}
		})
	}

	if runtime.GOOS == "windows" {
		want := abs(work, "repo.git") + "#main"
		if got := normalizeAddInput("git", `.\repo.git#main`); got != want {
			t.Fatalf("windows .\\ normalize = %q, want %q", got, want)
		}
	}
}
