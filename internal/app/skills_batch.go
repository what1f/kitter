package app

import (
	"context"
	"fmt"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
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
		s.root.mu.RLock()
		lib := s.root.lib
		var targets []string
		for _, n := range names {
			rec, err := lib.RecordByStorage(n)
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
		s.root.mu.RUnlock()

		if len(targets) > 0 {
			rmRes := s.root.svc.RemoveSkillsByStorage(context.Background(), targets)
			res.Succeeded = rmRes.Removed
			res.Failed += len(rmRes.Failures)
			if len(rmRes.Failures) > 0 && res.FirstErr == nil {
				res.FirstErr = fmt.Errorf("%s", rmRes.Failures[0])
			}
		}
		_ = s.Refresh()
		_ = s.root.Projects.Refresh()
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
		s.root.mu.Lock()
		lib := s.root.lib
		for _, storage := range names {
			rec, err := lib.RecordByStorage(storage)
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
			if err := lib.MoveToGroupByStorage(storage, gidCopy); err != nil {
				res.Failed++
				if res.FirstErr == nil {
					res.FirstErr = err
				}
				continue
			}
			res.Succeeded++
		}
		s.root.mu.Unlock()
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
		s.root.mu.Lock()
		for _, storage := range names {
			for _, tid := range adds {
				s.root.tags.Skills.Assign(storage, tid)
			}
			for _, tid := range rems {
				s.root.tags.Skills.Unassign(storage, tid)
			}
		}
		err := s.root.tags.Save()
		s.root.mu.Unlock()
		if err != nil {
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
		lib := s.root.lib
		homeDir := s.root.homeDir
		skills := make([]domain.SkillSummary, 0, len(names))
		for _, storage := range names {
			rec, err := lib.RecordByStorage(storage)
			if err != nil {
				s.root.mu.RUnlock()
				return err
			}
			srcDir, err := lib.SkillPathByStorage(storage)
			if err != nil {
				s.root.mu.RUnlock()
				return err
			}
			skills = append(skills, domain.SkillSummary{Record: rec, Path: srcDir})
		}
		s.root.mu.RUnlock()

		isGlobal := isGlobalProjectDir(projectDir, homeDir)
		req := core.InstallSkillsRequest{
			Skills:     skills,
			ProjectDir: projectDir,
			Global:     isGlobal,
			Targets:    targetsCopy,
			Mode:       mode,
			Force:      force,
		}
		if _, err := s.root.svc.InstallWithOptions(ctx, req); err != nil {
			return err
		}
		s.root.syncFromCore()
		if err := s.Refresh(); err != nil {
			return err
		}
		_ = s.root.Projects.Refresh()
		return nil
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
		s.root.mu.Lock()
		reg := s.root.agents
		targetDir := projectDir
		if global {
			targetDir = s.root.homeDir
		} else {
			targetDir = platform.NormalizePath(projectDir)
		}
		for _, it := range copied {
			rec, err := s.root.lib.RecordByStorage(it.Storage)
			if err != nil {
				res.Failed++
				if res.FirstErr == nil {
					res.FirstErr = err
				}
				continue
			}
			srcDir, err := s.root.lib.SkillPathByStorage(it.Storage)
			if err != nil {
				res.Failed++
				if res.FirstErr == nil {
					res.FirstErr = err
				}
				continue
			}
			if err := project.UninstallFromPath(ctx, reg, targetDir, srcDir, rec.Name, it.Targets); err != nil {
				res.Failed++
				if res.FirstErr == nil {
					res.FirstErr = err
				}
				continue
			}
			res.Succeeded++
		}
		s.root.mu.Unlock()
		_ = s.Refresh()
		_ = s.root.Projects.Refresh()
		ch <- res
		return res.FirstErr
	})
	return ch
}
