package app

import (
	"context"
	"errors"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/effective"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// GlobalProjectPath is the sentinel project selection representing user global scope.
const GlobalProjectPath = "__global__"

// ProjectEntry describes one selectable project (or the global scope entry) in the sidebar.
type ProjectEntry struct {
	Path         string
	Name         string
	IsGlobal     bool
	Tags         []domain.Tag
	LastActivity uint64
}

// ProjectsStore manages project list state, installed skills, broken link inspection,
// project tags, and cancelable asynchronous effective-skill scans.
type ProjectsStore struct {
	root *Store

	Projects             *ui.Signal[[]ProjectEntry]
	SelectedProject      *ui.Signal[string]
	ProjectTags          *ui.Signal[[]domain.Tag]
	FilterTagID          *ui.Signal[domain.TagID]
	InstalledSkills      *ui.Signal[[]domain.ProjectSkill]
	BrokenLinks          *ui.Signal[[]project.BrokenLink]
	EffectiveEstimates   *ui.Signal[[]domain.AgentContextEstimate]
	EffectiveDiagnostics *ui.Signal[[]domain.PluginDiagnostic]
	ScopeView            *ui.Signal[effective.ScopeView]
	SourceFilter         *ui.Signal[effective.SourceFilter]
	Scanning             *ui.Signal[bool]
	LastError            *ui.Signal[string]

	// Shadow state & scan cancellation guarded by mu so background goroutines never
	// touch MyGO signals directly outside Store.Post.
	mu              sync.Mutex
	selectedProject string
	scopeView       effective.ScopeView
	sourceFilter    effective.SourceFilter
	filterTagID     domain.TagID
	scanCancel      context.CancelFunc
	scanSeq         uint64
}

func newProjectsStore(root *Store) *ProjectsStore {
	return &ProjectsStore{
		root:                 root,
		Projects:             ui.NewSignalFunc[[]ProjectEntry](nil, nil),
		SelectedProject:      ui.NewSignal(GlobalProjectPath),
		ProjectTags:          ui.NewSignalFunc[[]domain.Tag](nil, nil),
		FilterTagID:          ui.NewSignal(domain.TagID(0)),
		InstalledSkills:      ui.NewSignalFunc[[]domain.ProjectSkill](nil, nil),
		BrokenLinks:          ui.NewSignalFunc[[]project.BrokenLink](nil, nil),
		EffectiveEstimates:   ui.NewSignalFunc[[]domain.AgentContextEstimate](nil, nil),
		EffectiveDiagnostics: ui.NewSignalFunc[[]domain.PluginDiagnostic](nil, nil),
		ScopeView:            ui.NewSignal(effective.ViewAll),
		SourceFilter:         ui.NewSignal(effective.SourceAll),
		Scanning:             ui.NewSignal(false),
		LastError:            ui.NewSignal(""),
		selectedProject:      GlobalProjectPath,
		scopeView:            effective.ViewAll,
		sourceFilter:         effective.SourceAll,
	}
}

// Refresh reloads the project list, project tags, installed skills, and broken links
// for the currently selected project.
func (p *ProjectsStore) Refresh() error {
	ctx := context.Background()
	p.root.mu.RLock()
	cfg := p.root.cfg.Clone()
	reg := p.root.agents
	homeDir := p.root.homeDir
	dataDir := p.root.dataDir
	p.root.mu.RUnlock()

	p.mu.Lock()
	sel := p.selectedProject
	filterTag := p.filterTagID
	p.mu.Unlock()

	projTags, assignedByProj := p.root.svc.ProjectTagsSnapshot()
	paths := config.ProjectPaths(cfg)
	entries := make([]ProjectEntry, 0, len(paths)+1)
	entries = append(entries, ProjectEntry{
		Path:     GlobalProjectPath,
		Name:     "Global",
		IsGlobal: true,
	})

	selValid := sel == GlobalProjectPath
	for _, projPath := range paths {
		if filterTag != 0 && !p.root.svc.ProjectMatchesTagFilter(projPath, filterTag) {
			continue
		}
		if platform.SamePath(projPath, sel) {
			sel = projPath
			selValid = true
		}
		entries = append(entries, ProjectEntry{
			Path:         projPath,
			Name:         filepath.Base(projPath),
			IsGlobal:     false,
			Tags:         assignedByProj[projPath],
			LastActivity: cfg.ProjectActivity[projPath],
		})
	}
	if !selValid {
		sel = GlobalProjectPath
		p.mu.Lock()
		p.selectedProject = sel
		p.mu.Unlock()
	}

	targetDir := homeDir
	if sel != GlobalProjectPath {
		targetDir = sel
	}
	manifestPath := project.ResolveManifestPath(dataDir)
	installed, _ := project.ListWithManifest(ctx, reg, targetDir, p.root.svc.LibraryDir(), manifestPath)
	broken, _ := project.FindBrokenLinks(ctx, reg, targetDir)

	p.root.Post(func() {
		p.Projects.Set(entries)
		p.ProjectTags.Set(projTags)
		p.SelectedProject.Set(sel)
		p.InstalledSkills.Set(installed)
		p.BrokenLinks.Set(broken)
	})
	return nil
}

// SelectProject selects projectPath (or GlobalProjectPath), reloads installed skills,
// and triggers an asynchronous effective-skill scan.
func (p *ProjectsStore) SelectProject(projectPath string) <-chan error {
	if projectPath == "" {
		projectPath = GlobalProjectPath
	} else if projectPath != GlobalProjectPath {
		projectPath = platform.NormalizePath(projectPath)
	}
	p.mu.Lock()
	p.selectedProject = projectPath
	p.mu.Unlock()

	p.root.Post(func() { p.SelectedProject.Set(projectPath) })
	_ = p.Refresh()
	return p.RefreshEffective()
}

// SetScopeView switches the effective-skill scope filter and triggers a rescan.
func (p *ProjectsStore) SetScopeView(view effective.ScopeView) <-chan error {
	p.mu.Lock()
	p.scopeView = view
	p.mu.Unlock()
	p.root.Post(func() { p.ScopeView.Set(view) })
	return p.RefreshEffective()
}

// SetSourceFilter switches the effective-skill source filter and triggers a rescan.
func (p *ProjectsStore) SetSourceFilter(filter effective.SourceFilter) <-chan error {
	p.mu.Lock()
	p.sourceFilter = filter
	p.mu.Unlock()
	p.root.Post(func() { p.SourceFilter.Set(filter) })
	return p.RefreshEffective()
}

// SetFilterTag filters the visible project list by tagID (0 clears the filter).
func (p *ProjectsStore) SetFilterTag(tagID domain.TagID) error {
	p.mu.Lock()
	p.filterTagID = tagID
	p.mu.Unlock()
	p.root.Post(func() { p.FilterTagID.Set(tagID) })
	return p.Refresh()
}

// CancelEffectiveScan cancels any in-flight effective-skill scan.
func (p *ProjectsStore) CancelEffectiveScan() {
	p.mu.Lock()
	cancel := p.scanCancel
	p.scanCancel = nil
	p.scanSeq++
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	p.root.Post(func() { p.Scanning.Set(false) })
}

// RefreshEffective cancels any running scan and evaluates effective skills asynchronously.
func (p *ProjectsStore) RefreshEffective() <-chan error {
	p.mu.Lock()
	if p.scanCancel != nil {
		p.scanCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.scanCancel = cancel
	p.scanSeq++
	seq := p.scanSeq
	sel := p.selectedProject
	view := p.scopeView
	srcFilter := p.sourceFilter
	p.mu.Unlock()

	return p.root.runAsync(func() error {
		defer cancel()
		p.root.Post(func() {
			p.Scanning.Set(true)
			p.LastError.Set("")
		})

		p.root.mu.RLock()
		eng := p.root.effective
		homeDir := p.root.homeDir
		dataDir := p.root.dataDir
		p.root.mu.RUnlock()
		libDir := p.root.svc.LibraryDir()

		projectDir := ""
		evalView := view
		if sel == GlobalProjectPath {
			evalView = effective.ViewGlobal
		} else {
			projectDir = sel
		}

		res, err := eng.Evaluate(ctx, effective.EvalOptions{
			HomeDir:      homeDir,
			ProjectDir:   projectDir,
			LibraryDir:   libDir,
			ManifestPath: project.ResolveManifestPath(dataDir),
			View:         evalView,
			SourceFilter: srcFilter,
			Parallel:     true,
		})

		p.mu.Lock()
		stale := p.scanSeq != seq
		if !stale {
			p.scanCancel = nil
		}
		p.mu.Unlock()
		if stale {
			return nil
		}

		if err != nil {
			if errors.Is(err, context.Canceled) {
				p.root.Post(func() { p.Scanning.Set(false) })
				return nil
			}
			p.reportError(err)
			p.root.Post(func() { p.Scanning.Set(false) })
			return err
		}

		p.root.Post(func() {
			p.EffectiveEstimates.Set(res.Estimates)
			p.EffectiveDiagnostics.Set(res.Diagnostics)
			p.Scanning.Set(false)
		})
		return nil
	})
}

// AddProject registers projectDir in config.json, selects it, and refreshes state.
func (p *ProjectsStore) AddProject(projectDir string) <-chan error {
	return p.runMutation(func() error {
		canon, err := p.root.svc.AddProject(projectDir)
		if err != nil {
			return err
		}
		p.root.syncFromCore()

		p.mu.Lock()
		p.selectedProject = canon
		p.mu.Unlock()

		if err := p.Refresh(); err != nil {
			return err
		}
		_ = p.root.Skills.Refresh()
		_ = <-p.RefreshEffective()
		return nil
	})
}

// RemoveProject unregisters projectDir from config.json and clears its project tags.
func (p *ProjectsStore) RemoveProject(projectDir string) <-chan error {
	return p.runMutation(func() error {
		norm := platform.NormalizePath(projectDir)
		err := p.root.svc.RemoveProject(norm)
		p.root.syncFromCore()

		stillRemembered := false
		for _, proj := range p.root.svc.RememberedProjects() {
			if platform.SamePath(proj, norm) {
				stillRemembered = true
				break
			}
		}
		if !stillRemembered {
			p.mu.Lock()
			if platform.SamePath(p.selectedProject, norm) {
				p.selectedProject = GlobalProjectPath
			}
			p.mu.Unlock()
		}

		refreshErr := p.Refresh()
		_ = p.root.Skills.Refresh()
		_ = <-p.RefreshEffective()
		if err != nil {
			return err
		}
		return refreshErr
	})
}

// InstallSkill installs storageName into the currently selected project (or global scope).
func (p *ProjectsStore) InstallSkill(storageName string, targets []domain.InstallTarget) <-chan error {
	p.mu.Lock()
	sel := p.selectedProject
	p.mu.Unlock()
	return p.root.Skills.InstallToTargets(storageName, sel, sel == GlobalProjectPath, targets)
}

// UninstallSkill uninstalls storageName from the currently selected project (or global scope).
func (p *ProjectsStore) UninstallSkill(storageName string, targets []domain.InstallTarget) <-chan error {
	p.mu.Lock()
	sel := p.selectedProject
	p.mu.Unlock()
	return p.root.Skills.UninstallFromProject(storageName, sel, sel == GlobalProjectPath, targets)
}

// BatchUninstallSkills removes each item's exact targets from the currently selected project (or global scope).
func (p *ProjectsStore) BatchUninstallSkills(items []ProjectSkillRemoval) <-chan BatchOpResult {
	p.mu.Lock()
	sel := p.selectedProject
	p.mu.Unlock()
	return p.root.Skills.uninstallBatchFromProject(sel, sel == GlobalProjectPath, items)
}

// RemoveInstallation deletes one specific project skill installation (managed or unmanaged).
func (p *ProjectsStore) RemoveInstallation(inst domain.ProjectSkillInstallation) <-chan error {
	return p.runMutation(func() error {
		err := p.root.svc.RemoveInstallation(context.Background(), inst)
		refreshErr := p.Refresh()
		_ = p.root.Skills.Refresh()
		_ = <-p.RefreshEffective()
		if err != nil {
			return err
		}
		return refreshErr
	})
}

// RepairBrokenLinks repairs dangling skill links in the currently selected project
// (or global scope), optionally removing links that cannot be matched to the library.
func (p *ProjectsStore) RepairBrokenLinks(removeUnrepairable bool) <-chan error {
	return p.runMutation(func() error {
		ctx := context.Background()
		p.mu.Lock()
		sel := p.selectedProject
		p.mu.Unlock()

		p.root.mu.RLock()
		homeDir := p.root.homeDir
		p.root.mu.RUnlock()

		targetDir := homeDir
		if sel != GlobalProjectPath {
			targetDir = sel
		}

		_, err := p.root.svc.RepairBrokenLinks(ctx, targetDir, removeUnrepairable)
		refreshErr := p.Refresh()
		_ = p.root.Skills.Refresh()
		_ = <-p.RefreshEffective()
		if err != nil {
			return err
		}
		return refreshErr
	})
}

// CleanBrokenLinks removes all dangling skill links in the currently selected project.
func (p *ProjectsStore) CleanBrokenLinks() <-chan error {
	return p.runMutation(func() error {
		ctx := context.Background()
		p.mu.Lock()
		sel := p.selectedProject
		p.mu.Unlock()

		p.root.mu.RLock()
		homeDir := p.root.homeDir
		p.root.mu.RUnlock()

		targetDir := homeDir
		if sel != GlobalProjectPath {
			targetDir = sel
		}

		_, err := p.root.svc.CleanBrokenLinks(ctx, targetDir)
		refreshErr := p.Refresh()
		_ = p.root.Skills.Refresh()
		_ = <-p.RefreshEffective()
		if err != nil {
			return err
		}
		return refreshErr
	})
}

// CreateProjectTag adds a new tag in the project tag namespace.
func (p *ProjectsStore) CreateProjectTag(name string, parent *domain.TagID) <-chan error {
	return p.runMutation(func() error {
		if _, err := p.root.svc.CreateProjectTag(name, parent); err != nil {
			return err
		}
		return p.Refresh()
	})
}

// ToggleProjectTag toggles tagID assignment for projectDir and persists tags.json.
func (p *ProjectsStore) ToggleProjectTag(projectDir string, tagID domain.TagID) <-chan error {
	return p.runMutation(func() error {
		norm := platform.NormalizePath(projectDir)
		if err := p.root.svc.ToggleProjectTag(norm, tagID); err != nil {
			return err
		}
		return p.Refresh()
	})
}

func (p *ProjectsStore) runMutation(fn func() error) <-chan error {
	return p.root.runAsync(func() error {
		p.root.Post(func() { p.LastError.Set("") })
		if err := fn(); err != nil {
			p.reportError(err)
			return err
		}
		return nil
	})
}

func (p *ProjectsStore) reportError(err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	p.root.Post(func() { p.LastError.Set(msg) })
	p.root.Notify(ToastError, msg, "")
}
