package core

import (
	"context"
	"os"
	"path/filepath"
	"sync"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

var _ preset.SkillLinker = (*ProjectSkillLinker)(nil)

// ProjectSkillLinker is the single shared SkillLinker implementation bridging
// core/preset with core/project and core/library for both CLI and GUI.
type ProjectSkillLinker struct {
	mu          sync.RWMutex
	deployMu    *sync.Mutex
	reg         *agent.Registry
	lib         *library.Library
	homeDir     string
	installMode domain.InstallMode
}

// NewProjectSkillLinker constructs a ProjectSkillLinker bound to the given services.
func NewProjectSkillLinker(reg *agent.Registry, lib *library.Library, homeDir string) *ProjectSkillLinker {
	return &ProjectSkillLinker{
		reg:     reg,
		lib:     lib,
		homeDir: homeDir,
	}
}

// Bind updates the agent registry, library, and home directory used by this linker.
func (l *ProjectSkillLinker) Bind(reg *agent.Registry, lib *library.Library, homeDir string) {
	l.mu.Lock()
	l.reg = reg
	l.lib = lib
	l.homeDir = homeDir
	l.mu.Unlock()
}

// SetInstallMode overrides the deployment mode used by InstallToProject.
// Passing an empty InstallMode reverts to library Config.DefaultInstallMode.
func (l *ProjectSkillLinker) SetInstallMode(mode domain.InstallMode) {
	l.mu.Lock()
	if mode == "" {
		l.installMode = ""
	} else {
		l.installMode = domain.NormalizeInstallMode(mode)
	}
	l.mu.Unlock()
}

// InstallMode returns the active deployment mode, defaulting to Config.DefaultInstallMode.
func (l *ProjectSkillLinker) InstallMode() domain.InstallMode {
	l.mu.RLock()
	mode := l.installMode
	lib := l.lib
	l.mu.RUnlock()
	if mode != "" {
		return domain.NormalizeInstallMode(mode)
	}
	if lib != nil {
		return domain.NormalizeInstallMode(lib.Config.DefaultInstallMode)
	}
	return domain.InstallModeSymlink
}

// SetDeployMutex attaches a shared mutex used to serialize deployment manifest writes.
func (l *ProjectSkillLinker) SetDeployMutex(mu *sync.Mutex) {
	l.mu.Lock()
	l.deployMu = mu
	l.mu.Unlock()
}

func (l *ProjectSkillLinker) snapshot() (*agent.Registry, *library.Library, string, domain.InstallMode, *sync.Mutex) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	mode := l.installMode
	if mode == "" && l.lib != nil {
		mode = l.lib.Config.DefaultInstallMode
	}
	return l.reg, l.lib, l.homeDir, domain.NormalizeInstallMode(mode), l.deployMu
}

func linkerManifestPath(lib *library.Library) string {
	if lib == nil || lib.DataDir() == "" {
		return ""
	}
	return project.ResolveManifestPath(lib.DataDir())
}

func resolveSkillSourceDir(lib *library.Library, skill domain.SkillSummary) string {
	if skill.Path != "" {
		return skill.Path
	}
	if lib == nil {
		return ""
	}
	storage := skill.Record.EffectiveStorageName()
	if p, err := lib.SkillPathByStorage(storage); err == nil {
		return p
	}
	return filepath.Join(lib.LibraryDir(), storage)
}

func skillLinkName(skill domain.SkillSummary) string {
	if skill.Record.Name != "" {
		return skill.Record.Name
	}
	return skill.Record.EffectiveStorageName()
}

// InstallToProject deploys skill from the library into projectDir for the given targets
// using the configured InstallMode (symlink or copy).
func (l *ProjectSkillLinker) InstallToProject(
	ctx context.Context,
	projectDir string,
	skill domain.SkillSummary,
	targets []domain.InstallTarget,
) error {
	reg, lib, _, mode, deployMu := l.snapshot()
	if deployMu != nil {
		deployMu.Lock()
		defer deployMu.Unlock()
	}
	sourceDir := resolveSkillSourceDir(lib, skill)
	_, err := project.DeploySkill(ctx, reg, projectDir, sourceDir, skillLinkName(skill), targets, project.InstallOptions{
		Mode:         mode,
		ManifestPath: linkerManifestPath(lib),
		SkillStorage: skill.Record.EffectiveStorageName(),
	})
	return err
}

// RemoveFromProject removes managed symlink or copy-mode deployments for skill from projectDir.
func (l *ProjectSkillLinker) RemoveFromProject(
	ctx context.Context,
	projectDir string,
	skill domain.SkillSummary,
	targets []domain.InstallTarget,
) error {
	reg, lib, _, _, deployMu := l.snapshot()
	if deployMu != nil {
		deployMu.Lock()
		defer deployMu.Unlock()
	}
	sourceDir := resolveSkillSourceDir(lib, skill)
	_, err := project.UninstallSkill(ctx, reg, projectDir, sourceDir, skillLinkName(skill), targets, project.InstallOptions{
		ManifestPath: linkerManifestPath(lib),
		SkillStorage: skill.Record.EffectiveStorageName(),
	})
	return err
}

// HasSkill reports whether skill is currently deployed (via symlink or copy mode) at target in projectDir.
func (l *ProjectSkillLinker) HasSkill(
	ctx context.Context,
	projectDir string,
	skill domain.SkillSummary,
	target domain.InstallTarget,
) bool {
	reg, lib, homeDir, _, _ := l.snapshot()
	root, ok, err := project.ResolveTargetRoot(ctx, reg, projectDir, homeDir, target)
	if err != nil || !ok || root == "" {
		return false
	}
	destPath := filepath.Join(root, skillLinkName(skill))

	if sourceDir := resolveSkillSourceDir(lib, skill); sourceDir != "" {
		if resolvedSrc, err := platform.ResolvePath(sourceDir); err == nil {
			if resolvedLink, err := platform.ResolvePath(destPath); err == nil && platform.SamePath(resolvedLink, resolvedSrc) {
				return true
			}
		}
	}

	mp := linkerManifestPath(lib)
	if mp == "" {
		return false
	}
	manifest, err := project.LoadManifest(mp)
	if err != nil {
		return false
	}
	rec, ok := project.LookupDeployment(manifest, destPath)
	if !ok || rec.Mode != domain.InstallModeCopy {
		return false
	}
	storage := skill.Record.EffectiveStorageName()
	if storage != "" && rec.SkillStorage != "" && rec.SkillStorage != storage {
		return false
	}
	fi, err := os.Stat(filepath.Join(destPath, "SKILL.md"))
	return err == nil && fi.Mode().IsRegular()
}
