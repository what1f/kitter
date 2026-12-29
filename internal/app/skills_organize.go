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
		if err := s.root.svc.AssignGroupByStorage(names, gidCopy); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// MoveGroup reorders group id before or after targetID.
func (s *SkillsStore) MoveGroup(id, targetID string, after bool) <-chan error {
	return s.root.runAsync(func() error {
		if _, err := s.root.svc.MoveGroup(id, targetID, after); err != nil {
			return err
		}
		return s.Refresh()
	})
}

// MoveTag reorders tag id before or after targetID among siblings.
func (s *SkillsStore) MoveTag(id, targetID domain.TagID, after bool) <-chan error {
	return s.root.runAsync(func() error {
		moved, err := s.root.svc.MoveSkillTag(id, targetID, after)
		if err != nil || !moved {
			return err
		}
		return s.Refresh()
	})
}

// ReadSkillFile reads a relative file inside a stored skill directory.
func (s *SkillsStore) ReadSkillFile(storageName, relPath string) (string, error) {
	return s.root.svc.ReadSkillFileByStorage(storageName, relPath)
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
