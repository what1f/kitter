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
	"github.com/what1f/kitter/internal/platform"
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
	rowsMemo := ui.NewMemoFunc(func() []aggregatedProjectSkill {
		return aggregateEffectiveSkills(store, store.Projects.EffectiveEstimates.Get(), st.selectedAgent.Get())
	}, nil)
	removableKeysMemo := ui.NewMemoFunc(func() []string {
		_, keys := removableRowsAndKeys(rowsMemo.Get())
		return keys
	}, nil)

	ui.Watch(
		func() string { return strings.Join(removableKeysMemo.Get(), "\x00") },
		func(_, _ string) {
			st.selection.reconcile(removableKeysMemo.Peek())
		},
	)

	ui.Shortcut(ui.Cmd, ui.KeyA, func() {
		keys := removableKeysMemo.Peek()
		if len(keys) > 0 {
			st.selection.selectAll(keys)
		}
	})

	ui.Shortcut(0, ui.KeyEscape, func() {
		if st.selection.multiple.Peek() {
			st.selection.clear()
		}
	})

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		projectsBatchBar(store, st, rowsMemo)
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Dynamic(func() {
				rows := rowsMemo.Get()
				if len(rows) == 0 {
					ui.Column().Style(s.Width(s.Fill), s.Padding(32, 24)).Children(func() {
						kit.EmptyState(ds.IconPackage, "", i18n.T("projects.effective_empty"))
					})
					return
				}

				ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 28, 0)).Children(func() {
					for _, r := range rows {
						renderProjectSkillRow(store, st, r, removableKeysMemo)
					}
				})
			})
		})
	})
}

func installPathKey(p string) string {
	if p == "" {
		return ""
	}
	parent := platform.NormalizePath(filepath.Dir(p))
	base := filepath.Base(p)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return parent
	}
	return filepath.Join(parent, base)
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

	// Index current scope's discovered installations by path and by SkillStorage so
	// duplicate-named skills from different library sources stay isolated.
	installedSkills := store.Projects.InstalledSkills.Get()
	installedByPath := make(map[string]domain.ProjectSkillInstallation)
	targetsByStorage := make(map[string][]domain.InstallTarget)
	seenStorageTarget := make(map[string]map[domain.InstallTarget]bool)
	for _, ps := range installedSkills {
		for _, inst := range ps.Installations {
			if k := installPathKey(inst.Path); k != "" {
				installedByPath[k] = inst
			}
			if inst.Managed && inst.SkillStorage != "" {
				if seenStorageTarget[inst.SkillStorage] == nil {
					seenStorageTarget[inst.SkillStorage] = map[domain.InstallTarget]bool{}
				}
				if !seenStorageTarget[inst.SkillStorage][inst.Target] {
					seenStorageTarget[inst.SkillStorage][inst.Target] = true
					targetsByStorage[inst.SkillStorage] = append(targetsByStorage[inst.SkillStorage], inst.Target)
				}
			}
		}
	}

	type bucket struct {
		item       aggregatedProjectSkill
		rootSet    map[string]bool
		agentSeen  map[domain.AgentID]bool
		targetSeen map[domain.InstallTarget]bool
	}
	buckets := map[string]*bucket{}
	var order []string
	addTarget := func(b *bucket, t domain.InstallTarget) {
		if t == "" || b.targetSeen[t] {
			return
		}
		b.targetSeen[t] = true
		b.item.targets = append(b.item.targets, t)
	}

	for _, est := range estimates {
		if filterAgent != "" && string(est.AgentID) != filterAgent {
			continue
		}
		for _, sk := range est.Skills {
			if sk.Source == domain.EntrySourcePlugin {
				continue
			}
			rootLabel := shortSkillRoot(sk.Dir, projDir, home, isGlobal)
			skPathKey := installPathKey(sk.Dir)
			inst, hasInst := installedByPath[skPathKey]

			var key, storage string
			if hasInst && inst.Managed && inst.SkillStorage != "" {
				storage = inst.SkillStorage
				key = "storage:" + storage
			} else if skPathKey != "" {
				key = "path:" + skPathKey + "\x00" + strings.ToLower(sk.Name)
			} else {
				key = "name:" + strings.ToLower(sk.Name)
			}

			b, ok := buckets[key]
			if !ok {
				b = &bucket{
					item: aggregatedProjectSkill{
						key:        key,
						name:       sk.Name,
						manualOnly: sk.Visibility == domain.VisibilityManualOnly,
						managed:    sk.Managed || (hasInst && inst.Managed),
					},
					rootSet:    map[string]bool{},
					agentSeen:  map[domain.AgentID]bool{},
					targetSeen: map[domain.InstallTarget]bool{},
				}
				buckets[key] = b
				order = append(order, key)
			}
			if storage != "" {
				b.item.managed = true
				b.item.removable = true
				b.item.storage = storage
				if filterAgent == "" {
					for _, t := range targetsByStorage[storage] {
						addTarget(b, t)
					}
				} else if filterTarget := domain.InstallTarget(filterAgent); seenStorageTarget[storage][filterTarget] {
					addTarget(b, filterTarget)
				} else {
					addTarget(b, inst.Target)
				}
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
			for _, inst := range ps.Installations {
				if !inst.Managed || inst.SkillStorage == "" {
					continue
				}
				key := "storage:" + inst.SkillStorage
				b, exists := buckets[key]
				if !exists {
					b = &bucket{
						item: aggregatedProjectSkill{
							key:       key,
							name:      ps.Name,
							managed:   true,
							removable: true,
							storage:   inst.SkillStorage,
						},
						rootSet:    map[string]bool{},
						agentSeen:  map[domain.AgentID]bool{},
						targetSeen: map[domain.InstallTarget]bool{},
					}
					buckets[key] = b
					order = append(order, key)
				}
				addTarget(b, inst.Target)
				if rootLbl := shortSkillRoot(inst.Path, projDir, home, isGlobal); rootLbl != "" && !b.rootSet[rootLbl] {
					b.rootSet[rootLbl] = true
					b.item.roots = append(b.item.roots, rootLbl)
				}
			}
		}
	}

	sort.Slice(order, func(i, j int) bool {
		ni := strings.ToLower(buckets[order[i]].item.name)
		nj := strings.ToLower(buckets[order[j]].item.name)
		if ni != nj {
			return ni < nj
		}
		return buckets[order[i]].item.key < buckets[order[j]].item.key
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
