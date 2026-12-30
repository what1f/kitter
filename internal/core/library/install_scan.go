package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

func (l *Library) resolveManifestPath() string {
	if strings.TrimSpace(l.dataDir) != "" {
		return filepath.Join(platform.NormalizePath(l.dataDir), "deployments.json")
	}
	if strings.TrimSpace(l.Config.LibraryDir) != "" {
		return filepath.Join(filepath.Dir(platform.NormalizePath(l.Config.LibraryDir)), "deployments.json")
	}
	return ""
}

func (l *Library) loadDeploymentManifest() domain.DeploymentManifest {
	manifestPath := l.resolveManifestPath()
	if manifestPath == "" {
		return domain.DeploymentManifest{}
	}
	var m domain.DeploymentManifest
	if err := platform.LoadJSON(manifestPath, &m); err != nil {
		return domain.DeploymentManifest{}
	}
	return m
}

func linkRecordKey(p string) string {
	if p == "" {
		return ""
	}
	return filepath.Join(platform.NormalizePath(filepath.Dir(p)), filepath.Base(p))
}

func (l *Library) syncDeploymentRecordsForRemoval(storageName string, removedLinks []string) error {
	if storageName == "" && len(removedLinks) == 0 {
		return nil
	}
	manifestPath := l.resolveManifestPath()
	if manifestPath == "" {
		return nil
	}
	var m domain.DeploymentManifest
	if err := platform.LoadJSON(manifestPath, &m); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if len(m.Records) == 0 {
		return nil
	}

	removedKeys := make(map[string]bool, len(removedLinks))
	for _, p := range removedLinks {
		if k := linkRecordKey(p); k != "" {
			removedKeys[k] = true
		}
	}
	normLib := platform.NormalizePath(l.Config.LibraryDir)

	filtered := make([]domain.DeploymentRecord, 0, len(m.Records))
	changed := false
	for _, rec := range m.Records {
		if rk := linkRecordKey(rec.Path); rk != "" && removedKeys[rk] {
			changed = true
			continue
		}
		if rec.SkillStorage == storageName {
			if rec.Mode == domain.InstallModeSymlink && rec.Path != "" {
				if isLink, _ := platform.IsDirLink(rec.Path); isLink {
					if resolved, rErr := platform.ResolvePath(rec.Path); rErr == nil {
						normResolved := platform.NormalizePath(resolved)
						if normLib != "" && platform.IsStrictlyBelow(normLib, normResolved) {
							if rel, relErr := filepath.Rel(normLib, normResolved); relErr == nil {
								rebound := strings.Split(filepath.ToSlash(rel), "/")[0]
								if rebound != "" && rebound != storageName {
									rec.SkillStorage = rebound
									filtered = append(filtered, rec)
									changed = true
									continue
								}
							}
						}
					}
				}
			}
			changed = true
			continue
		}
		filtered = append(filtered, rec)
	}
	if !changed {
		return nil
	}
	m.Records = filtered
	return platform.SaveJSON(manifestPath, m)
}

func (l *Library) collectProjectInstalledSources(ctx context.Context) []map[string]bool {
	if l.agentReg == nil || len(l.Config.RecentProjects) == 0 {
		return nil
	}
	home, _ := platform.UserHome()
	manifest := l.loadDeploymentManifest()
	out := make([]map[string]bool, 0, len(l.Config.RecentProjects))
	for _, project := range l.Config.RecentProjects {
		if home != "" && platform.SamePath(project, home) {
			continue
		}
		out = append(out, installedSourcesInDir(ctx, l.agentReg, project, home, l.Config.LibraryDir, manifest))
	}
	return out
}

func installedSourcesInDir(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, homeDir, libraryDir string,
	manifest domain.DeploymentManifest,
) map[string]bool {
	roots := collectInstallDirs(ctx, reg, projectDir, homeDir)
	seenRoots := make(map[string]bool, len(roots))
	sources := make(map[string]bool)
	for _, root := range roots {
		seenRoots[platform.NormalizePath(root)] = true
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
			if !isRegularFile(filepath.Join(full, "SKILL.md")) {
				continue
			}
			if resolved, err := platform.ResolvePath(full); err == nil {
				sources[platform.NormalizePath(resolved)] = true
			}
		}
	}
	if libraryDir != "" {
		for _, rec := range manifest.Records {
			if domain.NormalizeInstallMode(rec.Mode) != domain.InstallModeCopy || rec.SkillStorage == "" {
				continue
			}
			if !platform.SamePath(rec.ProjectDir, projectDir) {
				continue
			}
			if !seenRoots[platform.NormalizePath(filepath.Dir(rec.Path))] {
				continue
			}
			if isLink, _ := platform.IsDirLink(rec.Path); isLink {
				continue
			}
			if isRegularFile(filepath.Join(rec.Path, "SKILL.md")) {
				sources[platform.NormalizePath(filepath.Join(libraryDir, rec.SkillStorage))] = true
			}
		}
	}
	return sources
}

func collectInstallDirs(ctx context.Context, reg *agent.Registry, projectDir, homeDir string) []string {
	isGlobal := homeDir != "" && platform.SamePath(projectDir, homeDir)
	seen := make(map[string]bool)
	var dirs []string
	add := func(dir string) {
		if dir == "" {
			return
		}
		norm := platform.NormalizePath(dir)
		if !seen[norm] {
			seen[norm] = true
			dirs = append(dirs, dir)
		}
	}

	add(filepath.Join(projectDir, ".agents", "skills"))
	if reg == nil {
		return dirs
	}
	for _, def := range reg.Agents() {
		var dir string
		var ok bool
		if isGlobal {
			dir, ok, _ = reg.Executor().InstallGlobal(ctx, def, homeDir)
		} else {
			dir, ok, _ = reg.Executor().InstallProject(ctx, def, projectDir, homeDir)
		}
		if ok {
			add(dir)
		}
	}
	return dirs
}

func (l *Library) findAffectedProjects(ctx context.Context, skillPath string) []string {
	if l.agentReg == nil || len(l.Config.RecentProjects) == 0 {
		return nil
	}
	normSkill := platform.NormalizePath(skillPath)
	home, _ := platform.UserHome()
	manifest := l.loadDeploymentManifest()
	var affected []string
	for _, proj := range l.Config.RecentProjects {
		sources := installedSourcesInDir(ctx, l.agentReg, proj, home, l.Config.LibraryDir, manifest)
		if sources[normSkill] {
			affected = append(affected, proj)
		}
	}
	return affected
}

func collectManagedLinksForSource(ctx context.Context, reg *agent.Registry, projectDir, homeDir, normSource string) ([]string, []error) {
	if reg == nil || projectDir == "" || normSource == "" {
		return nil, nil
	}
	var out []string
	var errs []error
	for _, root := range collectInstallDirs(ctx, reg, projectDir, homeDir) {
		entries, err := os.ReadDir(root)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		for _, entry := range entries {
			link := filepath.Join(root, entry.Name())
			isLink, err := platform.IsDirLink(link)
			if err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					errs = append(errs, err)
				}
				continue
			}
			if !isLink {
				continue
			}
			if resolved, err := platform.ResolvePath(link); err == nil && platform.SamePath(resolved, normSource) {
				out = append(out, link)
			}
		}
	}
	return out, errs
}
