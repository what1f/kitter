package core

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

// --- Updates ---

// SkillUpdateResult reports batch skill update outcomes.
type SkillUpdateResult struct {
	Updated           int
	Failures          []string
	ModifiedCopyPaths []string
}

// UpdateSkill updates a single skill by selector and refreshes copy-mode deployments,
// returning *domain.LocalModConflictError if a copy deployment was locally modified and !forceCopyRefresh.
func (s *Service) UpdateSkill(ctx context.Context, selector string, forceCopyRefresh bool) error {
	sk, err := s.ResolveSkill(ctx, selector)
	if err != nil {
		return err
	}
	return s.updateSkillByStorage(ctx, sk.Record.EffectiveStorageName(), forceCopyRefresh)
}

// UpdateSkillByStorage updates a single skill by storage name and refreshes unmodified copy deployments.
func (s *Service) UpdateSkillByStorage(ctx context.Context, storageName string) error {
	return s.updateSkillByStorage(ctx, storageName, false)
}

// UpdateAll updates all skills marked as UpdateAvailable (both legacy and Source-plugin),
// refreshing unmodified copy deployments and continuing past locally modified copies.
func (s *Service) UpdateAll(ctx context.Context) (SkillUpdateResult, error) {
	return s.UpdateSkills(ctx, nil, true)
}

// UpdateSkills updates selected skills (or all updatable skills when updateAll is true).
func (s *Service) UpdateSkills(ctx context.Context, selectors []string, updateAll bool) (SkillUpdateResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var res SkillUpdateResult
	if updateAll {
		s.mu.RLock()
		lib := s.lib
		s.mu.RUnlock()

		summaries, err := lib.ListSummaries(ctx)
		if err != nil {
			return res, err
		}
		for _, sk := range summaries {
			if !sk.Record.UpdateAvailable {
				continue
			}
			isPlugin := sk.Record.Origin.Type == domain.OriginPlugin && strings.TrimSpace(sk.Record.Origin.SourceID) != ""
			if isPlugin || source.CanUpdate(lib, sk.Record) {
				s.applyBatchSkillUpdate(ctx, sk.Record.Name, sk.Record.EffectiveStorageName(), &res)
			}
		}
		return res, nil
	}

	for _, sel := range selectors {
		sk, err := s.ResolveSkill(ctx, sel)
		if err != nil {
			res.Failures = append(res.Failures, fmt.Sprintf("%s: %v", sel, err))
			continue
		}
		s.applyBatchSkillUpdate(ctx, sel, sk.Record.EffectiveStorageName(), &res)
	}
	return res, nil
}

func (s *Service) applyBatchSkillUpdate(ctx context.Context, label, storage string, res *SkillUpdateResult) {
	err := s.updateSkillByStorage(ctx, storage, false)
	if err == nil {
		res.Updated++
		return
	}
	var lmErr *domain.LocalModConflictError
	if errors.As(err, &lmErr) {
		res.Updated++
		res.ModifiedCopyPaths = append(res.ModifiedCopyPaths, lmErr.Paths...)
		res.Failures = append(res.Failures, fmt.Sprintf("%s: %v", label, lmErr))
		return
	}
	res.Failures = append(res.Failures, fmt.Sprintf("%s: %v", label, err))
}

func (s *Service) updateSkillByStorage(ctx context.Context, storageName string, forceCopyRefresh bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	rec, err := s.lib.RecordByStorage(storageName)
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	if rec.Origin.Type == domain.OriginPlugin {
		return s.UpdatePluginSkill(ctx, storageName, forceCopyRefresh)
	}

	s.mu.Lock()
	err = source.UpdateSkillByStorage(ctx, s.lib, storageName)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	_, err = s.RefreshCopyDeployments(ctx, storageName, forceCopyRefresh)
	return err
}

// --- Groups ---

// ListGroups returns all skill groups in display order.
func (s *Service) ListGroups() []domain.SkillGroup {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lib.Groups()
}

// ResolveGroup looks up a group by exact ID or display name.
func (s *Service) ResolveGroup(selector string) (domain.SkillGroup, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, g := range s.lib.Groups() {
		if g.ID == selector || g.Name == selector {
			return g, nil
		}
	}
	return domain.SkillGroup{}, fmt.Errorf("%s: %w", i18n.T("errors.group_not_found", "name", selector), domain.ErrNotFound)
}

// CreateGroup creates a new skill group.
func (s *Service) CreateGroup(name string) (domain.SkillGroup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lib.CreateGroup(name)
}

// RenameGroup renames a skill group by ID.
func (s *Service) RenameGroup(id, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lib.RenameGroup(id, name)
}

// MoveGroup reorders a group relative to targetID.
func (s *Service) MoveGroup(id, targetID string, after bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lib.MoveGroup(id, targetID, after)
}

// DeleteGroup removes a group. When deleteSkills is true, all non-builtin skills in the group
// are deleted along with their managed project/global installations, tags, and preset references.
func (s *Service) DeleteGroup(ctx context.Context, id string, deleteSkills bool) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !deleteSkills {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, err := s.lib.DeleteGroup(ctx, id, false, s.homeDir)
		return 0, err
	}

	summaries, err := s.ListSkills(ctx, "")
	if err != nil {
		return 0, err
	}
	var storages []string
	for _, sk := range summaries {
		if sk.Record.GroupID != nil && *sk.Record.GroupID == id && !sk.Record.Origin.IsBuiltin() {
			storages = append(storages, sk.Record.EffectiveStorageName())
		}
	}
	res := s.RemoveSkillsByStorage(ctx, storages)
	if len(res.Failures) > 0 {
		errs := []error{fmt.Errorf("%s", res.Failures[0])}
		if len(res.Warnings) > 0 {
			errs = append(errs, fmt.Errorf("%s", res.Warnings[0]))
		}
		return res.Removed, errors.Join(errs...)
	}

	s.mu.Lock()
	_, err = s.lib.DeleteGroup(ctx, id, false, s.homeDir)
	s.mu.Unlock()
	if err != nil {
		return res.Removed, err
	}
	if len(res.Warnings) > 0 {
		return res.Removed, fmt.Errorf("%s", res.Warnings[0])
	}
	return res.Removed, nil
}

// AssignGroupByStorage moves skills into groupID (or clears their group when groupID is nil).
func (s *Service) AssignGroupByStorage(storageNames []string, groupID *string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range storageNames {
		if err := s.lib.MoveToGroupByStorage(st, groupID); err != nil {
			return err
		}
	}
	return nil
}

// --- Tags ---

// ResolveTagSelector resolves a tag by "id:<n>", numeric ID, full path ("Parent/Child"), or unique leaf name.
func ResolveTagSelector(ts *tags.TagSet, selector string) (domain.TagID, error) {
	s := strings.TrimSpace(selector)
	if s == "" {
		return 0, fmt.Errorf("tag selector cannot be empty: %w", domain.ErrInvalidArgument)
	}
	if rawID, ok := strings.CutPrefix(s, "id:"); ok {
		var n uint64
		if _, err := fmt.Sscanf(rawID, "%d", &n); err != nil {
			return 0, fmt.Errorf("invalid tag ID %q: %w", s, domain.ErrInvalidArgument)
		}
		if _, exists := ts.Tag(domain.TagID(n)); !exists {
			return 0, fmt.Errorf("tag %q: %w", s, domain.ErrNotFound)
		}
		return domain.TagID(n), nil
	}

	var pathMatches, nameMatches []domain.TagID
	for _, t := range ts.Tags() {
		if p, ok := ts.Path(t.ID); ok && strings.EqualFold(p, s) {
			pathMatches = append(pathMatches, t.ID)
		}
		if strings.EqualFold(t.Name, s) {
			nameMatches = append(nameMatches, t.ID)
		}
	}
	if len(pathMatches) == 1 {
		return pathMatches[0], nil
	}
	if len(nameMatches) == 1 {
		return nameMatches[0], nil
	}
	if len(nameMatches) > 1 {
		return 0, fmt.Errorf("multiple tags named %q; use full path or id:<num>: %w", s, domain.ErrInvalidArgument)
	}
	return 0, fmt.Errorf("tag %q: %w", s, domain.ErrNotFound)
}

// CreateSkillTag creates a new skill tag and saves tags.json.
func (s *Service) CreateSkillTag(name string, parent *domain.TagID) (domain.TagID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, err := s.tags.Skills.Add(name, parent)
	if err != nil {
		return 0, err
	}
	return id, s.tags.Save()
}

// RenameSkillTag renames a skill tag and saves tags.json.
func (s *Service) RenameSkillTag(id domain.TagID, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.tags.Skills.Rename(id, name); err != nil {
		return err
	}
	return s.tags.Save()
}

// DeleteSkillTag deletes a skill tag (and its descendants) and saves tags.json.
func (s *Service) DeleteSkillTag(id domain.TagID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tags.Skills.Delete(id)
	return s.tags.Save()
}

// MoveSkillTag reorders a skill tag relative to targetID among its siblings.
func (s *Service) MoveSkillTag(id, targetID domain.TagID, after bool) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var moved bool
	if after {
		moved = s.tags.Skills.MoveAfter(id, targetID)
	} else {
		moved = s.tags.Skills.MoveBefore(id, targetID)
	}
	if !moved {
		return false, nil
	}
	return true, s.tags.Save()
}

// AssignSkillTag assigns tagID to one or more skills by storage name.
func (s *Service) AssignSkillTag(tagID domain.TagID, storageNames []string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := 0
	for _, st := range storageNames {
		if s.tags.Skills.Assign(st, tagID) {
			changed++
		}
	}
	return changed, s.tags.Save()
}

// UnassignSkillTag removes tagID from one or more skills by storage name.
func (s *Service) UnassignSkillTag(tagID domain.TagID, storageNames []string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := 0
	for _, st := range storageNames {
		if s.tags.Skills.Unassign(st, tagID) {
			changed++
		}
	}
	return changed, s.tags.Save()
}

// ToggleSkillTag toggles tagID on a skill by storage name.
func (s *Service) ToggleSkillTag(storageName string, tagID domain.TagID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tags.Skills.ToggleAssignment(storageName, tagID)
	return s.tags.Save()
}

// CreateProjectTag creates a new project tag and saves tags.json.
func (s *Service) CreateProjectTag(name string, parent *domain.TagID) (domain.TagID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, err := s.tags.Projects.Add(name, parent)
	if err != nil {
		return 0, err
	}
	return id, s.tags.Save()
}

// ToggleProjectTag toggles tagID on a project path.
func (s *Service) ToggleProjectTag(projectDir string, tagID domain.TagID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tags.Projects.ToggleAssignment(projectDir, tagID)
	return s.tags.Save()
}

// BatchUpdateSkillTags assigns addIDs and unassigns removeIDs across storageNames in one save.
func (s *Service) BatchUpdateSkillTags(storageNames []string, addIDs, removeIDs []domain.TagID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, storage := range storageNames {
		for _, tid := range addIDs {
			s.tags.Skills.Assign(storage, tid)
		}
		for _, tid := range removeIDs {
			s.tags.Skills.Unassign(storage, tid)
		}
	}
	return s.tags.Save()
}

// SkillTagsSnapshot returns a copy of all skill tags and their storage assignments.
func (s *Service) SkillTagsSnapshot() ([]domain.Tag, map[string][]domain.TagID) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := s.tags.Skills.Tags()
	st := s.tags.Skills.State()
	assignments := make(map[string][]domain.TagID, len(st.Assignments))
	for k, ids := range st.Assignments {
		assignments[k] = append([]domain.TagID(nil), ids...)
	}
	return all, assignments
}

// AssignedSkillTags returns the tags assigned to storageName.
func (s *Service) AssignedSkillTags(storageName string) []domain.Tag {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tags.Skills.AssignedTags(storageName)
}

// ProjectTagsSnapshot returns all project tags and a matcher/lookup helper for projects.
func (s *Service) ProjectTagsSnapshot() ([]domain.Tag, map[string][]domain.Tag) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := s.tags.Projects.Tags()
	st := s.tags.Projects.State()
	assigned := make(map[string][]domain.Tag, len(st.Assignments))
	for proj := range st.Assignments {
		assigned[proj] = s.tags.Projects.AssignedTags(proj)
	}
	return all, assigned
}

// ProjectMatchesTagFilter reports whether projectPath has filterTag or one of its descendants.
func (s *Service) ProjectMatchesTagFilter(projectPath string, filterTag domain.TagID) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tags.Projects.MatchesFilter(projectPath, filterTag)
}
