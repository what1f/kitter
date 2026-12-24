package app

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

// PresetProjectSync pairs a preset installation with its computed sync status.
type PresetProjectSync struct {
	Installation domain.PresetInstallation
	Status       domain.PresetStatus
	Err          string
}

// PendingConflict represents unresolved file conflicts waiting for user overwrite/skip decisions.
type PendingConflict struct {
	PresetID  string
	Project   string
	Paths     []string
	IsInstall bool
	Targets   []domain.InstallTarget
}

// PresetsStore manages preset definitions, skill membership, instruction file trees,
// AGENTS.md templates, project sync status, and conflict resolution.
type PresetsStore struct {
	root *Store

	Presets             *ui.Signal[[]domain.Preset]
	SelectedID          *ui.Signal[string]
	SelectedPreset      *ui.Signal[*domain.Preset]
	Skills              *ui.Signal[[]string]
	Files               *ui.Signal[[]string]
	SelectedFile        *ui.Signal[string]
	SelectedFileContent *ui.Signal[string]
	AgentsMD            *ui.Signal[string]
	Installations       *ui.Signal[[]PresetProjectSync]
	PendingConflicts    *ui.Signal[*PendingConflict]
	Syncing             *ui.Signal[bool]
	LastError           *ui.Signal[string]

	mu              sync.Mutex
	selectedID      string
	selectedFile    string
	pendingConflict *PendingConflict
}

func newPresetsStore(root *Store) *PresetsStore {
	return &PresetsStore{
		root:                root,
		Presets:             ui.NewSignalFunc[[]domain.Preset](nil, nil),
		SelectedID:          ui.NewSignal(""),
		SelectedPreset:      ui.NewSignalFunc[*domain.Preset](nil, nil),
		Skills:              ui.NewSignalFunc[[]string](nil, slices.Equal),
		Files:               ui.NewSignalFunc[[]string](nil, slices.Equal),
		SelectedFile:        ui.NewSignal(""),
		SelectedFileContent: ui.NewSignal(""),
		AgentsMD:            ui.NewSignal(""),
		Installations:       ui.NewSignalFunc[[]PresetProjectSync](nil, nil),
		PendingConflicts:    ui.NewSignalFunc[*PendingConflict](nil, nil),
		Syncing:             ui.NewSignal(false),
		LastError:           ui.NewSignal(""),
	}
}

// Refresh reloads all presets and hydrates the currently selected preset's files,
// AGENTS.md content, and installation sync statuses.
func (p *PresetsStore) Refresh() error {
	ctx := context.Background()
	p.root.mu.RLock()
	ps := p.root.presets
	lib := p.root.lib
	p.root.mu.RUnlock()

	all := ps.List()

	p.mu.Lock()
	selID := p.selectedID
	selFile := p.selectedFile
	p.mu.Unlock()

	var selPreset *domain.Preset
	for i := range all {
		if all[i].ID == selID {
			cp := all[i]
			selPreset = &cp
			break
		}
	}
	if selPreset == nil && len(all) > 0 {
		cp := all[0]
		selPreset = &cp
		selID = cp.ID
		selFile = ""
	} else if selPreset == nil {
		selID = ""
		selFile = ""
	}

	var (
		skills      []string
		files       []string
		fileContent string
		agentsMD    string
		syncRows    []PresetProjectSync
	)

	if selPreset != nil {
		skills = append([]string(nil), selPreset.Skills...)
		files, _ = ps.ListFiles(selID)
		agentsMD, _ = ps.AgentsMD(selID)

		if selFile != "" && slices.Contains(files, selFile) {
			fileContent, _ = ps.ReadFile(selID, selFile)
		} else {
			selFile = ""
		}

		summaries, _ := lib.ListSummaries(ctx)
		insts := ps.Installations(selID)
		syncRows = make([]PresetProjectSync, 0, len(insts))
		for _, inst := range insts {
			row := PresetProjectSync{Installation: inst}
			st, err := ps.Status(ctx, selID, inst.Project, summaries)
			if err != nil {
				row.Err = err.Error()
			} else {
				row.Status = st
			}
			syncRows = append(syncRows, row)
		}
	}

	p.mu.Lock()
	p.selectedID = selID
	p.selectedFile = selFile
	p.mu.Unlock()

	p.root.Post(func() {
		p.Presets.Set(all)
		p.SelectedID.Set(selID)
		p.SelectedPreset.Set(selPreset)
		p.Skills.Set(skills)
		p.Files.Set(files)
		p.SelectedFile.Set(selFile)
		p.SelectedFileContent.Set(fileContent)
		p.AgentsMD.Set(agentsMD)
		p.Installations.Set(syncRows)
	})
	return nil
}

// Select sets the active preset by ID and refreshes its details.
func (p *PresetsStore) Select(id string) error {
	p.mu.Lock()
	p.selectedID = id
	p.selectedFile = ""
	p.mu.Unlock()
	return p.Refresh()
}

// SelectFile loads one instruction file from the selected preset into SelectedFileContent.
func (p *PresetsStore) SelectFile(relPath string) error {
	p.mu.Lock()
	selID := p.selectedID
	p.mu.Unlock()

	if selID == "" || relPath == "" {
		p.mu.Lock()
		p.selectedFile = ""
		p.mu.Unlock()
		p.root.Post(func() {
			p.SelectedFile.Set("")
			p.SelectedFileContent.Set("")
		})
		return nil
	}

	p.root.mu.RLock()
	ps := p.root.presets
	p.root.mu.RUnlock()

	content, err := ps.ReadFile(selID, relPath)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.selectedFile = relPath
	p.mu.Unlock()
	p.root.Post(func() {
		p.SelectedFile.Set(relPath)
		p.SelectedFileContent.Set(content)
	})
	return nil
}

// Create creates a new preset, selects it, and refreshes preset state.
func (p *PresetsStore) Create(name string) <-chan error {
	return p.runMutation(func() error {
		p.root.mu.Lock()
		created, err := p.root.presets.Create(name)
		p.root.mu.Unlock()
		if err != nil {
			return err
		}
		p.mu.Lock()
		p.selectedID = created.ID
		p.selectedFile = ""
		p.mu.Unlock()
		return p.Refresh()
	})
}

// Rename renames an existing preset.
func (p *PresetsStore) Rename(id, name string) <-chan error {
	return p.runMutation(func() error {
		p.root.mu.Lock()
		err := p.root.presets.Rename(id, name)
		p.root.mu.Unlock()
		if err != nil {
			return err
		}
		return p.Refresh()
	})
}

// Delete uninstalls a preset from all linked projects and removes it permanently.
func (p *PresetsStore) Delete(id string) <-chan error {
	return p.runMutation(func() error {
		ctx := context.Background()
		p.root.mu.Lock()
		summaries, err := p.root.lib.ListSummaries(ctx)
		if err == nil {
			_, err = p.root.presets.Delete(ctx, id, summaries)
		}
		p.root.mu.Unlock()
		if err != nil {
			return err
		}
		p.mu.Lock()
		if p.selectedID == id {
			p.selectedID = ""
			p.selectedFile = ""
		}
		p.mu.Unlock()
		if err := p.Refresh(); err != nil {
			return err
		}
		_ = p.root.Skills.Refresh()
		_ = p.root.Projects.Refresh()
		return nil
	})
}

// AddSkill adds storageName to preset id.
func (p *PresetsStore) AddSkill(id, storageName string) <-chan error {
	return p.runMutation(func() error {
		p.root.mu.Lock()
		err := p.root.presets.AddSkills(id, []string{storageName})
		p.root.mu.Unlock()
		if err != nil {
			return err
		}
		return p.Refresh()
	})
}

// RemoveSkill removes storageName from preset id.
func (p *PresetsStore) RemoveSkill(id, storageName string) <-chan error {
	return p.runMutation(func() error {
		p.root.mu.Lock()
		err := p.root.presets.RemoveSkills(id, []string{storageName})
		p.root.mu.Unlock()
		if err != nil {
			return err
		}
		return p.Refresh()
	})
}

// ReorderSkills updates the skill order of preset id.
func (p *PresetsStore) ReorderSkills(id string, ordered []string) <-chan error {
	return p.runMutation(func() error {
		p.root.mu.Lock()
		err := p.root.presets.ReorderSkills(id, ordered)
		p.root.mu.Unlock()
		if err != nil {
			return err
		}
		return p.Refresh()
	})
}

// SetAgentsMD saves (or clears when empty) the AGENTS.md template for preset id.
func (p *PresetsStore) SetAgentsMD(id, content string) <-chan error {
	return p.runMutation(func() error {
		p.root.mu.Lock()
		err := p.root.presets.SetAgentsMD(id, content)
		p.root.mu.Unlock()
		if err != nil {
			return err
		}
		return p.Refresh()
	})
}

// SetFile writes UTF-8 content to <preset>/files/<relPath>.
func (p *PresetsStore) SetFile(id, relPath, content string) <-chan error {
	return p.runMutation(func() error {
		p.root.mu.Lock()
		err := p.root.presets.SetFile(id, relPath, []byte(content))
		p.root.mu.Unlock()
		if err != nil {
			return err
		}
		p.mu.Lock()
		if p.selectedID == id {
			p.selectedFile = relPath
		}
		p.mu.Unlock()
		return p.Refresh()
	})
}

// RemoveFile deletes <preset>/files/<relPath>.
func (p *PresetsStore) RemoveFile(id, relPath string) <-chan error {
	return p.runMutation(func() error {
		p.root.mu.Lock()
		err := p.root.presets.RemoveFile(id, relPath)
		p.root.mu.Unlock()
		if err != nil {
			return err
		}
		p.mu.Lock()
		if p.selectedID == id && p.selectedFile == relPath {
			p.selectedFile = ""
		}
		p.mu.Unlock()
		return p.Refresh()
	})
}

// MoveFile moves/renames a file inside <preset>/files/.
func (p *PresetsStore) MoveFile(id, fromRel, toRel string) <-chan error {
	return p.runMutation(func() error {
		p.root.mu.Lock()
		err := p.root.presets.MoveFile(id, fromRel, toRel)
		p.root.mu.Unlock()
		if err != nil {
			return err
		}
		p.mu.Lock()
		if p.selectedID == id && p.selectedFile == fromRel {
			p.selectedFile = toRel
		}
		p.mu.Unlock()
		return p.Refresh()
	})
}

// ImportPaths imports dropped host files or folders into preset id under targetDir
// ("" for the preset root). Dropping AGENTS.md into the root updates AGENTS.md.
func (p *PresetsStore) ImportPaths(id, targetDir string, hostPaths []string) <-chan error {
	return p.runMutation(func() error {
		prefix := strings.Trim(filepath.ToSlash(strings.TrimSpace(targetDir)), "/")
		var lastRel string
		imported := 0

		importFile := func(srcPath, rel string) error {
			raw, err := os.ReadFile(srcPath)
			if err != nil {
				return err
			}
			if !utf8.Valid(raw) {
				return fmt.Errorf("%s: %w", i18n.T("errors.preset_file_text", "path", filepath.Base(srcPath)), domain.ErrInvalidArgument)
			}
			cleanRel := strings.Trim(filepath.ToSlash(rel), "/")
			if cleanRel == "" {
				return nil
			}
			p.root.mu.Lock()
			if strings.EqualFold(cleanRel, "AGENTS.md") {
				err = p.root.presets.SetAgentsMD(id, string(raw))
				lastRel = "AGENTS.md"
			} else {
				err = p.root.presets.SetFile(id, cleanRel, raw)
				lastRel = cleanRel
			}
			p.root.mu.Unlock()
			if err != nil {
				return err
			}
			imported++
			return nil
		}

		for _, rawPath := range hostPaths {
			cleaned := filepath.Clean(strings.TrimSpace(rawPath))
			if cleaned == "" || cleaned == "." {
				continue
			}
			info, err := os.Stat(cleaned)
			if err != nil {
				return err
			}
			base := filepath.Base(cleaned)
			if !info.IsDir() {
				rel := base
				if prefix != "" {
					rel = prefix + "/" + base
				}
				if err := importFile(cleaned, rel); err != nil {
					return err
				}
				continue
			}
			walkErr := filepath.WalkDir(cleaned, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				name := d.Name()
				if d.IsDir() {
					if name == ".git" || name == "node_modules" {
						return filepath.SkipDir
					}
					return nil
				}
				if name == ".DS_Store" || name == "Thumbs.db" {
					return nil
				}
				sub, err := filepath.Rel(cleaned, path)
				if err != nil {
					return err
				}
				rel := filepath.ToSlash(filepath.Join(base, sub))
				if prefix != "" {
					rel = prefix + "/" + rel
				}
				return importFile(path, rel)
			})
			if walkErr != nil {
				return walkErr
			}
		}

		if imported == 0 {
			return nil
		}
		p.mu.Lock()
		if p.selectedID == id && lastRel != "" {
			if lastRel == "AGENTS.md" {
				p.selectedFile = ""
			} else {
				p.selectedFile = lastRel
			}
		}
		p.mu.Unlock()
		return p.Refresh()
	})
}

// InstalledPresetIDs reports which preset IDs are currently installed in projectDir ("" for global).
func (p *PresetsStore) InstalledPresetIDs(projectDir string) map[string]bool {
	p.root.mu.RLock()
	ps := p.root.presets
	p.root.mu.RUnlock()
	out := map[string]bool{}
	if ps == nil {
		return out
	}
	for _, pr := range ps.List() {
		for _, inst := range ps.Installations(pr.ID) {
			if inst.Project == projectDir {
				out[pr.ID] = true
				break
			}
		}
	}
	return out
}
