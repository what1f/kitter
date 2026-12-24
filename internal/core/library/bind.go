package library

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// BindOrigin replaces a skill's persisted origin without overwriting its library files.
// When the library entry is a legacy directory link it is first materialized atomically
// into an independent copy so the binding survives without breaking existing installations.
func (l *Library) BindOrigin(storageName string, origin domain.SkillOrigin, updateAvailable bool) (domain.SkillRecord, error) {
	if err := ValidateName(storageName); err != nil {
		return domain.SkillRecord{}, err
	}
	rec, ok := l.registry.Skills[storageName]
	if !ok {
		var err error
		rec, err = l.RecordByStorage(storageName)
		if err != nil {
			return domain.SkillRecord{}, err
		}
	}
	if rec.StorageName == "" {
		rec.StorageName = storageName
	}
	skillDir := filepath.Join(l.Config.LibraryDir, storageName)
	if !isRegularFile(filepath.Join(skillDir, "SKILL.md")) {
		return domain.SkillRecord{}, fmt.Errorf("%s: %w", i18n.T("errors.skill_not_found", "name", storageName), domain.ErrNotFound)
	}

	var rollback func() error
	var cleanup func()
	if l.IsLinkedSource(storageName) {
		rb, cl, err := materializeLinkedSource(l.Config.LibraryDir, storageName)
		if err != nil {
			return domain.SkillRecord{}, err
		}
		rollback, cleanup = rb, cl
	}
	fail := func(err error) (domain.SkillRecord, error) {
		if rollback != nil {
			if rbErr := rollback(); rbErr != nil {
				if cleanup != nil {
					cleanup()
				}
				return domain.SkillRecord{}, fmt.Errorf("%w (rollback failed: %v)", err, rbErr)
			}
		}
		if cleanup != nil {
			cleanup()
		}
		return domain.SkillRecord{}, err
	}

	before := l.registry.clone()
	oldOrigin := rec.Origin
	oldIdentity := rec.IdentityKey()

	rec.Origin = origin
	rec.UpdateAvailable = updateAvailable
	rec.LastOperatedAt = operationStamp()
	if rec.LastOperatedAt <= before.Skills[storageName].LastOperatedAt {
		rec.LastOperatedAt = before.Skills[storageName].LastOperatedAt + 1
	}
	l.registry.Skills[storageName] = rec

	delete(l.registry.AdoptedSources, storageName)
	delete(l.registry.RemoteSkillSources, oldIdentity)

	oldKey := oldOrigin.Source().Key()
	if srec, ok := l.registry.Sources[oldKey]; ok {
		filtered := make([]string, 0, len(srec.AddedSkills))
		for _, name := range srec.AddedSkills {
			if name != rec.Name {
				filtered = append(filtered, name)
			}
		}
		srec.AddedSkills = filtered
		l.registry.Sources[oldKey] = srec
	}

	newSrc := origin.Source()
	newKey := newSrc.Key()
	srec := l.registry.Sources[newKey]
	srec.Source = newSrc
	srec.DiscoveredSkills = dedupSorted(append(srec.DiscoveredSkills, rec.Name))
	srec.AddedSkills = dedupSorted(append(srec.AddedSkills, rec.Name))
	l.registry.Sources[newKey] = srec

	if err := l.Save(); err != nil {
		l.registry = before
		return fail(err)
	}
	if cleanup != nil {
		cleanup()
	}
	return rec, nil
}

func materializeLinkedSource(libraryDir, storageName string) (func() error, func(), error) {
	linkPath := filepath.Join(libraryDir, storageName)
	target, err := platform.ReadDirLink(linkPath)
	if err != nil {
		return nil, nil, err
	}
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		return nil, nil, fmt.Errorf("%s: %w", i18n.T("errors.skill_marker_missing"), domain.ErrInvalidArgument)
	}
	staging, err := os.MkdirTemp(libraryDir, ".kitter-materialize-*")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(staging) }
	staged := filepath.Join(staging, "skill")
	backup := filepath.Join(staging, "link")
	if err := platform.CopyDirRecursive(linkPath, staged); err != nil {
		cleanup()
		return nil, nil, err
	}
	if err := os.Rename(linkPath, backup); err != nil {
		cleanup()
		return nil, nil, err
	}
	if err := os.Rename(staged, linkPath); err != nil {
		_ = os.Rename(backup, linkPath)
		cleanup()
		return nil, nil, err
	}
	rollback := func() error {
		_ = os.RemoveAll(linkPath)
		if err := os.Rename(backup, linkPath); err != nil {
			return err
		}
		return nil
	}
	return rollback, cleanup, nil
}
