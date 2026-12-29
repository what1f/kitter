package app

import (
	"context"
	"errors"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// ClearPendingConflicts dismisses any pending file conflict dialog state.
func (p *PresetsStore) ClearPendingConflicts() {
	p.mu.Lock()
	p.pendingConflict = nil
	p.mu.Unlock()
	p.root.Post(func() { p.PendingConflicts.Set(nil) })
}

// ResolvePendingConflicts applies overwrite or skip to every pending conflicted file path.
func (p *PresetsStore) ResolvePendingConflicts(overwrite bool) <-chan error {
	p.mu.Lock()
	pc := p.pendingConflict
	p.mu.Unlock()
	if pc == nil || len(pc.Paths) == 0 {
		ch := make(chan error, 1)
		close(ch)
		return ch
	}
	decision := domain.FileDecisionSkip
	if overwrite {
		decision = domain.FileDecisionOverwrite
	}
	dec := make(preset.FileDecisions, len(pc.Paths))
	for _, rel := range pc.Paths {
		dec[rel] = decision
	}
	return p.SyncWithDecisions(pc.PresetID, pc.Project, dec)
}

// Install installs preset id into projectDir for targets via core.Service.
// If unresolved file conflicts are detected, PendingConflicts is populated with the paths.
func (p *PresetsStore) Install(id, projectDir string, targets []domain.InstallTarget) <-chan error {
	return p.runSync(func() error {
		ctx := context.Background()
		isGlobal := projectDir == "" || projectDir == GlobalProjectPath
		normProj := p.resolveProjectPath(projectDir)

		_, err := p.root.svc.InstallPreset(ctx, core.PresetInstallRequest{
			PresetSelector: id,
			ProjectDir:     normProj,
			Global:         isGlobal,
			Targets:        targets,
		})
		p.root.syncFromCore()

		if p.captureConflict(err, id, normProj, true, targets) {
			return err
		}
		if err != nil {
			_ = p.refreshAfterSync()
			return err
		}
		p.ClearPendingConflicts()
		return p.refreshAfterSync()
	})
}

// Sync brings projectDir's installation of preset id up to date via core.Service.
// If unresolved file conflicts are detected, PendingConflicts is populated with the paths.
func (p *PresetsStore) Sync(id, projectDir string) <-chan error {
	return p.runSync(func() error {
		ctx := context.Background()
		normProj := p.resolveProjectPath(projectDir)

		_, err := p.root.svc.SyncPreset(ctx, core.PresetSyncRequest{
			PresetID:   id,
			ProjectDir: normProj,
		})

		if p.captureConflict(err, id, normProj, false, nil) {
			return err
		}
		if err != nil {
			_ = p.refreshAfterSync()
			return err
		}
		p.ClearPendingConflicts()
		return p.refreshAfterSync()
	})
}

// SyncWithDecisions retries a conflicted Install or Sync with explicit per-file decisions.
func (p *PresetsStore) SyncWithDecisions(id, projectDir string, decisions preset.FileDecisions) <-chan error {
	return p.runSync(func() error {
		ctx := context.Background()
		normProj := p.resolveProjectPath(projectDir)

		p.mu.Lock()
		pending := p.pendingConflict
		p.mu.Unlock()

		isInstall := false
		var targets []domain.InstallTarget
		if pending != nil && pending.IsInstall && pending.PresetID == id && platform.SamePath(pending.Project, normProj) {
			isInstall = true
			targets = append([]domain.InstallTarget(nil), pending.Targets...)
		}

		var err error
		if isInstall {
			isGlobal := platform.SamePath(normProj, p.root.HomeDir())
			_, err = p.root.svc.InstallPreset(ctx, core.PresetInstallRequest{
				PresetSelector: id,
				ProjectDir:     normProj,
				Global:         isGlobal,
				Targets:        targets,
				Decisions:      decisions,
			})
			p.root.syncFromCore()
		} else {
			_, err = p.root.svc.SyncPreset(ctx, core.PresetSyncRequest{
				PresetID:   id,
				ProjectDir: normProj,
				Decisions:  decisions,
			})
		}

		if p.captureConflict(err, id, normProj, isInstall, targets) {
			return err
		}
		if err != nil {
			_ = p.refreshAfterSync()
			return err
		}
		p.ClearPendingConflicts()
		return p.refreshAfterSync()
	})
}

// Uninstall removes preset id's owned files, links, and AGENTS.md blocks from projectDir.
func (p *PresetsStore) Uninstall(id, projectDir string) <-chan error {
	return p.runSync(func() error {
		ctx := context.Background()
		isGlobal := projectDir == "" || projectDir == GlobalProjectPath
		normProj := p.resolveProjectPath(projectDir)

		_, _, _, err := p.root.svc.UninstallPreset(ctx, id, normProj, isGlobal)
		if err != nil {
			_ = p.refreshAfterSync()
			return err
		}
		p.ClearPendingConflicts()
		return p.refreshAfterSync()
	})
}

func (p *PresetsStore) resolveProjectPath(projectDir string) string {
	if projectDir == "" || projectDir == GlobalProjectPath {
		return p.root.HomeDir()
	}
	return platform.NormalizePath(projectDir)
}

func (p *PresetsStore) captureConflict(err error, id, proj string, isInstall bool, targets []domain.InstallTarget) bool {
	var conflict *domain.FileConflictError
	if !errors.As(err, &conflict) {
		return false
	}
	pc := &PendingConflict{
		PresetID:  id,
		Project:   proj,
		Paths:     append([]string(nil), conflict.Paths...),
		IsInstall: isInstall,
		Targets:   append([]domain.InstallTarget(nil), targets...),
	}
	p.mu.Lock()
	p.pendingConflict = pc
	p.mu.Unlock()
	p.root.Post(func() { p.PendingConflicts.Set(pc) })
	return true
}

func (p *PresetsStore) refreshAfterSync() error {
	if err := p.Refresh(); err != nil {
		return err
	}
	_ = p.root.Skills.Refresh()
	_ = p.root.Projects.Refresh()
	_ = <-p.root.Projects.RefreshEffective()
	return nil
}

func (p *PresetsStore) runMutation(fn func() error) <-chan error {
	return p.root.runAsync(func() error {
		p.root.Post(func() { p.LastError.Set("") })
		if err := fn(); err != nil {
			p.reportError(err)
			return err
		}
		return nil
	})
}

func (p *PresetsStore) runSync(fn func() error) <-chan error {
	return p.root.runAsync(func() error {
		p.root.Post(func() {
			p.Syncing.Set(true)
			p.LastError.Set("")
		})
		defer p.root.Post(func() { p.Syncing.Set(false) })
		if err := fn(); err != nil {
			var conflict *domain.FileConflictError
			if !errors.As(err, &conflict) {
				p.reportError(err)
			}
			return err
		}
		return nil
	})
}

func (p *PresetsStore) reportError(err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	p.root.Post(func() { p.LastError.Set(msg) })
	s := p.root
	s.Notify(ToastError, msg, "")
}
