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
	"time"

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
	conflict      InstallConflict
	expected      entryState
	mode          domain.InstallMode
	target        domain.InstallTarget
	projectDir    string
	skillStorage  string
	managedBySame bool
}

// InstallPlan stages one or more skill installations, detects conflicts before
// touching disk, verifies no TOCTOU drift, and executes with same-filesystem rollback.
type InstallPlan struct {
	entries      []plannedEntry
	manifestPath string
}

// Add stages installing name from sourceDir into targets under projectDir using symlink mode.
func (p *InstallPlan) Add(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, sourceDir, name string,
	targets []domain.InstallTarget,
) error {
	return p.AddWithOptions(ctx, reg, projectDir, sourceDir, name, targets, InstallOptions{
		Mode: domain.InstallModeSymlink,
	})
}

// AddWithOptions stages installing name from sourceDir into targets under projectDir
// honoring InstallOptions (symlink or copy mode, manifest tracking).
func (p *InstallPlan) AddWithOptions(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, sourceDir, name string,
	targets []domain.InstallTarget,
	opts InstallOptions,
) error {
	if info, err := os.Stat(projectDir); err != nil || !info.IsDir() {
		return fmt.Errorf("%s: %w", i18n.T("errors.project_missing", "path", projectDir), domain.ErrNotFound)
	}
	dests, err := resolveTargetDests(ctx, reg, projectDir, name, targets, true)
	if err != nil {
		return err
	}
	if opts.ManifestPath != "" {
		p.manifestPath = opts.ManifestPath
	}
	return p.addTargetDests(projectDir, sourceDir, name, dests, opts)
}

// AddToRoots stages installing name from sourceDir into explicit target directories.
func (p *InstallPlan) AddToRoots(sourceDir, name string, roots []string) error {
	dests := make([]targetDest, 0, len(roots))
	for _, parent := range roots {
		dests = append(dests, targetDest{path: filepath.Join(parent, name)})
	}
	return p.addTargetDests("", sourceDir, name, dests, InstallOptions{
		Mode: domain.InstallModeSymlink,
	})
}

func (p *InstallPlan) addTargetDests(
	projectDir, sourceDir, name string,
	dests []targetDest,
	opts InstallOptions,
) error {
	if err := library.ValidateName(name); err != nil {
		return err
	}
	resolvedSrc, err := filepath.EvalSymlinks(sourceDir)
	if err != nil {
		return fmt.Errorf("%s: %w", i18n.T("errors.skill_missing"), domain.ErrNotFound)
	}
	resolvedSrc = filepath.Clean(resolvedSrc)

	mode := domain.NormalizeInstallMode(opts.Mode)
	storage := opts.SkillStorage
	if storage == "" {
		storage = filepath.Base(resolvedSrc)
	}
	manifest, err := LoadManifest(p.manifestPath)
	if err != nil {
		return err
	}

	for _, td := range dests {
		dest := td.path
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
		managedSame := false
		if rec, ok := LookupDeployment(manifest, dest); ok && sameSkillRecord(rec, storage, name) {
			managedSame = true
		}

		p.entries = append(p.entries, plannedEntry{
			conflict: InstallConflict{
				Name:          name,
				Destination:   dest,
				Source:        resolvedSrc,
				CurrentSource: currentSrc,
			},
			expected:      st,
			mode:          mode,
			target:        td.target,
			projectDir:    projectDir,
			skillStorage:  storage,
			managedBySame: managedSame,
		})
	}
	return nil
}

// Conflicts returns all planned entries whose destination is currently occupied
// by something other than an existing installation already managed by this skill.
func (p *InstallPlan) Conflicts() []InstallConflict {
	var out []InstallConflict
	for _, item := range p.entries {
		if item.expected.kind == entryMissing {
			continue
		}
		if isUnchangedEntry(item) || item.managedBySame {
			continue
		}
		out = append(out, item.conflict)
	}
	return out
}

// Execute validates all destinations against their planned states and materializes
// symlinks or copies atomically, rolling back backups if any step fails.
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

	manifest, err := LoadManifest(p.manifestPath)
	if err != nil {
		return err
	}

	type appliedChange struct {
		destination string
		backupDir   string
		created     bool
	}
	var applied []appliedChange
	now := uint64(time.Now().Unix())

	execErr := func() error {
		for _, item := range p.entries {
			mode := domain.NormalizeInstallMode(item.mode)
			if isUnchangedEntry(item) {
				if p.manifestPath != "" {
					var dh string
					if mode == domain.InstallModeCopy {
						dh, _ = platform.HashDirSHA256(item.conflict.Destination)
					}
					UpsertDeployment(&manifest, domain.DeploymentRecord{
						SkillStorage: item.skillStorage,
						SkillName:    item.conflict.Name,
						ProjectDir:   item.projectDir,
						Target:       item.target,
						Path:         item.conflict.Destination,
						Mode:         mode,
						DeployedHash: dh,
						UpdatedAt:    now,
					})
				}
				continue
			}

			parent := filepath.Dir(item.conflict.Destination)
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return err
			}
			var stagedTmp, stagedCopy, deployedHash string
			if mode == domain.InstallModeCopy {
				var err error
				stagedTmp, stagedCopy, deployedHash, err = stageCopyDir(parent, item.conflict.Source)
				if err != nil {
					return err
				}
			}
			backupDir, err := backupExistingDest(parent, item.conflict.Destination, item.expected.kind != entryMissing)
			if err != nil {
				_ = os.RemoveAll(stagedTmp)
				return err
			}
			applied = append(applied, appliedChange{
				destination: item.conflict.Destination,
				backupDir:   backupDir,
			})
			if mode == domain.InstallModeCopy {
				err = os.Rename(stagedCopy, item.conflict.Destination)
				_ = os.RemoveAll(stagedTmp)
			} else {
				err = platform.CreateDirLink(item.conflict.Source, item.conflict.Destination)
			}
			if err != nil {
				return err
			}
			applied[len(applied)-1].created = true

			if p.manifestPath != "" {
				UpsertDeployment(&manifest, domain.DeploymentRecord{
					SkillStorage: item.skillStorage,
					SkillName:    item.conflict.Name,
					ProjectDir:   item.projectDir,
					Target:       item.target,
					Path:         item.conflict.Destination,
					Mode:         mode,
					DeployedHash: deployedHash,
					UpdatedAt:    now,
				})
			}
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
	if p.manifestPath != "" {
		return SaveManifest(p.manifestPath, manifest)
	}
	return nil
}

func isUnchangedEntry(item plannedEntry) bool {
	if domain.NormalizeInstallMode(item.mode) == domain.InstallModeCopy {
		if item.expected.kind != entryFiles || !item.managedBySame {
			return false
		}
		curHash, err1 := platform.HashDirSHA256(item.conflict.Destination)
		srcHash, err2 := platform.HashDirSHA256(item.conflict.Source)
		return err1 == nil && err2 == nil && curHash == srcHash
	}
	if item.expected.kind != entryLink {
		return false
	}
	return linkPointsTo(item.conflict.Destination, item.conflict.Source)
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
		h.Write([]byte(filepath.ToSlash(rel)))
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
