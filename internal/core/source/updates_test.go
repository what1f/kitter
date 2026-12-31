package source

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/domain"
)

func writeLocateSkill(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := "---\nname: " + name + "\ndescription: Locate test skill\n---\n\nBody.\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newLocateTestLibrary(t *testing.T) *library.Library {
	t.Helper()
	lib, err := library.Open(t.TempDir())
	if err != nil {
		t.Fatalf("library.Open: %v", err)
	}
	return lib
}

func skillRecord(name string, typ domain.SkillOriginType, subdir *string) domain.SkillRecord {
	return domain.SkillRecord{
		Name: name,
		Origin: domain.SkillOrigin{
			Type:       typ,
			Repository: "https://example.invalid/repo",
			Subdir:     subdir,
		},
	}
}

func TestLocateSkillInCheckoutSubdirStrict(t *testing.T) {
	checkout := t.TempDir()
	writeLocateSkill(t, filepath.Join(checkout, "skills", "alpha"), "alpha")

	got, err := locateSkillInCheckout(
		nil,
		checkout,
		domain.RemoteSkill{Subdir: "skills/alpha"},
		skillRecord("alpha", domain.OriginGit, nil),
		nil,
	)
	if err != nil {
		t.Fatalf("expected subdir skill, got error: %v", err)
	}
	if want := filepath.Join(checkout, "skills", "alpha"); got != want {
		t.Fatalf("locate = %q, want %q", got, want)
	}
}

func TestLocateSkillInCheckoutSubdirMissingDoesNotFallback(t *testing.T) {
	checkout := t.TempDir()
	// A single unrelated skill exists elsewhere in the repo.
	writeLocateSkill(t, filepath.Join(checkout, "skills", "other"), "other")

	_, err := locateSkillInCheckout(
		nil,
		checkout,
		domain.RemoteSkill{Subdir: "skills/alpha"},
		skillRecord("alpha", domain.OriginGit, nil),
		nil,
	)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing subdir, got %v", err)
	}
}

func TestLocateSkillInCheckoutSubdirSkillMDMustBeRegularFile(t *testing.T) {
	checkout := t.TempDir()
	dir := filepath.Join(checkout, "skills", "alpha")
	if err := os.MkdirAll(filepath.Join(dir, "SKILL.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md", "inner.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := locateSkillInCheckout(
		nil,
		checkout,
		domain.RemoteSkill{Subdir: "skills/alpha"},
		skillRecord("alpha", domain.OriginGit, nil),
		nil,
	)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound when SKILL.md is a directory, got %v", err)
	}
}

func TestLocateSkillInCheckoutRootStrictWithPersistedSource(t *testing.T) {
	checkout := t.TempDir()
	writeLocateSkill(t, checkout, "root-skill")

	got, err := locateSkillInCheckout(
		nil,
		checkout,
		domain.RemoteSkill{},
		skillRecord("root-skill", domain.OriginGit, nil),
		nil,
	)
	if err != nil || got != checkout {
		t.Fatalf("expected root skill at checkout, got path=%q err=%v", got, err)
	}
}

func TestLocateSkillInCheckoutRootDeletedDoesNotPickSubdirSkill(t *testing.T) {
	checkout := t.TempDir()
	writeLocateSkill(t, filepath.Join(checkout, "skills", "root-skill"), "root-skill")

	rec := skillRecord("root-skill", domain.OriginGit, nil)
	lib := newLocateTestLibrary(t)
	if err := lib.SetRemoteSkillSource(rec.IdentityKey(), domain.RemoteSkill{
		Repo: "https://example.invalid/repo",
	}); err != nil {
		t.Fatalf("SetRemoteSkillSource: %v", err)
	}

	_, err := locateSkillInCheckout(
		lib,
		checkout,
		domain.RemoteSkill{Repo: "https://example.invalid/repo"},
		rec,
		nil,
	)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound when root skill deleted, got %v", err)
	}
}

func TestLocateSkillInCheckoutOriginSubdirPointerIsStrictRoot(t *testing.T) {
	checkout := t.TempDir()
	writeLocateSkill(t, filepath.Join(checkout, "skills", "alpha"), "alpha")

	empty := ""
	_, err := locateSkillInCheckout(
		nil,
		checkout,
		domain.RemoteSkill{},
		skillRecord("alpha", domain.OriginGit, &empty),
		nil,
	)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for strict root when Origin.Subdir is set, got %v", err)
	}
}

func TestLocateSkillInCheckoutLegacyNpxFallbackMatchesName(t *testing.T) {
	checkout := t.TempDir()
	writeLocateSkill(t, filepath.Join(checkout, "skills", "some-dir"), "Legacy-NPX")
	writeLocateSkill(t, filepath.Join(checkout, "skills", "other-dir"), "other")

	rec := skillRecord("legacy-npx", domain.OriginNpx, nil)
	got, err := locateSkillInCheckout(
		newLocateTestLibrary(t),
		checkout,
		domain.RemoteSkill{Repo: "acme/toolkit"},
		rec,
		nil,
	)
	if err != nil {
		t.Fatalf("expected legacy npx fallback match, got error: %v", err)
	}
	if want := filepath.Join(checkout, "skills", "some-dir"); got != want {
		t.Fatalf("locate = %q, want %q", got, want)
	}
}

func TestLocateSkillInCheckoutLegacyNpxFallbackNeverReturnsUnrelated(t *testing.T) {
	checkout := t.TempDir()
	writeLocateSkill(t, filepath.Join(checkout, "skills", "other-dir"), "other")

	rec := skillRecord("missing-skill", domain.OriginNpx, nil)
	_, err := locateSkillInCheckout(
		newLocateTestLibrary(t),
		checkout,
		domain.RemoteSkill{Repo: "acme/toolkit"},
		rec,
		nil,
	)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unrelated legacy npx skill, got %v", err)
	}
}

func TestLocateSkillInCheckoutLegacyGitDoesNotFallback(t *testing.T) {
	checkout := t.TempDir()
	writeLocateSkill(t, filepath.Join(checkout, "skills", "alpha"), "alpha")

	_, err := locateSkillInCheckout(
		newLocateTestLibrary(t),
		checkout,
		domain.RemoteSkill{Repo: "https://example.invalid/repo"},
		skillRecord("alpha", domain.OriginGit, nil),
		nil,
	)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for legacy root git skill without root SKILL.md, got %v", err)
	}
}
