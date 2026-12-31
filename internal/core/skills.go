package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

// ImportSourceRequest specifies a skill import from local, git, github, npx, claude, or auto-detected source.
type ImportSourceRequest struct {
	Kind           string // "auto", "local", "git", "github", "npx", "claude"
	Target         string
	SelectedSkills []string // empty imports all discovered skills
	GroupName      string
	CopyMode       bool
}

// ListSkills returns all library skills, optionally filtered by a tag selector (including child tags).
func (s *Service) ListSkills(ctx context.Context, tagSelector string) ([]domain.SkillSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	skills, err := s.lib.ListSummaries(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(tagSelector) == "" {
		return skills, nil
	}

	tagID, err := ResolveTagSelector(s.tags.Skills, tagSelector)
	if err != nil {
		return nil, err
	}
	filtered := make([]domain.SkillSummary, 0, len(skills))
	for _, sk := range skills {
		if s.tags.Skills.MatchesFilter(sk.Record.EffectiveStorageName(), tagID) {
			filtered = append(filtered, sk)
		}
	}
	return filtered, nil
}

// ResolveSkill looks up one skill by display name or explicit "id:<storage_name>" selector.
func (s *Service) ResolveSkill(ctx context.Context, selector string) (domain.SkillSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lib.Resolve(ctx, selector)
}

// ResolveSkills resolves multiple selectors, deduplicating by storage name while preserving order.
func (s *Service) ResolveSkills(ctx context.Context, selectors []string) ([]domain.SkillSummary, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	seen := make(map[string]bool, len(selectors))
	out := make([]domain.SkillSummary, 0, len(selectors))
	for _, sel := range selectors {
		sk, err := s.lib.Resolve(ctx, sel)
		if err != nil {
			return nil, err
		}
		key := sk.Record.EffectiveStorageName()
		if !seen[key] {
			seen[key] = true
			out = append(out, sk)
		}
	}
	return out, nil
}

// SkillFiles lists relative file paths inside a skill.
func (s *Service) SkillFiles(ctx context.Context, selector string) ([]string, error) {
	sk, err := s.ResolveSkill(ctx, selector)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	lib := s.lib
	s.mu.RUnlock()
	return lib.FilesByStorage(sk.Record.EffectiveStorageName())
}

// ReadSkillFile reads a single UTF-8 file from a skill by selector.
func (s *Service) ReadSkillFile(ctx context.Context, selector, relPath string) (string, error) {
	sk, err := s.ResolveSkill(ctx, selector)
	if err != nil {
		return "", err
	}
	s.mu.RLock()
	lib := s.lib
	s.mu.RUnlock()
	return lib.ReadFileByStorage(sk.Record.EffectiveStorageName(), relPath)
}

// SkillRecordPathByStorage returns the persisted SkillRecord and on-disk library path
// for storageName without scanning recent projects.
func (s *Service) SkillRecordPathByStorage(storageName string) (domain.SkillRecord, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, err := s.lib.RecordByStorage(storageName)
	if err != nil {
		return domain.SkillRecord{}, "", err
	}
	dir, err := s.lib.SkillPathByStorage(storageName)
	if err != nil {
		return domain.SkillRecord{}, "", err
	}
	return rec, dir, nil
}

// SkillFilesByStorage lists relative file paths inside a stored skill directory.
func (s *Service) SkillFilesByStorage(storageName string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lib.FilesByStorage(storageName)
}

// ReadSkillFileByStorage reads a single UTF-8 file from a skill by storage name.
func (s *Service) ReadSkillFileByStorage(storageName, relPath string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lib.ReadFileByStorage(storageName, relPath)
}

// IsLinkedSkillSource reports whether storageName in the library is a directory link.
func (s *Service) IsLinkedSkillSource(storageName string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lib.IsLinkedSource(storageName)
}

func (s *Service) scanLegacySource(ctx context.Context, kind, target string) (*source.SkillScan, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	reg := s.agents
	s.mu.RUnlock()

	resolvedKind := strings.ToLower(strings.TrimSpace(kind))
	trimmedTarget := strings.TrimSpace(target)
	if resolvedKind == "" || resolvedKind == "auto" {
		lower := strings.ToLower(trimmedTarget)
		switch {
		case strings.HasPrefix(lower, "claude "):
			resolvedKind = "claude"
		case strings.HasPrefix(lower, "npx "):
			resolvedKind = "npx"
		default:
			if _, err := os.Stat(trimmedTarget); err == nil {
				resolvedKind = "local"
			} else {
				resolvedKind = "git"
			}
		}
	}

	switch resolvedKind {
	case "local":
		return source.ScanLocal(trimmedTarget)
	case "git", "github":
		return source.ScanGit(ctx, trimmedTarget, reg)
	case "npx":
		return source.ScanNpx(ctx, trimmedTarget, reg)
	case "claude":
		return source.ScanClaude(ctx, trimmedTarget)
	default:
		return nil, fmt.Errorf("unknown source kind %q: %w", kind, domain.ErrInvalidArgument)
	}
}

// ImportSource scans and imports skills from local, git, github, npx, claude, or auto source.
// When req.SelectedSkills is empty, all discovered skills are imported.
func (s *Service) ImportSource(ctx context.Context, req ImportSourceRequest) (source.ImportSummary, error) {
	scan, err := s.scanLegacySource(ctx, req.Kind, req.Target)
	if err != nil {
		return source.ImportSummary{}, err
	}
	defer scan.Close()

	mode := domain.LocalInstallCopy
	if scan.SkillSource().Type == domain.OriginLocal && !req.CopyMode {
		mode = domain.LocalInstallLink
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	return scan.Import(s.lib, req.SelectedSkills, req.GroupName, mode)
}

// ImportFromScan imports skills from an already-completed legacy SkillScan.
func (s *Service) ImportFromScan(scan *source.SkillScan, selected []string, groupName string, mode domain.LocalInstallMode) (source.ImportSummary, error) {
	if scan == nil {
		return source.ImportSummary{}, fmt.Errorf("scan is required: %w", domain.ErrInvalidArgument)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return scan.Import(s.lib, selected, groupName, mode)
}

// SkillRemoveResult reports batch skill removal outcomes.
// Removed and Failures are mutually exclusive; Warnings holds non-fatal
// post-commit cleanup errors (such as failing to delete a leftover symlink).
type SkillRemoveResult struct {
	Removed  int
	Failures []string
	Warnings []string
}

// RemoveSkills removes skills selected by display name or "id:<storage>" along with
// their managed project/global installations, tag assignments, and preset references.
func (s *Service) RemoveSkills(ctx context.Context, selectors []string) (SkillRemoveResult, error) {
	skills, err := s.ResolveSkills(ctx, selectors)
	if err != nil {
		return SkillRemoveResult{}, err
	}
	storages := make([]string, len(skills))
	for i, sk := range skills {
		storages[i] = sk.Record.EffectiveStorageName()
	}
	return s.RemoveSkillsByStorage(ctx, storages), nil
}

// RemoveSkillsByStorage removes skills by storage name along with all managed project/global links,
// tag assignments, and preset references.
func (s *Service) RemoveSkillsByStorage(ctx context.Context, storageNames []string) SkillRemoveResult {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deployMu.Lock()
	defer s.deployMu.Unlock()

	var result SkillRemoveResult
	extraProjects := append([]string{s.homeDir}, s.presets.Projects()...)

	for _, storage := range storageNames {
		if storage == "" {
			continue
		}
		rec, err := s.lib.RecordByStorage(storage)
		if err != nil {
			result.Failures = append(result.Failures, fmt.Sprintf("%s: %v", storage, err))
			continue
		}
		if rec.Origin.IsBuiltin() {
			result.Failures = append(result.Failures, fmt.Sprintf("%s: %s", rec.Name, i18n.T("errors.builtin_delete_protected")))
			continue
		}

		if err := s.lib.RemoveByStorage(ctx, storage, extraProjects...); err != nil {
			var cleanupErr *library.PostCommitCleanupError
			if !errors.As(err, &cleanupErr) {
				result.Failures = append(result.Failures, fmt.Sprintf("%s: %v", rec.Name, err))
				continue
			}
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s: %v", rec.Name, err))
		}
		s.cfg = s.lib.Config
		s.tags.Skills.RemoveItem(storage)
		_ = s.tags.Save()
		_ = s.presets.ForgetSkill(storage)
		result.Removed++
	}
	return result
}

// RenameSkill changes a skill's display name while preserving its storage folder.
func (s *Service) RenameSkill(selector, newName string) (domain.SkillRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lib.Rename(selector, newName)
}

// RenameSkillByStorage changes a skill's display name by storage name.
func (s *Service) RenameSkillByStorage(storageName, newName string) (domain.SkillRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lib.RenameByStorage(storageName, newName)
}

// DescribeSkill sets or resets a skill's custom display description.
func (s *Service) DescribeSkill(ctx context.Context, selector string, description *string) (domain.SkillSummary, error) {
	sk, err := s.ResolveSkill(ctx, selector)
	if err != nil {
		return domain.SkillSummary{}, err
	}
	storage := sk.Record.EffectiveStorageName()
	if err := s.DescribeSkillByStorage(storage, description); err != nil {
		return domain.SkillSummary{}, err
	}
	return s.ResolveSkill(ctx, "id:"+storage)
}

// DescribeSkillByStorage sets or clears a custom description by storage name.
func (s *Service) DescribeSkillByStorage(storageName string, description *string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	val := ""
	if description != nil {
		val = *description
	}
	return s.lib.SetCustomDescriptionByStorage(storageName, val)
}

// TriggerInfo reports a skill's current trigger mode and manual-only status.
type TriggerInfo struct {
	ID         string             `json:"id"`
	Name       string             `json:"name"`
	Mode       domain.TriggerMode `json:"mode"`
	ManualOnly bool               `json:"manual_only"`
}

// GetTriggerMode inspects a skill's trigger mode.
func (s *Service) GetTriggerMode(ctx context.Context, selector string) (TriggerInfo, error) {
	sk, err := s.ResolveSkill(ctx, selector)
	if err != nil {
		return TriggerInfo{}, err
	}
	s.mu.RLock()
	storage := sk.Record.EffectiveStorageName()
	mode := s.lib.TriggerMode(storage)
	s.mu.RUnlock()
	return TriggerInfo{
		ID:         "id:" + storage,
		Name:       sk.Record.Name,
		Mode:       mode,
		ManualOnly: sk.ManualOnly,
	}, nil
}

// SetTriggerMode updates a skill's trigger mode (follow|manual|auto).
func (s *Service) SetTriggerMode(ctx context.Context, selector string, mode domain.TriggerMode) (TriggerInfo, error) {
	sk, err := s.ResolveSkill(ctx, selector)
	if err != nil {
		return TriggerInfo{}, err
	}
	storage := sk.Record.EffectiveStorageName()
	if err := s.SetTriggerModeByStorage(storage, mode); err != nil {
		return TriggerInfo{}, err
	}
	return s.GetTriggerMode(ctx, "id:"+storage)
}

// TriggerModeByStorage returns the configured trigger mode override for storageName.
func (s *Service) TriggerModeByStorage(storageName string) domain.TriggerMode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lib.TriggerMode(storageName)
}

// SetTriggerModeByStorage updates a skill's trigger mode by storage name.
func (s *Service) SetTriggerModeByStorage(storageName string, mode domain.TriggerMode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lib.SetTriggerModeByStorage(storageName, mode)
}

// CheckSkillUpdates checks all managed skills (legacy and Source-plugin) for available updates.
func (s *Service) CheckSkillUpdates(ctx context.Context, onProgress func(source.UpdateCheckProgress)) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	legacyAvail, legacyErr := source.CheckUpdates(ctx, s.lib, onProgress)
	summaries, sumErr := s.lib.ListSummaries(ctx)
	s.mu.Unlock()
	if sumErr != nil {
		if legacyErr != nil {
			return legacyAvail, fmt.Errorf("%v; %w", legacyErr, sumErr)
		}
		return legacyAvail, sumErr
	}

	var pluginRecords []domain.SkillRecord
	for _, sk := range summaries {
		if sk.Record.Origin.Type == domain.OriginPlugin && strings.TrimSpace(sk.Record.Origin.SourceID) != "" {
			pluginRecords = append(pluginRecords, sk.Record)
		}
	}
	if len(pluginRecords) == 0 {
		return legacyAvail, legacyErr
	}

	outcomes := make([]library.UpdateCheckOutcome, 0, len(pluginRecords))
	observedSourceRevs := make(map[string]string)
	var failures []string
	for i, rec := range pluginRecords {
		if onProgress != nil {
			onProgress(source.UpdateCheckProgress{Scanned: i, Total: len(pluginRecords), Current: rec.Name})
		}
		res, cErr := s.CheckPluginSourceUpdate(ctx, rec)
		if cErr != nil {
			failures = append(failures, fmt.Sprintf("%s: %s", rec.Name, cErr.Error()))
			outcomes = append(outcomes, library.UpdateCheckOutcome{Record: rec, Available: false})
			continue
		}
		if res == nil {
			failures = append(failures, fmt.Sprintf("%s: %s", rec.Name, i18n.T("errors.update_check_empty_result")))
			outcomes = append(outcomes, library.UpdateCheckOutcome{Record: rec, Available: false})
			continue
		}
		if rev := strings.TrimSpace(res.SourceRevision); rev != "" && !isNonRescannableOrigin(rec.Origin) {
			observedSourceRevs[rec.Origin.Source().Key()] = rev
		}
		switch res.Status {
		case domain.SourceUpdateAvailable:
			outcomes = append(outcomes, library.UpdateCheckOutcome{Record: rec, Available: true})
		case domain.SourceUpdateUpToDate:
			outcomes = append(outcomes, library.UpdateCheckOutcome{Record: rec, Available: false})
		case domain.SourceUpdateUnsupported:
			// Plugin explicitly reports update checks are unsupported for this skill.
		case domain.SourceUpdateError:
			msg := strings.TrimSpace(res.Error)
			if msg == "" {
				msg = string(res.Status)
			}
			failures = append(failures, fmt.Sprintf("%s: %s", rec.Name, msg))
			outcomes = append(outcomes, library.UpdateCheckOutcome{Record: rec, Available: false})
		default:
			failures = append(failures, fmt.Sprintf("%s: unknown update status %q", rec.Name, string(res.Status)))
			outcomes = append(outcomes, library.UpdateCheckOutcome{Record: rec, Available: false})
		}
	}
	pluginAvail := 0
	var applyErr error
	if len(outcomes) > 0 {
		s.mu.Lock()
		pluginAvail, applyErr = s.lib.ApplyUpdateResults(outcomes)
		s.mu.Unlock()
	}
	totalAvail := legacyAvail + pluginAvail

	var errParts []string
	if legacyErr != nil {
		errParts = append(errParts, legacyErr.Error())
	}
	if len(failures) > 0 {
		errParts = append(errParts, pluginCheckFailureMessage(failures))
	}
	if applyErr != nil {
		if len(errParts) > 0 {
			return totalAvail, fmt.Errorf("%s; %w", strings.Join(errParts, "; "), applyErr)
		}
		return totalAvail, applyErr
	}
	s.checkTrackedSourcesForNewSkills(ctx, observedSourceRevs)
	if len(errParts) > 0 {
		return totalAvail, fmt.Errorf("%s", strings.Join(errParts, "; "))
	}
	return totalAvail, nil
}

func pluginCheckFailureMessage(failures []string) string {
	return i18n.T("errors.update_check_detail", "failures", strings.Join(failures, "; "))
}
