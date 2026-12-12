package preset

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

type persistedInstallation struct {
	Preset         string                 `json:"preset"`
	Project        string                 `json:"project"`
	Targets        []domain.InstallTarget `json:"targets"`
	Owned          []domain.OwnedLink     `json:"owned"`
	AgentsMdHash   *string                `json:"agents_md_hash,omitempty"`
	GlobalAgentsMd []domain.OwnedAgentsMd `json:"global_agents_md,omitempty"`
	Files          []domain.OwnedFile     `json:"files"`
	CreatedDirs    []string               `json:"created_dirs"`
	SkippedFiles   []string               `json:"skipped_files,omitempty"`
}

func (p persistedInstallation) toDomain() domain.PresetInstallation {
	var hashCopy *string
	if p.AgentsMdHash != nil {
		h := *p.AgentsMdHash
		hashCopy = &h
	}
	return domain.PresetInstallation{
		Preset:         p.Preset,
		Project:        p.Project,
		Targets:        append([]domain.InstallTarget(nil), p.Targets...),
		Owned:          append([]domain.OwnedLink(nil), p.Owned...),
		AgentsMdHash:   hashCopy,
		GlobalAgentsMd: append([]domain.OwnedAgentsMd(nil), p.GlobalAgentsMd...),
		Files:          append([]domain.OwnedFile(nil), p.Files...),
		CreatedDirs:    append([]string(nil), p.CreatedDirs...),
	}
}

type persistedDocument struct {
	Presets       []domain.Preset         `json:"presets"`
	Installations []persistedInstallation `json:"installations"`
}

// Document returns a snapshot of the PresetDocument in domain form.
func (s *Store) Document() domain.PresetDocument {
	presets := make([]domain.Preset, len(s.doc.Presets))
	for i, p := range s.doc.Presets {
		presets[i] = clonePreset(p)
	}
	installs := make([]domain.PresetInstallation, len(s.doc.Installations))
	for i, inst := range s.doc.Installations {
		installs[i] = inst.toDomain()
	}
	return domain.PresetDocument{
		Presets:       presets,
		Installations: installs,
	}
}

// Projects returns every unique project path that has at least one preset installed.
func (s *Store) Projects() []string {
	var out []string
	for _, inst := range s.doc.Installations {
		if !containsString(out, inst.Project) {
			out = append(out, inst.Project)
		}
	}
	return out
}

// Installations returns all installations of a preset.
func (s *Store) Installations(id string) []domain.PresetInstallation {
	var out []domain.PresetInstallation
	for _, inst := range s.doc.Installations {
		if inst.Preset == id {
			out = append(out, inst.toDomain())
		}
	}
	return out
}

// ProjectInstallations returns all preset installations for a project.
func (s *Store) ProjectInstallations(project string) []domain.PresetInstallation {
	key := projectKey(project)
	var out []domain.PresetInstallation
	for _, inst := range s.doc.Installations {
		if inst.Project == key {
			out = append(out, inst.toDomain())
		}
	}
	return out
}

// Installation returns a specific preset installation in a project.
func (s *Store) Installation(id, project string) (domain.PresetInstallation, bool) {
	idx := s.installationIndex(id, projectKey(project))
	if idx < 0 {
		return domain.PresetInstallation{}, false
	}
	return s.doc.Installations[idx].toDomain(), true
}

func (s *Store) findPreset(id string) (*domain.Preset, error) {
	for i := range s.doc.Presets {
		if s.doc.Presets[i].ID == id {
			return &s.doc.Presets[i], nil
		}
	}
	return nil, fmt.Errorf("preset %q: %w", id, domain.ErrNotFound)
}

func (s *Store) installationIndex(id, projKey string) int {
	for i := range s.doc.Installations {
		if s.doc.Installations[i].Preset == id && s.doc.Installations[i].Project == projKey {
			return i
		}
	}
	return -1
}

func (s *Store) validateName(name, currentID string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", fmt.Errorf("preset name is required: %w", domain.ErrInvalidArgument)
	}
	for _, p := range s.doc.Presets {
		if p.Name == trimmed && p.ID != currentID {
			return "", fmt.Errorf("preset %q: %w", trimmed, domain.ErrAlreadyExists)
		}
	}
	return trimmed, nil
}

func (s *Store) uniqueID(name string) string {
	var slugBuilder strings.Builder
	prevDash := true
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			slugBuilder.WriteRune(r)
			prevDash = false
		} else if r >= 'A' && r <= 'Z' {
			slugBuilder.WriteRune(r - 'A' + 'a')
			prevDash = false
		} else if !prevDash {
			slugBuilder.WriteByte('-')
			prevDash = true
		}
	}
	base := strings.Trim(slugBuilder.String(), "-")
	if base == "" {
		base = "preset"
	}
	taken := func(candidate string) bool {
		for _, p := range s.doc.Presets {
			if p.ID == candidate {
				return true
			}
		}
		return false
	}
	if !taken(base) {
		return base
	}
	for idx := 2; ; idx++ {
		candidate := fmt.Sprintf("%s-%d", base, idx)
		if !taken(candidate) {
			return candidate
		}
	}
}

func clonePreset(p domain.Preset) domain.Preset {
	p.Skills = append([]string(nil), p.Skills...)
	return p
}

func projectKey(project string) string {
	return platform.NormalizePath(project)
}

func cleanStoredPath(p string) string {
	p = strings.TrimPrefix(p, `\\?\`)
	return filepath.Clean(p)
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
