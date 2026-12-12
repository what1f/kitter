package library

import (
	"context"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

// Groups returns a copy of all skill groups in display order.
func (l *Library) Groups() []domain.SkillGroup {
	out := make([]domain.SkillGroup, len(l.registry.Groups))
	copy(out, l.registry.Groups)
	return out
}

// CreateGroup creates a new uniquely named skill group.
func (l *Library) CreateGroup(name string) (domain.SkillGroup, error) {
	normalized, err := normalizeGroupName(name)
	if err != nil {
		return domain.SkillGroup{}, err
	}
	for _, g := range l.registry.Groups {
		if strings.EqualFold(g.Name, normalized) {
			return domain.SkillGroup{}, fmt.Errorf("%s: %w", i18n.T("errors.group_duplicate"), domain.ErrAlreadyExists)
		}
	}
	group := domain.SkillGroup{
		ID:        l.newGroupID(),
		Name:      normalized,
		CreatedAt: operationStamp(),
	}
	l.registry.Groups = append(l.registry.Groups, group)
	if err := l.Save(); err != nil {
		l.registry.Groups = l.registry.Groups[:len(l.registry.Groups)-1]
		return domain.SkillGroup{}, err
	}
	return group, nil
}

// EnsureGroup returns the existing group ID matching name (case-insensitive) or creates one.
func (l *Library) EnsureGroup(name string) (string, error) {
	normalized, err := normalizeGroupName(name)
	if err != nil {
		return "", err
	}
	for _, g := range l.registry.Groups {
		if strings.EqualFold(g.Name, normalized) {
			return g.ID, nil
		}
	}
	group, err := l.CreateGroup(normalized)
	if err != nil {
		return "", err
	}
	return group.ID, nil
}

// RenameGroup changes the name of an existing skill group.
func (l *Library) RenameGroup(id, name string) error {
	normalized, err := normalizeGroupName(name)
	if err != nil {
		return err
	}
	targetIdx := -1
	for i, g := range l.registry.Groups {
		if g.ID == id {
			targetIdx = i
			continue
		}
		if strings.EqualFold(g.Name, normalized) {
			return fmt.Errorf("%s: %w", i18n.T("errors.group_duplicate"), domain.ErrAlreadyExists)
		}
	}
	if targetIdx < 0 {
		return fmt.Errorf("%s: %w", i18n.T("errors.group_missing"), domain.ErrNotFound)
	}
	prev := l.registry.Groups[targetIdx].Name
	l.registry.Groups[targetIdx].Name = normalized
	if err := l.Save(); err != nil {
		l.registry.Groups[targetIdx].Name = prev
		return err
	}
	return nil
}

// MoveGroup reorders group id before or after targetID, returning true if order changed.
func (l *Library) MoveGroup(id, targetID string, after bool) (bool, error) {
	from, to := -1, -1
	for i, g := range l.registry.Groups {
		if g.ID == id {
			from = i
		}
		if g.ID == targetID {
			to = i
		}
	}
	if from < 0 || to < 0 || from == to {
		return false, nil
	}
	insert := to
	if after {
		insert++
	}
	if from < to {
		insert--
	}
	if from == insert {
		return false, nil
	}

	prev := append([]domain.SkillGroup(nil), l.registry.Groups...)
	moved := l.registry.Groups[from]
	groups := append(l.registry.Groups[:from], l.registry.Groups[from+1:]...)
	groups = append(groups, domain.SkillGroup{})
	copy(groups[insert+1:], groups[insert:])
	groups[insert] = moved
	l.registry.Groups = groups

	if err := l.Save(); err != nil {
		l.registry.Groups = prev
		return false, err
	}
	return true, nil
}

// DeleteGroup removes a skill group, either deleting its member skills or
// moving them back to ungrouped, and returns the affected storage names.
func (l *Library) DeleteGroup(ctx context.Context, id string, deleteSkills bool, extraProjects ...string) ([]string, error) {
	var storageNames []string
	for storage, rec := range l.registry.Skills {
		if rec.GroupID != nil && *rec.GroupID == id {
			storageNames = append(storageNames, rec.EffectiveStorageName())
			_ = storage
		}
	}
	if deleteSkills {
		for _, storage := range storageNames {
			if err := l.RemoveByStorage(ctx, storage, extraProjects...); err != nil {
				return nil, err
			}
		}
	} else {
		stamp := operationStamp()
		for storage, rec := range l.registry.Skills {
			if rec.GroupID != nil && *rec.GroupID == id {
				rec.GroupID = nil
				rec.LastOperatedAt = stamp
				l.registry.Skills[storage] = rec
			}
		}
	}

	kept := make([]domain.SkillGroup, 0, len(l.registry.Groups))
	for _, g := range l.registry.Groups {
		if g.ID != id {
			kept = append(kept, g)
		}
	}
	l.registry.Groups = kept
	if err := l.Save(); err != nil {
		return nil, err
	}
	return storageNames, nil
}

// MoveToGroup assigns a skill (by storage name or display name) to groupID (or ungrouped when nil).
func (l *Library) MoveToGroup(selector string, groupID *string) error {
	if _, ok := l.registry.Skills[selector]; ok {
		return l.MoveToGroupByStorage(selector, groupID)
	}
	rec, err := l.Record(selector)
	if err != nil {
		return err
	}
	return l.MoveToGroupByStorage(rec.EffectiveStorageName(), groupID)
}

// MoveToGroupByStorage assigns storageName to groupID (or ungrouped when nil).
func (l *Library) MoveToGroupByStorage(storageName string, groupID *string) error {
	rec, ok := l.registry.Skills[storageName]
	if !ok {
		return fmt.Errorf("%s: %w", i18n.T("errors.skill_missing"), domain.ErrNotFound)
	}
	if rec.Origin.IsBuiltin() {
		return fmt.Errorf("%s: %w", i18n.T("errors.builtin_position_fixed"), domain.ErrInvalidArgument)
	}
	if groupID != nil && *groupID != "" {
		if !groupIDExists(l.registry.Groups, *groupID) {
			return fmt.Errorf("%s: %w", i18n.T("errors.group_missing"), domain.ErrNotFound)
		}
		v := *groupID
		rec.GroupID = &v
	} else {
		rec.GroupID = nil
	}
	rec.LastOperatedAt = operationStamp()
	l.registry.Skills[storageName] = rec
	return l.Save()
}

func (l *Library) newGroupID() string {
	stamp := operationStamp()
	base := fmt.Sprintf("group-%d", stamp)
	candidate := base
	for suffix := 1; groupIDExists(l.registry.Groups, candidate); suffix++ {
		candidate = fmt.Sprintf("%s-%d", base, suffix)
	}
	return candidate
}

func normalizeGroupName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.group_name_required"), domain.ErrInvalidArgument)
	}
	return trimmed, nil
}
