package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// BrokenLink describes a dangling directory link found inside a project/global skill folder.
type BrokenLink struct {
	Project    string
	Target     domain.InstallTarget
	Name       string
	Path       string
	LinkTarget string
}

// RepairReport summarizes broken link repair and cleanup actions.
type RepairReport struct {
	Repaired []BrokenLink
	Removed  []BrokenLink
	Failed   []string
}

// FindBrokenLinks scans all install target directories of projectDir for
// dangling directory links (links whose target does not exist or lacks SKILL.md).
func FindBrokenLinks(ctx context.Context, reg *agent.Registry, projectDir string) ([]BrokenLink, error) {
	homeDir, _ := platform.UserHome()
	seenRoots := make(map[string]bool)
	var broken []BrokenLink

	for _, target := range allInstallTargets(reg) {
		root, ok, err := ResolveTargetRoot(ctx, reg, projectDir, homeDir, target)
		if err != nil || !ok || root == "" {
			continue
		}
		normRoot := platform.NormalizePath(root)
		if seenRoots[normRoot] {
			continue
		}
		seenRoots[normRoot] = true

		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			p := filepath.Join(root, entry.Name())
			isLink, err := platform.IsDirLink(p)
			if err != nil || !isLink {
				continue
			}
			linkTarget, _ := platform.ReadDirLink(p)
			if fi, err := os.Stat(filepath.Join(p, "SKILL.md")); err == nil && fi.Mode().IsRegular() {
				continue
			}
			broken = append(broken, BrokenLink{
				Project:    projectDir,
				Target:     target,
				Name:       entry.Name(),
				Path:       p,
				LinkTarget: linkTarget,
			})
		}
	}
	return broken, nil
}

// CleanBrokenLinks removes all dangling directory links in projectDir.
func CleanBrokenLinks(ctx context.Context, reg *agent.Registry, projectDir string) (RepairReport, error) {
	return CleanBrokenLinksWithManifest(ctx, reg, projectDir, "")
}

// CleanBrokenLinksWithManifest removes all dangling directory links in projectDir
// and prunes their entries from deployments.json when manifestPath is provided.
func CleanBrokenLinksWithManifest(ctx context.Context, reg *agent.Registry, projectDir, manifestPath string) (RepairReport, error) {
	broken, err := FindBrokenLinks(ctx, reg, projectDir)
	if err != nil {
		return RepairReport{}, err
	}
	manifest, _ := LoadManifest(manifestPath)
	dirty := false
	var report RepairReport
	seen := make(map[string]bool)
	for _, bl := range broken {
		key := InstallationKey(bl.Path)
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := platform.RemoveDirLink(bl.Path); err != nil {
			report.Failed = append(report.Failed, fmt.Sprintf("%s: %v", bl.Path, err))
		} else {
			report.Removed = append(report.Removed, bl)
			dirty = RemoveDeployment(&manifest, bl.Path) || dirty
		}
	}
	if dirty && manifestPath != "" {
		_ = SaveManifest(manifestPath, manifest)
	}
	return report, nil
}

// RepairBrokenLinks attempts to relink dangling skill links in projectDir to a
// matching skill folder inside libraryDir.
func RepairBrokenLinks(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, libraryDir string,
	removeUnrepairable bool,
) (RepairReport, error) {
	return RepairBrokenLinksWithManifest(ctx, reg, projectDir, libraryDir, inferManifestPath(libraryDir, ""), removeUnrepairable)
}

// RepairBrokenLinksWithManifest attempts to relink dangling skill links and keeps deployments.json in sync.
func RepairBrokenLinksWithManifest(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, libraryDir, manifestPath string,
	removeUnrepairable bool,
) (RepairReport, error) {
	broken, err := FindBrokenLinks(ctx, reg, projectDir)
	if err != nil {
		return RepairReport{}, err
	}
	manifest, _ := LoadManifest(manifestPath)
	dirty := false
	now := uint64(time.Now().Unix())
	normProj := platform.NormalizePath(projectDir)

	var report RepairReport
	seen := make(map[string]bool)

	for _, bl := range broken {
		key := InstallationKey(bl.Path)
		if seen[key] {
			continue
		}
		seen[key] = true

		replacement := findLibraryReplacement(libraryDir, bl)
		if replacement != "" {
			if err := platform.RemoveDirLink(bl.Path); err != nil {
				report.Failed = append(report.Failed, fmt.Sprintf("%s: %v", bl.Path, err))
				continue
			}
			if err := platform.CreateDirLink(replacement, bl.Path); err != nil {
				report.Failed = append(report.Failed, fmt.Sprintf("%s: %v", bl.Path, err))
				continue
			}
			repaired := bl
			repaired.LinkTarget = replacement
			report.Repaired = append(report.Repaired, repaired)
			if manifestPath != "" {
				UpsertDeployment(&manifest, domain.DeploymentRecord{
					SkillStorage: filepath.Base(replacement),
					SkillName:    bl.Name,
					ProjectDir:   normProj,
					Target:       bl.Target,
					Path:         bl.Path,
					Mode:         domain.InstallModeSymlink,
					UpdatedAt:    now,
				})
				dirty = true
			}
			continue
		}

		if removeUnrepairable {
			if err := platform.RemoveDirLink(bl.Path); err != nil {
				report.Failed = append(report.Failed, fmt.Sprintf("%s: %v", bl.Path, err))
			} else {
				report.Removed = append(report.Removed, bl)
				dirty = RemoveDeployment(&manifest, bl.Path) || dirty
			}
		}
	}
	if dirty && manifestPath != "" {
		_ = SaveManifest(manifestPath, manifest)
	}
	return report, nil
}

// RefreshCopyDeployments updates all unmodified copy-mode deployments of skillStorage to match sourceDir.
// Locally modified copies are skipped (unless force is true) and reported via *domain.LocalModConflictError.
func RefreshCopyDeployments(
	manifestPath, skillStorage, skillName, sourceDir string,
	force bool,
) ([]DeployAction, error) {
	if strings.TrimSpace(manifestPath) == "" || strings.TrimSpace(skillStorage) == "" {
		return nil, nil
	}
	manifest, err := LoadManifest(manifestPath)
	if err != nil {
		return nil, err
	}
	records := FindCopyDeploymentsByStorage(manifest, skillStorage)
	if len(records) == 0 {
		return nil, nil
	}
	resolvedSrc, err := filepath.EvalSymlinks(sourceDir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.skill_missing"), domain.ErrNotFound)
	}
	srcHash, err := platform.HashDirSHA256(resolvedSrc)
	if err != nil {
		return nil, err
	}

	effectiveName := skillName
	if effectiveName == "" {
		effectiveName = records[0].SkillName
	}
	var actions []DeployAction
	var modifiedPaths []string
	dirty := false
	now := uint64(time.Now().Unix())

	for _, rec := range records {
		name := effectiveName
		if name == "" {
			name = rec.SkillName
		}
		if _, err := os.Lstat(rec.Path); errors.Is(err, os.ErrNotExist) {
			dirty = RemoveDeployment(&manifest, rec.Path) || dirty
			continue
		}
		if isLink, _ := platform.IsDirLink(rec.Path); isLink {
			continue
		}
		curHash, hashErr := platform.HashDirSHA256(rec.Path)
		if hashErr == nil && curHash == srcHash {
			actions = append(actions, DeployAction{
				SkillName: name, Target: rec.Target, Path: rec.Path, Mode: domain.InstallModeCopy, Action: ActionSkip,
			})
			if rec.DeployedHash != srcHash {
				rec.DeployedHash, rec.UpdatedAt = srcHash, now
				UpsertDeployment(&manifest, rec)
				dirty = true
			}
			continue
		}
		if rec.DeployedHash != "" && (hashErr != nil || curHash != rec.DeployedHash) && !force {
			modifiedPaths = append(modifiedPaths, rec.Path)
			actions = append(actions, DeployAction{
				SkillName: name, Target: rec.Target, Path: rec.Path, Mode: domain.InstallModeCopy,
				Action: ActionSkip, Conflict: "local modifications detected",
			})
			continue
		}
		newHash, err := copyDirAtomic(resolvedSrc, rec.Path)
		if err != nil {
			return actions, err
		}
		rec.DeployedHash, rec.UpdatedAt = newHash, now
		if name != "" {
			rec.SkillName = name
		}
		UpsertDeployment(&manifest, rec)
		dirty = true
		actions = append(actions, DeployAction{
			SkillName: name, Target: rec.Target, Path: rec.Path, Mode: domain.InstallModeCopy, Action: ActionUpdate,
		})
	}

	if dirty {
		if err := SaveManifest(manifestPath, manifest); err != nil {
			return actions, err
		}
	}
	if len(modifiedPaths) > 0 {
		return actions, &domain.LocalModConflictError{SkillName: effectiveName, Paths: modifiedPaths}
	}
	return actions, nil
}

// PruneStaleDeployments removes records from deployments.json whose on-disk paths no longer exist.
func PruneStaleDeployments(manifestPath string) (int, error) {
	if strings.TrimSpace(manifestPath) == "" {
		return 0, nil
	}
	manifest, err := LoadManifest(manifestPath)
	if err != nil {
		return 0, err
	}
	kept := make([]domain.DeploymentRecord, 0, len(manifest.Records))
	removed := 0
	for _, rec := range manifest.Records {
		if _, err := os.Lstat(rec.Path); errors.Is(err, os.ErrNotExist) {
			removed++
			continue
		}
		kept = append(kept, rec)
	}
	if removed > 0 {
		manifest.Records = kept
		if err := SaveManifest(manifestPath, manifest); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

func findLibraryReplacement(libraryDir string, bl BrokenLink) string {
	if libraryDir == "" {
		return ""
	}
	candidates := []string{}
	if bl.LinkTarget != "" {
		base := filepath.Base(bl.LinkTarget)
		if base != "" && base != "." && base != string(filepath.Separator) {
			candidates = append(candidates, base)
		}
	}
	if bl.Name != "" {
		candidates = append(candidates, bl.Name)
	}
	for _, cand := range candidates {
		dir := filepath.Join(libraryDir, cand)
		if fi, err := os.Stat(filepath.Join(dir, "SKILL.md")); err == nil && fi.Mode().IsRegular() {
			if resolved, err := filepath.EvalSymlinks(dir); err == nil {
				return resolved
			}
			return dir
		}
	}
	return ""
}

func resolveTargetDests(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, skillName string,
	targets []domain.InstallTarget,
	strict bool,
) ([]targetDest, error) {
	if strict && len(targets) == 0 {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.install_location_required"), domain.ErrInvalidArgument)
	}
	homeDir, _ := platform.UserHome()
	seen := make(map[string]bool, len(targets))
	out := make([]targetDest, 0, len(targets))
	for _, target := range targets {
		root, ok, err := ResolveTargetRoot(ctx, reg, projectDir, homeDir, target)
		if err != nil {
			if strict {
				return nil, err
			}
			continue
		}
		if !ok || root == "" {
			if !strict {
				continue
			}
			agentName := string(target)
			if reg != nil {
				if def, found := reg.AgentAny(string(target)); found {
					agentName = def.Spec.Name
				}
			}
			return nil, fmt.Errorf("%s: %w", i18n.T("errors.install_target_unavailable", "agent", agentName), domain.ErrInvalidArgument)
		}
		dest := filepath.Join(root, skillName)
		if key := InstallationKey(dest); !seen[key] {
			seen[key] = true
			out = append(out, targetDest{target: target, path: dest})
		}
	}
	return out, nil
}

func stageCopyDir(parent, src string) (tmpDir, staged, hash string, err error) {
	tmpDir, err = os.MkdirTemp(parent, ".kitter-copy-*")
	if err != nil {
		return "", "", "", err
	}
	staged = filepath.Join(tmpDir, "skill")
	if err = platform.CopyDirRecursive(src, staged); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", "", "", err
	}
	hash, err = platform.HashDirSHA256(staged)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", "", "", err
	}
	return tmpDir, staged, hash, nil
}

func backupExistingDest(parent, dest string, exists bool) (string, error) {
	if !exists {
		return "", nil
	}
	tmpBak, err := os.MkdirTemp(parent, ".kitter-replace-*")
	if err != nil {
		return "", err
	}
	if err := os.Rename(dest, filepath.Join(tmpBak, "original")); err != nil {
		_ = os.RemoveAll(tmpBak)
		return "", err
	}
	return tmpBak, nil
}

func copyDirAtomic(src, dst string) (string, error) {
	parent := filepath.Dir(dst)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	tmpDir, staged, hash, err := stageCopyDir(parent, src)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmpDir)

	backup := filepath.Join(tmpDir, "backup")
	hasBackup := false
	if _, err := os.Lstat(dst); err == nil {
		if err := os.Rename(dst, backup); err != nil {
			return "", err
		}
		hasBackup = true
	}
	if err := os.Rename(staged, dst); err != nil {
		if hasBackup {
			_ = os.Rename(backup, dst)
		}
		return "", err
	}
	return hash, nil
}
