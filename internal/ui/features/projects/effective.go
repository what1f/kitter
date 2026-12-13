package projects

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

const defaultVisibleAgents = 6

func agentEstimateOverviewCard(
	store *app.Store,
	selectedAgentID *ui.Signal[domain.AgentID],
	agentsExpanded *ui.Signal[bool],
	agentsMap *ui.Memo[map[domain.AgentID]agentMeta],
) {
	ui.Box().Style(
		s.Width(s.Fill),
		s.Padding(16, 20, 8, 20),
		s.NoShrink(true),
	).Children(func() {
		kit.Card(func() {
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Width(s.Fill),
				s.Align(s.Start),
				s.Gap(8),
			).Children(func() {
				ui.Column().Style(
					s.Grow(1),
					s.MinWidth(0),
				).Children(func() {
					ui.Dynamic(func() {
						_ = store.LocaleVersion.Get()
						estimates := store.Projects.EffectiveEstimates.Get()
						scanning := store.Projects.Scanning.Get()
						expanded := agentsExpanded.Get()
						lookup := agentsMap.Get()

						if len(estimates) == 0 {
							ui.Row().Style(
								s.Direction(s.Horizontal),
								s.Width(s.Fill),
								s.Align(s.Center),
								s.Gap(8),
								s.Padding(12, 4),
							).Children(func() {
								if scanning {
									kit.StatusDot(kit.ToneAccent, 8)
									kit.MutedText(i18n.T("projects.scanning_project"))
								} else {
									kit.MutedText(effectiveEmptyMessage(store, "", lookup, false))
								}
							})
							return
						}

						visible := estimates
						if !expanded && len(visible) > defaultVisibleAgents {
							visible = visible[:defaultVisibleAgents]
						}

						gridAttrs := []s.Attr{
							s.Width(s.Fill),
							s.Gap(10),
						}
						if expanded && len(visible) > 9 {
							gridAttrs = append(gridAttrs, s.MaxHeight(300), s.Overflow(s.Scroll))
						}
						ui.Column().Style(gridAttrs...).Children(func() {
							for start := 0; start < len(visible); start += 3 {
								ui.Row().Style(
									s.Direction(s.Horizontal),
									s.Width(s.Fill),
									s.Gap(12),
								).Children(func() {
									for col := 0; col < 3; col++ {
										idx := start + col
										if idx < len(visible) {
											est := visible[idx]
											ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
												agentEstimateCell(est, selectedAgentID, lookup)
											})
										} else {
											ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
										}
									}
								})
							}
						})
					})
				})

				ui.Box().Style(s.NoShrink(true)).Children(func() {
					ui.Show(store.Projects.Scanning, func() {
						kit.IconButton(ds.IconX, i18n.T("common.cancel"), func() {
							store.Projects.CancelEffectiveScan()
						}, kit.WithSize(kit.SizeSM))
					}, func() {
						kit.IconButton(ds.IconRotateCW, i18n.T("projects.refresh_context"), func() {
							store.Projects.RefreshEffective()
						}, kit.WithSize(kit.SizeSM))
					})
				})
			})

			ui.Show(func() bool { return len(store.Projects.EffectiveEstimates.Get()) > defaultVisibleAgents }, func() {
				ui.Row().Style(
					s.Direction(s.Horizontal),
					s.Width(s.Fill),
					s.Justify(s.Center),
					s.NoShrink(true),
				).Children(func() {
					ui.DynamicOn(agentsExpanded.Get, func(open bool) {
						icon := ds.IconChevronDown
						if open {
							icon = ds.IconChevronUp
						}
						kit.IconButton(icon, i18n.T("settings.agents"), func() {
							agentsExpanded.Set(!agentsExpanded.Peek())
						}, kit.WithSize(kit.SizeSM))
					})
				})
			})
		}).Style(s.Padding(14, 16, 10, 16), s.Gap(6))
	})
}

func agentEstimateCell(
	est domain.AgentContextEstimate,
	selectedAgentID *ui.Signal[domain.AgentID],
	lookup map[domain.AgentID]agentMeta,
) {
	meta := lookup[est.AgentID]
	name := est.AgentName
	if name == "" {
		name = meta.Name
	}
	if name == "" {
		name = string(est.AgentID)
	}
	autoCount, manualCount, condCount, nameOnlyCount := countSkillVisibilities(est.Skills)

	kit.ListRow(kit.ListRowOptions{
		Height: 68,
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
			ui.Column().Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Gap(4),
				s.Overflow(s.Clip),
			).Children(func() {
				ui.Row().Style(
					s.Direction(s.Horizontal),
					s.Align(s.Center),
					s.Gap(7),
				).Children(func() {
					kit.AgentMark(meta.Icon, name, 16)
					kit.SecondaryText(name).Style(s.SingleLine(true))
				})

				kit.TokenValue(formatApproxTokens(est.EstimatedTokens)).Style(s.SingleLine(true))

				ui.Row().Style(
					s.Direction(s.Horizontal),
					s.Align(s.Center),
					s.Gap(10),
					s.Wrap(true),
				).Children(func() {
					kit.Caption(cleanContextLabel(i18n.T("context.automatic", "count", autoCount))).Style(s.NoWrap(true))
					kit.Caption(cleanContextLabel(i18n.T("context.manual", "count", manualCount))).Style(s.NoWrap(true))
					if condCount > 0 {
						kit.Caption(cleanContextLabel(i18n.T("context.conditional", "count", condCount))).Style(s.NoWrap(true))
					}
					if nameOnlyCount > 0 {
						kit.Caption(cleanContextLabel(i18n.T("context.name_only", "count", nameOnlyCount))).Style(s.NoWrap(true))
					}
				})
			})
		},
	}).Style(s.Padding(6, 8))
}

func effectiveSkillsTabPanel(
	store *app.Store,
	selectedAgentID *ui.Signal[domain.AgentID],
	agentsMap *ui.Memo[map[domain.AgentID]agentMeta],
	quickInstallOpen *ui.Signal[bool],
	openUninstall func(domain.ProjectSkill),
	pluginsOnly bool,
) {
	homeDir := store.HomeDir()

	rows := ui.NewMemoFunc(func() []aggregatedSkillRow {
		_ = store.LocaleVersion.Get()
		return aggregateEffectiveSkills(
			store.Projects.EffectiveEstimates.Get(),
			store.Projects.InstalledSkills.Get(),
			agentsMap.Get(),
			selectedAgentID.Get(),
			store.Projects.SelectedProject.Get(),
			homeDir,
			pluginsOnly,
		)
	}, nil)

	ui.Column().Style(
		s.Width(s.Fill),
		s.Grow(1),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.Show(func() bool {
			return store.Projects.Scanning.Get() && len(rows.Get()) == 0
		}, func() {
			kit.EmptyState(ds.IconClock, i18n.T("projects.scanning_project"), "")
		}, func() {
			ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
				ui.Dynamic(func() {
					msg := effectiveEmptyMessage(store, selectedAgentID.Get(), agentsMap.Get(), pluginsOnly)
					if pluginsOnly {
						kit.EmptyState(ds.IconPuzzle, msg, "")
						return
					}
					kit.EmptyState(ds.IconPackage, msg, "", func() {
						kit.PrimaryButton(i18n.T("skills.install_skill"), func() {
							quickInstallOpen.Set(true)
						}, kit.WithIcon(ds.IconPlus))
					})
				})
			}, func() {
				kit.VirtualList(rows, func(r aggregatedSkillRow) string { return r.Key }, func(r aggregatedSkillRow, _ ui.ListRow) {
					isGlobal := store.Projects.SelectedProject.Peek() == app.GlobalProjectPath
					effectiveSkillListRow(r, isGlobal, pluginsOnly, openUninstall)
				}).EstimatedRowHeight(60)
			})
		})
	})
}

func effectiveSkillListRow(
	r aggregatedSkillRow,
	isGlobal bool,
	pluginsOnly bool,
	openUninstall func(domain.ProjectSkill),
) {
	removeLabel := i18n.T("projects.remove_from_project")
	if isGlobal {
		removeLabel = i18n.T("projects.global_remove")
	}

	leadIcon := ds.IconPackage
	if pluginsOnly {
		leadIcon = ds.IconPuzzle
	}

	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(12),
			s.Padding(12, 20),
		).Children(func() {
			kit.Icon(leadIcon, 15).Style(s.Opacity(0.65))

			ui.Column().Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Gap(3),
				s.Overflow(s.Clip),
			).Children(func() {
				ui.Row().Style(
					s.Direction(s.Horizontal),
					s.Align(s.Center),
					s.Gap(8),
				).Children(func() {
					kit.MonoText(r.Name).Style(
						s.FontWeight(s.Semibold),
						s.SingleLine(true),
					)
					if r.Managed {
						kit.Pill(i18n.T("common.managed"), kit.WithPillIcon(ds.IconCrown))
					}
					if pluginsOnly && r.PluginName != "" {
						kit.Pill(r.PluginName)
					}
				})

				if r.SourceSummary != "" {
					kit.MonoText(r.SourceSummary).Style(
						s.Opacity(0.55),
						s.SingleLine(true),
					)
				}
			})

			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Gap(10),
				s.NoShrink(true),
			).Children(func() {
				if len(r.Agents) > 0 {
					kit.AgentIconCluster(r.Agents, 5)
				}
				if r.CanRemove && r.ProjectSkill != nil {
					sk := *r.ProjectSkill
					kit.DangerIconButton(ds.IconTrash, removeLabel, func() {
						openUninstall(sk)
					}, kit.WithSize(kit.SizeSM))
				}
			})
		})
		kit.Divider()
	})
}

func effectiveEmptyMessage(
	store *app.Store,
	agentID domain.AgentID,
	lookup map[domain.AgentID]agentMeta,
	pluginsOnly bool,
) string {
	if agentID != "" {
		name := string(agentID)
		if meta, ok := lookup[agentID]; ok && meta.Name != "" {
			name = meta.Name
		}
		return i18n.T("projects.agent_empty", "agent", name)
	}
	if pluginsOnly {
		return i18n.T("projects.plugins_empty")
	}
	if store.Projects.SelectedProject.Get() == app.GlobalProjectPath {
		return i18n.T("projects.user_skills_empty")
	}
	return i18n.T("projects.effective_empty")
}
