package preset

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

const (
	presetsFileName = "presets.json"
	agentsMDName    = "AGENTS.md"
)

// SkillLinker decouples preset sync from the project/library link implementation.
type SkillLinker interface {
	InstallToProject(ctx context.Context, project string, skill domain.SkillSummary, targets []domain.InstallTarget) error
	RemoveFromProject(ctx context.Context, project string, skill domain.SkillSummary, targets []domain.InstallTarget) error
	HasSkill(ctx context.Context, project string, skill domain.SkillSummary, target domain.InstallTarget) bool
}

// FileDecisions maps preset-relative slash paths to user conflict resolutions.
type FileDecisions map[string]domain.FileConflictDecision

// SkillFailure records one non-fatal skill link error during preset sync or uninstall.
type SkillFailure struct {
	Skill string
	Error string
}

// SyncReport summarizes skill link changes performed during install/sync/uninstall.
type SyncReport struct {
	Installed int
	Removed   int
	Failures  []SkillFailure
}

// Store manages presets.json and <dataDir>/presets/<id>/ instruction files.
type Store struct {
	dataDir string
	homeDir string
	agents  *agent.Registry
	linker  SkillLinker
	doc     persistedDocument
}

// Open loads (or initializes) presets.json from dataDir.
func Open(dataDir string, agents *agent.Registry, linker SkillLinker) (*Store, error) {
	if dataDir == "" {
		return nil, fmt.Errorf("dataDir is required: %w", domain.ErrInvalidArgument)
	}
	path := filepath.Join(dataDir, presetsFileName)
	var doc persistedDocument
	if err := platform.LoadJSON(path, &doc); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("load %s: %w", path, err)
		}
		doc = persistedDocument{
			Presets:       []domain.Preset{},
			Installations: []persistedInstallation{},
		}
	}
	if doc.Presets == nil {
		doc.Presets = []domain.Preset{}
	}
	if doc.Installations == nil {
		doc.Installations = []persistedInstallation{}
	}
	for i := range doc.Installations {
		inst := &doc.Installations[i]
		inst.Project = cleanStoredPath(inst.Project)
		if inst.Targets == nil {
			inst.Targets = []domain.InstallTarget{}
		}
		if inst.Owned == nil {
			inst.Owned = []domain.OwnedLink{}
		}
		if inst.Files == nil {
			inst.Files = []domain.OwnedFile{}
		}
		if inst.CreatedDirs == nil {
			inst.CreatedDirs = []string{}
		}
		for j := range inst.GlobalAgentsMd {
			inst.GlobalAgentsMd[j].Path = cleanStoredPath(inst.GlobalAgentsMd[j].Path)
		}
	}
	return &Store{
		dataDir: filepath.Clean(dataDir),
		agents:  agents,
		linker:  linker,
		doc:     doc,
	}, nil
}

// WithHomeDir overrides the resolved user home directory (useful in tests).
func (s *Store) WithHomeDir(homeDir string) *Store {
	s.homeDir = filepath.Clean(homeDir)
	return s
}

func (s *Store) resolveHome() (string, error) {
	if s.homeDir != "" {
		return s.homeDir, nil
	}
	return platform.UserHome()
}

func (s *Store) isHome(project string) bool {
	home, err := s.resolveHome()
	if err != nil || home == "" {
		return false
	}
	return projectKey(home) == projectKey(project)
}

func (s *Store) normalizeForSave() {
	if s.doc.Presets == nil {
		s.doc.Presets = []domain.Preset{}
	}
	for i := range s.doc.Presets {
		if s.doc.Presets[i].Skills == nil {
			s.doc.Presets[i].Skills = []string{}
		}
	}
	if s.doc.Installations == nil {
		s.doc.Installations = []persistedInstallation{}
	}
	for i := range s.doc.Installations {
		inst := &s.doc.Installations[i]
		if inst.Targets == nil {
			inst.Targets = []domain.InstallTarget{}
		}
		if inst.Owned == nil {
			inst.Owned = []domain.OwnedLink{}
		}
		if inst.Files == nil {
			inst.Files = []domain.OwnedFile{}
		}
		if inst.CreatedDirs == nil {
			inst.CreatedDirs = []string{}
		}
	}
}

func (s *Store) save() error {
	s.normalizeForSave()
	return platform.SaveJSON(filepath.Join(s.dataDir, presetsFileName), s.doc)
}

func (s *Store) presetDir(id string) string {
	return filepath.Join(s.dataDir, "presets", id)
}

// List returns all presets in display order.
func (s *Store) List() []domain.Preset {
	out := make([]domain.Preset, len(s.doc.Presets))
	for i, p := range s.doc.Presets {
		out[i] = clonePreset(p)
	}
	return out
}

// Get returns a preset by exact ID.
func (s *Store) Get(id string) (domain.Preset, error) {
	p, err := s.findPreset(id)
	if err != nil {
		return domain.Preset{}, err
	}
	return clonePreset(*p), nil
}

// Resolve resolves a preset by exact ID first, then by unique name.
func (s *Store) Resolve(selector string) (domain.Preset, error) {
	for _, p := range s.doc.Presets {
		if p.ID == selector {
			return clonePreset(p), nil
		}
	}
	var matches []domain.Preset
	for _, p := range s.doc.Presets {
		if p.Name == selector {
			matches = append(matches, clonePreset(p))
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return domain.Preset{}, fmt.Errorf("preset %q: %w", selector, domain.ErrNotFound)
	default:
		return domain.Preset{}, fmt.Errorf("preset %q is ambiguous: %w", selector, domain.ErrInvalidArgument)
	}
}

// Create creates a new preset with a unique slug ID and persists presets.json.
func (s *Store) Create(name string) (domain.Preset, error) {
	trimmed, err := s.validateName(name, "")
	if err != nil {
		return domain.Preset{}, err
	}
	p := domain.Preset{
		ID:        s.uniqueID(trimmed),
		Name:      trimmed,
		Skills:    []string{},
		CreatedAt: uint64(time.Now().UnixMilli()),
	}
	s.doc.Presets = append(s.doc.Presets, p)
	if err := s.save(); err != nil {
		return domain.Preset{}, err
	}
	return clonePreset(p), nil
}

// Rename updates a preset's display name.
func (s *Store) Rename(id, name string) error {
	trimmed, err := s.validateName(name, id)
	if err != nil {
		return err
	}
	p, err := s.findPreset(id)
	if err != nil {
		return err
	}
	p.Name = trimmed
	return s.save()
}

// Delete uninstalls a preset from every project it is installed in, then removes
// its metadata and <dataDir>/presets/<id>/ directory.
func (s *Store) Delete(ctx context.Context, id string, skills []domain.SkillSummary) (SyncReport, error) {
	if _, err := s.findPreset(id); err != nil {
		return SyncReport{}, err
	}
	var report SyncReport
	var projects []string
	for _, inst := range s.doc.Installations {
		if inst.Preset == id {
			projects = append(projects, inst.Project)
		}
	}
	for _, proj := range projects {
		partial, err := s.Uninstall(ctx, id, proj, skills)
		if err != nil {
			return report, err
		}
		report.Removed += partial.Removed
		report.Failures = append(report.Failures, partial.Failures...)
	}

	filtered := s.doc.Presets[:0]
	for _, p := range s.doc.Presets {
		if p.ID != id {
			filtered = append(filtered, p)
		}
	}
	s.doc.Presets = filtered

	dir := s.presetDir(id)
	if err := os.RemoveAll(dir); err != nil {
		return report, fmt.Errorf("remove preset dir %s: %w", dir, err)
	}
	if err := s.save(); err != nil {
		return report, err
	}
	return report, nil
}

// AddSkills appends library skill storage names to a preset without duplicates.
func (s *Store) AddSkills(id string, storageNames []string) error {
	p, err := s.findPreset(id)
	if err != nil {
		return err
	}
	for _, name := range storageNames {
		if name == "" || containsString(p.Skills, name) {
			continue
		}
		p.Skills = append(p.Skills, name)
	}
	return s.save()
}

// RemoveSkills removes library skill storage names from a preset.
func (s *Store) RemoveSkills(id string, storageNames []string) error {
	p, err := s.findPreset(id)
	if err != nil {
		return err
	}
	drop := make(map[string]bool, len(storageNames))
	for _, n := range storageNames {
		drop[n] = true
	}
	kept := make([]string, 0, len(p.Skills))
	for _, existing := range p.Skills {
		if !drop[existing] {
			kept = append(kept, existing)
		}
	}
	p.Skills = kept
	return s.save()
}

// ReorderSkills sets the display order of skills in a preset. Only existing
// skills are reordered; any existing skills omitted from ordered are appended
// in their original relative order.
func (s *Store) ReorderSkills(id string, ordered []string) error {
	p, err := s.findPreset(id)
	if err != nil {
		return err
	}
	existing := make(map[string]bool, len(p.Skills))
	for _, n := range p.Skills {
		existing[n] = true
	}
	next := make([]string, 0, len(p.Skills))
	added := make(map[string]bool, len(p.Skills))
	for _, n := range ordered {
		if existing[n] && !added[n] {
			next = append(next, n)
			added[n] = true
		}
	}
	for _, n := range p.Skills {
		if !added[n] {
			next = append(next, n)
		}
	}
	p.Skills = next
	return s.save()
}

// ForgetSkill removes a deleted library skill from all presets and owned link records.
func (s *Store) ForgetSkill(storageName string) error {
	changed := false
	for i := range s.doc.Presets {
		p := &s.doc.Presets[i]
		kept := p.Skills[:0]
		for _, n := range p.Skills {
			if n == storageName {
				changed = true
				continue
			}
			kept = append(kept, n)
		}
		p.Skills = kept
	}
	for i := range s.doc.Installations {
		inst := &s.doc.Installations[i]
		kept := inst.Owned[:0]
		for _, link := range inst.Owned {
			if link.Skill == storageName {
				changed = true
				continue
			}
			kept = append(kept, link)
		}
		inst.Owned = kept
	}
	if !changed {
		return nil
	}
	return s.save()
}
