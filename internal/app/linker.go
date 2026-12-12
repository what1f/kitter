package app

import (
	"context"
	"path/filepath"
	"sync"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

var _ preset.SkillLinker = (*SkillLinker)(nil)

// SkillLinker bridges core/preset with core/project and core/library.
// It holds its own lock-isolated references updated via Bind so preset.Store
// callbacks never re-enter Store.mu.
type SkillLinker struct {
	mu      sync.RWMutex
	reg     *agent.Registry
	lib     *library.Library
	homeDir string
}

// NewSkillLinker constructs a SkillLinker bound to store's current services.
func NewSkillLinker(store *Store) *SkillLinker {
	l := &SkillLinker{}
	if store != nil {
		l.Bind(store.AgentRegistry(), store.Library(), store.HomeDir())
	}
	return l
}

// Bind updates the agent registry, library, and home directory used by this linker.
func (l *SkillLinker) Bind(reg *agent.Registry, lib *library.Library, homeDir string) {
	l.mu.Lock()
	l.reg = reg
	l.lib = lib
	l.homeDir = homeDir
	l.mu.Unlock()
}

func (l *SkillLinker) snapshot() (*agent.Registry, *library.Library, string) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.reg, l.lib, l.homeDir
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

// InstallToProject links skill from the library into projectDir for the given targets.
func (l *SkillLinker) InstallToProject(
	ctx context.Context,
	projectDir string,
	skill domain.SkillSummary,
	targets []domain.InstallTarget,
) error {
	reg, lib, _ := l.snapshot()
	sourceDir := resolveSkillSourceDir(lib, skill)
	return project.InstallFromPath(ctx, reg, projectDir, sourceDir, skillLinkName(skill), targets)
}

// RemoveFromProject removes managed links for skill from projectDir for the given targets.
func (l *SkillLinker) RemoveFromProject(
	ctx context.Context,
	projectDir string,
	skill domain.SkillSummary,
	targets []domain.InstallTarget,
) error {
	reg, lib, _ := l.snapshot()
	sourceDir := resolveSkillSourceDir(lib, skill)
	return project.UninstallFromPath(ctx, reg, projectDir, sourceDir, skillLinkName(skill), targets)
}

// HasSkill reports whether skill is currently linked at target in projectDir.
func (l *SkillLinker) HasSkill(
	ctx context.Context,
	projectDir string,
	skill domain.SkillSummary,
	target domain.InstallTarget,
) bool {
	reg, lib, homeDir := l.snapshot()
	root, ok, err := project.ResolveTargetRoot(ctx, reg, projectDir, homeDir, target)
	if err != nil || !ok || root == "" {
		return false
	}
	sourceDir := resolveSkillSourceDir(lib, skill)
	if sourceDir == "" {
		return false
	}
	resolvedSrc, err := filepath.EvalSymlinks(sourceDir)
	if err != nil {
		return false
	}
	linkPath := filepath.Join(root, skillLinkName(skill))
	resolvedLink, err := filepath.EvalSymlinks(linkPath)
	if err != nil {
		return false
	}
	return platform.SamePath(resolvedLink, resolvedSrc)
}
