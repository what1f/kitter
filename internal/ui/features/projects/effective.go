package projects

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type effectiveRow struct {
	Key       string
	AgentID   domain.AgentID
	AgentName string
	AgentIcon domain.AgentIcon
	Skill     domain.EffectiveSkill
}

func effectivePanel(store *app.Store, selectedAgentID *ui.Signal[domain.AgentID]) {
	homeDir := store.HomeDir()
	searchQuery := ui.NewSignal("")
	scopeIdx := ui.NewSignal(scopeViewToIndex(store.Projects.ScopeView.Peek()))
	sourceIdx := ui.NewSignal(sourceFilterToIndex(store.Projects.SourceFilter.Peek()))

	ui.Watch(scopeIdx.Get, func(idx, prev int) {
		if idx == prev {
			return
		}
		want := indexToScopeView(idx)
		if store.Projects.ScopeView.Peek() != want {
			store.Projects.SetScopeView(want)
		}
	})
	ui.Watch(store.Projects.ScopeView.Get, func(v, _ app.ScopeView) {
		idx := scopeViewToIndex(v)
		if scopeIdx.Peek() != idx {
			scopeIdx.Set(idx)
		}
	})

	ui.Watch(sourceIdx.Get, func(idx, prev int) {
		if idx == prev {
			return
		}
		want := indexToSourceFilter(idx)
		if store.Projects.SourceFilter.Peek() != want {
			store.Projects.SetSourceFilter(want)
		}
	})
	ui.Watch(store.Projects.SourceFilter.Get, func(v, _ app.SourceFilter) {
		idx := sourceFilterToIndex(v)
		if sourceIdx.Peek() != idx {
			sourceIdx.Set(idx)
		}
	})

	agentsMap := ui.NewMemoFunc(func() map[domain.AgentID]agentMeta {
		return agentLookupMap(store.Settings.Agents.Get())
	}, nil)

	visibleRows := ui.NewMemoFunc(func() []effectiveRow {
		estimates := store.Projects.EffectiveEstimates.Get()
		filterAgent := selectedAgentID.Get()
		q := strings.ToLower(strings.TrimSpace(searchQuery.Get()))
		lookup := agentsMap.Get()

		out := make([]effectiveRow, 0, 32)
		for _, est := range estimates {
			if filterAgent != "" && est.AgentID != filterAgent {
				continue
			}
			meta := lookup[est.AgentID]
			agentName := est.AgentName
			if agentName == "" {
				agentName = meta.Name
			}
			if agentName == "" {
				agentName = string(est.AgentID)
			}
			for i, sk := range est.Skills {
				if q != "" {
					hay := strings.ToLower(sk.Name + " " + sk.Description + " " + sk.File)
					if !strings.Contains(hay, q) {
						continue
					}
				}
				key := fmt.Sprintf("%s:%s:%s:%d", est.AgentID, sk.ID, sk.File, i)
				out = append(out, effectiveRow{
					Key:       key,
					AgentID:   est.AgentID,
					AgentName: agentName,
					AgentIcon: meta.Icon,
					Skill:     sk,
				})
			}
		}
		return out
	}, nil)

	ui.Column().Style(
		s.Width(s.Fill),
		s.Grow(1),
		s.Padding(12, 16),
		s.Gap(10),
		s.Overflow(s.Clip),
	).Children(func() {
		effectiveToolbar(store, scopeIdx, sourceIdx, searchQuery)
		effectiveDiagnosticsBanner(store)
		agentEstimateCards(store, selectedAgentID, agentsMap)

		ui.Column().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Overflow(s.Clip),
		).Children(func() {
			ui.Show(func() bool {
				return store.Projects.Scanning.Get() && len(visibleRows.Get()) == 0
			}, func() {
				kit.EmptyState(ds.IconClock, i18n.T("projects.scanning_project"), "")
			}, func() {
				ui.Show(func() bool { return len(visibleRows.Get()) == 0 }, func() {
					ui.Dynamic(func() {
						kit.EmptyState(ds.IconSparkle, effectiveEmptyMessage(store, selectedAgentID.Get(), agentsMap.Get()), "")
					})
				}, func() {
					kit.VirtualList(visibleRows, func(r effectiveRow) string { return r.Key }, func(r effectiveRow, _ ui.ListRow) {
						effectiveSkillRow(r, selectedAgentID, homeDir)
					}).EstimatedRowHeight(62)
				})
			})
		})
	})
}

func effectiveToolbar(
	store *app.Store,
	scopeIdx *ui.Signal[int],
	sourceIdx *ui.Signal[int],
	searchQuery *ui.Signal[string],
) {
	ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Wrap(true),
		s.Align(s.Center),
		s.Gap(8),
		s.NoShrink(true),
	).Children(func() {
		ui.Show(func() bool {
			return store.Projects.SelectedProject.Get() != app.GlobalProjectPath
		}, func() {
			kit.Segmented(
				scopeIdx,
				i18n.T("common.all_skills"),
				projectScopeLabel(),
				i18n.T("common.global"),
			)
		}, func() {
			kit.Chip(i18n.T("common.global"), kit.WithChipIcon(ds.IconHouse))
		})

		kit.Segmented(
			sourceIdx,
			i18n.T("common.all_skills"),
			i18n.T("common.skills"),
			i18n.T("common.plugins"),
		)

		kit.SearchField(searchQuery, kit.WithPlaceholder(i18n.T("common.search_skills"))).
			Style(s.Grow(1), s.MinWidth(160), s.MaxWidth(260))

		ui.Show(store.Projects.Scanning, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
				kit.StatusDot(kit.ToneAccent, 8)
				kit.Button(i18n.T("common.cancel"), func() {
					store.Projects.CancelEffectiveScan()
				}, kit.WithIcon(ds.IconX), kit.WithSize(kit.SizeSM))
			})
		}, func() {
			kit.Button(i18n.T("projects.refresh_context"), func() {
				store.Projects.RefreshEffective()
			}, kit.WithIcon(ds.IconRotateCW), kit.WithSize(kit.SizeSM))
		})
	})
}

func effectiveDiagnosticsBanner(store *app.Store) {
	ui.Show(func() bool { return len(store.Projects.EffectiveDiagnostics.Get()) > 0 }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.NoShrink(true)).Children(func() {
			ui.Dynamic(func() {
				for _, diag := range store.Projects.EffectiveDiagnostics.Get() {
					title := diag.AgentID
					if title == "" {
						title = diag.File
					}
					kit.DangerNote(title, diag.Message)
				}
			})
		})
	})
}

func agentEstimateCards(
	store *app.Store,
	selectedAgentID *ui.Signal[domain.AgentID],
	agentsMap *ui.Memo[map[domain.AgentID]agentMeta],
) {
	ui.Show(func() bool { return len(store.Projects.EffectiveEstimates.Get()) > 0 }, func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Wrap(true),
			s.Gap(8),
			s.NoShrink(true),
		).Children(func() {
			ui.Dynamic(func() {
				estimates := store.Projects.EffectiveEstimates.Get()
				lookup := agentsMap.Get()
				for _, item := range estimates {
					est := item
					meta := lookup[est.AgentID]
					name := est.AgentName
					if name == "" {
						name = meta.Name
					}
					if name == "" {
						name = string(est.AgentID)
					}

					ui.Box().Style(s.MinWidth(168), s.MaxWidth(240), s.Grow(1)).Children(func() {
						kit.Pane(func() {
							kit.ListRow(kit.ListRowOptions{
								Height: 54,
								Selected: func() bool {
									return selectedAgentID.Get() == est.AgentID
								},
								OnClick: func() {
									if selectedAgentID.Peek() == est.AgentID {
										selectedAgentID.Set("")
									} else {
										selectedAgentID.Set(est.AgentID)
									}
								},
								Content: func() {
									kit.AgentMark(meta.Icon, name, 20)
									ui.Column().Style(s.Grow(1), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
										kit.Subheading(name).Style(s.SingleLine(true))
										ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
											kit.StatusDot(tokenTone(est.EstimatedTokens), 6)
											kit.MonoText(formatTokens(est.EstimatedTokens)).Style(s.NoWrap(true))
										})
									})
								},
							})
						}).Style(s.Width(s.Fill))
					})
				}
			})
		})
	})
}

func effectiveSkillRow(r effectiveRow, selectedAgentID *ui.Signal[domain.AgentID], homeDir string) {
	kit.ListRow(kit.ListRowOptions{
		Height: 58,
		Content: func() {
			ui.Show(func() bool { return selectedAgentID.Get() == "" }, func() {
				kit.AgentMark(r.AgentIcon, r.AgentName, 18)
			})
			kit.StatusDot(visibilityTone(r.Skill.Visibility), 7)

			ui.Column().Style(s.Grow(1), s.Gap(3), s.Overflow(s.Clip)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
					kit.Subheading(r.Skill.Name).Style(s.SingleLine(true))
					if label := rootScopeLabel(r.Skill.Scope); label != "" {
						kit.TagChip(label)
					}
					switch r.Skill.Source {
					case domain.EntrySourceBuiltin:
						kit.TagChip(i18n.T("projects.built_in"))
					case domain.EntrySourcePlugin:
						pluginLabel := i18n.T("common.plugins")
						if r.Skill.Plugin != nil && r.Skill.Plugin.DisplayName != "" {
							pluginLabel = r.Skill.Plugin.DisplayName
						}
						kit.TagChip(pluginLabel)
					}
					if r.Skill.Managed {
						kit.TagChip(i18n.T("common.managed"))
					}
				})
				if r.Skill.Description != "" {
					kit.MutedText(r.Skill.Description).Style(s.SingleLine(true))
				} else if r.Skill.File != "" {
					kit.Caption(shortenPath(r.Skill.File, homeDir)).Style(s.SingleLine(true))
				}
			})

			if vis := visibilityLabel(r.Skill.Visibility); vis != "" {
				kit.Chip(vis, kit.WithChipDot(visibilityTone(r.Skill.Visibility)))
			}
		},
	})
}

func effectiveEmptyMessage(store *app.Store, agentID domain.AgentID, lookup map[domain.AgentID]agentMeta) string {
	if agentID != "" {
		name := string(agentID)
		if meta, ok := lookup[agentID]; ok && meta.Name != "" {
			name = meta.Name
		}
		return i18n.T("projects.agent_empty", "agent", name)
	}
	if store.Projects.SourceFilter.Get() == app.SourceFilterPlugins {
		return i18n.T("projects.plugins_empty")
	}
	if store.Projects.SelectedProject.Get() == app.GlobalProjectPath || store.Projects.ScopeView.Get() == app.ScopeViewGlobal {
		return i18n.T("projects.user_skills_empty")
	}
	return i18n.T("projects.effective_empty")
}
