package tags

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// FileName is the persisted tag store filename inside the Kitter data directory.
const FileName = "tags.json"

// Store manages both skill and project hierarchical tags backed by tags.json.
type Store struct {
	dataDir  string
	Skills   *TagSet
	Projects *TagSet
}

// Load opens <dataDir>/tags.json. Missing files initialize empty tag sets.
func Load(dataDir string) (*Store, error) {
	if dataDir == "" {
		return nil, fmt.Errorf("dataDir is empty: %w", domain.ErrInvalidArgument)
	}
	path := filepath.Join(dataDir, FileName)
	var doc domain.TagDocument
	if err := platform.LoadJSON(path, &doc); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return &Store{
		dataDir:  dataDir,
		Skills:   NewTagSet(doc.Skills),
		Projects: NewTagSet(doc.Projects),
	}, nil
}

// LoadDefault opens tags.json from platform.ResolveDataDir().
func LoadDefault() (*Store, error) {
	return Load(platform.ResolveDataDir())
}

// Document returns a snapshot of the persisted domain.TagDocument.
func (s *Store) Document() domain.TagDocument {
	return domain.TagDocument{
		Skills:   s.Skills.State(),
		Projects: s.Projects.State(),
	}
}

// Save atomically persists both tag sets to <dataDir>/tags.json.
func (s *Store) Save() error {
	return SaveTo(s.dataDir, s.Document())
}

// SaveTo atomically writes doc to <dataDir>/tags.json.
func SaveTo(dataDir string, doc domain.TagDocument) error {
	if dataDir == "" {
		return fmt.Errorf("dataDir is empty: %w", domain.ErrInvalidArgument)
	}
	normalizeTagState(&doc.Skills)
	normalizeTagState(&doc.Projects)
	return platform.SaveJSON(filepath.Join(dataDir, FileName), &doc)
}

func cloneTag(t domain.Tag) domain.Tag {
	cp := t
	if t.Parent != nil {
		v := *t.Parent
		cp.Parent = &v
	}
	return cp
}

func cloneTagState(st domain.TagState) domain.TagState {
	out := domain.TagState{
		NextID:      st.NextID,
		Tags:        make([]domain.Tag, len(st.Tags)),
		Assignments: make(map[string][]domain.TagID, len(st.Assignments)),
	}
	for i, t := range st.Tags {
		out.Tags[i] = cloneTag(t)
	}
	for k, ids := range st.Assignments {
		cp := make([]domain.TagID, len(ids))
		copy(cp, ids)
		out.Assignments[k] = cp
	}
	return out
}

func normalizeTagState(st *domain.TagState) {
	if st.Tags == nil {
		st.Tags = []domain.Tag{}
	}
	if st.Assignments == nil {
		st.Assignments = map[string][]domain.TagID{}
	}
	for k, ids := range st.Assignments {
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		st.Assignments[k] = dedupTagIDs(ids)
	}
}

func dedupTagIDs(in []domain.TagID) []domain.TagID {
	if len(in) <= 1 {
		return in
	}
	out := in[:1]
	for _, id := range in[1:] {
		if id != out[len(out)-1] {
			out = append(out, id)
		}
	}
	return out
}
