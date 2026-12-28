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
	// Even a same-named skill in a nested subdirectory must NOT replace the deleted original subpath.
	nestedSameName := []domain.SourceCandidate{
		{Name: "alpha", Subpath: "skills/alpha/nested"},
	}
	if got, ok := matchRefetchedCandidate(nestedSameName, rec); ok {
		t.Fatalf("expected no match for same-named skill in nested subdir, got %+v", got)
	}
	// Renaming the skill at the exact same subpath still matches.
	renamedSameSubpath := []domain.SourceCandidate{
		{Name: "alpha-renamed", Subpath: "skills/alpha"},
	}
	if got, ok := matchRefetchedCandidate(renamedSameSubpath, rec); !ok || got.Name != "alpha-renamed" {
		t.Fatalf("expected exact subpath match to succeed, got %+v ok=%v", got, ok)
	}

	// Root-level Git skill (empty subpath) must NOT match a subdirectory skill even if it is the sole candidate.
	rootRec := domain.SkillRecord{
		Name: "root-skill",
		Origin: domain.SkillOrigin{
			Type:     domain.OriginPlugin,
			SourceID: "git",
			Meta:     map[string]string{"repo_url": "https://gitlab.corp.com/team/repo.git"},
		},
	}
	subdirOnly := []domain.SourceCandidate{
		{Name: "demo", Subpath: "examples/demo"},
	}
	if got, ok := matchRefetchedCandidate(subdirOnly, rootRec); ok {
		t.Fatalf("expected root git skill not to match examples/demo, got %+v", got)
	}
	rootMatch := []domain.SourceCandidate{
		{Name: "root-renamed", Subpath: ""},
	}
	if got, ok := matchRefetchedCandidate(rootMatch, rootRec); !ok || got.Name != "root-renamed" {
		t.Fatalf("expected root git skill to match empty subpath, got %+v ok=%v", got, ok)
	}

	// Well-known records share SourceID "git" and must still match normally.
	wellKnownRec := domain.SkillRecord{
		Name: "demo",
		Origin: domain.SkillOrigin{
			Type:     domain.OriginPlugin,
			SourceID: "git",
			Meta:     map[string]string{"well_known_url": "https://example.com/.well-known/agent-skills/demo/SKILL.md"},
		},
	}
	if got, ok := matchRefetchedCandidate([]domain.SourceCandidate{{Name: "demo", Subpath: "demo"}}, wellKnownRec); !ok || got.Name != "demo" {
		t.Fatalf("expected well-known candidate to match, got %+v ok=%v", got, ok)
	}
}

func TestPluginRefetchInputCarriesSha256ObjectFormat(t *testing.T) {
	sha256Commit := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	origin := domain.SkillOrigin{
		Type:     domain.OriginPlugin,
		SourceID: "git",
		Locator:  "https://gitlab.corp.com/team/repo.git",
		Meta: map[string]string{
			"repo_url": "https://gitlab.corp.com/team/repo.git",
			"ref":      "main",
			"ref_type": "branch",
			"commit":   sha256Commit,
		},
	}
	input := pluginRefetchInput(origin)
	var payload struct {
		ObjectFormat string `json:"objectFormat"`
	}
	if err := json.Unmarshal([]byte(input), &payload); err != nil {
		t.Fatalf("unmarshal sha256 refetch input: %v", err)
	}
	if payload.ObjectFormat != "sha256" {
		t.Fatalf("objectFormat = %q, want sha256", payload.ObjectFormat)
	}

	sha1Origin := origin
	sha1Origin.Meta = map[string]string{
		"repo_url": "https://gitlab.corp.com/team/repo.git",
		"ref":      "main",
		"ref_type": "branch",
		"commit":   "0123456789abcdef0123456789abcdef01234567",
	}
	sha1Input := pluginRefetchInput(sha1Origin)
	var sha1Payload struct {
		ObjectFormat string `json:"objectFormat"`
	}
	if err := json.Unmarshal([]byte(sha1Input), &sha1Payload); err != nil {
		t.Fatalf("unmarshal sha1 refetch input: %v", err)
	}
	if sha1Payload.ObjectFormat != "sha1" {
		t.Fatalf("sha1 objectFormat = %q, want sha1", sha1Payload.ObjectFormat)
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
