package settings

import (
	"context"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func openAddAgentDialog(st *settingsState) {
	st.setFetchSession(nil)
	st.addSourceTab.Set(0)
	st.addInput.Set("")
	st.addFetching.Set(false)
	st.addInstalling.Set(false)
	st.addError.Set("")
	st.addCandidates.Set(nil)
	st.addSelectedIDs.Set(map[string]bool{})
	st.addOpen.Set(true)
}

func renderAddAgentDialog(ctx context.Context, store *app.Store, st *settingsState) {
	kit.DialogSized(st.addOpen, 520, i18n.T("agent_manage.add"), func() {
		kit.SegmentedFill(st.addSourceTab, i18n.T("agent_manage.github"), i18n.T("agent_manage.local"))

		ui.DynamicOn(st.addSourceTab.Get, func(tab int) {
			if tab == 0 {
				kit.TextInput(st.addInput,
					kit.WithPlaceholder("https://github.com/owner/repo"),
					kit.WithOnSubmit(func() { triggerFetchAgents(ctx, store, st) }),
				)
			} else {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).OnFileDrop(func(files []string) {
					if len(files) > 0 && strings.TrimSpace(files[0]) != "" {
						st.addInput.Set(files[0])
						triggerFetchAgents(ctx, store, st)
					}
				}).Children(func() {
					kit.Button(i18n.T("agent_manage.choose_file"), func() {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: i18n.T("agent_manage.add")})
						if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
							return
						}
						st.addInput.Set(paths[0])
						triggerFetchAgents(ctx, store, st)
					}, kit.WithIcon(ds.IconFile))
					kit.Button(i18n.T("common.local_folder"), func() {
						paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: i18n.T("agent_manage.add"), Directory: true})
						if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
							return
						}
						st.addInput.Set(paths[0])
						triggerFetchAgents(ctx, store, st)
					}, kit.WithIcon(ds.IconFolder))
					kit.MonoMuted(func() string {
						if v := strings.TrimSpace(st.addInput.Get()); v != "" {
							return abbreviateHome(v, store.HomeDir())
						}
						return ""
					}).Style(s.Grow(1), s.SingleLine(true))
				})
			}
		})

		kit.FieldError(st.addError)

		ui.Dynamic(func() {
			cands := st.addCandidates.Get()
			if len(cands) == 0 {
				return
			}
			kit.FlushCard(func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(240)).Children(func() {
					for i, c := range cands {
						renderCandidateRow(st, c, i == len(cands)-1)
					}
				})
			})
		})
	}, func() {
		kit.GhostButton(i18n.T("common.cancel"), func() {
			st.setFetchSession(nil)
			st.addOpen.Set(false)
		})
		ui.DynamicOn(func() int { return len(st.addCandidates.Get()) }, func(n int) {
			if n == 0 {
				kit.PrimaryButton(i18n.T("agent_manage.next"), func() {
					triggerFetchAgents(ctx, store, st)
				}, kit.WithDisabledFunc(func() bool {
					return st.addFetching.Get() || strings.TrimSpace(st.addInput.Get()) == ""
				}))
				return
			}
			kit.PrimaryButton(i18n.T("agent_manage.add_button"), func() {
				installSelectedAgents(store, st)
			}, kit.WithDisabledFunc(func() bool {
				return st.addInstalling.Get() || len(selectedCandidateIDs(st)) == 0
			}))
		})
	})
}

func renderCandidateRow(st *settingsState, c app.AgentCandidate, isLast bool) {
	checked := ui.NewSignal(st.addSelectedIDs.Peek()[c.ID])
	ui.Watch(checked.Get, func(on, _ bool) {
		cur := copyBoolMap(st.addSelectedIDs.Peek())
		if on {
			cur[c.ID] = true
		} else {
			delete(cur, c.ID)
		}
		st.addSelectedIDs.Set(cur)
	})
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Width(s.Fill),
			s.MinHeight(44),
			s.Padding(0, 12),
			s.Gap(10),
		).Children(func() {
			if c.Status != "invalid" {
				kit.Checkbox(checked, "")
			} else {
				kit.IconToned(ds.IconTriangleAlert, kit.ToneDanger, 14).Tooltip(c.Message)
			}
			kit.AgentAvatar(c.Icon, c.Name, 24)
			kit.Text(c.Name).Style(s.Grow(1), s.SingleLine(true))
			if c.Status == "alreadyAdded" {
				kit.Pill(i18n.T("agent_manage.already_added"))
			}
		})
		if !isLast {
			kit.Divider()
		}
	})
}

func triggerFetchAgents(ctx context.Context, store *app.Store, st *settingsState) {
	input := strings.TrimSpace(st.addInput.Peek())
	if input == "" || st.addFetching.Peek() {
		return
	}
	st.addFetching.Set(true)
	st.addError.Set("")
	go func() {
		sess, err := store.Settings.FetchAgents(ctx, input)
		store.Post(func() {
			st.addFetching.Set(false)
			if err != nil {
				st.addError.Set(err.Error())
				return
			}
			st.setFetchSession(sess)
			cands := sess.Candidates()
			sel := map[string]bool{}
			for _, c := range cands {
				if c.Status == "ready" || c.Status == "override" {
					sel[c.ID] = true
				}
			}
			st.addSelectedIDs.Set(sel)
			st.addCandidates.Set(cands)
		})
	}()
}

func installSelectedAgents(store *app.Store, st *settingsState) {
	sess := st.getFetchSession()
	ids := selectedCandidateIDs(st)
	if sess == nil || len(ids) == 0 {
		return
	}
	st.addInstalling.Set(true)
	go func() {
		err := <-sess.Install(ids)
		store.Post(func() {
			st.addInstalling.Set(false)
			if err != nil {
				st.addError.Set(err.Error())
				return
			}
			st.setFetchSession(nil)
			st.addOpen.Set(false)
		})
	}()
}

func selectedCandidateIDs(st *settingsState) []string {
	m := st.addSelectedIDs.Peek()
	out := make([]string, 0, len(m))
	for id, on := range m {
		if on {
			out = append(out, id)
		}
	}
	return out
}

func copyBoolMap(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
