package source

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// UpdateProgress reports incremental progress during batch skill updates.
type UpdateProgress struct {
	Completed int
	Total     int
	Current   string
}

// UpdateFailure records a single skill update failure in a batch update.
type UpdateFailure struct {
	Name  string
	Error string
}

// BatchUpdateReport summarizes a batch update run.
type BatchUpdateReport struct {
	Updated  int
	Failures []UpdateFailure
}

// UpdateSkill updates a single skill selected by display name or id:<storage_name>.
func UpdateSkill(ctx context.Context, lib *library.Library, selector string) error {
	rec, err := lib.Record(selector)
	if err != nil {
		return err
	}
	return UpdateSkillByStorage(ctx, lib, rec.EffectiveStorageName())
}

// UpdateSkillByStorage fetches the latest source for storageName and atomically replaces it.
func UpdateSkillByStorage(ctx context.Context, lib *library.Library, storageName string) error {
	rec, err := lib.RecordByStorage(storageName)
	if err != nil {
		return err
	}
	if lib.IsLinkedSource(storageName) {
		return fmt.Errorf("%s: %w", i18n.T("errors.linked_update_required"), domain.ErrInvalidArgument)
	}
	if rec.Origin.IsBuiltin() {
		return fmt.Errorf("%s: %w", i18n.T("errors.builtin_update_managed"), domain.ErrInvalidArgument)
	}

	tempDir, err := os.MkdirTemp("", "kitter-update-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)

	var sourceDir string
	var updatedOrigin *domain.SkillOrigin
	var updatedRemote *domain.RemoteSkill

	switch rec.Origin.Type {
	case domain.OriginLocal:
		if _, err := os.Stat(rec.Origin.Path); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if _, err := os.Stat(filepath.Join(rec.Origin.Path, "SKILL.md")); err != nil {
			return fmt.Errorf("%s: %w", i18n.T("errors.skill_marker_missing"), domain.ErrNotFound)
		}
		snap := filepath.Join(tempDir, "local")
		if err := platform.CopyDirRecursive(rec.Origin.Path, snap); err != nil {
			return err
		}
		hash, err := platform.HashDirSHA256(snap)
		if err != nil {
			return err
		}
		orig := rec.Origin
		orig.SourceHash = hash
		updatedOrigin = &orig
		sourceDir = snap

	case domain.OriginGit, domain.OriginNpx:
		rem, err := resolveRemoteForRecord(lib, rec)
		if err != nil {
			return err
		}
		checkout := filepath.Join(tempDir, "repo")
		commit, err := CheckoutGit(ctx, rem, checkout)
		if err != nil {
			return err
		}
		located, err := locateSkillInCheckout(lib, checkout, rem, rec, lib.AgentRegistry())
		if err != nil {
			return err
		}
		hash, _ := hashDirExcludingGit(located)
		rem.Commit = commit
		rem.Hash = hash
		updatedRemote = &rem
		sourceDir = located

	case domain.OriginClaudeMarketplace:
		if _, ok := platform.FindTool("claude"); ok {
			if _, err := platform.RunCommand(ctx, "", claudeCommandTimeout, "claude", "plugin", "update", rec.Origin.Plugin); err != nil {
				return err
			}
		}
		dirs, err := findClaudePluginSkillDirs(rec.Origin.Plugin)
		if err != nil {
			return err
		}
		for _, dir := range dirs {
			name, _, _ := library.ReadFrontmatter(filepath.Join(dir, "SKILL.md"))
			if name == "" {
				name = filepath.Base(dir)
			}
			if strings.EqualFold(name, rec.Origin.Skill) || strings.EqualFold(name, rec.Name) {
				sourceDir = dir
				break
			}
		}
		if sourceDir == "" {
			return fmt.Errorf("%s: %w", i18n.T("errors.skill_not_found", "name", rec.Name), domain.ErrNotFound)
		}

	default:
		return fmt.Errorf("%s: %w", i18n.T("errors.update_source_missing"), domain.ErrInvalidArgument)
	}

	latest, err := library.OpenWithAgents(lib.DataDir(), lib.AgentRegistry())
	if err != nil {
		return err
	}
	latestRec, err := latest.RecordByStorage(storageName)
	if err != nil {
		return err
	}
	if latestRec.IdentityKey() != rec.IdentityKey() || latestRec.LastOperatedAt != rec.LastOperatedAt {
		return fmt.Errorf("%s: %w", i18n.T("errors.skill_changed_notice"), domain.ErrInvalidArgument)
	}
	if updatedOrigin != nil {
		latestRec.Origin = *updatedOrigin
	}
	latestRec.UpdateAvailable = false

	if err := latest.ReplaceByStorage(ctx, sourceDir, storageName, latestRec); err != nil {
		return err
	}
	if updatedRemote != nil {
		if err := latest.SetRemoteSkillSource(latestRec.IdentityKey(), *updatedRemote); err != nil {
			return err
		}
	}
	*lib = *latest
	return nil
}

// UpdateAll updates all specified storageNames (or all updatable skills with
// UpdateAvailable == true when storageNames is empty).
func UpdateAll(
	ctx context.Context,
	lib *library.Library,
	storageNames []string,
	onProgress func(UpdateProgress),
) (BatchUpdateReport, error) {
	var targets []domain.SkillRecord
	seen := make(map[string]bool)

	if len(storageNames) == 0 {
		summaries, err := lib.ListSummaries(ctx)
		if err != nil {
			return BatchUpdateReport{}, err
		}
		for _, s := range summaries {
			if s.Record.UpdateAvailable && CanUpdate(lib, s.Record) {
				targets = append(targets, s.Record)
			}
		}
	} else {
		for _, st := range storageNames {
			if seen[st] {
				continue
			}
			seen[st] = true
			rec, err := lib.RecordByStorage(st)
			if err != nil || !CanUpdate(lib, rec) {
				continue
			}
			targets = append(targets, rec)
		}
	}

	progress := UpdateProgress{Total: len(targets)}
	var report BatchUpdateReport
	emit := func() {
		if onProgress != nil {
			onProgress(progress)
		}
	}
	emit()

	for _, rec := range targets {
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		storage := rec.EffectiveStorageName()
		progress.Current = storage
		emit()
		if err := UpdateSkillByStorage(ctx, lib, storage); err != nil {
			report.Failures = append(report.Failures, UpdateFailure{Name: rec.Name, Error: err.Error()})
		} else {
			report.Updated++
		}
		progress.Completed++
		progress.Current = ""
		emit()
	}
	return report, nil
}

func resolveRemoteForRecord(lib *library.Library, rec domain.SkillRecord) (domain.RemoteSkill, error) {
	if rem, ok := lib.RemoteSkillSource(rec); ok && rem.Repo != "" {
		return rem, nil
	}
	switch rec.Origin.Type {
	case domain.OriginGit:
		target, err := ParseGitTarget(rec.Origin.Repository)
		if err != nil {
			return domain.RemoteSkill{}, err
		}
		if rec.Origin.Subdir != nil && *rec.Origin.Subdir != "" {
			target.Source.Subdir = *rec.Origin.Subdir
		}
		return target.Source, nil
	case domain.OriginNpx:
		target, err := ParseGitTarget(rec.Origin.Repository)
		if err != nil {
			return domain.RemoteSkill{}, err
		}
		return target.Source, nil
	default:
		return domain.RemoteSkill{}, fmt.Errorf("%s: %w", i18n.T("errors.update_source_missing"), domain.ErrInvalidArgument)
	}
}

func locateSkillInCheckout(
	lib *library.Library,
	checkout string,
	rem domain.RemoteSkill,
	rec domain.SkillRecord,
	reg *agent.Registry,
) (string, error) {
	skillName := rec.Name
	subdir := strings.Trim(strings.TrimSpace(rem.Subdir), "/")
	if subdir != "" {
		if !isSafeRelativePath(subdir) {
			return "", fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
		}
		cand := filepath.Join(checkout, filepath.FromSlash(subdir))
		if fi, err := os.Stat(filepath.Join(cand, "SKILL.md")); err == nil && fi.Mode().IsRegular() {
			return cand, nil
		}
		return "", fmt.Errorf("%s: %w", i18n.T("errors.skill_not_found", "name", skillName), domain.ErrNotFound)
	}

	if fi, err := os.Stat(filepath.Join(checkout, "SKILL.md")); err == nil && fi.Mode().IsRegular() {
		return checkout, nil
	}

	hasExactSource := rec.Origin.Subdir != nil
	if !hasExactSource && lib != nil {
		if _, ok := lib.RemoteSkillSource(rec); ok {
			hasExactSource = true
		}
	}
	if hasExactSource || rec.Origin.Type != domain.OriginNpx {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.skill_not_found", "name", skillName), domain.ErrNotFound)
	}

	// Only very old Npx records without persisted remote metadata may look for a
	// subdirectory skill, and only by exact/case-insensitive name match.
	discovered, err := DiscoverGitSkills(checkout, domain.RemoteSkill{Repo: rem.Repo, Ref: rem.Ref}, skillName, reg)
	if err != nil {
		return "", err
	}
	for _, d := range discovered {
		if strings.EqualFold(d.Skill.Name, skillName) {
			return d.Skill.Path, nil
		}
	}
	return "", fmt.Errorf("%s: %w", i18n.T("errors.skill_not_found", "name", skillName), domain.ErrNotFound)
}
