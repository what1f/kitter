package app

import (
	"context"
	"fmt"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/domain"
)

// BatchOpResult summarizes the outcome of a multi-item mutation.
type BatchOpResult struct {
	Succeeded int
	Failed    int
	Skipped   int
	FirstErr  error
}

// ProjectSkillRemoval identifies one managed skill and the exact targets to remove.
type ProjectSkillRemoval struct {
	Storage string
	Targets []domain.InstallTarget
}

func dedupeStrings(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it == "" || seen[it] {
			continue
		}
		seen[it] = true
		out = append(out, it)
	}
	return out
}

// BatchRemove deletes multiple non-builtin skills from the library, skipping builtins.
func (s *SkillsStore) BatchRemove(storageNames []string) <-chan BatchOpResult {
	names := dedupeStrings(storageNames)
	ch := make(chan BatchOpResult, 1)
	s.root.runAsync(func() error {
		defer close(ch)
		var res BatchOpResult
		if len(names) == 0 {
			ch <- res
			return nil
		}
		ctx := context.Background()
		var targets []string
		for _, n := range names {
			rec, _, err := s.root.svc.SkillRecordPathByStorage(n)
			if err != nil {
				res.Failed++
				if res.FirstErr == nil {
					res.FirstErr = err
				}
				continue
			}
			if rec.Origin.IsBuiltin() {
				res.Skipped++
				continue
			}
			targets = append(targets, n)
		}

		if len(targets) > 0 {
			rmRes := s.root.svc.RemoveSkillsByStorage(ctx, targets)
			s.root.syncFromCore()
			res.Succeeded = rmRes.Removed
			res.Failed += len(rmRes.Failures)
			if len(rmRes.Failures) > 0 && res.FirstErr == nil {
				res.FirstErr = fmt.Errorf("%s", rmRes.Failures[0])
			}
			if len(rmRes.Warnings) > 0 {
				if res.FirstErr == nil {
					res.FirstErr = fmt.Errorf("%s", rmRes.Warnings[0])
				}
				s.root.Notify(ToastError, rmRes.Warnings[0], "")
			}
		}
		_ = s.Refresh()
		_ = s.root.Projects.Refresh()
		_ = <-s.root.Projects.RefreshEffective()
		_ = s.root.Presets.Refresh()
		ch <- res
		return res.FirstErr
	})
	return ch
}

// BatchMoveToGroup moves multiple non-builtin skills into groupID (or ungrouped when nil).
func (s *SkillsStore) BatchMoveToGroup(storageNames []string, groupID *string) <-chan BatchOpResult {
	names := dedupeStrings(storageNames)
	var gidCopy *string
	if groupID != nil && *groupID != "" {
		v := *groupID
		gidCopy = &v
	}
	ch := make(chan BatchOpResult, 1)
	s.root.runAsync(func() error {
		defer close(ch)
		var res BatchOpResult
		if len(names) == 0 {
			ch <- res
			return nil
		}
		for _, storage := range names {
			rec, _, err := s.root.svc.SkillRecordPathByStorage(storage)
			if err != nil {
				res.Failed++
				if res.FirstErr == nil {
					res.FirstErr = err
				}
				continue
			}
			if rec.Origin.IsBuiltin() {
				res.Skipped++
				continue
			}
			if err := s.root.svc.AssignGroupByStorage([]string{storage}, gidCopy); err != nil {
				res.Failed++
				if res.FirstErr == nil {
					res.FirstErr = err
				}
				continue
			}
			res.Succeeded++
		}
		_ = s.Refresh()
		ch <- res
		return res.FirstErr
	})
	return ch
}

// BatchAssignTags assigns addIDs and unassigns removeIDs across all given storageNames in one save.
func (s *SkillsStore) BatchAssignTags(storageNames []string, addIDs, removeIDs []domain.TagID) <-chan error {
	names := dedupeStrings(storageNames)
	adds := append([]domain.TagID(nil), addIDs...)
	rems := append([]domain.TagID(nil), removeIDs...)
	return s.runMutation(func() error {
		if len(names) == 0 || (len(adds) == 0 && len(rems) == 0) {
			return nil
		}
		if err := s.root.svc.BatchUpdateSkillTags(names, adds, rems); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// BatchInstallWithMode deploys multiple skills into projectDir (or global scope) in one operation.
func (s *SkillsStore) BatchInstallWithMode(
	storageNames []string,
	projectDir string,
	targets []domain.InstallTarget,
	mode domain.InstallMode,
	force bool,
) <-chan error {
	names := dedupeStrings(storageNames)
	targetsCopy := append([]domain.InstallTarget(nil), targets...)
	return s.runInteractiveMutation(func() error {
		if len(names) == 0 {
			return nil
		}
		ctx := context.Background()
		s.root.mu.RLock()
		homeDir := s.root.homeDir
		s.root.mu.RUnlock()

		skills := make([]domain.SkillSummary, 0, len(names))
		for _, storage := range names {
			rec, srcDir, err := s.root.svc.SkillRecordPathByStorage(storage)
			if err != nil {
				return err
			}
			skills = append(skills, domain.SkillSummary{Record: rec, Path: srcDir})
		}

		isGlobal := isGlobalProjectDir(projectDir, homeDir)
		req := core.InstallSkillsRequest{
			Skills:     skills,
			ProjectDir: projectDir,
			Global:     isGlobal,
			Targets:    targetsCopy,
			Mode:       mode,
			Force:      force,
		}
		_, err := s.root.svc.InstallWithOptions(ctx, req)
		if isPreFlightInstallConflict(err) {
			return err
		}
		s.root.syncFromCore()
		refreshErr := s.Refresh()
		_ = s.root.Projects.Refresh()
		_ = <-s.root.Projects.RefreshEffective()
		if err != nil {
			return err
		}
		return refreshErr
	})
}

func (s *SkillsStore) uninstallBatchFromProject(projectDir string, global bool, items []ProjectSkillRemoval) <-chan BatchOpResult {
	copied := make([]ProjectSkillRemoval, 0, len(items))
	for _, it := range items {
		if it.Storage == "" || len(it.Targets) == 0 {
			continue
		}
		copied = append(copied, ProjectSkillRemoval{
			Storage: it.Storage,
			Targets: append([]domain.InstallTarget(nil), it.Targets...),
		})
	}
	ch := make(chan BatchOpResult, 1)
	s.root.runAsync(func() error {
		defer close(ch)
		var res BatchOpResult
		if len(copied) == 0 {
			ch <- res
			return nil
		}
		ctx := context.Background()
		for _, it := range copied {
			req := core.UninstallSkillsRequest{
				SkillSelectors: []string{"id:" + it.Storage},
				ProjectDir:     projectDir,
				Global:         global,
				Targets:        it.Targets,
			}
			if _, err := s.root.svc.UninstallWithOptions(ctx, req); err != nil {
				res.Failed++
				if res.FirstErr == nil {
					res.FirstErr = err
				}
				continue
			}
			res.Succeeded++
		}
		_ = s.Refresh()
		_ = s.root.Projects.Refresh()
		_ = <-s.root.Projects.RefreshEffective()
		ch <- res
		return res.FirstErr
	})
	return ch
}
