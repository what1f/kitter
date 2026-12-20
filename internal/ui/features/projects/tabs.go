package projects

import (
	"path/filepath"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type aggregatedProjectSkill struct {
	key        string
	name       string
	roots      []string
	agents     []kit.AgentClusterItem
	manualOnly bool
	managed    bool
	removable  bool
	storage    string
	targets    []domain.InstallTarget
}

func renderProjectSkillsTab(store *app.Store, st *projectsState) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Dynamic(func() {
			estimates := store.Projects.EffectiveEstimates.Get()
			filterAgent := st.selectedAgent.Get()
			rows := aggregateEffectiveSkills(store, estimates, filterAgent)
			if len(rows) == 0 {
				ui.Column().Style(s.Width(s.Fill), s.Padding(32, 24)).Children(func() {
					kit.EmptyState(ds.IconPackage, "", i18n.T("projects.effective_empty"))
				})
				return
			}

			ui.Column().Style(s.Width(s.Fill), s.Padding(6, 0, 28, 0)).Children(func() {
				for _, r := range rows {
					row := r
					ui.Row().Style(
						s.Direction(s.Horizontal),
						s.Align(s.Center),
						s.Width(s.Fill),
						s.MinHeight(60),
						s.Padding(0, 32),
						s.Gap(12),
					).Children(func() {
						kit.IconToned(ds.IconPackage, kit.ToneNeutral, 16)
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.MinWidth(0)).Children(func() {
								kit.MonoLabel(row.name).Style(s.SingleLine(true))
								if row.manualOnly {
									kit.ManualBadge(i18n.T("common.manual"))
								}
								if row.managed {
									kit.ManagedBadge(i18n.T("common.managed"))
								}
							})
							kit.MonoMuted(strings.Join(row.roots, "  ")).Style(s.SingleLine(true))
						})
						kit.AgentIconCluster(row.agents, 5)
						if row.removable && row.storage != "" {
							kit.DangerIconButton(ds.IconTrash, i18n.T("common.remove"), func() {
								go func() {
									if err := <-store.Projects.UninstallSkill(row.storage, row.targets); err != nil {
										store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
									}
								}()
							})
						} else {
							ui.Box().Style(s.Width(28), s.Height(28), s.NoShrink(true))
						}
					})
					kit.Divider()
				}
			})
		})
	})
}

func aggregateEffectiveSkills(
	store *app.Store,
	estimates []domain.AgentContextEstimate,
	filterAgent string,
) []aggregatedProjectSkill {
	iconByAgent := buildAgentIconLookup(store)
	home := store.HomeDir()
	projDir := store.Projects.SelectedProject.Peek()
	isGlobal := projDir == "" || projDir == app.GlobalProjectPath

	// Build removal map from InstalledSkills (reactively tracked) so managed installs always show & can be removed.
	installedSkills := store.Projects.InstalledSkills.Get()
	installedByName := map[string]domain.ProjectSkill{}
	for _, ps := range installedSkills {
		installedByName[strings.ToLower(ps.Name)] = ps
	}

	type bucket struct {
		item      aggregatedProjectSkill
		rootSet   map[string]bool
		agentSeen map[domain.AgentID]bool
	}
	buckets := map[string]*bucket{}
	var order []string

	for _, est := range estimates {
		if filterAgent != "" && string(est.AgentID) != filterAgent {
			continue
		}
		for _, sk := range est.Skills {
			if sk.Source == domain.EntrySourcePlugin {
				continue
			}
			rootLabel := shortSkillRoot(sk.Dir, projDir, home, isGlobal)
			key := strings.ToLower(sk.Name)
			b, ok := buckets[key]
			if !ok {
				b = &bucket{
					item: aggregatedProjectSkill{
						key:        key,
						name:       sk.Name,
						manualOnly: sk.Visibility == domain.VisibilityManualOnly,
						managed:    sk.Managed,
					},
					rootSet:   map[string]bool{},
					agentSeen: map[domain.AgentID]bool{},
				}
				if ps, found := installedByName[strings.ToLower(sk.Name)]; found {
					var matched []domain.InstallTarget
					if filterAgent == "" {
						for _, inst := range ps.Installations {
							matched = append(matched, inst.Target)
						}
					} else {
						for _, inst := range ps.Installations {
							if string(inst.Target) == filterAgent {
								matched = append(matched, inst.Target)
							}
						}
						if len(matched) == 0 && sk.Dir != "" {
							wantDir := filepath.Clean(sk.Dir)
							for _, inst := range ps.Installations {
								if filepath.Clean(inst.Path) == wantDir {
									matched = append(matched, inst.Target)
								}
							}
						}
					}
					if len(matched) > 0 {
						b.item.removable = true
						b.item.storage = ps.Name
						b.item.targets = matched
					}
				}
				buckets[key] = b
				order = append(order, key)
			}
			if rootLabel != "" && !b.rootSet[rootLabel] {
				b.rootSet[rootLabel] = true
				b.item.roots = append(b.item.roots, rootLabel)
			}
			if !b.agentSeen[est.AgentID] {
				b.agentSeen[est.AgentID] = true
				b.item.agents = append(b.item.agents, kit.AgentClusterItem{
					Name: est.AgentName,
					Icon: iconByAgent[est.AgentID],
				})
			}
		}
	}

	// Ensure managed InstalledSkills appear even if no enabled agent scanned them yet.
	if filterAgent == "" {
		for _, ps := range installedSkills {
			key := strings.ToLower(ps.Name)
			if _, exists := buckets[key]; exists {
				continue
			}
			b := &bucket{
				item: aggregatedProjectSkill{
					key:       key,
					name:      ps.Name,
					managed:   true,
					removable: true,
					storage:   ps.Name,
				},
				rootSet:   map[string]bool{},
				agentSeen: map[domain.AgentID]bool{},
			}
			for _, inst := range ps.Installations {
				b.item.targets = append(b.item.targets, inst.Target)
				if rootLbl := shortSkillRoot(inst.Path, projDir, home, isGlobal); rootLbl != "" && !b.rootSet[rootLbl] {
					b.rootSet[rootLbl] = true
					b.item.roots = append(b.item.roots, rootLbl)
				}
			}
			buckets[key] = b
			order = append(order, key)
		}
	}

	sort.Slice(order, func(i, j int) bool {
		return strings.ToLower(buckets[order[i]].item.name) < strings.ToLower(buckets[order[j]].item.name)
	})
	out := make([]aggregatedProjectSkill, 0, len(order))
	for _, k := range order {
		sort.Strings(buckets[k].item.roots)
		out = append(out, buckets[k].item)
	}
	return out
}

func shortSkillRoot(skillDir, projDir, home string, isGlobal bool) string {
	parent := filepath.Dir(filepath.Clean(skillDir))
	if !isGlobal && projDir != "" {
		if rel, err := filepath.Rel(projDir, parent); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	if home != "" {
		if rel, err := filepath.Rel(home, parent); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(abbreviateHome(parent, home))
}

type pluginGroup struct {
	key       string
	name      string
	agentName string
	agentIcon domain.AgentIcon
	skills    []string
}

func renderProjectPluginsTab(store *app.Store, st *projectsState) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Dynamic(func() {
			estimates := store.Projects.EffectiveEstimates.Get()
			filterAgent := st.selectedAgent.Get()
			groups := collectPluginGroups(store, estimates, filterAgent)
			if len(groups) == 0 {
				ui.Column().Style(s.Width(s.Fill), s.Padding(32, 24)).Children(func() {
					kit.EmptyState(ds.IconPackage, "", i18n.T("projects.plugins_empty"))
				})
				return
			}
			expanded := st.expandedPlugs.Get()

			ui.Column().Style(s.Width(s.Fill), s.Padding(16, 24, 28, 24)).Children(func() {
				kit.FlushCard(func() {
					for i, grp := range groups {
						g := grp
						isOpen := expanded[g.key]
						row := ui.ButtonBase().Label(g.name).OnClick(func() {
							m := make(map[string]bool, len(st.expandedPlugs.Peek())+1)
							for k, v := range st.expandedPlugs.Peek() {
								m[k] = v
							}
							m[g.key] = !m[g.key]
							st.expandedPlugs.Set(m)
						}).Style(
							s.Direction(s.Horizontal),
							s.Align(s.Center),
							s.Width(s.Fill),
							s.MinHeight(56),
							s.Padding(0, 16),
							s.Gap(12),
							s.Cursor(s.CursorPointer),
						)
						row.Children(func() {
							kit.AgentAvatar(g.agentIcon, g.agentName, 24)
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
								kit.MonoLabel(g.name).Style(s.SingleLine(true))
								kit.MutedText(g.agentName).Style(s.SingleLine(true))
							})
							ic := ds.IconChevronRight
							if isOpen {
								ic = ds.IconChevronDown
							}
							kit.IconMuted(ic, 14)
						})

						if isOpen {
							for _, skName := range g.skills {
								ui.Row().Style(
									s.Direction(s.Horizontal),
									s.Align(s.Center),
									s.Width(s.Fill),
									s.MinHeight(36),
									s.Padding(0, 16, 0, 52),
									s.Gap(8),
								).Children(func() {
									kit.IconToned(ds.IconPackage, kit.ToneNeutral, 14)
									kit.MonoMuted(skName).Style(s.SingleLine(true))
								})
							}
						}

						if i < len(groups)-1 {
							kit.Divider()
						}
					}
				})
			})
		})
	})
}

func collectPluginGroups(store *app.Store, estimates []domain.AgentContextEstimate, filterAgent string) []pluginGroup {
	iconByAgent := buildAgentIconLookup(store)
	byKey := map[string]*pluginGroup{}
	for _, est := range estimates {
		if filterAgent != "" && string(est.AgentID) != filterAgent {
			continue
		}
		for _, sk := range est.Skills {
			if sk.Source != domain.EntrySourcePlugin {
				continue
			}
			plugName := est.AgentName
			plugID := string(est.AgentID)
			if sk.Plugin != nil && sk.Plugin.DisplayName != "" {
				plugName = sk.Plugin.DisplayName
				plugID = sk.Plugin.ID
			}
			key := string(est.AgentID) + ":" + plugID
			g, ok := byKey[key]
			if !ok {
				g = &pluginGroup{
					key:       key,
					name:      plugName,
					agentName: est.AgentName,
					agentIcon: iconByAgent[est.AgentID],
				}
				byKey[key] = g
			}
			g.skills = append(g.skills, sk.Name)
		}
	}
	out := make([]pluginGroup, 0, len(byKey))
	for _, g := range byKey {
		sort.Strings(g.skills)
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].name) < strings.ToLower(out[j].name)
	})
	return out
}

func renderProjectPresetsTab(store *app.Store, _ *projectsState) {
	installOpen := ui.NewSignal(false)
	installModalOpen := ui.NewSignal(false)
	installModalPreset := ui.NewSignalFunc[*domain.Preset](nil, nil)

	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Dynamic(func() {
			proj := store.Projects.SelectedProject.Get()
			isGlobal := proj == "" || proj == app.GlobalProjectPath
			targetKey := proj
			if isGlobal {
				targetKey = ""
			}
			allPresets := store.Presets.Presets.Get()
			installedSet := store.Presets.InstalledPresetIDs(targetKey)

			var installed []domain.Preset
			var available []domain.Preset
			for _, pr := range allPresets {
				if installedSet[pr.ID] {
					installed = append(installed, pr)
				} else {
					available = append(available, pr)
				}
			}

			ui.Column().Style(s.Width(s.Fill), s.Padding(16, 24, 28, 24), s.Gap(12)).Children(func() {
				if len(installed) > 0 {
					kit.FlushCard(func() {
						for i, pr := range installed {
							captured := pr
							targetDir := proj
							if isGlobal {
								targetDir = ""
							}
							ui.Row().Style(
								s.Direction(s.Horizontal),
								s.Align(s.Center),
								s.Width(s.Fill),
								s.MinHeight(48),
								s.Padding(0, 16),
								s.Gap(12),
							).Children(func() {
								kit.IconToned(ds.IconLayers, kit.ToneNeutral, 16)
								kit.MonoLabel(captured.Name).Style(s.Grow(1), s.SingleLine(true))
								kit.IconButton(ds.IconRotateCW, i18n.T("presets.sync"), func() {
									go func() { _ = <-store.Presets.Sync(captured.ID, targetDir) }()
								}, kit.WithSize(kit.SizeSM))
								kit.DangerIconButton(ds.IconTrash, i18n.T("common.remove"), func() {
									go func() { _ = <-store.Presets.Uninstall(captured.ID, targetDir) }()
								})
							})
							if i < len(installed)-1 {
								kit.Divider()
							}
						}
					})
				}

				if len(available) > 0 {
					trigger := kit.GhostButton(i18n.T("presets.install_preset"), func() {
						installOpen.Set(!installOpen.Peek())
					}, kit.WithIcon(ds.IconPlus), kit.WithSize(kit.SizeSM))

					kit.MenuPopover(trigger, installOpen, func() {
						ui.Column().Style(s.Width(244), s.Gap(2)).Children(func() {
							for _, pr := range available {
								captured := pr
								kit.MenuAction(captured.Name, ds.IconLayers, false, func() {
									installOpen.Set(false)
									pCopy := captured
									installModalPreset.Set(&pCopy)
									installModalOpen.Set(true)
								})
							}
						})
					}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 4})
				} else if len(installed) == 0 {
					kit.EmptyState(ds.IconLayers, "", i18n.T("presets.empty"))
				}
			})
		})
	})

	renderProjectPresetInstallModal(store, installModalOpen, installModalPreset)
}
