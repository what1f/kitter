package app

import (
	"path/filepath"

	"github.com/what1f/kitter/internal/domain"
)

// MoveManyToGroup moves multiple skills into groupID (or ungrouped when nil) in one refresh cycle.
func (s *SkillsStore) MoveManyToGroup(storageNames []string, groupID *string) <-chan error {
	names := append([]string(nil), storageNames...)
	var gidCopy *string
	if groupID != nil {
		v := *groupID
		gidCopy = &v
	}
	return s.root.runAsync(func() error {
		s.root.mu.RLock()
		lib := s.root.lib
		s.root.mu.RUnlock()
		for _, storage := range names {
			if err := lib.MoveToGroup(storage, gidCopy); err != nil {
				return err
			}
		}
		return s.Refresh()
	})
}

// MoveGroup reorders group id before or after targetID.
func (s *SkillsStore) MoveGroup(id, targetID string, after bool) <-chan error {
	return s.root.runAsync(func() error {
		s.root.mu.RLock()
		lib := s.root.lib
		s.root.mu.RUnlock()
		if _, err := lib.MoveGroup(id, targetID, after); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// MoveTag reorders tag id before or after targetID among siblings.
func (s *SkillsStore) MoveTag(id, targetID domain.TagID, after bool) <-chan error {
	return s.root.runAsync(func() error {
		s.root.mu.RLock()
		tagStore := s.root.tags
		s.root.mu.RUnlock()
		var moved bool
		if after {
			moved = tagStore.Skills.MoveAfter(id, targetID)
		} else {
			moved = tagStore.Skills.MoveBefore(id, targetID)
		}
		if !moved {
			return nil
		}
		if err := tagStore.Save(); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// ReadSkillFile reads a relative file inside a stored skill directory.
func (s *SkillsStore) ReadSkillFile(storageName, relPath string) (string, error) {
	s.root.mu.RLock()
	lib := s.root.lib
	s.root.mu.RUnlock()
	return lib.ReadFileByStorage(storageName, relPath)
}

// SkillDir returns the on-disk directory path for a stored skill.
func (s *SkillsStore) SkillDir(storageName string) string {
	s.root.mu.RLock()
	dataDir := s.root.dataDir
	s.root.mu.RUnlock()
	if dataDir == "" || storageName == "" {
		return ""
	}
	return filepath.Join(dataDir, "skills", storageName)
}
