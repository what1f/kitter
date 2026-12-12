package app

import (
	"context"
	"slices"
	"strings"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// ToggleGroupCollapsed toggles and persists collapsed UI state for groupID.
func (s *SkillsStore) ToggleGroupCollapsed(groupID string) <-chan error {
	return s.runMutation(func() error {
		s.root.mu.Lock()
		cfg := s.root.cfg
		cur := slices.Contains(cfg.CollapsedSkillGroups, groupID)
		config.SetCollapsedGroup(&cfg, groupID, !cur)
		if err := config.SaveTo(s.root.dataDir, cfg); err != nil {
			s.root.mu.Unlock()
			return err
		}
		s.root.cfg = cfg
		s.root.lib.Config = cfg
		s.root.mu.Unlock()
		return s.Refresh()
	})
}

// AddFromLocal imports skills from a local folder (selected empty = import all).
func (s *SkillsStore) AddFromLocal(root string, selected []string, groupName string, mode domain.LocalInstallMode) <-chan error {
	return s.runMutation(func() error {
		s.root.mu.Lock()
		_, err := source.ImportLocal(s.root.lib, root, selected, groupName, mode)
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		return s.Refresh()
	})
}

// AddFromRemote scans and imports skills from a Git/GitHub/npx/Claude source.
func (s *SkillsStore) AddFromRemote(input string, selected []string, groupName string) <-chan error {
	return s.runMutation(func() error {
		ctx := context.Background()
		s.root.mu.RLock()
		reg := s.root.agents
		s.root.mu.RUnlock()

		trimmed := strings.TrimSpace(input)
		var (
			scan *source.SkillScan
			err  error
		)
		lower := strings.ToLower(trimmed)
		switch {
		case strings.HasPrefix(lower, "claude "):
			scan, err = source.ScanClaude(ctx, trimmed)
		case strings.HasPrefix(lower, "npx "):
			scan, err = source.ScanNpx(ctx, trimmed, reg)
		default:
			scan, err = source.ScanGit(ctx, trimmed, reg)
		}
		if err != nil {
			return err
		}
		defer scan.Close()

		s.root.mu.Lock()
		_, err = scan.ImportSelected(s.root.lib, selected, groupName, domain.LocalInstallCopy)
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		return s.Refresh()
	})
}

// Remove deletes a skill from the library, removes its managed links, and cleans tags/presets.
func (s *SkillsStore) Remove(storageName string) <-chan error {
	return s.runMutation(func() error {
		ctx := context.Background()
		s.root.mu.Lock()
		err := s.root.lib.RemoveByStorage(ctx, storageName)
		if err == nil {
			s.root.tags.Skills.RemoveItem(storageName)
			_ = s.root.tags.Save()
			_ = s.root.presets.ForgetSkill(storageName)
		}
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		if err := s.Refresh(); err != nil {
			return err
		}
		_ = s.root.Projects.Refresh()
		_ = s.root.Presets.Refresh()
		return nil
	})
}

// Rename changes the display name of storageName while keeping its storage directory stable.
func (s *SkillsStore) Rename(storageName, newName string) <-chan error {
	return s.runMutation(func() error {
		s.root.mu.Lock()
		_, err := s.root.lib.RenameByStorage(storageName, newName)
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		return s.Refresh()
	})
}

// SetCustomDescription sets or clears (when blank) the Kitter-only display description.
func (s *SkillsStore) SetCustomDescription(storageName, description string) <-chan error {
	return s.runMutation(func() error {
		s.root.mu.Lock()
		err := s.root.lib.SetCustomDescriptionByStorage(storageName, description)
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		return s.Refresh()
	})
}

// SetTriggerMode switches the trigger mode override for storageName.
func (s *SkillsStore) SetTriggerMode(storageName string, mode domain.TriggerMode) <-chan error {
	return s.runMutation(func() error {
		s.root.mu.Lock()
		err := s.root.lib.SetTriggerModeByStorage(storageName, mode)
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		return s.Refresh()
	})
}

// MoveToGroup moves storageName to groupID (nil moves to ungrouped).
func (s *SkillsStore) MoveToGroup(storageName string, groupID *string) <-chan error {
	return s.runMutation(func() error {
		s.root.mu.Lock()
		err := s.root.lib.MoveToGroupByStorage(storageName, groupID)
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		return s.Refresh()
	})
}

// CreateGroup creates a new skill group.
func (s *SkillsStore) CreateGroup(name string) <-chan error {
	return s.runMutation(func() error {
		s.root.mu.Lock()
		_, err := s.root.lib.CreateGroup(name)
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		return s.Refresh()
	})
}

// RenameGroup renames an existing skill group.
func (s *SkillsStore) RenameGroup(id, name string) <-chan error {
	return s.runMutation(func() error {
		s.root.mu.Lock()
		err := s.root.lib.RenameGroup(id, name)
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		return s.Refresh()
	})
}

// DeleteGroup removes a skill group, optionally deleting member skills.
func (s *SkillsStore) DeleteGroup(id string, deleteSkills bool) <-chan error {
	return s.runMutation(func() error {
		ctx := context.Background()
		s.root.mu.Lock()
		affected, err := s.root.lib.DeleteGroup(ctx, id, deleteSkills)
		if err == nil && deleteSkills {
			for _, st := range affected {
				s.root.tags.Skills.RemoveItem(st)
				_ = s.root.presets.ForgetSkill(st)
			}
			_ = s.root.tags.Save()
		}
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		s.mu.Lock()
		clearFilter := s.groupFilter == id
		if clearFilter {
			s.groupFilter = ""
		}
		s.mu.Unlock()
		if clearFilter {
			s.root.Post(func() { s.GroupID.Set("") })
		}
		return s.Refresh()
	})
}

// CreateTag adds a new skill tag (root when parent is nil).
func (s *SkillsStore) CreateTag(name string, parent *domain.TagID) <-chan error {
	return s.runMutation(func() error {
		s.root.mu.Lock()
		_, err := s.root.tags.Skills.Add(name, parent)
		if err == nil {
			err = s.root.tags.Save()
		}
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		return s.Refresh()
	})
}

// RenameTag renames an existing skill tag.
func (s *SkillsStore) RenameTag(id domain.TagID, name string) <-chan error {
	return s.runMutation(func() error {
		s.root.mu.Lock()
		err := s.root.tags.Skills.Rename(id, name)
		if err == nil {
			err = s.root.tags.Save()
		}
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		return s.Refresh()
	})
}

// DeleteTag removes a skill tag and its assignments.
func (s *SkillsStore) DeleteTag(id domain.TagID) <-chan error {
	return s.runMutation(func() error {
		s.root.mu.Lock()
		s.root.tags.Skills.Delete(id)
		err := s.root.tags.Save()
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		return s.Refresh()
	})
}

// ToggleTag flips assignment of tagID on storageName and persists tags.json.
func (s *SkillsStore) ToggleTag(storageName string, tagID domain.TagID) <-chan error {
	return s.runMutation(func() error {
		s.root.mu.Lock()
		s.root.tags.Skills.ToggleAssignment(storageName, tagID)
		err := s.root.tags.Save()
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		return s.Refresh()
	})
}

// InstallToTargets links storageName into projectDir (or user home when global is true).
func (s *SkillsStore) InstallToTargets(storageName, projectDir string, global bool, targets []domain.InstallTarget) <-chan error {
	return s.runMutation(func() error {
		ctx := context.Background()
		s.root.mu.Lock()
		rec, err := s.root.lib.RecordByStorage(storageName)
		if err != nil {
			s.root.mu.Unlock()
			return err
		}
		srcDir, err := s.root.lib.SkillPathByStorage(storageName)
		if err != nil {
			s.root.mu.Unlock()
			return err
		}
		reg := s.root.agents
		targetDir := projectDir
		if global {
			targetDir = s.root.homeDir
		} else {
			targetDir = platform.NormalizePath(projectDir)
		}
		if err := project.InstallFromPath(ctx, reg, targetDir, srcDir, rec.Name, targets); err != nil {
			s.root.mu.Unlock()
			return err
		}
		if !global {
			config.TouchProject(&s.root.cfg, targetDir)
			if err := config.SaveTo(s.root.dataDir, s.root.cfg); err != nil {
				s.root.mu.Unlock()
				return err
			}
			s.root.lib.Config = s.root.cfg
		}
		s.root.mu.Unlock()

		if err := s.Refresh(); err != nil {
			return err
		}
		_ = s.root.Projects.Refresh()
		return nil
	})
}

// UninstallFromProject removes managed links for storageName from projectDir (or global).
// When targets is empty, links across all known targets are removed.
func (s *SkillsStore) UninstallFromProject(storageName, projectDir string, global bool, targets []domain.InstallTarget) <-chan error {
	return s.runMutation(func() error {
		ctx := context.Background()
		s.root.mu.Lock()
		rec, err := s.root.lib.RecordByStorage(storageName)
		if err != nil {
			s.root.mu.Unlock()
			return err
		}
		srcDir, err := s.root.lib.SkillPathByStorage(storageName)
		if err != nil {
			s.root.mu.Unlock()
			return err
		}
		reg := s.root.agents
		targetDir := projectDir
		if global {
			targetDir = s.root.homeDir
		} else {
			targetDir = platform.NormalizePath(projectDir)
		}
		if len(targets) == 0 {
			err = project.UninstallAllFromPath(ctx, reg, targetDir, srcDir, rec.Name)
		} else {
			err = project.UninstallFromPath(ctx, reg, targetDir, srcDir, rec.Name, targets)
		}
		s.root.mu.Unlock()
		if err != nil {
			return err
		}
		if err := s.Refresh(); err != nil {
			return err
		}
		_ = s.root.Projects.Refresh()
		return nil
	})
}

// CheckUpdates checks all updatable skills for remote/local updates in the background.
func (s *SkillsStore) CheckUpdates() <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() {
			s.CheckingUpdates.Set(true)
			s.LastError.Set("")
		})
		defer s.root.Post(func() { s.CheckingUpdates.Set(false) })

		s.root.mu.RLock()
		lib := s.root.lib
		s.root.mu.RUnlock()

		_, err := source.CheckUpdates(context.Background(), lib, func(p source.UpdateCheckProgress) {
			s.root.Post(func() { s.UpdateCheckProgress.Set(p) })
		})
		if err != nil {
			s.reportError(err)
			return err
		}
		return s.Refresh()
	})
}

// UpdateSkill updates a single skill by storage name in the background.
func (s *SkillsStore) UpdateSkill(storageName string) <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() {
			s.Updating.Set(true)
			s.LastError.Set("")
		})
		defer s.root.Post(func() { s.Updating.Set(false) })

		s.root.mu.Lock()
		err := source.UpdateSkillByStorage(context.Background(), s.root.lib, storageName)
		s.root.mu.Unlock()
		if err != nil {
			s.reportError(err)
			return err
		}
		return s.Refresh()
	})
}

// UpdateAll updates the given storageNames (or all skills with UpdateAvailable when empty).
func (s *SkillsStore) UpdateAll(storageNames ...string) <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() {
			s.Updating.Set(true)
			s.LastError.Set("")
		})
		defer s.root.Post(func() { s.Updating.Set(false) })

		s.root.mu.Lock()
		_, err := source.UpdateAll(context.Background(), s.root.lib, storageNames, func(p source.UpdateProgress) {
			s.root.Post(func() { s.UpdateProgress.Set(p) })
		})
		s.root.mu.Unlock()
		if err != nil {
			s.reportError(err)
			return err
		}
		return s.Refresh()
	})
}

func (s *SkillsStore) runMutation(fn func() error) <-chan error {
	return s.root.runAsync(func() error {
		s.root.Post(func() { s.LastError.Set("") })
		if err := fn(); err != nil {
			s.reportError(err)
			return err
		}
		return nil
	})
}

func (s *SkillsStore) reportError(err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	s.root.Post(func() { s.LastError.Set(msg) })
	s.root.Notify(ToastError, msg, "")
}
