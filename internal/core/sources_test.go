package core

import (
	"encoding/json"
	"testing"

	"github.com/what1f/kitter/internal/domain"
)

func TestPluginRefetchInputGitStructuredPayload(t *testing.T) {
	origin := domain.SkillOrigin{
		Type:       domain.OriginPlugin,
		SourceID:   "git",
		Locator:    "https://gitlab.corp.com/team/sub/repo.git",
		Repository: "https://gitlab.corp.com/team/sub/repo.git",
		WebURL:     "https://gitlab.corp.com/team/sub/repo",
		Meta:       map[string]string{"repo_url": "https://gitlab.corp.com/team/sub/repo.git", "ref": "feature/v2", "ref_type": "branch", "subpath": "packages/skills/gamma"},
	}
	input := pluginRefetchInput(origin)
	var payload struct {
		Marker  bool   `json:"__kitter_git_refetch"`
		RepoURL string `json:"repoUrl"`
		Ref     string `json:"ref"`
		RefType string `json:"refType"`
		Subpath string `json:"subpath"`
	}
	if err := json.Unmarshal([]byte(input), &payload); err != nil {
		t.Fatalf("pluginRefetchInput returned non-JSON %q: %v", input, err)
	}
	if !payload.Marker || payload.RepoURL != origin.Meta["repo_url"] || payload.Ref != "feature/v2" || payload.RefType != "branch" || payload.Subpath != "packages/skills/gamma" {
		t.Fatalf("unexpected refetch payload: %+v (raw=%s)", payload, input)
	}
}

func TestPluginRefetchInputGitFallsBackToLocator(t *testing.T) {
	// Meta without repo_url must fall back to origin.Locator.
	originNoMetaRepo := domain.SkillOrigin{
		Type:     domain.OriginPlugin,
		SourceID: "git",
		Locator:  "https://gitlab.corp.com/team/sub/repo.git",
	}
	if got := pluginRefetchInput(originNoMetaRepo); got != originNoMetaRepo.Locator {
		t.Fatalf("pluginRefetchInput without meta repo_url = %q, want %q", got, originNoMetaRepo.Locator)
	}

	// Trailing space in persisted subpath must be preserved (only trim slashes).
	originSpaceSubpath := domain.SkillOrigin{
		Type:     domain.OriginPlugin,
		SourceID: "git",
		Locator:  "https://gitlab.corp.com/team/sub/repo.git",
		Meta:     map[string]string{"subpath": "/skills/alpha /"},
	}
	raw := pluginRefetchInput(originSpaceSubpath)
	var payload struct {
		RepoURL string `json:"repoUrl"`
		Subpath string `json:"subpath"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("unmarshal space subpath payload: %v", err)
	}
	if payload.RepoURL != originSpaceSubpath.Locator || payload.Subpath != "skills/alpha " {
		t.Fatalf("unexpected payload: %+v", payload)
	}

	wellKnown := domain.SkillOrigin{
		Type:     domain.OriginPlugin,
		SourceID: "git",
		Locator:  "https://example.com/.well-known/agent-skills/demo",
		Meta:     map[string]string{"well_known_url": "https://example.com/.well-known/agent-skills/demo/SKILL.md"},
	}
	if got := pluginRefetchInput(wellKnown); got != wellKnown.Locator {
		t.Fatalf("pluginRefetchInput for well-known = %q, want %q", got, wellKnown.Locator)
	}
}

func TestMatchRefetchedCandidateDoesNotOverwriteUnrelatedSubpath(t *testing.T) {
	rec := domain.SkillRecord{
		Name: "alpha",
		Origin: domain.SkillOrigin{
			Type:     domain.OriginPlugin,
			SourceID: "git",
			Meta:     map[string]string{"subpath": "skills/alpha"},
		},
	}
	unrelated := []domain.SourceCandidate{
		{Name: "demo", Subpath: "skills/alpha/examples/demo"},
	}
	if got, ok := matchRefetchedCandidate(unrelated, rec); ok {
		t.Fatalf("expected no match when original subpath skill was replaced by nested unrelated skill, got %+v", got)
	}
	// Renaming the skill at the exact same subpath still matches.
	renamedSameSubpath := []domain.SourceCandidate{
		{Name: "alpha-renamed", Subpath: "skills/alpha"},
	}
	if got, ok := matchRefetchedCandidate(renamedSameSubpath, rec); !ok || got.Name != "alpha-renamed" {
		t.Fatalf("expected exact subpath match to succeed, got %+v ok=%v", got, ok)
	}
}

func TestPluginRefetchInputPrefersMetaRepoURL(t *testing.T) {
	origin := domain.SkillOrigin{
		Type:     domain.OriginPlugin,
		SourceID: "git",
		Locator:  "https://gitlab.corp.com/team/sub/repo.git",
		Meta:     map[string]string{"repo_url": "https://gitlab.corp.com/team/sub/other.git", "ref": "main"},
	}
	input := pluginRefetchInput(origin)
	var payload struct {
		RepoURL string `json:"repoUrl"`
	}
	if err := json.Unmarshal([]byte(input), &payload); err != nil {
		t.Fatalf("unmarshal refetch input: %v", err)
	}
	if payload.RepoURL != "https://gitlab.corp.com/team/sub/other.git" {
		t.Fatalf("repoUrl = %q, want meta repo_url", payload.RepoURL)
	}
}
