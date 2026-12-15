package preset

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

func (s *Store) fileStatus(id, project string) ([]domain.FileStatus, error) {
	var inst *persistedInstallation
	if idx := s.installationIndex(id, projectKey(project)); idx >= 0 {
		inst = &s.doc.Installations[idx]
	}

	desired, err := s.projectFiles(id, project)
	if err != nil {
		return nil, err
	}
	desiredSet := make(map[string]bool, len(desired))
	for _, p := range desired {
		desiredSet[p] = true
	}

	var statuses []domain.FileStatus
	for _, rel := range desired {
		if inst != nil && containsString(inst.SkippedFiles, rel) {
			continue
		}
		dest, err := checkedPath(project, rel)
		if err != nil {
			return nil, err
		}
		curBytes, exists, err := readOptionalBytes(dest)
		if err != nil {
			return nil, err
		}
		presetContent, err := s.ReadFile(id, rel)
		if err != nil {
			return nil, err
		}
		wantedHash := fileHash([]byte(presetContent))
		curHash := ""
		if exists {
			curHash = fileHash(curBytes)
		}

		var owned *domain.OwnedFile
		if inst != nil {
			for i := range inst.Files {
				if inst.Files[i].Path == rel {
					owned = &inst.Files[i]
					break
				}
			}
		}

		var state domain.FileState
		switch {
		case owned != nil && !exists:
			state = domain.FileStateOutdated
		case owned != nil && curHash != owned.Hash:
			state = domain.FileStateModified
		case owned != nil && curHash == wantedHash:
			state = domain.FileStateCurrent
		case owned != nil:
			state = domain.FileStateOutdated
		case !exists || curHash == wantedHash:
			state = domain.FileStateOutdated
		default:
			state = domain.FileStateConflict
		}

		statuses = append(statuses, domain.FileStatus{
			Path:    rel,
			State:   state,
			Removed: false,
		})
	}

	if inst != nil {
		for _, owned := range inst.Files {
			if desiredSet[owned.Path] {
				continue
			}
			dest, err := checkedPath(project, owned.Path)
			if err != nil {
				return nil, err
			}
			curBytes, exists, err := readOptionalBytes(dest)
			if err != nil {
				return nil, err
			}
			state := domain.FileStateRemoved
			if exists && fileHash(curBytes) != owned.Hash {
				state = domain.FileStateModified
			}
			statuses = append(statuses, domain.FileStatus{
				Path:    owned.Path,
				State:   state,
				Removed: true,
			})
		}
	}

	return statuses, nil
}

func (s *Store) checkFileDecisions(
	id, project string,
	overwriteModified bool,
	decisions FileDecisions,
	defaultConflictDecision domain.FileConflictDecision,
) error {
	statuses, err := s.fileStatus(id, project)
	if err != nil {
		return err
	}
	var unresolved []string
	for _, st := range statuses {
		needsDecision := st.State == domain.FileStateConflict ||
			(!overwriteModified && st.State == domain.FileStateModified && !st.Removed)
		if !needsDecision {
			continue
		}
		dec := resolveDecision(st.Path, st.State, overwriteModified, decisions, defaultConflictDecision)
		if dec != domain.FileDecisionOverwrite && dec != domain.FileDecisionSkip {
			unresolved = append(unresolved, st.Path)
		}
	}
	if len(unresolved) > 0 {
		return &domain.FileConflictError{Paths: unresolved}
	}
	return nil
}

func resolveDecision(
	rel string,
	state domain.FileState,
	overwriteModified bool,
	decisions FileDecisions,
	defaultConflictDecision domain.FileConflictDecision,
) domain.FileConflictDecision {
	if decisions != nil {
		if dec, ok := decisions[rel]; ok && (dec == domain.FileDecisionOverwrite || dec == domain.FileDecisionSkip) {
			return dec
		}
	}
	if state == domain.FileStateModified && overwriteModified {
		return domain.FileDecisionOverwrite
	}
	if state == domain.FileStateConflict && (defaultConflictDecision == domain.FileDecisionOverwrite || defaultConflictDecision == domain.FileDecisionSkip) {
		return defaultConflictDecision
	}
	return ""
}

func (s *Store) syncFiles(
	id string,
	inst *persistedInstallation,
	overwriteModified bool,
	decisions FileDecisions,
	defaultConflictDecision domain.FileConflictDecision,
) error {
	project := inst.Project
	desired, err := s.projectFiles(id, project)
	if err != nil {
		return err
	}
	desiredSet := make(map[string]bool, len(desired))
	for _, p := range desired {
		desiredSet[p] = true
	}

	var removed []domain.OwnedFile
	keptFiles := make([]domain.OwnedFile, 0, len(inst.Files))
	for _, f := range inst.Files {
		if desiredSet[f.Path] {
			keptFiles = append(keptFiles, f)
		} else {
			removed = append(removed, f)
		}
	}
	if err := releaseFiles(project, removed); err != nil {
		return err
	}
	inst.Files = keptFiles

	for _, rel := range desired {
		if containsString(inst.SkippedFiles, rel) {
			continue
		}
		dest, err := checkedPath(project, rel)
		if err != nil {
			return err
		}
		content, err := s.ReadFile(id, rel)
		if err != nil {
			return err
		}
		contentBytes := []byte(content)
		wantedHash := fileHash(contentBytes)
		curBytes, exists, err := readOptionalBytes(dest)
		if err != nil {
			return err
		}

		ownedIdx := -1
		for i := range inst.Files {
			if inst.Files[i].Path == rel {
				ownedIdx = i
				break
			}
		}

		isUnmanagedConflict := ownedIdx < 0 && exists && fileHash(curBytes) != wantedHash
		isModifiedOwned := ownedIdx >= 0 && exists && fileHash(curBytes) != inst.Files[ownedIdx].Hash

		if isUnmanagedConflict {
			dec := resolveDecision(rel, domain.FileStateConflict, overwriteModified, decisions, defaultConflictDecision)
			if dec == domain.FileDecisionSkip {
				inst.SkippedFiles = append(inst.SkippedFiles, rel)
				continue
			}
		}
		if isModifiedOwned {
			dec := resolveDecision(rel, domain.FileStateModified, overwriteModified, decisions, defaultConflictDecision)
			if dec == domain.FileDecisionSkip {
				continue
			}
			if dec != domain.FileDecisionOverwrite {
				continue
			}
		}

		if !exists || string(curBytes) != content {
			missingDirs := collectMissingParentDirs(project, rel)
			if err := platform.AtomicWriteFile(dest, contentBytes, 0o644); err != nil {
				return err
			}
			inst.CreatedDirs = append(inst.CreatedDirs, missingDirs...)
		}

		if ownedIdx >= 0 {
			inst.Files[ownedIdx].Hash = wantedHash
		} else {
			inst.Files = append(inst.Files, domain.OwnedFile{Path: rel, Hash: wantedHash})
		}
	}

	cleanupDirs(project, &inst.CreatedDirs)
	return nil
}

func collectMissingParentDirs(project, rel string) []string {
	var missing []string
	dir := path.Dir(rel)
	for dir != "." && dir != "" && dir != "/" {
		if _, err := os.Stat(filepath.Join(project, filepath.FromSlash(dir))); errors.Is(err, os.ErrNotExist) {
			missing = append(missing, dir)
		}
		dir = path.Dir(dir)
	}
	return missing
}

func releaseFiles(project string, files []domain.OwnedFile) error {
	for _, owned := range files {
		if _, err := validateRelPath(owned.Path); err != nil {
			return err
		}
		full, err := checkedPath(project, owned.Path)
		if err != nil {
			return err
		}
		curBytes, exists, err := readOptionalBytes(full)
		if err != nil {
			return err
		}
		if exists && fileHash(curBytes) == owned.Hash {
			if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("remove %s: %w", full, err)
			}
		}
	}
	return nil
}

func cleanupDirs(project string, dirs *[]string) {
	if dirs == nil || len(*dirs) == 0 {
		return
	}
	unique := make([]string, 0, len(*dirs))
	seen := make(map[string]bool, len(*dirs))
	for _, d := range *dirs {
		norm := filepath.ToSlash(d)
		if !seen[norm] {
			seen[norm] = true
			unique = append(unique, norm)
		}
	}
	sort.Slice(unique, func(i, j int) bool {
		di := strings.Count(unique[i], "/")
		dj := strings.Count(unique[j], "/")
		if di != dj {
			return di > dj
		}
		return unique[i] > unique[j]
	})

	remaining := make([]string, 0, len(unique))
	for _, rel := range unique {
		if _, err := validateRelPath(rel); err != nil {
			remaining = append(remaining, rel)
			continue
		}
		full, err := checkedPath(project, rel)
		if err != nil {
			remaining = append(remaining, rel)
			continue
		}
		err = os.Remove(full)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			remaining = append(remaining, rel)
		}
	}
	*dirs = remaining
}
