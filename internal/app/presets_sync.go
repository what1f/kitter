package app

import (
	"context"
	"errors"

	"github.com/what1f/kitter/internal/core/config"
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

// Install installs preset id into projectDir for targets.
// If unresolved file conflicts are detected, PendingConflicts is populated with the paths.
func (p *PresetsStore) Install(id, projectDir string, targets []domain.InstallTarget) <-chan error {
	return p.runSync(func() error {
		ctx := context.Background()
		normProj := p.resolveProjectPath(projectDir)

		p.root.mu.Lock()
		summaries, err := p.root.lib.ListSummaries(ctx)
		if err == nil {
			_, err = p.root.presets.Install(ctx, id, normProj, targets, summaries)
		}
		if err == nil && !platform.SamePath(normProj, p.root.homeDir) {
			config.TouchProject(&p.root.cfg, normProj)
			_ = config.SaveTo(p.root.dataDir, p.root.cfg)
			p.root.lib.Config = p.root.cfg
		}
		p.root.mu.Unlock()

		if p.captureConflict(err, id, normProj, true, targets) {
			return err
		}
		if err != nil {
			return err
		}
		p.ClearPendingConflicts()
		return p.refreshAfterSync()
	})
}

// Sync brings projectDir's installation of preset id up to date.
// If unresolved file conflicts are detected, PendingConflicts is populated with the paths.
func (p *PresetsStore) Sync(id, projectDir string) <-chan error {
	return p.runSync(func() error {
		ctx := context.Background()
		normProj := p.resolveProjectPath(projectDir)

		p.root.mu.Lock()
		summaries, err := p.root.lib.ListSummaries(ctx)
		if err == nil {
			_, err = p.root.presets.Sync(ctx, id, normProj, summaries, nil)
		}
		p.root.mu.Unlock()

		if p.captureConflict(err, id, normProj, false, nil) {
			return err
		}
		if err != nil {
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

		p.root.mu.Lock()
		summaries, err := p.root.lib.ListSummaries(ctx)
		if err == nil {
			if isInstall {
				_, err = p.root.presets.InstallWithDecisions(ctx, id, normProj, targets, summaries, decisions)
				if err == nil && !platform.SamePath(normProj, p.root.homeDir) {
					config.TouchProject(&p.root.cfg, normProj)
					_ = config.SaveTo(p.root.dataDir, p.root.cfg)
					p.root.lib.Config = p.root.cfg
				}
			} else {
				_, err = p.root.presets.Sync(ctx, id, normProj, summaries, decisions)
			}
		}
		p.root.mu.Unlock()

		if p.captureConflict(err, id, normProj, isInstall, targets) {
			return err
		}
		if err != nil {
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
		normProj := p.resolveProjectPath(projectDir)

		p.root.mu.Lock()
		summaries, err := p.root.lib.ListSummaries(ctx)
		if err == nil {
			_, err = p.root.presets.Uninstall(ctx, id, normProj, summaries)
		}
		p.root.mu.Unlock()
		if err != nil {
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
