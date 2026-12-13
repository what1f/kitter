package settings

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func renderAddAgentDialog(ctx context.Context, store *app.Store, st *settingsState) {
	a := &st.addAgent

	ui.Watch(a.open.Get, func(isOpen, prev bool) {
		if prev && !isOpen {
			a.clearSession()
		}
	})
	ui.Watch(a.mode.Get, func(cur, prev int) {
		if cur != prev {
			a.scanErr.Set("")
		}
	})

	isBusy := func() bool {
		return a.scanning.Get() || a.installing.Get()
	}

	canNotScan := func() bool {
		return isBusy() || strings.TrimSpace(a.sourceInput.Get()) == ""
	}

	canNotInstall := func() bool {
		return isBusy() || len(a.selectedIDs.Get()) == 0
	}

	closeDialog := func() {
		a.clearSession()
		a.open.Set(false)
	}

	doScan := func() {
		input := strings.TrimSpace(a.sourceInput.Peek())
		if input == "" || a.scanning.Peek() || a.installing.Peek() {
			return
		}
		a.clearSession()
		scanCtx, cancel := context.WithCancel(ctx)
		a.mu.Lock()
		a.scanCancel = cancel
		a.mu.Unlock()

		a.scanning.Set(true)
		a.scanErr.Set("")
		a.candidates.Set(nil)
		a.selectedIDs.Set(nil)

		c := ui.Current()
		go func() {
			sess, err := store.Settings.FetchAgents(scanCtx, input)
			if scanCtx.Err() != nil {
				if sess != nil {
					_ = sess.Close()
				}
				return
			}
			if err != nil {
				postUI(store, c, func() {
					a.scanning.Set(false)
					a.scanErr.Set(err.Error())
				})
				return
			}

			cands := sess.Candidates()
			defaults := make([]string, 0, len(cands))
			for _, cand := range cands {
				if cand.Status == app.AgentCandidateReady || cand.Status == app.AgentCandidateOverride {
					defaults = append(defaults, cand.ID)
				}
			}

			a.mu.Lock()
			if scanCtx.Err() != nil || ctx.Err() != nil {
				a.mu.Unlock()
				_ = sess.Close()
				return
			}
			a.session = sess
			a.mu.Unlock()

			postUI(store, c, func() {
				a.scanning.Set(false)
				if len(cands) == 0 {
					a.scanErr.Set(i18n.T("agent_manage.no_candidates"))
					return
				}
				a.selectedIDs.Set(defaults)
				a.candidates.Set(cands)
			})
		}()
	}

	pickLocal := func(directory bool) {
		if a.scanning.Peek() || a.installing.Peek() {
			return
		}
		c := ui.Current()
		opts := mygo.OpenDialogOptions{
			Title:     i18n.T("agent_manage.add"),
			Directory: directory,
		}
		if !directory {
			opts.Filters = []mygo.FileFilter{
				{Name: "JavaScript", Extensions: []string{"js"}},
			}
		}
		go func() {
			paths, err := mygo.Dialog.Open(opts)
			if err != nil || len(paths) == 0 || ctx.Err() != nil {
				return
			}
			chosen := paths[0]
			postUI(store, c, func() {
				a.sourceInput.Set(chosen)
				doScan()
			})
		}()
	}

	doInstall := func() {
		ids := slices.Clone(a.selectedIDs.Peek())
		if len(ids) == 0 || a.installing.Peek() || a.scanning.Peek() {
			return
		}
		a.mu.Lock()
		sess := a.session
		a.mu.Unlock()
		if sess == nil {
			return
		}

		a.installing.Set(true)
		a.scanErr.Set("")
		c := ui.Current()
		ch := sess.Install(ids)
		go func() {
			select {
			case <-ctx.Done():
				return
			case err := <-ch:
				postUI(store, c, func() {
					a.installing.Set(false)
					if err != nil {
						a.scanErr.Set(err.Error())
						return
					}
					a.clearSession()
					a.open.Set(false)
					if len(ids) == 1 {
						store.Notify(app.ToastSuccess, i18n.T("agent_manage.added", "id", ids[0]), "")
					} else {
						store.Notify(app.ToastSuccess, i18n.T("add.added"), "")
					}
				})
			}
		}()
	}

	toggleCandidate := func(id string, checked bool) {
		a.selectedIDs.Update(func(cur []string) []string {
			idx := slices.Index(cur, id)
			if checked {
				if idx >= 0 {
					return cur
				}
				return append(slices.Clone(cur), id)
			}
			if idx < 0 {
				return cur
			}
			next := slices.Clone(cur)
			return slices.Delete(next, idx, idx+1)
		})
	}

	kit.Dialog(a.open, i18n.T("agent_manage.add"), func() {
		kit.SegmentedFill(a.mode,
			i18n.T("agent_manage.github"),
			i18n.T("agent_manage.local"),
		)

		ui.Show(func() bool { return a.mode.Get() == 0 }, func() {
			kit.TextInput(a.sourceInput,
				kit.WithPlaceholder(i18n.T("agent_manage.url_placeholder")),
				kit.WithInputLabel(i18n.T("agent_manage.github")),
				kit.WithOnSubmit(doScan),
				kit.WithInputDisabled(isBusy),
			).Style(s.Width(s.Fill))
		}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
				kit.TextInput(a.sourceInput,
					kit.WithPlaceholder(i18n.T("agent_manage.path")),
					kit.WithInputLabel(i18n.T("agent_manage.local")),
					kit.WithMono(),
					kit.WithOnSubmit(doScan),
					kit.WithInputDisabled(isBusy),
				).Style(s.Grow(1))
				kit.IconButton(ds.IconFile, i18n.T("agent_manage.choose_file"), func() { pickLocal(false) },
					kit.WithVariant(kit.ButtonSecondary),
					kit.WithSize(kit.SizeSM),
					kit.WithDisabledFunc(isBusy),
				)
				kit.IconButton(ds.IconFolderOpen, i18n.T("common.local_folder"), func() { pickLocal(true) },
					kit.WithVariant(kit.ButtonSecondary),
					kit.WithSize(kit.SizeSM),
					kit.WithDisabledFunc(isBusy),
				)
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			kit.Button(i18n.T("add.scan"), doScan,
				kit.WithSize(kit.SizeSM),
				kit.WithIcon(ds.IconSearch),
				kit.WithDisabledFunc(canNotScan),
			)
			ui.Show(a.scanning, func() {
				kit.MutedText(i18n.T("common.scanning"))
			})
		})

		kit.FieldError(a.scanErr)

		ui.Show(func() bool { return len(a.candidates.Get()) > 0 }, func() {
			kit.Divider()
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(220)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.For(a.candidates, candidateKey, func(cand app.AgentCandidate) {
						renderCandidateRow(cand, a.selectedIDs, toggleCandidate)
					})
				})
			})
		})
	}, func() {
		kit.Button(i18n.T("common.cancel"), closeDialog)
		kit.PrimaryButton(i18n.T("agent_manage.add_button"), doInstall,
			kit.WithDisabledFunc(canNotInstall),
		)
	})
}

func renderCandidateRow(
	cand app.AgentCandidate,
	selectedIDs *ui.Signal[[]string],
	onToggle func(id string, checked bool),
) {
	name := cand.Name
	if name == "" {
		name = cand.ID
	}
	if name == "" {
		name = cand.Path
	}

	switch cand.Status {
	case app.AgentCandidateReady, app.AgentCandidateOverride:
		initial := slices.Contains(selectedIDs.Peek(), cand.ID)
		checkedSig := ui.NewSignal(initial)
		last := initial
		ui.Watch(checkedSig.Get, func(v, _ bool) {
			if v == last {
				return
			}
			last = v
			onToggle(cand.ID, v)
		})
		ui.Row().Style(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(8),
			s.Padding(4, 2),
		).Children(func() {
			kit.Checkbox(checkedSig, "")
			kit.AgentMark(cand.Icon, name, 18)
			ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					kit.Text(name).Style(s.SingleLine(true))
					if cand.ID != "" && cand.ID != name {
						kit.Caption(cand.ID).Style(s.SingleLine(true))
					}
				})
				if cand.Status == app.AgentCandidateOverride {
					kit.Caption(i18n.T("agent_manage.override_hint"))
				}
			})
		})

	case app.AgentCandidateAlreadyAdded:
		ui.Row().Style(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(8),
			s.Padding(4, 2),
		).Children(func() {
			kit.AgentMark(cand.Icon, name, 18)
			kit.SecondaryText(name).Style(s.Grow(1), s.SingleLine(true))
			kit.Pill(i18n.T("agent_manage.already_added"))
		})

	default:
		kit.DangerNote(name, cand.Message)
	}
}

func candidateKey(c app.AgentCandidate) string {
	return c.ID + "\x00" + c.Path + "\x00" + string(c.Status)
}
