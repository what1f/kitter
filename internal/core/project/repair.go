package project

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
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
	broken, err := FindBrokenLinks(ctx, reg, projectDir)
	if err != nil {
		return RepairReport{}, err
	}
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
		}
	}
	return report, nil
}

// RepairBrokenLinks attempts to relink dangling skill links in projectDir to a
// matching skill folder inside libraryDir (matching either the old target basename
// or the link's own name). If removeUnrepairable is true, links that cannot be
// matched to libraryDir are removed.
func RepairBrokenLinks(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, libraryDir string,
	removeUnrepairable bool,
) (RepairReport, error) {
	broken, err := FindBrokenLinks(ctx, reg, projectDir)
	if err != nil {
		return RepairReport{}, err
	}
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
			continue
		}

		if removeUnrepairable {
			if err := platform.RemoveDirLink(bl.Path); err != nil {
				report.Failed = append(report.Failed, fmt.Sprintf("%s: %v", bl.Path, err))
			} else {
				report.Removed = append(report.Removed, bl)
			}
		}
	}
	return report, nil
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
