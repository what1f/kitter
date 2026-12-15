package library

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// ListSummaries scans the library directory, hydrates SKILL.md frontmatter
// metadata, manual_only state (driven by agentReg.AllTriggerRules), and
// installed project counts, returning skills sorted with builtin first.
func (l *Library) ListSummaries(ctx context.Context) ([]domain.SkillSummary, error) {
	entries, err := os.ReadDir(l.Config.LibraryDir)
	if err != nil {
		return nil, err
	}

	rules := l.TriggerRules()
	projectSources := l.collectProjectInstalledSources(ctx)

	var summaries []domain.SkillSummary
	for _, entry := range entries {
		storageName := entry.Name()
		skillDir := filepath.Join(l.Config.LibraryDir, storageName)
		skillMD := filepath.Join(skillDir, "SKILL.md")
		if !isRegularFile(skillMD) {
			continue
		}

		fm, _ := ReadFrontmatterDetails(skillMD)
		rec, ok := l.registry.Skills[storageName]
		if !ok {
			rec = domain.SkillRecord{
				Name:        storageName,
				StorageName: storageName,
				Origin:      domain.SkillOrigin{Type: domain.OriginUnknown},
			}
		}
		if rec.StorageName == "" {
			rec.StorageName = storageName
		}

		origDesc := fm.Description
		if rec.CustomDescription != nil && strings.TrimSpace(*rec.CustomDescription) != "" {
			rec.Description = *rec.CustomDescription
		} else {
			rec.Description = origDesc
		}

		installedCount := 0
		if normDir := platform.NormalizePath(skillDir); normDir != "" {
			for _, sources := range projectSources {
				if sources[normDir] {
					installedCount++
				}
			}
		}

		summaries = append(summaries, domain.SkillSummary{
			OriginalDescription: origDesc,
			Version:             fm.Version,
			Record:              rec,
			Path:                skillDir,
			InstalledProjects:   installedCount,
			ManualOnly:          IsManualOnly(skillDir, rules),
		})
	}

	sort.Slice(summaries, func(i, j int) bool {
		bi := summaries[i].Record.Origin.IsBuiltin()
		bj := summaries[j].Record.Origin.IsBuiltin()
		if bi != bj {
			return bi
		}
		if summaries[i].Record.Name != summaries[j].Record.Name {
			return summaries[i].Record.Name < summaries[j].Record.Name
		}
		return summaries[i].Record.StorageName < summaries[j].Record.StorageName
	})
	return summaries, nil
}

// Get resolves a skill summary by display name or explicit "id:<storage_name>" selector.
func (l *Library) Get(selector string) (domain.SkillSummary, error) {
	return l.Resolve(context.Background(), selector)
}

// Resolve resolves a skill summary by display name or explicit "id:<storage_name>" selector.
func (l *Library) Resolve(ctx context.Context, selector string) (domain.SkillSummary, error) {
	if storageName, ok := strings.CutPrefix(selector, "id:"); ok {
		if err := ValidateName(storageName); err != nil {
			return domain.SkillSummary{}, err
		}
		skills, err := l.ListSummaries(ctx)
		if err != nil {
			return domain.SkillSummary{}, err
		}
		for _, s := range skills {
			if s.Record.EffectiveStorageName() == storageName {
				return s, nil
			}
		}
		return domain.SkillSummary{}, fmt.Errorf("%s: %w", i18n.T("errors.skill_not_found", "name", selector), domain.ErrNotFound)
	}

	if err := ValidateName(selector); err != nil {
		return domain.SkillSummary{}, err
	}
	skills, err := l.ListSummaries(ctx)
	if err != nil {
		return domain.SkillSummary{}, err
	}
	var matches []domain.SkillSummary
	for _, s := range skills {
		if s.Record.Name == selector {
			matches = append(matches, s)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return domain.SkillSummary{}, fmt.Errorf("%s: %w", i18n.T("errors.skill_not_found", "name", selector), domain.ErrNotFound)
	default:
		return domain.SkillSummary{}, fmt.Errorf("%s: %w", i18n.T("errors.skill_id_required"), domain.ErrInvalidArgument)
	}
}

// Record resolves a skill's persisted SkillRecord by selector.
func (l *Library) Record(selector string) (domain.SkillRecord, error) {
	summary, err := l.Get(selector)
	if err != nil {
		return domain.SkillRecord{}, err
	}
	return summary.Record, nil
}

// RecordByStorage returns a skill's persisted SkillRecord by storage folder name.
func (l *Library) RecordByStorage(storageName string) (domain.SkillRecord, error) {
	if err := ValidateName(storageName); err != nil {
		return domain.SkillRecord{}, err
	}
	if rec, ok := l.registry.Skills[storageName]; ok {
		if rec.StorageName == "" {
			rec.StorageName = storageName
		}
		return rec, nil
	}
	skills, err := l.ListSummaries(context.Background())
	if err != nil {
		return domain.SkillRecord{}, err
	}
	for _, s := range skills {
		if s.Record.EffectiveStorageName() == storageName {
			return s.Record, nil
		}
	}
	return domain.SkillRecord{}, fmt.Errorf("%s: %w", i18n.T("errors.skill_missing"), domain.ErrNotFound)
}

// SkillPath returns the on-disk directory path for a skill matched by selector.
func (l *Library) SkillPath(selector string) (string, error) {
	summary, err := l.Get(selector)
	if err != nil {
		return "", err
	}
	return summary.Path, nil
}

// SkillPathByStorage validates storageName and verifies SKILL.md exists on disk.
func (l *Library) SkillPathByStorage(storageName string) (string, error) {
	if err := ValidateName(storageName); err != nil {
		return "", err
	}
	p := filepath.Join(l.Config.LibraryDir, storageName)
	if !isRegularFile(filepath.Join(p, "SKILL.md")) {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.skill_not_found", "name", storageName), domain.ErrNotFound)
	}
	return p, nil
}

// Files returns sorted relative file paths inside the selected skill directory.
func (l *Library) Files(selector string) ([]string, error) {
	root, err := l.SkillPath(selector)
	if err != nil {
		return nil, err
	}
	return listSkillFiles(root)
}

// FilesByStorage returns sorted relative file paths inside storageName.
func (l *Library) FilesByStorage(storageName string) ([]string, error) {
	root, err := l.SkillPathByStorage(storageName)
	if err != nil {
		return nil, err
	}
	return listSkillFiles(root)
}

// ReadFile reads a relative file within the selected skill directory, rejecting escapes.
func (l *Library) ReadFile(selector, relPath string) (string, error) {
	root, err := l.SkillPath(selector)
	if err != nil {
		return "", err
	}
	return readSkillFile(root, relPath)
}

// ReadFileByStorage reads a relative file within storageName, rejecting escapes.
func (l *Library) ReadFileByStorage(storageName, relPath string) (string, error) {
	root, err := l.SkillPathByStorage(storageName)
	if err != nil {
		return "", err
	}
	return readSkillFile(root, relPath)
}

// IsLinkedSource reports whether the skill entry in library_dir is a directory link.
func (l *Library) IsLinkedSource(storageName string) bool {
	isLink, err := platform.IsDirLink(filepath.Join(l.Config.LibraryDir, storageName))
	return err == nil && isLink
}

// ContainsIdentity reports whether a skill with the given identity key is already present on disk.
func (l *Library) ContainsIdentity(identity string) bool {
	for _, rec := range l.registry.Skills {
		if rec.IdentityKey() == identity {
			if isRegularFile(filepath.Join(l.Config.LibraryDir, rec.EffectiveStorageName(), "SKILL.md")) {
				return true
			}
		}
	}
	return false
}

// Rename changes the display name of a skill while keeping its storage directory
// stable so existing project links remain valid.
func (l *Library) Rename(selector, newName string) (domain.SkillRecord, error) {
	skill, err := l.Get(selector)
	if err != nil {
		return domain.SkillRecord{}, err
	}
	return l.RenameByStorage(skill.Record.EffectiveStorageName(), newName)
}

// RenameByStorage changes the display name of storageName.
func (l *Library) RenameByStorage(storageName, newName string) (domain.SkillRecord, error) {
	newName = strings.TrimSpace(newName)
	if err := ValidateName(newName); err != nil {
		return domain.SkillRecord{}, err
	}
	rec, err := l.RecordByStorage(storageName)
	if err != nil {
		return domain.SkillRecord{}, err
	}
	if rec.Origin.IsBuiltin() {
		return domain.SkillRecord{}, fmt.Errorf("%s: %w", i18n.T("errors.builtin_delete_protected"), domain.ErrInvalidArgument)
	}
	if rec.Name == newName {
		return rec, nil
	}

	oldIdentity := rec.IdentityKey()
	oldName := rec.Name
	rec.Name = newName
	newIdentity := rec.IdentityKey()
	for otherStorage, other := range l.registry.Skills {
		if otherStorage != storageName && other.IdentityKey() == newIdentity {
			return domain.SkillRecord{}, fmt.Errorf("%s: %w", i18n.T("errors.skill_name_conflict", "name", newName), domain.ErrAlreadyExists)
		}
	}

	before := l.registry.clone()
	rec.LastOperatedAt = operationStamp()
	l.registry.Skills[storageName] = rec

	if remoteSrc, ok := l.registry.RemoteSkillSources[oldIdentity]; ok {
		delete(l.registry.RemoteSkillSources, oldIdentity)
		l.registry.RemoteSkillSources[newIdentity] = remoteSrc
	}
	srcKey := rec.Origin.Source().Key()
	if srec, ok := l.registry.Sources[srcKey]; ok {
		srec.AddedSkills = replaceInSlice(srec.AddedSkills, oldName, newName)
		srec.DiscoveredSkills = replaceInSlice(srec.DiscoveredSkills, oldName, newName)
		l.registry.Sources[srcKey] = srec
	}

	if err := l.Save(); err != nil {
		l.registry = before
		return domain.SkillRecord{}, err
	}
	return rec, nil
}

// SetCustomDescription sets a Kitter-only display description for selector.
// A blank description restores the original SKILL.md description.
func (l *Library) SetCustomDescription(selector, description string) error {
	skill, err := l.Get(selector)
	if err != nil {
		return err
	}
	return l.SetCustomDescriptionByStorage(skill.Record.EffectiveStorageName(), description)
}

// SetCustomDescriptionByStorage sets or clears the custom description for storageName.
func (l *Library) SetCustomDescriptionByStorage(storageName, description string) error {
	skill, err := l.Get("id:" + storageName)
	if err != nil {
		return err
	}
	rec := skill.Record
	trimmed := strings.TrimSpace(description)
	if trimmed == "" {
		rec.CustomDescription = nil
	} else {
		rec.CustomDescription = &trimmed
	}

	prev, hadPrev := l.registry.Skills[storageName]
	l.registry.Skills[storageName] = rec
	if err := l.Save(); err != nil {
		if hadPrev {
			l.registry.Skills[storageName] = prev
		} else {
			delete(l.registry.Skills, storageName)
		}
		return err
	}
	return nil
}

// SetUpdateAvailable sets the update_available flag on a skill matched by selector.
func (l *Library) SetUpdateAvailable(selector string, available bool) error {
	rec, err := l.Record(selector)
	if err != nil {
		return err
	}
	return l.SetUpdateAvailableByStorage(rec.EffectiveStorageName(), available)
}

// SetUpdateAvailableByStorage sets the update_available flag on storageName.
func (l *Library) SetUpdateAvailableByStorage(storageName string, available bool) error {
	rec, ok := l.registry.Skills[storageName]
	if !ok {
		return fmt.Errorf("%s: %w", i18n.T("errors.skill_missing"), domain.ErrNotFound)
	}
	rec.UpdateAvailable = available
	l.registry.Skills[storageName] = rec
	return l.Save()
}

func (l *Library) collectProjectInstalledSources(ctx context.Context) []map[string]bool {
	if l.agentReg == nil || len(l.Config.RecentProjects) == 0 {
		return nil
	}
	home, _ := platform.UserHome()
	out := make([]map[string]bool, 0, len(l.Config.RecentProjects))
	for _, project := range l.Config.RecentProjects {
		if home != "" && platform.SamePath(project, home) {
			continue
		}
		out = append(out, installedSourcesInDir(ctx, l.agentReg, project, home))
	}
	return out
}

func installedSourcesInDir(ctx context.Context, reg *agent.Registry, projectDir, homeDir string) map[string]bool {
	roots := collectInstallDirs(ctx, reg, projectDir, homeDir)
	sources := make(map[string]bool)
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			full := filepath.Join(root, entry.Name())
			if resolved, err := filepath.EvalSymlinks(full); err == nil {
				sources[platform.NormalizePath(resolved)] = true
			}
		}
	}
	return sources
}

func collectInstallDirs(ctx context.Context, reg *agent.Registry, projectDir, homeDir string) []string {
	isGlobal := homeDir != "" && platform.SamePath(projectDir, homeDir)
	seen := make(map[string]bool)
	var dirs []string
	add := func(dir string) {
		if dir == "" {
			return
		}
		norm := platform.NormalizePath(dir)
		if !seen[norm] {
			seen[norm] = true
			dirs = append(dirs, dir)
		}
	}

	add(filepath.Join(projectDir, ".agents", "skills"))
	if reg == nil {
		return dirs
	}
	for _, def := range reg.Agents() {
		var dir string
		var ok bool
		if isGlobal {
			dir, ok, _ = reg.Executor().InstallGlobal(ctx, def, homeDir)
		} else {
			dir, ok, _ = reg.Executor().InstallProject(ctx, def, projectDir, homeDir)
		}
		if ok {
			add(dir)
		}
	}
	return dirs
}

func listSkillFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func readSkillFile(root, relPath string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	target := filepath.Join(realRoot, filepath.FromSlash(relPath))
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.file_outside_skill"), domain.ErrInvalidArgument)
	}
	data, err := os.ReadFile(realTarget)
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.file_preview_unavailable"), err)
	}
	return string(data), nil
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func replaceInSlice(in []string, oldVal, newVal string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == oldVal {
			out = append(out, newVal)
		} else {
			out = append(out, s)
		}
	}
	return dedupSorted(out)
}
