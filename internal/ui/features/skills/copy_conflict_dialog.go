package skills

import (
	"errors"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

// copyConflictDialog renders the local-modification confirmation modal when installing,
// updating, or uninstalling a copy-mode deployment that was edited after deployment.
func copyConflictDialog(store *app.Store, state *pageState) {
	busy := ui.NewSignal(false)

	ui.Watch(state.copyConflictOpen.Get, func(open, _ bool) {
		if !open {
			busy.Set(false)
		}
	})

	ui.DynamicOn(state.copyConflictOpen.Get, func(open bool) {
		if !open {
			return
		}
		skillName := state.copyConflictSkill.Peek()
		paths := append([]string(nil), state.copyConflictPaths.Peek()...)
		retry := state.copyConflictRetry

		kit.DialogSized(state.copyConflictOpen, 460, skillName, func() {
			kit.WarningHeader(ds.IconAlertTriangle, i18n.T("install.copy_conflict_title"))
			kit.SecondaryText(i18n.T("install.copy_conflict_body"))

			if len(paths) > 0 {
				kit.InsetBox(func() {
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(160)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							for _, p := range paths {
								kit.MonoSecondary(abbreviateHome(p, store.HomeDir())).Style(s.SingleLine(true))
							}
						})
					})
				})
			}
		}, func() {
			kit.GhostButton(i18n.T("install.keep_local_changes"), func() {
				state.copyConflictOpen.Set(false)
			})
			kit.DangerButton(i18n.T("install.overwrite_update"), func() {
				if retry == nil || busy.Peek() {
					return
				}
				busy.Set(true)
				retryCh := retry()
				store.Go(func() {
					err := <-retryCh
					store.Post(func() {
						busy.Set(false)
						if err != nil {
							kit.NotifyError(i18n.T("errors.generic"), err.Error())
							return
						}
						state.copyConflictOpen.Set(false)
					})
				})
			}, kit.WithDisabledFunc(func() bool { return busy.Get() }))
		})
	})
}

func handleLocalModConflict(err error, state *pageState, onForce func() <-chan error) bool {
	var lmErr *domain.LocalModConflictError
	if !errors.As(err, &lmErr) {
		return false
	}
	state.openCopyConflict(lmErr.SkillName, lmErr.Paths, onForce)
	return true
}

func runSkillUpdate(store *app.Store, state *pageState, storage string) {
	go func() {
		err := <-store.Skills.UpdateSkillWithForce(storage, false)
		store.Post(func() {
			if err == nil {
				return
			}
			if handleLocalModConflict(err, state, func() <-chan error {
				return store.Skills.UpdateSkillWithForce(storage, true)
			}) {
				return
			}
			kit.NotifyError(i18n.T("errors.generic"), err.Error())
		})
	}()
}
