package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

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
func Install(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, libraryDir, name string,
	targets []domain.InstallTarget,
) error {
	if err := library.ValidateName(name); err != nil {
		return err
	}
	sourceDir := filepath.Join(libraryDir, name)
	return InstallFromPath(ctx, reg, projectDir, sourceDir, name, targets)
}

// InstallGlobal links <libraryDir>/<name> into each target in user global scope.
func InstallGlobal(
	ctx context.Context,
	reg *agent.Registry,
	libraryDir, name string,
	targets []domain.InstallTarget,
) error {
	home, err := platform.UserHome()
	if err != nil {
		return err
	}
	return Install(ctx, reg, home, libraryDir, name, targets)
}

// InstallFromPath links sourceDir into each target inside projectDir as name.
func InstallFromPath(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, sourceDir, name string,
	targets []domain.InstallTarget,
) error {
	var plan InstallPlan
	if err := plan.Add(ctx, reg, projectDir, sourceDir, name, targets); err != nil {
		return err
	}
	if conflicts := plan.Conflicts(); len(conflicts) > 0 {
		return fmt.Errorf("%s: %w", i18n.T("errors.location_occupied", "path", conflicts[0].Destination), domain.ErrAlreadyExists)
	}
	return plan.Execute()
}

// Uninstall removes managed links for <libraryDir>/<name> from the selected targets in projectDir.
func Uninstall(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, libraryDir, name string,
	targets []domain.InstallTarget,
) error {
	if err := library.ValidateName(name); err != nil {
		return err
	}
	return UninstallFromPath(ctx, reg, projectDir, filepath.Join(libraryDir, name), name, targets)
}

// UninstallGlobal removes managed links for <libraryDir>/<name> from the selected targets in user global scope.
func UninstallGlobal(
	ctx context.Context,
	reg *agent.Registry,
	libraryDir, name string,
	targets []domain.InstallTarget,
) error {
	home, err := platform.UserHome()
	if err != nil {
		return err
	}
	return Uninstall(ctx, reg, home, libraryDir, name, targets)
}

// UninstallFromPath removes managed links pointing to sourceDir from targets in projectDir.
func UninstallFromPath(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, sourceDir, name string,
	targets []domain.InstallTarget,
) error {
	if err := library.ValidateName(name); err != nil {
		return err
	}
	resolvedSrc, _ := filepath.EvalSymlinks(sourceDir)
	homeDir, _ := platform.UserHome()

	var removable []string
	seenKeys := make(map[string]bool)

	for _, target := range targets {
		root, ok, err := ResolveTargetRoot(ctx, reg, projectDir, homeDir, target)
		if err != nil || !ok || root == "" {
			continue
		}
		link := filepath.Join(root, name)
		if _, err := os.Lstat(link); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("%s: %w", i18n.T("errors.location_check_failed", "path", link), err)
		}
		isLink, err := platform.IsDirLink(link)
		if err != nil {
			return err
		}
		if !isLink {
			return fmt.Errorf("%s: %w", i18n.T("errors.unmanaged_delete_protected", "path", link), domain.ErrInvalidArgument)
		}
		if resolvedSrc == "" {
			return fmt.Errorf("%s: %w", i18n.T("errors.link_skill_missing", "path", link), domain.ErrNotFound)
		}
		resolvedLink, err := filepath.EvalSymlinks(link)
		if err != nil || !platform.SamePath(resolvedLink, resolvedSrc) {
			return fmt.Errorf("%s: %w", i18n.T("errors.link_target_mismatch", "path", link), domain.ErrInvalidArgument)
		}
		key := InstallationKey(link)
		if !seenKeys[key] {
			seenKeys[key] = true
			removable = append(removable, link)
		}
	}

	for _, link := range removable {
		if err := platform.RemoveDirLink(link); err != nil {
			return err
		}
	}
	return nil
}

// UninstallAll removes managed links for <libraryDir>/<name> across all known targets in projectDir.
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
	resolvedSrc, err := filepath.EvalSymlinks(sourceDir)
	if err != nil {
		return nil
	}
	homeDir, _ := platform.UserHome()
	for _, target := range allInstallTargets(reg) {
		root, ok, err := ResolveTargetRoot(ctx, reg, projectDir, homeDir, target)
		if err != nil || !ok || root == "" {
			continue
		}
		link := filepath.Join(root, name)
		isLink, err := platform.IsDirLink(link)
		if err != nil || !isLink {
			continue
		}
		if resolvedLink, err := filepath.EvalSymlinks(link); err == nil && platform.SamePath(resolvedLink, resolvedSrc) {
			if err := platform.RemoveDirLink(link); err != nil {
				return err
			}
		}
	}
	return nil
}

// List inspects every target root in projectDir (or user home for global) and
// returns installed skills grouped by skill name, classifying each as managed vs unmanaged.
func List(ctx context.Context, reg *agent.Registry, projectDir, libraryDir string) ([]domain.ProjectSkill, error) {
	normLib := platform.NormalizePath(libraryDir)
	linkedSources := collectLibraryLinkedSources(libraryDir)
	homeDir, _ := platform.UserHome()

	grouped := make(map[string][]domain.ProjectSkillInstallation)
	listedRoots := make(map[string]bool)

	for _, target := range allInstallTargets(reg) {
		parent, ok, err := ResolveTargetRoot(ctx, reg, projectDir, homeDir, target)
		if err != nil || !ok || parent == "" {
			continue
		}
		if listedRoots[parent] {
			continue
		}
		listedRoots[parent] = true

		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			p := filepath.Join(parent, entry.Name())
			skillMD := filepath.Join(p, "SKILL.md")
			if fi, err := os.Stat(skillMD); err != nil || !fi.Mode().IsRegular() {
				continue
			}

			managed := false
			if resolved, err := filepath.EvalSymlinks(p); err == nil {
				normResolved := platform.NormalizePath(resolved)
				if isBelowDir(normLib, normResolved) {
					managed = true
				} else if linkedSources[normResolved] {
					if isLink, err := platform.IsDirLink(p); err == nil && isLink {
						managed = true
					}
				}
			}

			name, _, _ := library.ReadFrontmatter(skillMD)
			if name == "" {
				name = entry.Name()
			}
			grouped[name] = append(grouped[name], domain.ProjectSkillInstallation{
				Target:  target,
				Path:    p,
				Managed: managed,
			})
		}
	}

	names := make([]string, 0, len(grouped))
	for name := range grouped {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]domain.ProjectSkill, 0, len(names))
	for _, name := range names {
		out = append(out, domain.ProjectSkill{
			Name:          name,
			Installations: grouped[name],
		})
	}
	return out, nil
}

// ClassifyRemoval identifies whether an installation is a Kitter-managed link,
// an external symlink/junction, or direct source files.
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
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		target = resolved
	}
	return RemovalInfo{Kind: RemovalExternalLink, Source: target}
}

// RemoveSkill deletes one installed skill entry after verifying its path belongs
// to a valid target directory.
func RemoveSkill(ctx context.Context, reg *agent.Registry, inst domain.ProjectSkillInstallation) error {
	homeDir, _ := platform.UserHome()
	if !IsSupportedInstallationPath(ctx, reg, homeDir, inst) {
		return fmt.Errorf("%s: %w", i18n.T("errors.skill_path_outside_target", "path", inst.Path), domain.ErrInvalidArgument)
	}
	if _, err := os.Lstat(inst.Path); err != nil {
		return fmt.Errorf("%s: %w", i18n.T("errors.not_found", "path", inst.Path), domain.ErrNotFound)
	}
	return removeInstalledEntry(inst.Path)
}

// RemoveSkills removes a batch of skill installations, deduplicating physical
// paths via InstallationKey and collecting per-item failures.
func RemoveSkills(ctx context.Context, reg *agent.Registry, installations []domain.ProjectSkillInstallation) RemovalReport {
	var report RemovalReport
	seen := make(map[string]bool)
	for _, inst := range installations {
		key := InstallationKey(inst.Path)
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := RemoveSkill(ctx, reg, inst); err != nil {
			report.Failures = append(report.Failures, i18n.T("errors.item_detail", "item", inst.Path, "error", err.Error()))
		} else {
			report.Removed++
		}
	}
	return report
}

// InstalledSources returns the set of normalized canonical source directories
// currently installed across all targets in projectDir.
func InstalledSources(ctx context.Context, reg *agent.Registry, projectDir string) map[string]bool {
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
			if resolved, err := filepath.EvalSymlinks(filepath.Join(root, entry.Name())); err == nil {
				sources[platform.NormalizePath(resolved)] = true
			}
		}
	}
	return sources
}

// IsInstalledAny reports whether <libraryDir>/<name> is installed in any target of projectDir.
func IsInstalledAny(ctx context.Context, reg *agent.Registry, projectDir, libraryDir, name string) bool {
	return IsInstalledAnyFromPath(ctx, reg, projectDir, filepath.Join(libraryDir, name), name)
}

// IsInstalledAnyFromPath reports whether sourceDir is installed in any target of projectDir.
func IsInstalledAnyFromPath(ctx context.Context, reg *agent.Registry, projectDir, sourceDir, name string) bool {
	resolvedSrc, err := filepath.EvalSymlinks(sourceDir)
	if err != nil {
		return false
	}
	normSrc := platform.NormalizePath(resolvedSrc)
	homeDir, _ := platform.UserHome()
	for _, target := range allInstallTargets(reg) {
		parent, ok, err := ResolveTargetRoot(ctx, reg, projectDir, homeDir, target)
		if err != nil || !ok || parent == "" {
			continue
		}
		if name != "" {
			if resolved, err := filepath.EvalSymlinks(filepath.Join(parent, name)); err == nil && platform.SamePath(resolved, normSrc) {
				return true
			}
		}
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if resolved, err := filepath.EvalSymlinks(filepath.Join(parent, entry.Name())); err == nil && platform.SamePath(resolved, normSrc) {
				return true
			}
		}
	}
	return false
}

// ProjectsWithSkill returns all projects from candidates where the skill at sourceDir is installed.
func ProjectsWithSkill(
	ctx context.Context,
	reg *agent.Registry,
	candidates []string,
	sourceDir, name string,
) []string {
	var matched []string
	for _, proj := range candidates {
		if IsInstalledAnyFromPath(ctx, reg, proj, sourceDir, name) {
			matched = append(matched, proj)
		}
	}
	return matched
}

func collectLibraryLinkedSources(libraryDir string) map[string]bool {
	out := make(map[string]bool)
	entries, err := os.ReadDir(libraryDir)
	if err != nil {
		return out
	}
	for _, entry := range entries {
		p := filepath.Join(libraryDir, entry.Name())
		isLink, err := platform.IsDirLink(p)
		if err != nil || !isLink {
			continue
		}
		if fi, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if resolved, err := filepath.EvalSymlinks(p); err == nil {
			out[platform.NormalizePath(resolved)] = true
		}
	}
	return out
}

func isBelowDir(parent, child string) bool {
	if parent == "" || child == "" {
		return false
	}
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !filepath.IsAbs(rel) && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
