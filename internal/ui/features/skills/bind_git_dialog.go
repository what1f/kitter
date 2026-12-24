package skills

import (
	"context"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

// bindGitDialog renders the modal used to bind one locally installed skill to an
// upstream Git repository. It scans first, auto-binds a unique match, and otherwise
// presents a single-select candidate list.
func bindGitDialog(store *app.Store, state *pageState) {
	repo := ui.NewSignal("")
	ref := ui.NewSignal("")
	subpath := ui.NewSignal("")
	advancedOpen := ui.NewSignal(false)
	scanning := ui.NewSignal(false)
	binding := ui.NewSignal(false)
	errMsg := ui.NewSignal("")
	candidates := ui.NewSignalFunc[[]domain.SourceCandidate](nil, nil)
	selectedIdx := ui.NewSignal(-1)

	var (
		activeSession *app.BindGitScanSession
		scanSeq       uint64
	)

	closeSession := func() {
		if activeSession != nil {
			_ = activeSession.Close()
			activeSession = nil
		}
	}
	ui.OnCleanup(closeSession)

	reset := func() {
		scanSeq++
		closeSession()
		repo.Set("")
		ref.Set("")
		subpath.Set("")
		advancedOpen.Set(false)
		scanning.Set(false)
		binding.Set(false)
		errMsg.Set("")
		candidates.Set(nil)
		selectedIdx.Set(-1)
	}

	invalidateScan := func() {
		if activeSession == nil && len(candidates.Peek()) == 0 && !scanning.Peek() {
			return
		}
		scanSeq++
		closeSession()
		scanning.Set(false)
		candidates.Set(nil)
		selectedIdx.Set(-1)
	}

	ui.Watch(repo.Get, func(next, prev string) {
		if next != prev {
			invalidateScan()
		}
	})
	ui.Watch(ref.Get, func(next, prev string) {
		if next != prev {
			invalidateScan()
		}
	})
	ui.Watch(subpath.Get, func(next, prev string) {
		if next != prev {
			invalidateScan()
		}
	})

	ui.Watch(state.bindGitOpen.Get, func(open, _ bool) {
		if open {
			reset()
			return
		}
		scanSeq++
		closeSession()
		scanning.Set(false)
		binding.Set(false)
	})

	var bindCandidate func(cand domain.SourceCandidate)
	bindCandidate = func(cand domain.SourceCandidate) {
		if activeSession == nil || binding.Peek() {
			return
		}
		sess := activeSession
		seq := scanSeq
		binding.Set(true)
		errMsg.Set("")
		ch := sess.Bind(context.Background(), cand)
		go func() {
			out := <-ch
			store.Post(func() {
				if seq != scanSeq {
					if out.Err == nil && activeSession == sess {
						activeSession = nil
					}
					return
				}
				binding.Set(false)
				if out.Err != nil {
					errMsg.Set(out.Err.Error())
					return
				}
				closeSession()
				state.bindGitOpen.Set(false)
				key := "bind_git.bound_current"
				if out.Result.UpdateAvailable {
					key = "bind_git.bound_update"
				}
				store.Notify(app.ToastSuccess, i18n.T(key), i18n.T("bind_git.bound_desc", "name", out.Result.Record.Name))
			})
		}()
	}

	runScan := func() {
		if scanning.Peek() || binding.Peek() {
			return
		}
		repoVal := strings.TrimSpace(repo.Peek())
		if repoVal == "" {
			errMsg.Set(i18n.T("errors.source_address_required"))
			return
		}
		storage := state.bindGitStorage.Peek()
		if storage == "" {
			return
		}
		scanSeq++
		closeSession()
		seq := scanSeq
		scanning.Set(true)
		errMsg.Set("")
		candidates.Set(nil)
		selectedIdx.Set(-1)
		req := app.BindGitRequest{
			RepoURL: repoVal,
			Ref:     strings.TrimSpace(ref.Peek()),
			Subpath: strings.TrimSpace(subpath.Peek()),
		}
		store.Skills.ScanBindGitRepoAsync(context.Background(), "id:"+storage, req, func(sess *app.BindGitScanSession, err error) {
			if seq != scanSeq || !state.bindGitOpen.Peek() {
				if sess != nil {
					_ = sess.Close()
				}
				return
			}
			scanning.Set(false)
			if err != nil {
				errMsg.Set(err.Error())
				return
			}
			activeSession = sess
			if cand, ok := sess.AutoMatch(); ok {
				bindCandidate(cand)
				return
			}
			list := sess.Candidates()
			candidates.Set(list)
			if len(list) > 0 {
				selectedIdx.Set(0)
			}
		})
	}

	confirm := func() {
		if binding.Peek() || scanning.Peek() {
			return
		}
		if list := candidates.Peek(); len(list) > 0 {
			idx := selectedIdx.Peek()
			if idx < 0 || idx >= len(list) {
				return
			}
			bindCandidate(list[idx])
			return
		}
		runScan()
	}

	kit.DialogSized(state.bindGitOpen, 520, i18n.T("bind_git.title"), func() {
		kit.MonoMuted(state.bindGitName)

		kit.Field(i18n.T("bind_git.repository"), func() {
			kit.TextInput(
				repo,
				kit.WithPlaceholder(i18n.T("bind_git.repo_placeholder")),
				kit.WithOnSubmit(runScan),
			).Style(s.Width(s.Fill))
		})

		ui.Dynamic(func() {
			icon := ds.IconChevronDown
			if advancedOpen.Get() {
				icon = ds.IconChevronUp
			}
			kit.CompactGhostButton(i18n.T("bind_git.advanced_options"), icon, func() {
				advancedOpen.Set(!advancedOpen.Peek())
			})
		})

		ui.Show(advancedOpen.Get, func() {
			kit.Field(i18n.T("bind_git.ref"), func() {
				kit.TextInput(
					ref,
					kit.WithPlaceholder(i18n.T("bind_git.ref_placeholder")),
					kit.WithOnSubmit(runScan),
				).Style(s.Width(s.Fill))
			})
			kit.Field(i18n.T("bind_git.subpath"), func() {
				kit.TextInput(
					subpath,
					kit.WithPlaceholder(i18n.T("bind_git.subpath_placeholder")),
					kit.WithOnSubmit(runScan),
				).Style(s.Width(s.Fill))
			})
		})

		ui.Show(scanning.Get, func() {
			kit.MutedText(i18n.T("bind_git.scanning"))
		})

		kit.FieldError(errMsg)

		ui.Dynamic(func() {
			list := candidates.Get()
			if len(list) == 0 {
				return
			}
			kit.MutedText(i18n.T("bind_git.multiple_found"))
			kit.FlushCard(func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(220)).Children(func() {
					for i, cand := range list {
						idx := i
						item := cand
						kit.ListRow(kit.ListRowOptions{
							Height:   48,
							Selected: func() bool { return selectedIdx.Get() == idx },
							OnClick:  func() { selectedIdx.Set(idx) },
							Content: func() {
								ui.Show(
									func() bool { return selectedIdx.Get() == idx },
									func() { kit.Icon(ds.IconCheck, 14) },
									func() { ui.Box().Style(s.Width(14), s.Height(14), s.NoShrink(true)) },
								)
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.MinWidth(0)).Children(func() {
										kit.MonoLabel(item.Name).Style(s.SingleLine(true))
										if sub := strings.Trim(item.Subpath, "/"); sub != "" {
											kit.MonoMuted(sub).Style(s.SingleLine(true))
										}
									})
									if desc := strings.TrimSpace(item.Description); desc != "" {
										kit.MutedText(desc).Style(s.SingleLine(true))
									}
								})
							},
						})
					}
				})
			})
		})
	}, func() {
		kit.GhostButton(i18n.T("common.cancel"), func() {
			state.bindGitOpen.Set(false)
		}, kit.WithDisabledFunc(func() bool { return binding.Get() }))
		kit.PrimaryButton(i18n.T("bind_git.bind"), confirm, kit.WithDisabledFunc(func() bool {
			if binding.Get() || scanning.Get() || strings.TrimSpace(repo.Get()) == "" {
				return true
			}
			if list := candidates.Get(); len(list) > 0 {
				idx := selectedIdx.Get()
				return idx < 0 || idx >= len(list)
			}
			return false
		}))
	})
}
