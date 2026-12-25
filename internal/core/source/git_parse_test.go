package source

import (
	"errors"
	"testing"

	"github.com/what1f/kitter/internal/domain"
)

func TestParseRemoteURLCustomGitLabAndBlobURLs(t *testing.T) {
	cases := []struct {
		name       string
		input      string
		wantRepo   string
		wantRef    string
		wantSubdir string
		wantErr    bool
	}{
		{
			name:       "self-hosted gitlab multi-level subgroup tree",
			input:      "https://gitlab.corp.com/team/subteam/repo/-/tree/main/packages/skills",
			wantRepo:   "https://gitlab.corp.com/team/subteam/repo",
			wantRef:    "main",
			wantSubdir: "packages/skills",
		},
		{
			name:       "self-hosted gitlab tree strips ref_type query",
			input:      "https://gitlab.corp.com/team/subteam/repo/-/tree/main/packages/skills?ref_type=heads",
			wantRepo:   "https://gitlab.corp.com/team/subteam/repo",
			wantRef:    "main",
			wantSubdir: "packages/skills",
		},
		{
			name:       "self-hosted gitlab blob strips file name",
			input:      "https://gitlab.corp.com/team/subteam/repo/-/blob/main/packages/skills/demo/SKILL.md?ref_type=heads",
			wantRepo:   "https://gitlab.corp.com/team/subteam/repo",
			wantRef:    "main",
			wantSubdir: "packages/skills/demo",
		},
		{
			name:       "self-hosted gitlab blob reference file strips file name",
			input:      "https://gitlab.corp.com/team/subteam/repo/-/blob/main/packages/skills/demo/references/guide.md",
			wantRepo:   "https://gitlab.corp.com/team/subteam/repo",
			wantRef:    "main",
			wantSubdir: "packages/skills/demo/references",
		},
		{
			name:       "self-hosted gitlab blob at root file",
			input:      "https://gitlab.corp.com/team/repo/-/blob/main/SKILL.md",
			wantRepo:   "https://gitlab.corp.com/team/repo",
			wantRef:    "main",
			wantSubdir: "",
		},
		{
			name:       "self-hosted gitlab encoded branch slash",
			input:      "https://gitlab.corp.com/team/subteam/repo/-/tree/feature%2Fv2/packages/skills",
			wantRepo:   "https://gitlab.corp.com/team/subteam/repo",
			wantRef:    "feature/v2",
			wantSubdir: "packages/skills",
		},
		{
			name:       "self-hosted gitlab encoded subpath",
			input:      "https://gitlab.corp.com/team/subteam/repo/-/tree/main/packages/my%20skills/demo",
			wantRepo:   "https://gitlab.corp.com/team/subteam/repo",
			wantRef:    "main",
			wantSubdir: "packages/my skills/demo",
		},
		{
			name:       "self-hosted gitlab tree with .git project suffix",
			input:      "https://gitlab.corp.com/team/subteam/repo.git/-/tree/main/skills",
			wantRepo:   "https://gitlab.corp.com/team/subteam/repo",
			wantRef:    "main",
			wantSubdir: "skills",
		},
		{
			name:     "unsafe decoded subpath rejected",
			input:    "https://gitlab.corp.com/team/subteam/repo/-/tree/main/%2e%2e/secret",
			wantErr:  true,
			wantRepo: "",
		},
		{
			name:       "github blob support",
			input:      "https://github.com/acme/tools/blob/main/skills/lint/SKILL.md",
			wantRepo:   "https://github.com/acme/tools",
			wantRef:    "main",
			wantSubdir: "skills/lint",
		},
		{
			name:       "github tree behavior preserved",
			input:      "https://github.com/acme/tools/tree/v2/packages/skills",
			wantRepo:   "https://github.com/acme/tools",
			wantRef:    "v2",
			wantSubdir: "packages/skills",
		},
		{
			name:       "bitbucket tree behavior preserved",
			input:      "https://bitbucket.org/acme/tools/src/main/skills/demo",
			wantRepo:   "https://bitbucket.org/acme/tools",
			wantRef:    "main",
			wantSubdir: "skills/demo",
		},
		{
			name:       "gitlab.com still supported",
			input:      "https://gitlab.com/team/sub/repo/-/tree/main/skills",
			wantRepo:   "https://gitlab.com/team/sub/repo",
			wantRef:    "main",
			wantSubdir: "skills",
		},
		{
			name:     "plain git@ url unchanged",
			input:    "git@gitlab.corp.com:team/subteam/repo.git",
			wantRepo: "git@gitlab.corp.com:team/subteam/repo.git",
		},
		{
			name:     "plain http query stripped",
			input:    "https://gitlab.corp.com/team/subteam/repo.git?ref_type=heads",
			wantRepo: "https://gitlab.corp.com/team/subteam/repo.git",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src, err := parseRemoteURL(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", src)
				}
				if !errors.Is(err, domain.ErrInvalidArgument) {
					t.Fatalf("expected ErrInvalidArgument, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseRemoteURL(%q): %v", tc.input, err)
			}
			if src.Repo != tc.wantRepo {
				t.Errorf("Repo = %q, want %q", src.Repo, tc.wantRepo)
			}
			if src.Ref != tc.wantRef {
				t.Errorf("Ref = %q, want %q", src.Ref, tc.wantRef)
			}
			if src.Subdir != tc.wantSubdir {
				t.Errorf("Subdir = %q, want %q", src.Subdir, tc.wantSubdir)
			}
		})
	}
}

func TestParseGitTargetPreservesFragmentRefAndSkill(t *testing.T) {
	target, err := ParseGitTarget("https://gitlab.corp.com/team/subteam/repo.git#release-1@lint")
	if err != nil {
		t.Fatalf("ParseGitTarget: %v", err)
	}
	if target.Source.Repo != "https://gitlab.corp.com/team/subteam/repo.git" {
		t.Fatalf("Repo = %q", target.Source.Repo)
	}
	if target.Source.Ref != "release-1" {
		t.Fatalf("Ref = %q, want release-1", target.Source.Ref)
	}
	if target.Skill != "lint" {
		t.Fatalf("Skill = %q, want lint", target.Skill)
	}

	// Web tree/blob anchor fragments like #L10 must not override the URL's ref.
	blobTarget, err := ParseGitTarget("https://gitlab.corp.com/team/subteam/repo/-/blob/main/skills/demo/SKILL.md#L10")
	if err != nil {
		t.Fatalf("ParseGitTarget blob anchor: %v", err)
	}
	if blobTarget.Source.Ref != "main" {
		t.Fatalf("blob anchor Ref = %q, want main", blobTarget.Source.Ref)
	}
	if blobTarget.Source.Subdir != "skills/demo" {
		t.Fatalf("blob anchor Subdir = %q, want skills/demo", blobTarget.Source.Subdir)
	}
}
