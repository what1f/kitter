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

func (l *Library) removeDeploymentRecordsByStorage(storageName string) error {
	if storageName == "" {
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
	filtered := make([]domain.DeploymentRecord, 0, len(m.Records))
	removed := false
	for _, rec := range m.Records {
		if rec.SkillStorage == storageName {
			removed = true
			continue
		}
		filtered = append(filtered, rec)
	}
	if !removed {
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
