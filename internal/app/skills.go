package app

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/domain"
)

// UngroupedGroupID is the sentinel GroupID filter value for skills without a group.
const UngroupedGroupID = "__ungrouped__"

// SkillInstallFilter restricts the skills list by installation status.
type SkillInstallFilter string

const (
	InstallFilterAll          SkillInstallFilter = "all"
	InstallFilterInstalled    SkillInstallFilter = "installed"
	InstallFilterGlobal       SkillInstallFilter = "global"
	InstallFilterProjects     SkillInstallFilter = "projects"
	InstallFilterNotInstalled SkillInstallFilter = "not_installed"
)

// SkillSortMode controls ordering of SkillsStore.FilteredItems.
type SkillSortMode string

const (
	SkillSortRecent    SkillSortMode = "recent"
	SkillSortName      SkillSortMode = "name"
	SkillSortInstalled SkillSortMode = "installed"
)

// SkillProjectInstall summarizes where one skill is installed inside a project (or global scope)
// along with the resolved enabled agents that can read those installations.
type SkillProjectInstall struct {
	Project    string
	IsGlobal   bool
	Targets    []domain.InstallTarget
	AgentNames []string
	AgentIcons []domain.AgentIcon
}

// SkillDetail holds hydrated detail metadata for the currently selected skill.
type SkillDetail struct {
	Summary           domain.SkillSummary
	TriggerMode       domain.TriggerMode
	InstalledProjects []string
	Installations     []SkillProjectInstall
	Files             []string
	Markdown          string
	Tags              []domain.Tag
	CanUpdate         bool
	CanBindGit        bool
	IsLinked          bool
}

// SkillsStore orchestrates skill library state, filtering, groups, tags, installation,
// and remote/local update operations.
type SkillsStore struct {
	root *Store

	Items               *ui.Signal[[]domain.SkillSummary]
	FilteredItems       *ui.Memo[[]domain.SkillSummary]
	GlobalInstalled     *ui.Signal[map[string]bool]
	Groups              *ui.Signal[[]domain.SkillGroup]
	CollapsedGroups     *ui.Signal[map[string]bool]
	Tags                *ui.Signal[[]domain.Tag]
	TagAssignments      *ui.Signal[map[string][]domain.TagID]
	SearchQuery         *ui.Signal[string]
	GroupID             *ui.Signal[string]
	TagIDs              *ui.Signal[[]domain.TagID]
	InstallFilter       *ui.Signal[SkillInstallFilter]
	UpdateOnly          *ui.Signal[bool]
	SortMode            *ui.Signal[SkillSortMode]
	SelectedStorage     *ui.Signal[string]
	SelectedDetail      *ui.Signal[*SkillDetail]
	CheckingUpdates     *ui.Signal[bool]
	Updating            *ui.Signal[bool]
	UpdateCheckProgress *ui.Signal[source.UpdateCheckProgress]
	UpdateProgress      *ui.Signal[source.UpdateProgress]
	LastError           *ui.Signal[string]

	// Shadow state protected by mu so background goroutines never read MyGO signals directly.
	mu              sync.Mutex
	items           []domain.SkillSummary
	selectedStorage string
	groupFilter     string
}

func newSkillsStore(root *Store) *SkillsStore {
	st := &SkillsStore{
		root:                root,
		Items:               ui.NewSignalFunc[[]domain.SkillSummary](nil, nil),
		GlobalInstalled:     ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil),
		Groups:              ui.NewSignalFunc[[]domain.SkillGroup](nil, nil),
		CollapsedGroups:     ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil),
		Tags:                ui.NewSignalFunc[[]domain.Tag](nil, nil),
		TagAssignments:      ui.NewSignalFunc[map[string][]domain.TagID](map[string][]domain.TagID{}, nil),
		SearchQuery:         ui.NewSignal(""),
		GroupID:             ui.NewSignal(""),
		TagIDs:              ui.NewSignalFunc[[]domain.TagID](nil, slices.Equal),
		InstallFilter:       ui.NewSignal(InstallFilterAll),
		UpdateOnly:          ui.NewSignal(false),
		SortMode:            ui.NewSignal(SkillSortRecent),
		SelectedStorage:     ui.NewSignal(""),
		SelectedDetail:      ui.NewSignalFunc[*SkillDetail](nil, nil),
		CheckingUpdates:     ui.NewSignal(false),
		Updating:            ui.NewSignal(false),
		UpdateCheckProgress: ui.NewSignal(source.UpdateCheckProgress{}),
		UpdateProgress:      ui.NewSignal(source.UpdateProgress{}),
		LastError:           ui.NewSignal(""),
	}
	st.FilteredItems = ui.NewMemoFunc(st.computeFiltered, nil)
	return st
}

func (s *SkillsStore) computeFiltered() []domain.SkillSummary {
	items := s.Items.Get()
	query := strings.TrimSpace(strings.ToLower(s.SearchQuery.Get()))
	groupFilter := s.GroupID.Get()
	tagFilters := s.TagIDs.Get()
	installFilter := s.InstallFilter.Get()
	updateOnly := s.UpdateOnly.Get()
	sortMode := s.SortMode.Get()
	assignments := s.TagAssignments.Get()
	allTags := s.Tags.Get()
	globalMap := s.GlobalInstalled.Get()

	out := make([]domain.SkillSummary, 0, len(items))
	for _, it := range items {
		if updateOnly && !it.Record.UpdateAvailable {
			continue
		}
		isGlobal := globalMap[it.Record.EffectiveStorageName()]
		switch installFilter {
		case InstallFilterInstalled:
			if it.InstalledProjects == 0 && !isGlobal {
				continue
			}
		case InstallFilterGlobal:
			if !isGlobal {
				continue
			}
		case InstallFilterProjects:
			projCount := it.InstalledProjects
			if isGlobal && projCount > 0 {
				projCount--
			}
			if projCount == 0 {
				continue
			}
		case InstallFilterNotInstalled:
			if it.InstalledProjects > 0 || isGlobal {
				continue
			}
		}
		if groupFilter != "" {
			gid := ""
			if it.Record.GroupID != nil {
				gid = *it.Record.GroupID
			}
			if groupFilter == UngroupedGroupID {
				if gid != "" {
					continue
				}
			} else if gid != groupFilter {
				continue
			}
		}
		if len(tagFilters) > 0 {
			storage := it.Record.EffectiveStorageName()
			if !matchesAllTagFilters(assignments[storage], tagFilters, allTags) {
				continue
			}
		}
		if query != "" {
			hay := strings.ToLower(it.Record.Name + "\n" + it.DisplayDescription() + "\n" + it.Record.EffectiveStorageName())
			if !strings.Contains(hay, query) {
				continue
			}
		}
		out = append(out, it)
	}

	sortSkillSummaries(out, sortMode)
	return out
}

func matchesAllTagFilters(assigned []domain.TagID, filters []domain.TagID, allTags []domain.Tag) bool {
	if len(assigned) == 0 {
		return false
	}
	for _, want := range filters {
		matched := false
		for _, got := range assigned {
			if got == want {
				matched = true
				break
			}
			for _, t := range allTags {
				if t.ID == got && t.Parent != nil && *t.Parent == want {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func sortSkillSummaries(items []domain.SkillSummary, mode SkillSortMode) {
	sort.SliceStable(items, func(i, j int) bool {
		bi := items[i].Record.Origin.IsBuiltin()
		bj := items[j].Record.Origin.IsBuiltin()
		if bi != bj {
			return bi
		}
		switch mode {
		case SkillSortName:
			return strings.ToLower(items[i].Record.Name) < strings.ToLower(items[j].Record.Name)
		case SkillSortInstalled:
			if items[i].InstalledProjects != items[j].InstalledProjects {
				return items[i].InstalledProjects > items[j].InstalledProjects
			}
			return strings.ToLower(items[i].Record.Name) < strings.ToLower(items[j].Record.Name)
		default: // SkillSortRecent
			if items[i].Record.LastOperatedAt != items[j].Record.LastOperatedAt {
				return items[i].Record.LastOperatedAt > items[j].Record.LastOperatedAt
			}
			return strings.ToLower(items[i].Record.Name) < strings.ToLower(items[j].Record.Name)
		}
	})
}

// Refresh reloads skill summaries, groups, collapsed state, skill tags, and selected detail.
func (s *SkillsStore) Refresh() error {
	ctx := context.Background()
	s.root.mu.RLock()
	lib := s.root.lib
	tagStore := s.root.tags
	cfg := s.root.cfg
	s.root.mu.RUnlock()

	summaries, err := lib.ListSummaries(ctx)
	if err != nil {
		return err
	}
	groups := lib.Groups()
	collapsed := make(map[string]bool, len(cfg.CollapsedSkillGroups))
	for _, gid := range cfg.CollapsedSkillGroups {
		collapsed[gid] = true
	}

	skillTags := tagStore.Skills.Tags()
	tagState := tagStore.Skills.State()
	assignments := make(map[string][]domain.TagID, len(tagState.Assignments))
	for k, ids := range tagState.Assignments {
		assignments[k] = append([]domain.TagID(nil), ids...)
	}

	s.mu.Lock()
	s.items = append([]domain.SkillSummary(nil), summaries...)
	selStorage := s.selectedStorage
	s.mu.Unlock()

	if selStorage == "" && len(summaries) > 0 {
		selStorage = defaultSelectedSkillStorage(summaries)
		s.mu.Lock()
		s.selectedStorage = selStorage
		s.mu.Unlock()
	}

	var detail *SkillDetail
	if selStorage != "" {
		if d := s.buildDetail(ctx, summaries, selStorage); d != nil {
			detail = d
		} else if len(summaries) > 0 {
			selStorage = defaultSelectedSkillStorage(summaries)
			detail = s.buildDetail(ctx, summaries, selStorage)
			s.mu.Lock()
			s.selectedStorage = selStorage
			s.mu.Unlock()
		} else {
			selStorage = ""
			s.mu.Lock()
			s.selectedStorage = ""
			s.mu.Unlock()
		}
	}

	globalMap := s.computeGlobalInstalled(ctx, summaries)

	s.root.Post(func() {
		s.Items.Set(summaries)
		s.GlobalInstalled.Set(globalMap)
		s.Groups.Set(groups)
		s.CollapsedGroups.Set(collapsed)
		s.Tags.Set(skillTags)
		s.TagAssignments.Set(assignments)
		s.SelectedStorage.Set(selStorage)
		s.SelectedDetail.Set(detail)
	})
	return nil
}

func defaultSelectedSkillStorage(summaries []domain.SkillSummary) string {
	for _, it := range summaries {
		if it.Record.Origin.IsBuiltin() {
			return it.Record.EffectiveStorageName()
		}
	}
	if len(summaries) > 0 {
		return summaries[0].Record.EffectiveStorageName()
	}
	return ""
}

func (s *SkillsStore) computeGlobalInstalled(ctx context.Context, summaries []domain.SkillSummary) map[string]bool {
	s.root.mu.RLock()
	reg := s.root.agents
	lib := s.root.lib
	homeDir := s.root.homeDir
	s.root.mu.RUnlock()

	out := make(map[string]bool, len(summaries))
	if reg == nil || lib == nil || homeDir == "" {
		return out
	}
	installed, err := project.List(ctx, reg, homeDir, lib.LibraryDir())
	if err != nil {
		return out
	}
	byName := make(map[string]bool, len(installed))
	for _, ps := range installed {
		if len(ps.Installations) > 0 {
			byName[ps.Name] = true
		}
	}
	for _, sm := range summaries {
		if byName[sm.Record.Name] {
			out[sm.Record.EffectiveStorageName()] = true
		}
	}
	return out
}

func (s *SkillsStore) buildDetail(ctx context.Context, summaries []domain.SkillSummary, storage string) *SkillDetail {
	var found *domain.SkillSummary
	for i := range summaries {
		if summaries[i].Record.EffectiveStorageName() == storage {
			cp := summaries[i]
			found = &cp
			break
		}
	}
	if found == nil {
		return nil
	}

	s.root.mu.RLock()
	lib := s.root.lib
	reg := s.root.agents
	tagStore := s.root.tags
	cfg := s.root.cfg
	homeDir := s.root.homeDir
	s.root.mu.RUnlock()

	candidates := append([]string{homeDir}, config.ProjectPaths(cfg)...)
	installed := project.ProjectsWithSkill(ctx, reg, candidates, found.Path, found.Record.Name)
	installations := buildSkillProjectInstalls(ctx, reg, lib.LibraryDir(), homeDir, installed, found.Record.Name)
	files, _ := lib.FilesByStorage(storage)
	md, _ := lib.ReadFileByStorage(storage, "SKILL.md")

	return &SkillDetail{
		Summary:           *found,
		TriggerMode:       lib.TriggerMode(storage),
		InstalledProjects: installed,
		Installations:     installations,
		Files:             files,
		Markdown:          md,
		Tags:              tagStore.Skills.AssignedTags(storage),
		CanUpdate:         source.CanUpdate(lib, found.Record),
		CanBindGit:        domain.CanBindGitRepo(found.Record),
		IsLinked:          lib.IsLinkedSource(storage),
	}
}

// Select sets the active skill by storage name and hydrates SelectedDetail.
func (s *SkillsStore) Select(storageName string) {
	s.mu.Lock()
	items := append([]domain.SkillSummary(nil), s.items...)
	s.mu.Unlock()

	detail := s.buildDetail(context.Background(), items, storageName)
	if detail == nil {
		storageName = ""
	}
	s.mu.Lock()
	s.selectedStorage = storageName
	s.mu.Unlock()

	s.root.Post(func() {
		s.SelectedStorage.Set(storageName)
		s.SelectedDetail.Set(detail)
	})
}

// SetSearchQuery updates the search query filter.
func (s *SkillsStore) SetSearchQuery(q string) { s.root.Post(func() { s.SearchQuery.Set(q) }) }

// SetGroupID filters skills by group ID ("" = all, UngroupedGroupID = ungrouped).
func (s *SkillsStore) SetGroupID(id string) {
	s.mu.Lock()
	s.groupFilter = id
	s.mu.Unlock()
	s.root.Post(func() { s.GroupID.Set(id) })
}

// SetTagIDs replaces the active tag filter list.
func (s *SkillsStore) SetTagIDs(ids []domain.TagID) {
	cp := append([]domain.TagID(nil), ids...)
	s.root.Post(func() { s.TagIDs.Set(cp) })
}

// ToggleFilterTag adds or removes tagID from the active tag filter.
func (s *SkillsStore) ToggleFilterTag(tagID domain.TagID) {
	s.root.Post(func() {
		cur := s.TagIDs.Peek()
		idx := slices.Index(cur, tagID)
		if idx >= 0 {
			next := append([]domain.TagID(nil), cur[:idx]...)
			next = append(next, cur[idx+1:]...)
			s.TagIDs.Set(next)
			return
		}
		next := append(append([]domain.TagID(nil), cur...), tagID)
		s.TagIDs.Set(next)
	})
}

// SetInstallFilter updates the installation filter.
func (s *SkillsStore) SetInstallFilter(f SkillInstallFilter) {
	s.root.Post(func() { s.InstallFilter.Set(f) })
}

// SetUpdateOnly toggles showing only skills with available updates.
func (s *SkillsStore) SetUpdateOnly(only bool) { s.root.Post(func() { s.UpdateOnly.Set(only) }) }

// SetSortMode updates the sort order of FilteredItems.
func (s *SkillsStore) SetSortMode(mode SkillSortMode) { s.root.Post(func() { s.SortMode.Set(mode) }) }

// ClearFilters resets all search, group, tag, install, and update filters.
func (s *SkillsStore) ClearFilters() {
	s.mu.Lock()
	s.groupFilter = ""
	s.mu.Unlock()
	s.root.Post(func() {
		s.SearchQuery.Set("")
		s.GroupID.Set("")
		s.TagIDs.Set(nil)
		s.InstallFilter.Set(InstallFilterAll)
		s.UpdateOnly.Set(false)
	})
}
