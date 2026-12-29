package project

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// RemovalKind classifies what removing a project skill entry will delete.
type RemovalKind string

const (
	RemovalManaged      RemovalKind = "managed"
	RemovalExternalLink RemovalKind = "external_link"
	RemovalSourceFiles  RemovalKind = "source_files"
)

// RemovalInfo describes the classification and link target (when applicable) of an installation.
type RemovalInfo struct {
	Kind   RemovalKind
	Source string
}

// RemovalReport summarizes a batch removal of project skill installations.
type RemovalReport struct {
	Removed  int
	Failures []string
}

// RegisterProject validates projectDir and records it in <dataDir>/config.json.
func RegisterProject(dataDir, projectDir string) (domain.AppConfig, error) {
	info, err := os.Stat(projectDir)
	if err != nil || !info.IsDir() {
		return domain.AppConfig{}, fmt.Errorf("%s: %w", i18n.T("errors.project_missing", "path", projectDir), domain.ErrNotFound)
	}
	cfg, err := config.LoadFrom(dataDir)
	if err != nil {
		return domain.AppConfig{}, err
	}
	config.RememberProject(&cfg, platform.NormalizePath(projectDir))
	if err := config.SaveTo(dataDir, cfg); err != nil {
		return domain.AppConfig{}, err
	}
	return cfg, nil
}

// UnregisterProject removes projectDir from <dataDir>/config.json.
func UnregisterProject(dataDir, projectDir string) (domain.AppConfig, error) {
	cfg, err := config.LoadFrom(dataDir)
	if err != nil {
		return domain.AppConfig{}, err
	}
	config.RemoveProject(&cfg, projectDir)
	if err := config.SaveTo(dataDir, cfg); err != nil {
		return domain.AppConfig{}, err
	}
	return cfg, nil
}

// Install links <libraryDir>/<name> into each target inside projectDir (or user home for global).
func Install(ctx context.Context, reg *agent.Registry, projectDir, libraryDir, name string, targets []domain.InstallTarget) error {
	if err := library.ValidateName(name); err != nil {
		return err
	}
	return InstallFromPath(ctx, reg, projectDir, filepath.Join(libraryDir, name), name, targets)
}

// InstallGlobal links <libraryDir>/<name> into each target in user global scope.
func InstallGlobal(ctx context.Context, reg *agent.Registry, libraryDir, name string, targets []domain.InstallTarget) error {
	home, err := platform.UserHome()
	if err != nil {
		return err
	}
	return Install(ctx, reg, home, libraryDir, name, targets)
}

// InstallFromPath links sourceDir into each target inside projectDir as name.
func InstallFromPath(ctx context.Context, reg *agent.Registry, projectDir, sourceDir, name string, targets []domain.InstallTarget) error {
	var plan InstallPlan
	if err := plan.Add(ctx, reg, projectDir, sourceDir, name, targets); err != nil {
		return err
	}
	if conflicts := plan.Conflicts(); len(conflicts) > 0 {
		return fmt.Errorf("%s: %w", i18n.T("errors.location_occupied", "path", conflicts[0].Destination), domain.ErrAlreadyExists)
	}
	return plan.Execute()
}

// Uninstall removes managed installations for <libraryDir>/<name> from the selected targets in projectDir.
func Uninstall(ctx context.Context, reg *agent.Registry, projectDir, libraryDir, name string, targets []domain.InstallTarget) error {
	if err := library.ValidateName(name); err != nil {
		return err
	}
	_, err := UninstallSkill(ctx, reg, projectDir, filepath.Join(libraryDir, name), name, targets, InstallOptions{
		ManifestPath: inferManifestPath(libraryDir, ""),
		SkillStorage: name,
	})
	return err
}

// UninstallGlobal removes managed installations for <libraryDir>/<name> from user global scope.
func UninstallGlobal(ctx context.Context, reg *agent.Registry, libraryDir, name string, targets []domain.InstallTarget) error {
	home, err := platform.UserHome()
	if err != nil {
		return err
	}
	return Uninstall(ctx, reg, home, libraryDir, name, targets)
}

// UninstallFromPath removes managed links or manifest-tracked copies for sourceDir from targets in projectDir.
func UninstallFromPath(ctx context.Context, reg *agent.Registry, projectDir, sourceDir, name string, targets []domain.InstallTarget) error {
	_, err := UninstallSkill(ctx, reg, projectDir, sourceDir, name, targets, InstallOptions{
		ManifestPath: inferManifestPath(filepath.Dir(sourceDir), ""),
		SkillStorage: filepath.Base(sourceDir),
	})
	return err
}

// UninstallAll removes managed installations for <libraryDir>/<name> across all known targets in projectDir.
func UninstallAll(ctx context.Context, reg *agent.Registry, projectDir, libraryDir, name string) error {
	if err := library.ValidateName(name); err != nil {
		return err
	}
	return UninstallAllFromPath(ctx, reg, projectDir, filepath.Join(libraryDir, name), name)
}

// UninstallAllFromPath removes managed links pointing to sourceDir across all known targets in projectDir.
func UninstallAllFromPath(ctx context.Context, reg *agent.Registry, projectDir, sourceDir, name string) error {
	if err := library.ValidateName(name); err != nil {
		return err
	}
	resolvedSrc, _ := platform.ResolvePath(sourceDir)
	manifestPath := inferManifestPath(filepath.Dir(sourceDir), "")
	manifest, _ := LoadManifest(manifestPath)
	storage := filepath.Base(sourceDir)
	homeDir, _ := platform.UserHome()
	dirty := false

	for _, target := range allInstallTargets(reg) {
		root, ok, err := ResolveTargetRoot(ctx, reg, projectDir, homeDir, target)
		if err != nil || !ok || root == "" {
			continue
		}
		dest := filepath.Join(root, name)
		isLink, _ := platform.IsDirLink(dest)
		if isLink && linkPointsTo(dest, resolvedSrc) {
			if err := platform.RemoveDirLink(dest); err != nil {
				return err
			}
			dirty = RemoveDeployment(&manifest, dest) || dirty
			continue
		}
		if !isLink {
			if rec, ok := LookupDeployment(manifest, dest); ok && rec.Mode == domain.InstallModeCopy && sameSkillRecord(rec, storage, name) {
				if err := removeInstalledEntry(dest); err != nil {
					return err
				}
				dirty = RemoveDeployment(&manifest, dest) || dirty
			}
		}
	}
	if dirty && manifestPath != "" {
		return SaveManifest(manifestPath, manifest)
	}
	return nil
}

// List inspects every target root in projectDir and returns installed skills grouped by skill name.
func List(ctx context.Context, reg *agent.Registry, projectDir, libraryDir string) ([]domain.ProjectSkill, error) {
	return ListWithManifest(ctx, reg, projectDir, libraryDir, "")
}

// ListWithManifest inspects every target root in projectDir using manifestPath to detect copy-mode deployments.
func ListWithManifest(ctx context.Context, reg *agent.Registry, projectDir, libraryDir, manifestPath string) ([]domain.ProjectSkill, error) {
	detailed, err := InstalledSkills(ctx, reg, projectDir, libraryDir, manifestPath)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ProjectSkill, 0, len(detailed))
	for _, sk := range detailed {
		insts := make([]domain.ProjectSkillInstallation, 0, len(sk.Installations))
		for _, inst := range sk.Installations {
			insts = append(insts, domain.ProjectSkillInstallation{
				Target:       inst.Target,
				Path:         inst.Path,
				Managed:      inst.Managed,
				SkillStorage: inst.SkillStorage,
			})
		}
		out = append(out, domain.ProjectSkill{Name: sk.Name, Installations: insts})
	}
	return out, nil
}

// ClassifyRemoval identifies whether an installation is Kitter-managed, an external symlink, or direct source files.
func ClassifyRemoval(inst domain.ProjectSkillInstallation) RemovalInfo {
	if inst.Managed {
		return RemovalInfo{Kind: RemovalManaged}
	}
	isLink, err := platform.IsDirLink(inst.Path)
	if err != nil || !isLink {
		return RemovalInfo{Kind: RemovalSourceFiles}
	}
	target, err := platform.ReadDirLink(inst.Path)
	if err != nil {
		return RemovalInfo{Kind: RemovalExternalLink}
	}
	if resolved, err := platform.ResolvePath(target); err == nil {
		target = resolved
	}
	return RemovalInfo{Kind: RemovalExternalLink, Source: target}
}

// RemoveSkill deletes one installed skill entry after verifying its path belongs to a valid target directory.
func RemoveSkill(ctx context.Context, reg *agent.Registry, inst domain.ProjectSkillInstallation) error {
	return RemoveSkillWithManifest(ctx, reg, inst, "")
}

// RemoveSkillWithManifest deletes one installed skill entry and removes any matching manifest record.
func RemoveSkillWithManifest(ctx context.Context, reg *agent.Registry, inst domain.ProjectSkillInstallation, manifestPath string) error {
	homeDir, _ := platform.UserHome()
	if !IsSupportedInstallationPath(ctx, reg, homeDir, inst) {
		return fmt.Errorf("%s: %w", i18n.T("errors.skill_path_outside_target", "path", inst.Path), domain.ErrInvalidArgument)
	}
	if _, err := os.Lstat(inst.Path); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("errors.not_found", "path", inst.Path), domain.ErrNotFound)
	}
	if err := removeInstalledEntry(inst.Path); err != nil {
		return err
	}
	if manifestPath != "" {
		if manifest, err := LoadManifest(manifestPath); err == nil && RemoveDeployment(&manifest, inst.Path) {
			return SaveManifest(manifestPath, manifest)
		}
	}
	return nil
}

// RemoveSkills removes a batch of skill installations, deduplicating physical paths via InstallationKey.
func RemoveSkills(ctx context.Context, reg *agent.Registry, installations []domain.ProjectSkillInstallation) RemovalReport {
	return RemoveSkillsWithManifest(ctx, reg, installations, "")
}

// RemoveSkillsWithManifest removes a batch of skill installations and updates deployments.json.
func RemoveSkillsWithManifest(ctx context.Context, reg *agent.Registry, installations []domain.ProjectSkillInstallation, manifestPath string) RemovalReport {
	var report RemovalReport
	seen := make(map[string]bool)
	manifest, _ := LoadManifest(manifestPath)
	dirty := false
	for _, inst := range installations {
		key := InstallationKey(inst.Path)
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := RemoveSkillWithManifest(ctx, reg, inst, ""); err != nil {
			report.Failures = append(report.Failures, i18n.T("errors.item_detail", "item", inst.Path, "error", err.Error()))
		} else {
			report.Removed++
			dirty = RemoveDeployment(&manifest, inst.Path) || dirty
		}
	}
	if dirty && manifestPath != "" {
		if err := SaveManifest(manifestPath, manifest); err != nil {
			report.Failures = append(report.Failures, i18n.T("errors.item_detail", "item", manifestPath, "error", err.Error()))
		}
	}
	return report
}

// InstalledSources returns normalized canonical source directories installed across all targets in projectDir.
func InstalledSources(ctx context.Context, reg *agent.Registry, projectDir string) map[string]bool {
	return InstalledSourcesWithManifest(ctx, reg, projectDir, "", "")
}

// InstalledSourcesWithManifest includes both symlink targets and manifest-tracked copy deployments.
func InstalledSourcesWithManifest(ctx context.Context, reg *agent.Registry, projectDir, libraryDir, manifestPath string) map[string]bool {
	homeDir, _ := platform.UserHome()
	seenRoots := make(map[string]bool)
	sources := make(map[string]bool)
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
			full := filepath.Join(root, entry.Name())
			isLink, err := platform.IsDirLink(full)
			if err != nil || !isLink {
				continue
			}
			if fi, err := os.Stat(filepath.Join(full, "SKILL.md")); err != nil || !fi.Mode().IsRegular() {
				continue
			}
			if resolved, err := platform.ResolvePath(full); err == nil {
				sources[platform.NormalizePath(resolved)] = true
			}
		}
	}
	if resolvedManifest := inferManifestPath(libraryDir, manifestPath); resolvedManifest != "" && libraryDir != "" {
		if manifest, err := LoadManifest(resolvedManifest); err == nil {
			for _, rec := range FindDeploymentsByProject(manifest, projectDir) {
				if rec.Mode != domain.InstallModeCopy || rec.SkillStorage == "" {
					continue
				}
				if !seenRoots[platform.NormalizePath(filepath.Dir(rec.Path))] {
					continue
				}
				if isLink, _ := platform.IsDirLink(rec.Path); isLink {
					continue
				}
				if fi, err := os.Stat(filepath.Join(rec.Path, "SKILL.md")); err == nil && fi.Mode().IsRegular() {
					sources[platform.NormalizePath(filepath.Join(libraryDir, rec.SkillStorage))] = true
				}
			}
		}
	}
	return sources
}

// IsInstalledAny reports whether <libraryDir>/<name> is installed in any target of projectDir.
func IsInstalledAny(ctx context.Context, reg *agent.Registry, projectDir, libraryDir, name string) bool {
	return IsInstalledAnyWithManifest(ctx, reg, projectDir, filepath.Join(libraryDir, name), name, inferManifestPath(libraryDir, ""), name)
}

// IsInstalledAnyFromPath reports whether sourceDir is installed in any target of projectDir.
func IsInstalledAnyFromPath(ctx context.Context, reg *agent.Registry, projectDir, sourceDir, name string) bool {
	return IsInstalledAnyWithManifest(ctx, reg, projectDir, sourceDir, name, inferManifestPath(filepath.Dir(sourceDir), ""), filepath.Base(sourceDir))
}

// IsInstalledAnyWithManifest reports whether a skill is installed via symlink or manifest-tracked copy in projectDir.
func IsInstalledAnyWithManifest(ctx context.Context, reg *agent.Registry, projectDir, sourceDir, name, manifestPath, skillStorage string) bool {
	found, err := FindSkillInstallations(ctx, reg, projectDir, sourceDir, name, manifestPath, skillStorage)
	return err == nil && len(found) > 0
}

// ProjectsWithSkill returns all projects from candidates where the skill at sourceDir is installed.
func ProjectsWithSkill(ctx context.Context, reg *agent.Registry, candidates []string, sourceDir, name string) []string {
	return ProjectsWithSkillWithManifest(ctx, reg, candidates, sourceDir, name, inferManifestPath(filepath.Dir(sourceDir), ""), filepath.Base(sourceDir))
}

// ProjectsWithSkillWithManifest returns all projects where sourceDir is deployed via symlink or copy mode.
func ProjectsWithSkillWithManifest(ctx context.Context, reg *agent.Registry, candidates []string, sourceDir, name, manifestPath, skillStorage string) []string {
	var matched []string
	for _, proj := range candidates {
		if IsInstalledAnyWithManifest(ctx, reg, proj, sourceDir, name, manifestPath, skillStorage) {
			matched = append(matched, proj)
		}
	}
	return matched
}

func collectLibraryLinkedSources(libraryDir string) map[string]string {
	out := make(map[string]string)
	entries, err := os.ReadDir(libraryDir)
	if err != nil {
		return out
	}
	for _, entry := range entries {
		p := filepath.Join(libraryDir, entry.Name())
		if isLink, err := platform.IsDirLink(p); err != nil || !isLink {
			continue
		}
		if fi, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if resolved, err := platform.ResolvePath(p); err == nil {
			out[platform.NormalizePath(resolved)] = entry.Name()
		}
	}
	return out
}

func isBelowDir(parent, child string) bool {
	return platform.IsStrictlyBelow(parent, child)
}
