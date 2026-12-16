package tags

import (
	"fmt"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

// TagSet manages a two-level hierarchy of tags and item assignments for one scope.
type TagSet struct {
	state domain.TagState
}

// NewTagSet constructs a TagSet from a persisted domain.TagState.
func NewTagSet(state domain.TagState) *TagSet {
	cp := cloneTagState(state)
	normalizeTagState(&cp)
	return &TagSet{state: cp}
}

// State returns a deep copy of the underlying domain.TagState.
func (ts *TagSet) State() domain.TagState {
	return cloneTagState(ts.state)
}

// Tags returns all tags in their display order.
func (ts *TagSet) Tags() []domain.Tag {
	out := make([]domain.Tag, len(ts.state.Tags))
	for i, t := range ts.state.Tags {
		out[i] = cloneTag(t)
	}
	return out
}

// Tag returns the tag with the given ID.
func (ts *TagSet) Tag(id domain.TagID) (domain.Tag, bool) {
	for _, t := range ts.state.Tags {
		if t.ID == id {
			return cloneTag(t), true
		}
	}
	return domain.Tag{}, false
}

// Roots returns all top-level tags in display order.
func (ts *TagSet) Roots() []domain.Tag {
	var out []domain.Tag
	for _, t := range ts.state.Tags {
		if t.Parent == nil {
			out = append(out, cloneTag(t))
		}
	}
	return out
}

// Children returns all child tags under parent in display order.
func (ts *TagSet) Children(parent domain.TagID) []domain.Tag {
	var out []domain.Tag
	for _, t := range ts.state.Tags {
		if t.Parent != nil && *t.Parent == parent {
			out = append(out, cloneTag(t))
		}
	}
	return out
}

// Add creates a root tag (parent == nil) or child tag (max depth 2).
func (ts *TagSet) Add(name string, parent *domain.TagID) (domain.TagID, error) {
	normalized, err := normalizeTagName(name)
	if err != nil {
		return 0, err
	}
	if parent != nil {
		parentTag, ok := ts.Tag(*parent)
		if !ok {
			return 0, fmt.Errorf("%s: %w", i18n.T("errors.parent_tag_missing"), domain.ErrNotFound)
		}
		if parentTag.Parent != nil {
			return 0, fmt.Errorf("%s: %w", i18n.T("errors.tag_depth_exceeded"), domain.ErrInvalidArgument)
		}
	}
	if ts.siblingNameExists(normalized, parent, 0) {
		return 0, fmt.Errorf("%s: %w", i18n.T("errors.tag_duplicate"), domain.ErrAlreadyExists)
	}
	ts.state.NextID++
	id := ts.state.NextID
	var parentCopy *domain.TagID
	if parent != nil {
		v := *parent
		parentCopy = &v
	}
	ts.state.Tags = append(ts.state.Tags, domain.Tag{
		ID:     id,
		Name:   normalized,
		Parent: parentCopy,
	})
	return id, nil
}

// Rename changes a tag's name while enforcing sibling uniqueness.
func (ts *TagSet) Rename(id domain.TagID, name string) error {
	normalized, err := normalizeTagName(name)
	if err != nil {
		return err
	}
	idx := ts.tagIndex(id)
	if idx < 0 {
		return fmt.Errorf("%s: %w", i18n.T("errors.tag_missing"), domain.ErrNotFound)
	}
	if ts.siblingNameExists(normalized, ts.state.Tags[idx].Parent, id) {
		return fmt.Errorf("%s: %w", i18n.T("errors.tag_duplicate"), domain.ErrAlreadyExists)
	}
	ts.state.Tags[idx].Name = normalized
	return nil
}

// Delete removes a tag, any child tags under it, and all assignments referencing them.
func (ts *TagSet) Delete(id domain.TagID) {
	removed := map[domain.TagID]bool{id: true}
	for _, child := range ts.Children(id) {
		removed[child.ID] = true
	}
	kept := make([]domain.Tag, 0, len(ts.state.Tags))
	for _, t := range ts.state.Tags {
		if !removed[t.ID] {
			kept = append(kept, t)
		}
	}
	ts.state.Tags = kept

	for item, ids := range ts.state.Assignments {
		next := make([]domain.TagID, 0, len(ids))
		for _, tid := range ids {
			if !removed[tid] {
				next = append(next, tid)
			}
		}
		if len(next) == 0 {
			delete(ts.state.Assignments, item)
		} else {
			ts.state.Assignments[item] = next
		}
	}
}

// MoveBefore reorders id directly before targetID within the same parent level.
func (ts *TagSet) MoveBefore(id, targetID domain.TagID) bool {
	return ts.moveRelative(id, targetID, false)
}

// MoveAfter reorders id directly after targetID within the same parent level.
func (ts *TagSet) MoveAfter(id, targetID domain.TagID) bool {
	return ts.moveRelative(id, targetID, true)
}

func (ts *TagSet) moveRelative(id, targetID domain.TagID, after bool) bool {
	if id == targetID {
		return false
	}
	srcIdx := ts.tagIndex(id)
	tgtIdx := ts.tagIndex(targetID)
	if srcIdx < 0 || tgtIdx < 0 {
		return false
	}
	if !sameParent(ts.state.Tags[srcIdx].Parent, ts.state.Tags[tgtIdx].Parent) {
		return false
	}
	moved := ts.state.Tags[srcIdx]
	ts.state.Tags = append(ts.state.Tags[:srcIdx], ts.state.Tags[srcIdx+1:]...)
	if srcIdx < tgtIdx {
		tgtIdx--
	}
	insertIdx := tgtIdx
	if after {
		insertIdx++
	}
	if insertIdx > len(ts.state.Tags) {
		insertIdx = len(ts.state.Tags)
	}
	ts.state.Tags = append(ts.state.Tags, domain.Tag{})
	copy(ts.state.Tags[insertIdx+1:], ts.state.Tags[insertIdx:])
	ts.state.Tags[insertIdx] = moved
	return true
}

// Assign attaches tagID to item (clearing parent or children to keep assignments minimal).
func (ts *TagSet) Assign(item string, tagID domain.TagID) bool {
	return ts.SetAssignment(item, tagID, true)
}

// Unassign removes tagID from item.
func (ts *TagSet) Unassign(item string, tagID domain.TagID) bool {
	return ts.SetAssignment(item, tagID, false)
}

// ToggleAssignment flips the assignment of tagID for item and returns the new state.
func (ts *TagSet) ToggleAssignment(item string, tagID domain.TagID) bool {
	next := !ts.IsAssigned(item, tagID)
	ts.SetAssignment(item, tagID, next)
	return next
}

// SetAssignment sets whether item has tagID assigned and returns true if changed.
func (ts *TagSet) SetAssignment(item string, tagID domain.TagID, assigned bool) bool {
	tag, ok := ts.Tag(tagID)
	if !ok {
		return false
	}
	current := ts.state.Assignments[item]
	set := make(map[domain.TagID]bool, len(current)+1)
	for _, id := range current {
		set[id] = true
	}

	var changed bool
	if assigned {
		if !set[tagID] {
			set[tagID] = true
			changed = true
		}
		if tag.Parent != nil {
			if set[*tag.Parent] {
				delete(set, *tag.Parent)
				changed = true
			}
		} else {
			for _, child := range ts.Children(tagID) {
				if set[child.ID] {
					delete(set, child.ID)
					changed = true
				}
			}
		}
	} else {
		if set[tagID] {
			delete(set, tagID)
			changed = true
		}
	}

	if len(set) == 0 {
		delete(ts.state.Assignments, item)
	} else {
		next := make([]domain.TagID, 0, len(set))
		for id := range set {
			next = append(next, id)
		}
		sort.Slice(next, func(i, j int) bool { return next[i] < next[j] })
		ts.state.Assignments[item] = next
	}
	return changed
}

// IsAssigned reports whether item is directly assigned to tagID.
func (ts *TagSet) IsAssigned(item string, tagID domain.TagID) bool {
	for _, id := range ts.state.Assignments[item] {
		if id == tagID {
			return true
		}
	}
	return false
}

// AssignedTags returns the tags directly assigned to item in display order.
func (ts *TagSet) AssignedTags(item string) []domain.Tag {
	ids := ts.state.Assignments[item]
	if len(ids) == 0 {
		return nil
	}
	set := make(map[domain.TagID]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	var out []domain.Tag
	for _, t := range ts.state.Tags {
		if set[t.ID] {
			out = append(out, cloneTag(t))
		}
	}
	return out
}

// Path returns "parent/name" for child tags or "name" for root tags.
func (ts *TagSet) Path(id domain.TagID) (string, bool) {
	tag, ok := ts.Tag(id)
	if !ok {
		return "", false
	}
	if tag.Parent != nil {
		if parent, ok := ts.Tag(*tag.Parent); ok {
			return parent.Name + "/" + tag.Name, true
		}
	}
	return tag.Name, true
}

// FindPath resolves a tag ID by its case-insensitive path (ignoring leading '#').
func (ts *TagSet) FindPath(path string) (domain.TagID, bool) {
	clean := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(path), "#"))
	for _, t := range ts.state.Tags {
		if p, ok := ts.Path(t.ID); ok && strings.EqualFold(p, clean) {
			return t.ID, true
		}
	}
	return 0, false
}

// Count returns how many distinct items match id (including child tags for a root tag).
func (ts *TagSet) Count(id domain.TagID) int {
	tag, ok := ts.Tag(id)
	if !ok {
		return 0
	}
	desc := make(map[domain.TagID]bool)
	if tag.Parent == nil {
		for _, child := range ts.Children(id) {
			desc[child.ID] = true
		}
	}
	count := 0
	for _, assigned := range ts.state.Assignments {
		for _, tid := range assigned {
			if tid == id || desc[tid] {
				count++
				break
			}
		}
	}
	return count
}

// MatchesFilter reports whether item has filter assigned (or a child of filter if filter is a root tag).
func (ts *TagSet) MatchesFilter(item string, filter domain.TagID) bool {
	assigned := ts.state.Assignments[item]
	if len(assigned) == 0 {
		return false
	}
	set := make(map[domain.TagID]bool, len(assigned))
	for _, tid := range assigned {
		if tid == filter {
			return true
		}
		set[tid] = true
	}
	tag, ok := ts.Tag(filter)
	if !ok || tag.Parent != nil {
		return false
	}
	for _, child := range ts.Children(filter) {
		if set[child.ID] {
			return true
		}
	}
	return false
}

// FilterItems returns the subset of items matching filter, preserving order.
func (ts *TagSet) FilterItems(items []string, filter domain.TagID) []string {
	var out []string
	for _, item := range items {
		if ts.MatchesFilter(item, filter) {
			out = append(out, item)
		}
	}
	return out
}

// RemoveItem deletes all tag assignments for item.
func (ts *TagSet) RemoveItem(item string) {
	delete(ts.state.Assignments, item)
}

// RenameItem moves tag assignments from oldItem to newItem.
func (ts *TagSet) RenameItem(oldItem, newItem string) {
	if oldItem == newItem {
		return
	}
	if ids, ok := ts.state.Assignments[oldItem]; ok {
		ts.state.Assignments[newItem] = append([]domain.TagID(nil), ids...)
		delete(ts.state.Assignments, oldItem)
	}
}

func (ts *TagSet) tagIndex(id domain.TagID) int {
	for i, t := range ts.state.Tags {
		if t.ID == id {
			return i
		}
	}
	return -1
}

func (ts *TagSet) siblingNameExists(name string, parent *domain.TagID, except domain.TagID) bool {
	for _, t := range ts.state.Tags {
		if t.ID == except {
			continue
		}
		if sameParent(t.Parent, parent) && strings.EqualFold(t.Name, name) {
			return true
		}
	}
	return false
}

func normalizeTagName(name string) (string, error) {
	cleaned := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(name), "#"))
	if cleaned == "" {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.tag_name_required"), domain.ErrInvalidArgument)
	}
	if strings.ContainsRune(cleaned, '/') {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.tag_name_invalid"), domain.ErrInvalidArgument)
	}
	return cleaned, nil
}

func sameParent(a, b *domain.TagID) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
