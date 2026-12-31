package core

import (
	"context"
	"fmt"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// PresetInstallRequest configures installing a preset into a project or global home directory.
type PresetInstallRequest struct {
	PresetSelector     string
	ProjectDir         string
	Global             bool
	Targets            []domain.InstallTarget
	OverwriteConflicts bool
	SkipConflicts      bool
	Decisions          preset.FileDecisions
}

// PresetInstallResult summarizes a preset installation.
type PresetInstallResult struct {
	Preset      domain.Preset
	Destination string
	Report      preset.SyncReport
}

// PresetSyncRequest configures syncing a single preset installation.
type PresetSyncRequest struct {
	PresetID           string
	ProjectDir         string
	Force              bool
	OverwriteConflicts bool
	SkipConflicts      bool
	Decisions          preset.FileDecisions
}

// PresetSyncBatchRequest configures syncing one or all presets across one or all installed projects.
type PresetSyncBatchRequest struct {
	PresetSelector     string // empty means all presets
	ProjectDir         string // empty means all installed projects
	Global             bool
	Force              bool
	OverwriteConflicts bool
	SkipConflicts      bool
}

// PresetSyncBatchResult summarizes a batch sync run.
type PresetSyncBatchResult struct {
	Synced   int
	Failures []string
}

// PresetStatusEntry pairs a preset installation with its computed sync status.
type PresetStatusEntry struct {
	Preset  string              `json:"preset"`
	ID      string              `json:"id"`
	Project string              `json:"project"`
	Status  domain.PresetStatus `json:"status"`
}

func conflictDecisionFromFlags(overwrite, skip bool) domain.FileConflictDecision {
	if overwrite {
		return domain.FileDecisionOverwrite
	}
	if skip {
		return domain.FileDecisionSkip
	}
	return ""
}

// ListPresets returns all presets.
func (s *Service) ListPresets() []domain.Preset {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.presets.List()
}

// ResolvePreset looks up a preset by exact ID or display name.
func (s *Service) ResolvePreset(selector string) (domain.Preset, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.presets.Resolve(selector)
}

// CreatePreset creates a new empty preset.
func (s *Service) CreatePreset(name string) (domain.Preset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presets.Create(name)
}

// RenamePreset renames a preset by ID.
func (s *Service) RenamePreset(id, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presets.Rename(id, name)
}

// DeletePreset deletes a preset and uninstalls it from every project where it was installed.
func (s *Service) DeletePreset(ctx context.Context, id string) (preset.SyncReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	summaries, err := s.lib.ListSummaries(ctx)
	if err != nil {
		return preset.SyncReport{}, err
	}
	return s.presets.Delete(ctx, id, summaries)
}

// AddPresetSkills adds library skills (by storage name) to a preset.
func (s *Service) AddPresetSkills(id string, storageNames []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presets.AddSkills(id, storageNames)
}

// RemovePresetSkills removes library skills (by storage name) from a preset.
func (s *Service) RemovePresetSkills(id string, storageNames []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presets.RemoveSkills(id, storageNames)
}

// ReorderPresetSkills updates the skill ordering of preset id.
func (s *Service) ReorderPresetSkills(id string, ordered []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presets.ReorderSkills(id, ordered)
}

// PresetInstallationStatus computes sync status for preset id at projectDir.
func (s *Service) PresetInstallationStatus(ctx context.Context, id, projectDir string, summaries []domain.SkillSummary) (domain.PresetStatus, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.presets.Status(ctx, id, projectDir, summaries)
}

// PresetAgentsMD reads a preset's AGENTS.md content.
func (s *Service) PresetAgentsMD(id string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.presets.AgentsMD(id)
}

// SetPresetAgentsMD sets or clears a preset's AGENTS.md content.
func (s *Service) SetPresetAgentsMD(id, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presets.SetAgentsMD(id, content)
}

// SetPresetAgentsMDBytes validates UTF-8 bytes and replaces a preset's AGENTS.md content.
func (s *Service) SetPresetAgentsMDBytes(id string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presets.SetAgentsMDBytes(id, data)
}

// ListPresetFiles lists relative paths of text files stored in a preset.
func (s *Service) ListPresetFiles(id string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.presets.ListFiles(id)
}

// ReadPresetFile reads a UTF-8 text file stored in a preset.
func (s *Service) ReadPresetFile(id, relPath string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.presets.ReadFile(id, relPath)
}

// WritePresetFile writes a UTF-8 text file into a preset.
func (s *Service) WritePresetFile(id, relPath, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presets.SetFile(id, relPath, []byte(content))
}

// WritePresetFileBytes validates UTF-8 bytes and writes a text file into a preset.
func (s *Service) WritePresetFileBytes(id, relPath string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presets.SetFile(id, relPath, data)
}

// RenamePresetFile renames a file inside a preset.
func (s *Service) RenamePresetFile(id, from, to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presets.MoveFile(id, from, to)
}

// DeletePresetFile removes a file from a preset.
func (s *Service) DeletePresetFile(id, relPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.presets.RemoveFile(id, relPath)
}

// PresetInstallations returns all recorded installations for preset id.
func (s *Service) PresetInstallations(id string) []domain.PresetInstallation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.presets.Installations(id)
}

// InstallPreset installs a preset into a project or global home directory and remembers the project.
func (s *Service) InstallPreset(ctx context.Context, req PresetInstallRequest) (PresetInstallResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if req.OverwriteConflicts && req.SkipConflicts {
		return PresetInstallResult{}, fmt.Errorf("cannot combine overwrite-conflicts and skip-conflicts: %w", domain.ErrInvalidArgument)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	pr, err := s.presets.Resolve(req.PresetSelector)
	if err != nil {
		return PresetInstallResult{}, err
	}
	var destDir string
	if req.Global {
		destDir = s.homeDir
	} else {
		destDir, err = CanonicalProjectDir(req.ProjectDir)
		if err != nil {
			return PresetInstallResult{}, err
		}
	}

	summaries, err := s.lib.ListSummaries(ctx)
	if err != nil {
		return PresetInstallResult{}, err
	}
	report, err := s.presets.InstallWithOptions(ctx, pr.ID, destDir, req.Targets, summaries, preset.SyncOptions{
		OverwriteModified:       true,
		Decisions:               req.Decisions,
		DefaultConflictDecision: conflictDecisionFromFlags(req.OverwriteConflicts, req.SkipConflicts),
	})
	if err != nil {
		return PresetInstallResult{}, err
	}

	if !req.Global && !platform.SamePath(destDir, s.homeDir) {
		config.TouchProject(&s.cfg, destDir)
		_ = config.SaveTo(s.dataDir, s.cfg)
		s.lib.Config = s.cfg
	}

	return PresetInstallResult{
		Preset:      pr,
		Destination: destDir,
		Report:      report,
	}, nil
}

// SyncPreset synchronizes one installed preset in projectDir using unified conflict & force options.
func (s *Service) SyncPreset(ctx context.Context, req PresetSyncRequest) (preset.SyncReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if req.OverwriteConflicts && req.SkipConflicts {
		return preset.SyncReport{}, fmt.Errorf("cannot combine overwrite-conflicts and skip-conflicts: %w", domain.ErrInvalidArgument)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	summaries, err := s.lib.ListSummaries(ctx)
	if err != nil {
		return preset.SyncReport{}, err
	}
	return s.presets.SyncWithOptions(ctx, req.PresetID, req.ProjectDir, summaries, preset.SyncOptions{
		OverwriteModified:       req.Force,
		Decisions:               req.Decisions,
		DefaultConflictDecision: conflictDecisionFromFlags(req.OverwriteConflicts, req.SkipConflicts),
	})
}

// SyncPresets synchronizes one or all presets across one or all installed projects.
func (s *Service) SyncPresets(ctx context.Context, req PresetSyncBatchRequest) (PresetSyncBatchResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if req.OverwriteConflicts && req.SkipConflicts {
		return PresetSyncBatchResult{}, fmt.Errorf("cannot combine overwrite-conflicts and skip-conflicts: %w", domain.ErrInvalidArgument)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var presetIDs []string
	if req.PresetSelector != "" {
		pr, err := s.presets.Resolve(req.PresetSelector)
		if err != nil {
			return PresetSyncBatchResult{}, err
		}
		presetIDs = []string{pr.ID}
	} else {
		for _, pr := range s.presets.List() {
			presetIDs = append(presetIDs, pr.ID)
		}
	}

	var filterDir string
	if req.Global {
		filterDir = s.homeDir
	} else if req.ProjectDir != "" {
		var err error
		filterDir, err = CanonicalProjectDir(req.ProjectDir)
		if err != nil {
			return PresetSyncBatchResult{}, err
		}
	}

	summaries, err := s.lib.ListSummaries(ctx)
	if err != nil {
		return PresetSyncBatchResult{}, err
	}

	opts := preset.SyncOptions{
		OverwriteModified:       req.Force,
		DefaultConflictDecision: conflictDecisionFromFlags(req.OverwriteConflicts, req.SkipConflicts),
	}

	var res PresetSyncBatchResult
	for _, pid := range presetIDs {
		for _, inst := range s.presets.Installations(pid) {
			if filterDir != "" && !platform.SamePath(inst.Project, filterDir) {
				continue
			}
			report, err := s.presets.SyncWithOptions(ctx, pid, inst.Project, summaries, opts)
			if err != nil {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: %v", inst.Project, err))
				continue
			}
			for _, f := range report.Failures {
				res.Failures = append(res.Failures, fmt.Sprintf("%s: %s", f.Skill, f.Error))
			}
			res.Synced++
		}
	}
	return res, nil
}

// UninstallPreset removes a preset from projectDir (or global home when global is true).
func (s *Service) UninstallPreset(ctx context.Context, presetSelector, projectDir string, global bool) (domain.Preset, string, preset.SyncReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	pr, err := s.presets.Resolve(presetSelector)
	if err != nil {
		return domain.Preset{}, "", preset.SyncReport{}, err
	}
	var destDir string
	if global {
		destDir = s.homeDir
	} else {
		destDir, err = CanonicalProjectDir(projectDir)
		if err != nil {
			return domain.Preset{}, "", preset.SyncReport{}, err
		}
	}
	summaries, err := s.lib.ListSummaries(ctx)
	if err != nil {
		return domain.Preset{}, "", preset.SyncReport{}, err
	}
	report, err := s.presets.Uninstall(ctx, pr.ID, destDir, summaries)
	return pr, destDir, report, err
}

// PresetStatuses computes sync status entries for one or all presets across matching installations.
func (s *Service) PresetStatuses(ctx context.Context, presetSelector, projectDir string, global bool) ([]PresetStatusEntry, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	var presets []domain.Preset
	if presetSelector != "" {
		pr, err := s.presets.Resolve(presetSelector)
		if err != nil {
			return nil, err
		}
		presets = []domain.Preset{pr}
	} else {
		presets = s.presets.List()
	}

	var filterDir string
	if global {
		filterDir = s.homeDir
	} else if projectDir != "" {
		var err error
		filterDir, err = CanonicalProjectDir(projectDir)
		if err != nil {
			return nil, err
		}
	}

	summaries, err := s.lib.ListSummaries(ctx)
	if err != nil {
		return nil, err
	}

	entries := []PresetStatusEntry{}
	for _, pr := range presets {
		for _, inst := range s.presets.Installations(pr.ID) {
			if filterDir != "" && !platform.SamePath(inst.Project, filterDir) {
				continue
			}
			st, err := s.presets.Status(ctx, pr.ID, inst.Project, summaries)
			if err != nil {
				return nil, err
			}
			entries = append(entries, PresetStatusEntry{
				Preset:  pr.Name,
				ID:      pr.ID,
				Project: inst.Project,
				Status:  st,
			})
		}
	}
	return entries, nil
}
