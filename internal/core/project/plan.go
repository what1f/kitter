package project

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// InstallConflict describes an existing filesystem entry that would be replaced by an install.
type InstallConflict struct {
	Name          string
	Destination   string
	Source        string
	CurrentSource string
}

type entryKind int

const (
	entryMissing entryKind = iota
	entryLink
	entryFiles
)

type entryState struct {
	kind       entryKind
	linkTarget string
	filesHash  string
}

type plannedEntry struct {
	conflict InstallConflict
	expected entryState
}

// InstallPlan stages one or more skill installations, detects conflicts before
// touching disk, verifies no TOCTOU drift, and executes with same-filesystem rollback.
type InstallPlan struct {
	entries []plannedEntry
}

// Add stages installing name from sourceDir into targets under projectDir.
func (p *InstallPlan) Add(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, sourceDir, name string,
	targets []domain.InstallTarget,
) error {
	if info, err := os.Stat(projectDir); err != nil || !info.IsDir() {
		return fmt.Errorf("%s: %w", i18n.T("errors.project_missing", "path", projectDir), domain.ErrNotFound)
	}
	roots, err := resolveInstallationRoots(ctx, reg, projectDir, targets)
	if err != nil {
		return err
	}
	return p.AddToRoots(sourceDir, name, roots)
}

// AddToRoots stages installing name from sourceDir into explicit target directories.
func (p *InstallPlan) AddToRoots(sourceDir, name string, roots []string) error {
	if err := library.ValidateName(name); err != nil {
		return err
	}
	resolvedSrc, err := filepath.EvalSymlinks(sourceDir)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("errors.skill_missing"), domain.ErrNotFound)
	}
	resolvedSrc = filepath.Clean(resolvedSrc)

	for _, parent := range roots {
		dest := filepath.Join(parent, name)
		destKey := InstallationKey(dest)
		duplicate := false
		for _, prev := range p.entries {
			if InstallationKey(prev.conflict.Destination) == destKey {
				if !platform.SamePath(prev.conflict.Source, resolvedSrc) {
					return fmt.Errorf("%s: %w", i18n.T("errors.install_name_conflict", "name", name), domain.ErrAlreadyExists)
				}
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}

		st, err := inspectEntryState(dest)
		if err != nil {
			return err
		}
		currentSrc := ""
		if st.kind == entryLink {
			currentSrc = st.linkTarget
		}
		p.entries = append(p.entries, plannedEntry{
			conflict: InstallConflict{
				Name:          name,
				Destination:   dest,
				Source:        resolvedSrc,
				CurrentSource: currentSrc,
			},
			expected: st,
		})
	}
	return nil
}

// Conflicts returns all planned entries whose destination is currently occupied
// by something other than a link already pointing at the desired source.
func (p *InstallPlan) Conflicts() []InstallConflict {
	var out []InstallConflict
	for _, item := range p.entries {
		if item.expected.kind != entryMissing && !isUnchangedSource(item.conflict, item.expected) {
			out = append(out, item.conflict)
		}
	}
	return out
}

// Execute validates all destinations against their planned states and creates
// links atomically, rolling back backups if any step fails.
func (p *InstallPlan) Execute() error {
	for _, item := range p.entries {
		cur, err := inspectEntryState(item.conflict.Destination)
		if err != nil {
			return err
		}
		if cur != item.expected {
			return fmt.Errorf("%s: %w", i18n.T("errors.install_target_changed", "path", item.conflict.Destination), domain.ErrInvalidArgument)
		}
		if fi, err := os.Stat(filepath.Join(item.conflict.Source, "SKILL.md")); err != nil || !fi.Mode().IsRegular() {
			return fmt.Errorf("%s: %w", i18n.T("errors.skill_missing"), domain.ErrNotFound)
		}
		destKey := InstallationKey(item.conflict.Destination)
		if rel, err := filepath.Rel(destKey, item.conflict.Source); err == nil && (rel == "." || !strings.HasPrefix(rel, "..")) {
			return fmt.Errorf("%s: %w", i18n.T("errors.location_occupied", "path", item.conflict.Destination), domain.ErrInvalidArgument)
		}
	}

	type appliedChange struct {
		destination string
		backupDir   string
		created     bool
	}
	var applied []appliedChange

	execErr := func() error {
		for _, item := range p.entries {
			if isUnchangedSource(item.conflict, item.expected) {
				continue
			}
			parent := filepath.Dir(item.conflict.Destination)
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return err
			}
			backupDir := ""
			if item.expected.kind != entryMissing {
				tmpDir, err := os.MkdirTemp(parent, ".kitter-replace-*")
				if err != nil {
					return err
				}
				if err := os.Rename(item.conflict.Destination, filepath.Join(tmpDir, "original")); err != nil {
					_ = os.RemoveAll(tmpDir)
					return err
				}
				backupDir = tmpDir
			}
			applied = append(applied, appliedChange{
				destination: item.conflict.Destination,
				backupDir:   backupDir,
			})
			if err := platform.CreateDirLink(item.conflict.Source, item.conflict.Destination); err != nil {
				return err
			}
			applied[len(applied)-1].created = true
		}
		return nil
	}()

	if execErr != nil {
		var rollbackFailures []string
		for i := len(applied) - 1; i >= 0; i-- {
			ch := applied[i]
			if ch.created {
				if err := removeInstalledEntry(ch.destination); err != nil {
					rollbackFailures = append(rollbackFailures, fmt.Sprintf("%s: %v", ch.destination, err))
					continue
				}
			}
			if ch.backupDir != "" {
				if err := os.Rename(filepath.Join(ch.backupDir, "original"), ch.destination); err != nil {
					rollbackFailures = append(rollbackFailures, fmt.Sprintf("%s: %v", ch.backupDir, err))
					continue
				}
				_ = os.RemoveAll(ch.backupDir)
			}
		}
		if len(rollbackFailures) > 0 {
			return fmt.Errorf("%w\n%s", execErr, i18n.T("errors.rollback_failed", "failures", strings.Join(rollbackFailures, "\n")))
		}
		return execErr
	}

	for _, ch := range applied {
		if ch.backupDir != "" {
			if err := removeInstalledEntry(filepath.Join(ch.backupDir, "original")); err != nil {
				return fmt.Errorf("%s: %w", i18n.T("errors.install_backup_kept", "path", ch.backupDir, "error", err.Error()), err)
			}
			_ = os.RemoveAll(ch.backupDir)
		}
	}
	return nil
}

func isUnchangedSource(c InstallConflict, st entryState) bool {
	if st.kind != entryLink {
		return false
	}
	resolved, err := filepath.EvalSymlinks(c.Destination)
	if err != nil {
		return false
	}
	return platform.SamePath(resolved, c.Source)
}

func inspectEntryState(path string) (entryState, error) {
	if _, err := os.Lstat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return entryState{kind: entryMissing}, nil
		}
		return entryState{}, err
	}
	if isLink, err := platform.IsDirLink(path); err == nil && isLink {
		target, err := platform.ReadDirLink(path)
		if err != nil {
			return entryState{}, err
		}
		return entryState{kind: entryLink, linkTarget: target}, nil
	}
	fingerprint, err := fingerprintEntry(path)
	if err != nil {
		return entryState{}, err
	}
	return entryState{kind: entryFiles, filesHash: fingerprint}, nil
}

func fingerprintEntry(root string) (string, error) {
	var paths []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		paths = append(paths, p)
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(paths)

	h := sha256.New()
	var buf [8]byte
	for _, p := range paths {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return "", err
		}
		info, err := os.Lstat(p)
		if err != nil {
			return "", err
		}
		relSlash := filepath.ToSlash(rel)
		h.Write([]byte(relSlash))
		binary.LittleEndian.PutUint64(buf[:], uint64(info.Size()))
		h.Write(buf[:])
		binary.LittleEndian.PutUint64(buf[:], uint64(info.ModTime().UnixNano()))
		h.Write(buf[:])
		if info.Mode()&os.ModeSymlink != 0 {
			if target, err := os.Readlink(p); err == nil {
				h.Write([]byte(target))
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func removeInstalledEntry(path string) error {
	if isLink, err := platform.IsDirLink(path); err == nil && isLink {
		return platform.RemoveDirLink(path)
	}
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.IsDir() {
		return os.RemoveAll(path)
	}
	return os.Remove(path)
}
