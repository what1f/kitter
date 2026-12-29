package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

const (
	ActionLink   = "link"
	ActionCopy   = "copy"
	ActionUpdate = "update"
	ActionSkip   = "skip"
	ActionRemove = "remove"
)

// InstallOptions controls symlink vs copy deployment, conflict handling, dry-run, and manifest tracking.
type InstallOptions struct {
	Mode         domain.InstallMode
	Force        bool
	DryRun       bool
	ManifestPath string
	SkillStorage string
}

// DeployAction reports a planned or executed deployment action on a single destination path.
type DeployAction struct {
	SkillName string               `json:"skill_name"`
	Target    domain.InstallTarget `json:"target"`
	Path      string               `json:"path"`
	Mode      domain.InstallMode   `json:"mode"`
	Action    string               `json:"action"`
	Conflict  string               `json:"conflict,omitempty"`
}

type targetDest struct {
	target domain.InstallTarget
	path   string
}

type deployPlanItem struct {
	td     targetDest
	action DeployAction
	exists bool
}

// DeploySkill deploys sourceDir into targets under projectDir using symlink or copy mode.
// Target conflicts and local modifications are validated across all targets before any disk mutation.
func DeploySkill(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, sourceDir, skillName string,
	targets []domain.InstallTarget,
	opts InstallOptions,
) ([]DeployAction, error) {
	if err := library.ValidateName(skillName); err != nil {
		return nil, err
	}
	if info, err := os.Stat(projectDir); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.project_missing", "path", projectDir), domain.ErrNotFound)
	}
	resolvedSrc, err := platform.ResolvePath(sourceDir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.skill_missing"), domain.ErrNotFound)
	}
	resolvedSrc = filepath.Clean(resolvedSrc)
	if fi, err := os.Stat(filepath.Join(resolvedSrc, "SKILL.md")); err != nil || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.skill_missing"), domain.ErrNotFound)
	}

	dests, err := resolveTargetDests(ctx, reg, projectDir, skillName, targets, true)
	if err != nil {
		return nil, err
	}
	manifest, err := LoadManifest(opts.ManifestPath)
	if err != nil {
		return nil, err
	}

	mode := domain.NormalizeInstallMode(opts.Mode)
	storage := opts.SkillStorage
	if storage == "" {
		storage = filepath.Base(resolvedSrc)
	}

	items, actions, srcHash, err := planDeployTargets(dests, resolvedSrc, skillName, storage, mode, opts.Force, manifest)
	if err != nil || opts.DryRun {
		return actions, err
	}

	if err := executeDeployItems(items, resolvedSrc, projectDir, skillName, storage, mode, srcHash, opts.ManifestPath, &manifest); err != nil {
		return nil, err
	}
	return actions, nil
}

func planDeployTargets(
	dests []targetDest,
	resolvedSrc, skillName, storage string,
	mode domain.InstallMode,
	force bool,
	manifest domain.DeploymentManifest,
) ([]deployPlanItem, []DeployAction, string, error) {
	var srcHash string
	ensureSrcHash := func() (string, error) {
		if srcHash != "" {
			return srcHash, nil
		}
		h, err := platform.HashDirSHA256(resolvedSrc)
		if err != nil {
			return "", err
		}
		srcHash = h
		return srcHash, nil
	}

	items := make([]deployPlanItem, 0, len(dests))
	actions := make([]DeployAction, 0, len(dests))
	var conflicts []domain.TargetConflictDetail
	var localMods []string

	for _, td := range dests {
		if rel, err := filepath.Rel(InstallationKey(td.path), resolvedSrc); err == nil && (rel == "." || !strings.HasPrefix(rel, "..")) {
			return nil, nil, "", fmt.Errorf("%s: %w", i18n.T("errors.location_occupied", "path", td.path), domain.ErrInvalidArgument)
		}
		act := DeployAction{SkillName: skillName, Target: td.target, Path: td.path, Mode: mode}

		_, lstatErr := os.Lstat(td.path)
		if errors.Is(lstatErr, os.ErrNotExist) {
			act.Action = ActionLink
			if mode == domain.InstallModeCopy {
				act.Action = ActionCopy
			}
			items = append(items, deployPlanItem{td: td, action: act})
			actions = append(actions, act)
			continue
		}
		if lstatErr != nil {
			return nil, nil, "", fmt.Errorf("%s: %w", i18n.T("errors.location_check_failed", "path", td.path), lstatErr)
		}

		isLink, _ := platform.IsDirLink(td.path)
		matchingLink := isLink && linkPointsTo(td.path, resolvedSrc)
		rec, hasRec := LookupDeployment(manifest, td.path)
		sameManaged := hasRec && sameSkillRecord(rec, storage, skillName)

		switch {
		case matchingLink:
			act.Action = ActionUpdate
			if mode == domain.InstallModeSymlink {
				act.Action = ActionSkip
			}
		case sameManaged:
			if !isLink && rec.Mode == domain.InstallModeCopy && rec.DeployedHash != "" {
				curHash, hashErr := platform.HashDirSHA256(td.path)
				if mode == domain.InstallModeCopy {
					wantHash, err := ensureSrcHash()
					if err != nil {
						return nil, nil, "", err
					}
					if hashErr == nil && curHash == wantHash {
						act.Action = ActionSkip
						break
					}
				}
				if (hashErr != nil || curHash != rec.DeployedHash) && !force {
					act.Action = ActionSkip
					act.Conflict = "local modifications detected"
					localMods = append(localMods, td.path)
					break
				}
			}
			act.Action = ActionUpdate
		default:
			reason := conflictReason(isLink, hasRec, rec)
			if !force {
				act.Action = ActionSkip
				act.Conflict = reason
				conflicts = append(conflicts, domain.TargetConflictDetail{Path: td.path, Reason: reason, Skill: skillName})
			} else {
				act.Action = ActionUpdate
			}
		}

		items = append(items, deployPlanItem{td: td, action: act, exists: true})
		actions = append(actions, act)
	}

	if len(conflicts) > 0 {
		return items, actions, srcHash, &domain.TargetConflictError{Conflicts: conflicts}
	}
	if len(localMods) > 0 {
		return items, actions, srcHash, &domain.LocalModConflictError{SkillName: skillName, Paths: localMods}
	}
	return items, actions, srcHash, nil
}

func executeDeployItems(
	items []deployPlanItem,
	resolvedSrc, projectDir, skillName, storage string,
	mode domain.InstallMode,
	srcHash, manifestPath string,
	manifest *domain.DeploymentManifest,
) error {
	type appliedOp struct {
		dest, backupDir string
		created         bool
	}
	var applied []appliedOp
	now := uint64(time.Now().Unix())
	normProj := platform.NormalizePath(projectDir)

	execErr := func() error {
		for _, item := range items {
			dest := item.td.path
			var deployedHash string
			if item.action.Action == ActionSkip {
				if manifestPath != "" && mode == domain.InstallModeCopy {
					if srcHash == "" {
						var err error
						if srcHash, err = platform.HashDirSHA256(resolvedSrc); err != nil {
							return err
						}
					}
					deployedHash = srcHash
				}
			} else {
				parent := filepath.Dir(dest)
				if err := os.MkdirAll(parent, 0o755); err != nil {
					return err
				}
				var stagedTmp, stagedCopy string
				if mode == domain.InstallModeCopy {
					var err error
					stagedTmp, stagedCopy, deployedHash, err = stageCopyDir(parent, resolvedSrc)
					if err != nil {
						return err
					}
				}
				backupDir, err := backupExistingDest(parent, dest, item.exists)
				if err != nil {
					_ = os.RemoveAll(stagedTmp)
					return err
				}
				applied = append(applied, appliedOp{dest: dest, backupDir: backupDir})
				if mode == domain.InstallModeCopy {
					err = os.Rename(stagedCopy, dest)
					_ = os.RemoveAll(stagedTmp)
				} else {
					err = platform.CreateDirLink(resolvedSrc, dest)
				}
				if err != nil {
					return err
				}
				applied[len(applied)-1].created = true
			}
			if manifestPath != "" {
				UpsertDeployment(manifest, domain.DeploymentRecord{
					SkillStorage: storage, SkillName: skillName, ProjectDir: normProj,
					Target: item.td.target, Path: dest, Mode: mode, DeployedHash: deployedHash, UpdatedAt: now,
				})
			}
		}
		return nil
	}()

	if execErr != nil {
		for i := len(applied) - 1; i >= 0; i-- {
			if applied[i].created {
				_ = removeInstalledEntry(applied[i].dest)
			}
			if applied[i].backupDir != "" {
				_ = os.Rename(filepath.Join(applied[i].backupDir, "original"), applied[i].dest)
				_ = os.RemoveAll(applied[i].backupDir)
			}
		}
		return execErr
	}
	for _, op := range applied {
		if op.backupDir != "" {
			_ = removeInstalledEntry(filepath.Join(op.backupDir, "original"))
			_ = os.RemoveAll(op.backupDir)
		}
	}
	if manifestPath != "" {
		return SaveManifest(manifestPath, *manifest)
	}
	return nil
}

// UninstallSkill removes managed symlink and copy-mode deployments for skillName from targets.
// Locally modified copy-mode deployments are protected unless opts.Force is true.
func UninstallSkill(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, sourceDir, skillName string,
	targets []domain.InstallTarget,
	opts InstallOptions,
) ([]DeployAction, error) {
	if err := library.ValidateName(skillName); err != nil {
		return nil, err
	}
	resolvedSrc, _ := platform.ResolvePath(sourceDir)
	storage := opts.SkillStorage
	if storage == "" && sourceDir != "" {
		storage = filepath.Base(sourceDir)
	}
	manifest, err := LoadManifest(opts.ManifestPath)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		targets = allInstallTargets(reg)
	}
	dests, _ := resolveTargetDests(ctx, reg, projectDir, skillName, targets, false)

	var actions, removable []DeployAction
	var stalePaths, localMods []string

	for _, td := range dests {
		rec, hasRec := LookupDeployment(manifest, td.path)
		if _, err := os.Lstat(td.path); errors.Is(err, os.ErrNotExist) {
			if hasRec && sameSkillRecord(rec, storage, skillName) {
				stalePaths = append(stalePaths, td.path)
			}
			continue
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.T("errors.location_check_failed", "path", td.path), err)
		}

		isLink, err := platform.IsDirLink(td.path)
		if err != nil {
			return nil, err
		}
		act := DeployAction{SkillName: skillName, Target: td.target, Path: td.path, Action: ActionRemove}

		if hasRec && rec.Mode == domain.InstallModeCopy && sameSkillRecord(rec, storage, skillName) && !isLink {
			act.Mode = domain.InstallModeCopy
			if rec.DeployedHash != "" && !opts.Force {
				if curHash, err := platform.HashDirSHA256(td.path); err != nil || curHash != rec.DeployedHash {
					act.Conflict = "local modifications detected"
					localMods = append(localMods, td.path)
				}
			}
		} else if isLink {
			if !linkPointsTo(td.path, resolvedSrc) {
				_, targetErr := platform.ResolvePath(td.path)
				danglingOwned := errors.Is(targetErr, os.ErrNotExist) && hasRec && rec.Mode == domain.InstallModeSymlink && sameSkillRecord(rec, storage, skillName)
				if !danglingOwned {
					if resolvedSrc == "" {
						return nil, fmt.Errorf("%s: %w", i18n.T("errors.link_skill_missing", "path", td.path), domain.ErrNotFound)
					}
					return nil, fmt.Errorf("%s: %w", i18n.T("errors.link_target_mismatch", "path", td.path), domain.ErrInvalidArgument)
				}
			}
			act.Mode = domain.InstallModeSymlink
		} else if !opts.Force {
			return nil, fmt.Errorf("%s: %w", i18n.T("errors.unmanaged_delete_protected", "path", td.path), domain.ErrInvalidArgument)
		} else {
			act.Mode = domain.InstallModeCopy
		}
		actions = append(actions, act)
		removable = append(removable, act)
	}

	if len(localMods) > 0 {
		return actions, &domain.LocalModConflictError{SkillName: skillName, Paths: localMods}
	}
	if opts.DryRun {
		return actions, nil
	}

	dirty := false
	for _, act := range removable {
		if err := removeInstalledEntry(act.Path); err != nil {
			return actions, err
		}
		dirty = RemoveDeployment(&manifest, act.Path) || dirty
	}
	for _, stale := range stalePaths {
		dirty = RemoveDeployment(&manifest, stale) || dirty
	}
	if dirty && opts.ManifestPath != "" {
		return actions, SaveManifest(opts.ManifestPath, manifest)
	}
	return actions, nil
}

func linkPointsTo(linkPath, resolvedSrc string) bool {
	if resolvedSrc == "" {
		return false
	}
	resolved, err := platform.ResolvePath(linkPath)
	return err == nil && platform.SamePath(resolved, resolvedSrc)
}

func conflictReason(isLink, hasRec bool, rec domain.DeploymentRecord) string {
	if hasRec {
		return fmt.Sprintf("managed by another skill %q", rec.SkillName)
	}
	if isLink {
		return "existing symlink points to a different target"
	}
	return "unmanaged file or directory already exists"
}
