package library

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// PostCommitCleanupError indicates that a library removal already committed
// registry.json and deployments.json, but best-effort cleanup of staged backup
// files or symlinks returned an error.
type PostCommitCleanupError struct {
	Err error
}

func (e *PostCommitCleanupError) Error() string { return e.Err.Error() }
func (e *PostCommitCleanupError) Unwrap() error { return e.Err }

// Import imports a skill from sourceDir into the central library as a self-contained
// managed copy. Local folder imports are always copied with a SHA256 source_hash so
// the central library stays self-contained for sync plugins.
func (l *Library) Import(sourceDir string, record domain.SkillRecord) (domain.SkillRecord, error) {
	if !isRegularFile(filepath.Join(sourceDir, "SKILL.md")) {
		return domain.SkillRecord{}, fmt.Errorf("%s: %w", i18n.T("errors.skill_marker_missing"), domain.ErrInvalidArgument)
	}
	if err := ValidateName(record.Name); err != nil {
		return domain.SkillRecord{}, err
	}

	if record.Origin.Type == domain.OriginLocal {
		resolved, err := platform.ResolvePath(sourceDir)
		if err != nil {
			resolved = platform.NormalizePath(sourceDir)
		}
		record.Origin.Path = resolved
		record.Origin.InstallMode = domain.LocalInstallCopy
	}

	identity := record.IdentityKey()
	var existing *domain.SkillRecord
	for _, rec := range l.registry.Skills {
		if rec.IdentityKey() == identity {
			cp := rec
			existing = &cp
			break
		}
	}

	restoring := existing != nil
	var storageName string
	if existing != nil {
		storageName = existing.EffectiveStorageName()
	} else {
		storageName = l.storageNameFor(record.Name, identity)
	}
	dest := filepath.Join(l.Config.LibraryDir, storageName)

	if existing != nil {
		if err := ensureRepairableDestination(dest); err != nil {
			return domain.SkillRecord{}, err
		}
		existing.Origin = record.Origin
		existing.Description = record.Description
		existing.UpdateAvailable = false
		if record.GroupID != nil {
			existing.GroupID = record.GroupID
		}
		record = *existing
	}

	rules := l.TriggerRules()
	var restoredOverride *domain.TriggerOverride

	staging, err := os.MkdirTemp(l.Config.LibraryDir, ".kitter-import-*")
	if err != nil {
		return domain.SkillRecord{}, err
	}
	defer os.RemoveAll(staging)

	staged := filepath.Join(staging, "skill")
	if record.Origin.Type == domain.OriginLocal {
		if err := platform.CopyDirRecursive(sourceDir, staged); err != nil {
			return domain.SkillRecord{}, err
		}
		hash, err := platform.HashDirSHA256(staged)
		if err != nil {
			return domain.SkillRecord{}, err
		}
		record.Origin.InstallMode = domain.LocalInstallCopy
		record.Origin.SourceHash = hash
		record.UpdateAvailable = false
	} else {
		if err := CopySkillTree(sourceDir, staged); err != nil {
			return domain.SkillRecord{}, err
		}
	}

	if restoring {
		if prev, ok := l.registry.TriggerOverrides[storageName]; ok {
			baseSrc, err := ReadTriggerSource(staged, rules)
			if err != nil {
				return domain.SkillRecord{}, err
			}
			rendered, err := RenderTriggerSource(baseSrc, prev.Mode, rules)
			if err != nil {
				return domain.SkillRecord{}, err
			}
			if err := WriteTriggerSource(staged, rendered, rules); err != nil {
				return domain.SkillRecord{}, err
			}
			restoredOverride = &domain.TriggerOverride{Mode: prev.Mode, Source: baseSrc}
		}
	}

	if err := os.Rename(staged, dest); err != nil {
		return domain.SkillRecord{}, err
	}

	record.StorageName = storageName
	if restoring || record.LastOperatedAt == 0 {
		record.LastOperatedAt = operationStamp()
	}
	if record.GroupID != nil && !groupIDExists(l.registry.Groups, *record.GroupID) {
		record.GroupID = nil
	}

	before := l.registry.clone()
	if restoredOverride != nil {
		l.registry.TriggerOverrides[storageName] = *restoredOverride
	} else if !restoring {
		delete(l.registry.TriggerOverrides, storageName)
	}
	l.registry.Skills[storageName] = record

	// Keep source records in sync.
	src := record.Origin.Source()
	skey := src.Key()
	srec := l.registry.Sources[skey]
	srec.Source = src
	srec.DiscoveredSkills = dedupSorted(append(srec.DiscoveredSkills, record.Name))
	srec.AddedSkills = dedupSorted(append(srec.AddedSkills, record.Name))
	l.registry.Sources[skey] = srec

	if err := l.Save(); err != nil {
		l.registry = before
		_ = removeSkillEntry(dest)
		return domain.SkillRecord{}, err
	}
	return record, nil
}

// Replace replaces the on-disk contents of a copied/remote skill while
// preserving custom description, re-applying any active trigger override, and
// touching affected projects.
func (l *Library) Replace(ctx context.Context, sourceDir string, record domain.SkillRecord) error {
	return l.ReplaceByStorage(ctx, sourceDir, record.EffectiveStorageName(), record)
}

// ReplaceByStorage atomically swaps storageName's contents with sourceDir.
func (l *Library) ReplaceByStorage(ctx context.Context, sourceDir, storageName string, record domain.SkillRecord) error {
	if prev, ok := l.registry.Skills[storageName]; ok {
		record.CustomDescription = prev.CustomDescription
	}
	if l.IsLinkedSource(storageName) {
		return fmt.Errorf("%s: %w", i18n.T("errors.linked_update_required"), domain.ErrInvalidArgument)
	}
	dest, err := l.SkillPathByStorage(storageName)
	if err != nil {
		return err
	}

	affected := l.findAffectedProjects(ctx, dest)
	backup := dest + ".kitter-backup"
	_ = os.RemoveAll(backup)
	if err := os.Rename(dest, backup); err != nil {
		return err
	}

	prevRegistry := l.registry.clone()
	prevConfig := l.Config
	rules := l.TriggerRules()

	applyErr := func() error {
		if record.Origin.Type == domain.OriginLocal {
			record.Origin.InstallMode = domain.LocalInstallCopy
			if err := platform.CopyDirRecursive(sourceDir, dest); err != nil {
				return err
			}
			hash, err := platform.HashDirSHA256(dest)
			if err != nil {
				return err
			}
			record.Origin.SourceHash = hash
		} else {
			if err := CopySkillTree(sourceDir, dest); err != nil {
				return err
			}
		}

		if ov, ok := l.registry.TriggerOverrides[storageName]; ok {
			baseSrc, err := ReadTriggerSource(dest, rules)
			if err != nil {
				return err
			}
			rendered, err := RenderTriggerSource(baseSrc, ov.Mode, rules)
			if err != nil {
				return err
			}
			if err := WriteTriggerSource(dest, rendered, rules); err != nil {
				return err
			}
			ov.Source = baseSrc
			l.registry.TriggerOverrides[storageName] = ov
		}

		record.StorageName = storageName
		record.LastOperatedAt = operationStamp()
		l.registry.Skills[storageName] = record
		for _, proj := range affected {
			config.TouchProject(&l.Config, proj)
		}
		return l.Save()
	}()

	if applyErr != nil {
		_ = os.RemoveAll(dest)
		_ = os.Rename(backup, dest)
		l.registry = prevRegistry
		l.Config = prevConfig
		return applyErr
	}
	_ = os.RemoveAll(backup)
	return nil
}

// RemovalRecord resolves selector (storage_name or unique display name) for removal.
func (l *Library) RemovalRecord(selector string) (domain.SkillRecord, error) {
	if rec, ok := l.registry.Skills[selector]; ok {
		if rec.StorageName == "" {
			rec.StorageName = selector
		}
		return rec, nil
	}
	var matches []domain.SkillRecord
	for storage, rec := range l.registry.Skills {
		if rec.Name == selector {
			if rec.StorageName == "" {
				rec.StorageName = storage
			}
			matches = append(matches, rec)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return l.Record(selector)
	default:
		return domain.SkillRecord{}, fmt.Errorf("%s: %w", i18n.T("errors.skill_id_required"), domain.ErrInvalidArgument)
	}
}

// Remove deletes a skill selected by storage name or display name from the
// library and cleans up managed links in all known projects and global home.
func (l *Library) Remove(ctx context.Context, selector string, extraProjects ...string) error {
	rec, err := l.RemovalRecord(selector)
	if err != nil {
		return err
	}
	return l.RemoveByStorage(ctx, rec.EffectiveStorageName(), extraProjects...)
}

// RemoveByStorage deletes storageName from the library and removes all managed
// links pointing to it across recent projects, extraProjects, and user home.
func (l *Library) RemoveByStorage(ctx context.Context, storageName string, extraProjects ...string) error {
	rec, err := l.RecordByStorage(storageName)
	if err != nil {
		return err
	}
	if rec.Origin.IsBuiltin() {
		return fmt.Errorf("%s: %w", i18n.T("errors.builtin_delete_protected"), domain.ErrInvalidArgument)
	}
	if err := ValidateName(storageName); err != nil {
		return err
	}

	skillPath := filepath.Join(l.Config.LibraryDir, storageName)
	affected := l.findAffectedProjects(ctx, skillPath)
	home, _ := platform.UserHome()
	normSkill := platform.NormalizePath(skillPath)

	var managedLinks []string
	var scanErrs []error
	seenLink := make(map[string]bool)
	addLink := func(p string) {
		if p == "" {
			return
		}
		key := filepath.Join(platform.NormalizePath(filepath.Dir(p)), filepath.Base(p))
		if !seenLink[key] {
			seenLink[key] = true
			managedLinks = append(managedLinks, p)
		}
	}
	if l.agentReg != nil {
		roots := make([]string, 0, len(l.Config.RecentProjects)+len(extraProjects)+1)
		roots = append(roots, l.Config.RecentProjects...)
		roots = append(roots, extraProjects...)
		if home != "" {
			roots = append(roots, home)
		}
		for _, proj := range roots {
			links, errs := collectManagedLinksForSource(ctx, l.agentReg, proj, home, normSkill)
			for _, link := range links {
				addLink(link)
			}
			scanErrs = append(scanErrs, errs...)
		}
	}
	for _, drec := range l.loadDeploymentManifest().Records {
		if drec.Mode != domain.InstallModeSymlink || drec.Path == "" {
			continue
		}
		isLink, lErr := platform.IsDirLink(drec.Path)
		if lErr != nil {
			if drec.SkillStorage == storageName && !errors.Is(lErr, os.ErrNotExist) {
				scanErrs = append(scanErrs, lErr)
			}
			continue
		}
		if !isLink {
			continue
		}
		resolved, rErr := platform.ResolvePath(drec.Path)
		if rErr == nil && platform.SamePath(resolved, normSkill) {
			addLink(drec.Path)
		} else if drec.SkillStorage == storageName {
			if errors.Is(rErr, os.ErrNotExist) {
				addLink(drec.Path)
			} else if rErr != nil {
				scanErrs = append(scanErrs, rErr)
			}
		}
	}

	var backupDir, backupEntry string
	if _, statErr := os.Lstat(skillPath); statErr == nil {
		tmp, err := os.MkdirTemp(l.Config.LibraryDir, ".kitter-remove-*")
		if err != nil {
			return err
		}
		backupDir = tmp
		backupEntry = filepath.Join(tmp, "entry")
		if err := os.Rename(skillPath, backupEntry); err != nil {
			_ = os.RemoveAll(backupDir)
			return err
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	restoreSkill := func() error {
		if backupEntry == "" {
			return nil
		}
		err := os.Rename(backupEntry, skillPath)
		if err == nil {
			_ = os.RemoveAll(backupDir)
		}
		return err
	}

	srcKey := rec.Origin.Source().Key()
	before := l.registry.clone()
	beforeCfg := l.Config
	// Clone mutable config collections before TouchProject so callers sharing
	// the original Config map/slice are never mutated if removal rolls back.
	l.Config.RecentProjects = slices.Clone(l.Config.RecentProjects)
	l.Config.ProjectActivity = maps.Clone(l.Config.ProjectActivity)
	adopted, hasAdopted := l.registry.AdoptedSources[storageName]
	delete(l.registry.RemoteSkillSources, rec.IdentityKey())
	delete(l.registry.Skills, storageName)
	delete(l.registry.AdoptedSources, storageName)
	delete(l.registry.TriggerOverrides, storageName)
	if srec, ok := l.registry.Sources[srcKey]; ok {
		filtered := make([]string, 0, len(srec.AddedSkills))
		for _, name := range srec.AddedSkills {
			if name != rec.Name {
				filtered = append(filtered, name)
			}
		}
		srec.AddedSkills = filtered
		l.registry.Sources[srcKey] = srec
	}
	for _, proj := range affected {
		config.TouchProject(&l.Config, proj)
	}
	if err := l.Save(); err != nil {
		l.registry = before
		l.Config = beforeCfg
		return errors.Join(err, config.SaveTo(l.dataDir, beforeCfg), restoreSkill())
	}
	if err := l.syncDeploymentRecordsForRemoval(storageName, managedLinks); err != nil {
		l.registry = before
		l.Config = beforeCfg
		return errors.Join(err, l.Save(), restoreSkill())
	}

	cleanupErrs := append([]error(nil), scanErrs...)
	if backupDir != "" {
		if err := removeSkillEntry(backupEntry); err != nil {
			cleanupErrs = append(cleanupErrs, err)
		}
		if err := os.RemoveAll(backupDir); err != nil {
			cleanupErrs = append(cleanupErrs, err)
		}
	}
	for _, link := range managedLinks {
		if err := platform.RemoveDirLink(link); err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, platform.ErrNotDirLink) {
			cleanupErrs = append(cleanupErrs, err)
		}
	}
	if hasAdopted {
		for _, ref := range adopted.References {
			if ref.Kind != domain.ReferenceLink {
				continue
			}
			isLink, _ := platform.IsDirLink(ref.Path)
			if !isLink {
				continue
			}
			if resolved, err := platform.ResolvePath(ref.Path); err == nil && platform.SamePath(resolved, adopted.Source) {
				if err := platform.RemoveDirLink(ref.Path); err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, platform.ErrNotDirLink) {
					cleanupErrs = append(cleanupErrs, err)
				}
			}
		}
	}
	if len(cleanupErrs) > 0 {
		return &PostCommitCleanupError{Err: errors.Join(cleanupErrs...)}
	}
	return nil
}

func (l *Library) storageNameFor(name, identity string) string {
	direct := filepath.Join(l.Config.LibraryDir, name)
	if _, err := os.Lstat(direct); errors.Is(err, os.ErrNotExist) {
		if _, exists := l.registry.Skills[name]; !exists {
			return name
		}
	}
	base := fmt.Sprintf("%s--%s", name, shortHash32(identity))
	candidate := base
	for idx := 2; ; idx++ {
		_, statErr := os.Lstat(filepath.Join(l.Config.LibraryDir, candidate))
		_, exists := l.registry.Skills[candidate]
		if errors.Is(statErr, os.ErrNotExist) && !exists {
			return candidate
		}
		candidate = fmt.Sprintf("%s-%d", base, idx)
	}
}

func ensureRepairableDestination(dest string) error {
	info, err := os.Lstat(dest)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	isLink, _ := platform.IsDirLink(dest)
	if info.IsDir() && !isLink {
		entries, readErr := os.ReadDir(dest)
		if readErr == nil && len(entries) == 0 {
			return os.Remove(dest)
		}
	}
	return fmt.Errorf("%s: %w", i18n.T("errors.location_occupied", "path", dest), domain.ErrAlreadyExists)
}

func removeSkillEntry(path string) error {
	if isLink, err := platform.IsDirLink(path); err == nil && isLink {
		return platform.RemoveDirLink(path)
	}
	if err := os.RemoveAll(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
