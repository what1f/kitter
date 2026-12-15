package config

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// DataFolder classifies a candidate Kitter data directory target.
type DataFolder string

const (
	// DataFolderEmpty means the target is missing or empty; current data moves there.
	DataFolderEmpty DataFolder = "empty"
	// DataFolderExisting means the target already holds Kitter data; Kitter switches to it.
	DataFolderExisting DataFolder = "existing"
)

// MoveReport summarizes any links that could not be repointed during a data move.
type MoveReport struct {
	StaleLinks []string
}

var (
	cacheEntries = map[string]bool{
		"npx-sources":       true,
		"update-cache":      true,
		"update-check.lock": true,
		"crash.log":         true,
	}
	systemNoiseEntries = map[string]bool{
		".DS_Store":   true,
		"Thumbs.db":   true,
		"desktop.ini": true,
	}
)

// CurrentDataDir returns the resolved Kitter data directory for this process.
func CurrentDataDir() string {
	return platform.ResolveDataDir()
}

// InspectLocation validates target against the current process data directory
// and determines whether changing to target will move or switch data.
func InspectLocation(target string) (DataFolder, error) {
	if err := ensureLocationConfigurable(); err != nil {
		return "", err
	}
	return InspectLocationIn(platform.ResolveDataDir(), platform.DefaultDataDir(), target)
}

// InspectLocationIn inspects target relative to explicit current and defaultDir paths.
func InspectLocationIn(current, defaultDir, target string) (DataFolder, error) {
	if !filepath.IsAbs(target) {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.absolute_path_required"), domain.ErrInvalidArgument)
	}
	curNorm := platform.NormalizePath(current)
	tgtNorm := platform.NormalizePath(target)
	if sameNormalized(curNorm, tgtNorm) {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.data_location_same"), domain.ErrInvalidArgument)
	}
	if isNestedPath(curNorm, tgtNorm) || isNestedPath(tgtNorm, curNorm) {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.data_location_nested"), domain.ErrInvalidArgument)
	}

	isDefault := sameNormalized(tgtNorm, platform.NormalizePath(defaultDir))
	dirEntries, err := os.ReadDir(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DataFolderEmpty, nil
		}
		return "", err
	}

	var meaningful []string
	for _, entry := range dirEntries {
		name := entry.Name()
		if systemNoiseEntries[name] {
			continue
		}
		if isDefault && (name == platform.LocationFileName || name == "bin") {
			continue
		}
		meaningful = append(meaningful, name)
	}
	if len(meaningful) == 0 {
		return DataFolderEmpty, nil
	}
	for _, name := range meaningful {
		if name == FileName || name == "registry.json" {
			return DataFolderExisting, nil
		}
	}
	return "", fmt.Errorf("%s: %w", i18n.T("errors.data_location_not_empty"), domain.ErrInvalidArgument)
}

// ChangeLocation moves current data to an empty target or switches to an
// existing Kitter data directory, updating location.json and the process cache.
func ChangeLocation(ctx context.Context, reg *agent.Registry, target string, extraRoots ...string) (DataFolder, MoveReport, error) {
	if err := ensureLocationConfigurable(); err != nil {
		return "", MoveReport{}, err
	}
	return ChangeLocationIn(ctx, reg, platform.ResolveDataDir(), platform.DefaultDataDir(), target, extraRoots...)
}

// ChangeLocationIn performs a data directory move or switch using explicit
// current and defaultDir paths (useful for isolated tests).
func ChangeLocationIn(
	ctx context.Context,
	reg *agent.Registry,
	current, defaultDir, target string,
	extraRoots ...string,
) (DataFolder, MoveReport, error) {
	if sameNormalized(platform.NormalizePath(target), platform.NormalizePath(defaultDir)) {
		target = defaultDir
	}
	kind, err := InspectLocationIn(current, defaultDir, target)
	if err != nil {
		return "", MoveReport{}, err
	}

	var report MoveReport
	switch kind {
	case DataFolderExisting:
		if err := platform.WriteLocation(defaultDir, target); err != nil {
			return "", MoveReport{}, err
		}
	case DataFolderEmpty:
		cfg, err := LoadFrom(current)
		if err != nil {
			return "", MoveReport{}, err
		}
		roots := collectInstallRoots(cfg, extraRoots)
		report, err = moveDataDir(ctx, reg, current, defaultDir, cfg.LibraryDir, roots, target)
		if err != nil {
			return "", MoveReport{}, err
		}
	}

	platform.SetDataDir(target)
	return kind, report, nil
}

func ensureLocationConfigurable() error {
	if os.Getenv("KITTER_HOME") != "" {
		return fmt.Errorf("%s: %w", i18n.T("errors.data_location_env"), domain.ErrInvalidArgument)
	}
	return nil
}

func collectInstallRoots(cfg domain.AppConfig, extraRoots []string) []string {
	var roots []string
	if home, err := platform.UserHome(); err == nil && home != "" {
		roots = append(roots, home)
	}
	roots = append(roots, cfg.RecentProjects...)
	roots = append(roots, extraRoots...)
	return roots
}

type managedLink struct {
	linkPath string
	relPath  string
}

func moveDataDir(
	ctx context.Context,
	reg *agent.Registry,
	current, defaultDir, libraryDir string,
	roots []string,
	target string,
) (MoveReport, error) {
	ownLibrary := platform.SamePath(libraryDir, filepath.Join(current, "skills"))
	links := findManagedLinks(ctx, reg, roots, libraryDir)

	_, statErr := os.Stat(target)
	created := errors.Is(statErr, os.ErrNotExist)
	if err := os.MkdirAll(target, 0o755); err != nil {
		return MoveReport{}, err
	}

	isCurrentDefault := platform.SamePath(current, defaultDir)
	var copied []string

	copyErr := func() error {
		names, err := movableEntries(current, isCurrentDefault)
		if err != nil {
			return err
		}
		for _, name := range names {
			if !ownLibrary && name == "skills" {
				continue
			}
			dst := filepath.Join(target, name)
			copied = append(copied, dst)
			if err := copyEntryPreserveLinks(filepath.Join(current, name), dst); err != nil {
				return err
			}
		}
		if !ownLibrary {
			if _, err := os.Stat(libraryDir); err == nil {
				dst := filepath.Join(target, "skills")
				copied = append(copied, dst)
				if err := copyEntryPreserveLinks(libraryDir, dst); err != nil {
					return err
				}
			}
		}
		cfg, err := LoadFrom(target)
		if err != nil {
			return err
		}
		cfg.LibraryDir = filepath.Join(target, "skills")
		cfg.LibraryFallbackActive = ""
		cfg.LibraryFallbackStored = ""
		if err := SaveTo(target, cfg); err != nil {
			return err
		}
		return platform.WriteLocation(defaultDir, target)
	}()

	if copyErr != nil {
		if created {
			_ = removeEntryNoFollow(target)
		} else {
			for _, p := range copied {
				_ = removeEntryNoFollow(p)
			}
		}
		return MoveReport{}, copyErr
	}

	newLibrary := filepath.Join(target, "skills")
	var report MoveReport
	for _, ml := range links {
		isLink, err := platform.IsDirLink(ml.linkPath)
		if err != nil || !isLink {
			report.StaleLinks = append(report.StaleLinks, ml.linkPath)
			continue
		}
		if err := platform.RemoveDirLink(ml.linkPath); err != nil {
			report.StaleLinks = append(report.StaleLinks, ml.linkPath)
			continue
		}
		if err := platform.CreateDirLink(filepath.Join(newLibrary, ml.relPath), ml.linkPath); err != nil {
			report.StaleLinks = append(report.StaleLinks, ml.linkPath)
		}
	}

	// Clean up moved entries and caches from the old data directory.
	if names, err := movableEntries(current, isCurrentDefault); err == nil {
		for _, name := range names {
			_ = removeEntryNoFollow(filepath.Join(current, name))
		}
	}
	for name := range cacheEntries {
		_ = removeEntryNoFollow(filepath.Join(current, name))
	}
	if !isCurrentDefault {
		_ = os.Remove(current)
	}
	return report, nil
}

func movableEntries(dir string, isDefault bool) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var out []string
	for _, entry := range entries {
		name := entry.Name()
		if cacheEntries[name] || systemNoiseEntries[name] {
			continue
		}
		if isDefault && (name == platform.LocationFileName || name == "bin") {
			continue
		}
		out = append(out, name)
	}
	return out, nil
}

func findManagedLinks(ctx context.Context, reg *agent.Registry, roots []string, libraryDir string) []managedLink {
	if libraryDir == "" {
		return nil
	}
	normLib := platform.NormalizePath(libraryDir)
	home, _ := platform.UserHome()

	folders := make(map[string]bool)
	var links []managedLink

	scanFolder := func(folder string) {
		if folder == "" {
			return
		}
		normFolder := platform.NormalizePath(folder)
		if folders[normFolder] {
			return
		}
		folders[normFolder] = true

		entries, err := os.ReadDir(folder)
		if err != nil {
			return
		}
		for _, entry := range entries {
			p := filepath.Join(folder, entry.Name())
			isLink, err := platform.IsDirLink(p)
			if err != nil || !isLink {
				continue
			}
			target, err := platform.ReadDirLink(p)
			if err != nil {
				continue
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(folder, target)
			}
			if rel, ok := relBelowLibrary(target, libraryDir, normLib); ok {
				links = append(links, managedLink{linkPath: p, relPath: rel})
			}
		}
	}

	for _, root := range roots {
		if root == "" {
			continue
		}
		isGlobal := home != "" && platform.SamePath(root, home)
		scanFolder(filepath.Join(root, ".agents", "skills"))
		if reg == nil {
			continue
		}
		for _, def := range reg.Agents() {
			var folder string
			var ok bool
			if isGlobal {
				folder, ok, _ = reg.Executor().InstallGlobal(ctx, def, home)
			} else {
				folder, ok, _ = reg.Executor().InstallProject(ctx, def, root, home)
			}
			if ok {
				scanFolder(folder)
			}
		}
	}
	return links
}

func relBelowLibrary(target, libraryDir, normLib string) (string, bool) {
	if rel, err := filepath.Rel(libraryDir, target); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		return rel, true
	}
	normTarget := platform.NormalizePath(target)
	if rel, err := filepath.Rel(normLib, normTarget); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		return rel, true
	}
	// A linked source resolves outside the library; check if link target's parent is the library itself.
	parent := platform.NormalizePath(filepath.Dir(target))
	if sameNormalized(parent, normLib) {
		base := filepath.Base(target)
		if base != "" && base != "." {
			return base, true
		}
	}
	return "", false
}

func copyEntryPreserveLinks(src, dst string) error {
	isLink, err := platform.IsDirLink(src)
	if err == nil && isLink {
		rawTarget, err := os.Readlink(src)
		if err == nil && !filepath.IsAbs(rawTarget) && runtime.GOOS != "windows" {
			return os.Symlink(rawTarget, dst)
		}
		target, err := platform.ReadDirLink(src)
		if err != nil {
			return err
		}
		return platform.CreateDirLink(target, dst)
	}

	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		rawTarget, err := os.Readlink(src)
		if err != nil {
			return err
		}
		if err := os.Symlink(rawTarget, dst); err != nil {
			return copySingleFile(src, dst, 0o644)
		}
		return nil
	}
	if info.IsDir() {
		if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := copyEntryPreserveLinks(filepath.Join(src, entry.Name()), filepath.Join(dst, entry.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	return copySingleFile(src, dst, info.Mode().Perm())
}

func copySingleFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if perm == 0 {
		perm = 0o644
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func removeEntryNoFollow(path string) error {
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
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := removeEntryNoFollow(filepath.Join(path, entry.Name())); err != nil {
				return err
			}
		}
		return os.Remove(path)
	}
	return os.Remove(path)
}

func sameNormalized(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func isNestedPath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
