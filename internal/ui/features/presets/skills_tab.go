package presets

import (
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type presetSkillItem struct {
	StorageName string
	DisplayName string
	SourcePath  string
	Builtin     bool
	Missing     bool
}

func skillSourceLabel(summary domain.SkillSummary) string {
	if label := strings.TrimSpace(summary.Record.Origin.Source().DefaultLabel()); label != "" {
		return label
	}
	if p := strings.TrimSpace(summary.Record.Origin.Path); p != "" {
		return p
	}
	return summary.Record.EffectiveStorageName()
}

func computePresetSkills(skillIDs []string, library []domain.SkillSummary) []presetSkillItem {
	byStorage := make(map[string]domain.SkillSummary, len(library))
	for _, sk := range library {
		byStorage[sk.Record.EffectiveStorageName()] = sk
	}
	out := make([]presetSkillItem, 0, len(skillIDs))
	for _, id := range skillIDs {
		item := presetSkillItem{
			StorageName: id,
			DisplayName: id,
			SourcePath:  id,
		}
		if summary, ok := byStorage[id]; ok {
			if summary.Record.Name != "" {
				item.DisplayName = summary.Record.Name
			}
			item.SourcePath = skillSourceLabel(summary)
			item.Builtin = summary.Record.Origin.IsBuiltin()
		} else {
			item.Missing = true
		}
		out = append(out, item)
	}
	return out
}

func computeAvailableSkills(library []domain.SkillSummary, included []string, query string) []domain.SkillSummary {
	inPreset := make(map[string]bool, len(included))
	for _, id := range included {
		inPreset[id] = true
	}
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]domain.SkillSummary, 0, len(library))
	for _, sk := range library {
		storage := sk.Record.EffectiveStorageName()
		if inPreset[storage] {
			continue
		}
		if q != "" {
			nameMatch := strings.Contains(strings.ToLower(sk.Record.Name), q)
			idMatch := strings.Contains(strings.ToLower(storage), q)
			descMatch := strings.Contains(strings.ToLower(sk.DisplayDescription()), q)
			if !nameMatch && !idMatch && !descMatch {
				continue
			}
		}
		out = append(out, sk)
	}
	return out
}

func renderSkillsTab(st *presetsState) {
	ui.Show(func() bool { return len(st.presetSkills.Get()) > 0 }, func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(16, 24, 24, 24),
			).Children(func() {
				kit.FlushCard(func() {
					ui.Dynamic(func() {
						items := st.presetSkills.Get()
						total := len(items)
						for i, it := range items {
							if i > 0 {
								kit.Divider()
							}
							renderPresetSkillRow(st, it, i, total)
						}
					})
					kit.Divider()
					kit.CardAddRow(i18n.T("common.add_skill"), st.openAddSkillDialog)
				})
			})
		})
	}, func() {
		kit.EmptyState(ds.IconPackage, i18n.T("presets.skills_empty"), "", func() {
			kit.Button(i18n.T("common.add_skill"), st.openAddSkillDialog, kit.WithIcon(ds.IconPlus))
		})
	})
}

func renderPresetSkillRow(st *presetsState, item presetSkillItem, index int, total int) {
	ui.Box().Group().Style(s.Width(s.Fill)).Children(func() {
		kit.FlushCardRow(func() {
			switch {
			case item.Missing:
				kit.StatusDot(kit.ToneWarning, 8)
			case item.Builtin:
				kit.IconToned(ds.IconCrown, kit.ToneNeutral, 15)
			default:
				kit.IconToned(ds.IconPackage, kit.ToneNeutral, 15)
			}

			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
				kit.MonoText(item.DisplayName).Style(s.SingleLine(true), s.FontWeight(s.Semibold))
				if item.SourcePath != "" {
					kit.MonoText(item.SourcePath).Style(s.SingleLine(true), s.Opacity(0.55))
				}
			})
		}, func() {
			if total > 1 {
				ui.Row().Style(
					s.Direction(s.Horizontal),
					s.Align(s.Center),
					s.Gap(2),
					s.NoShrink(true),
					s.Opacity(0),
					s.GroupHover(s.Opacity(1)),
					s.GroupFocusWithin(s.Opacity(1)),
					ds.TransitionHover(),
				).Children(func() {
					kit.IconButton(
						ds.IconChevronUp,
						i18n.T("settings.data_move"),
						func() { st.moveSkillByID(item.StorageName, -1) },
						kit.WithDisabled(index == 0),
					)
					kit.IconButton(
						ds.IconChevronDown,
						i18n.T("settings.data_move"),
						func() { st.moveSkillByID(item.StorageName, 1) },
						kit.WithDisabled(index >= total-1),
					)
				})
			}
			kit.IconButton(
				ds.IconX,
				i18n.T("common.remove"),
				func() { st.removeSkill(item.StorageName) },
			)
		}).Style(s.MinHeight(56))
	})
}

func renderProjectsTab(st *presetsState) {
	ui.Show(func() bool { return len(st.store.Presets.Installations.Get()) > 0 }, func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(16, 24, 24, 24),
				s.Gap(10),
			).Children(func() {
				ui.Show(func() bool {
					return hasPendingInstallations(st.store.Presets.Installations.Get())
				}, func() {
					ui.Row().Style(
						s.Direction(s.Horizontal),
						s.Width(s.Fill),
						s.Justify(s.End),
						s.Align(s.Center),
					).Children(func() {
						kit.Button(
							i18n.T("presets.sync_all"),
							st.syncAllProjects,
							kit.WithIcon(ds.IconRotateCW),
							kit.WithSize(kit.SizeSM),
							kit.WithDisabledFunc(st.store.Presets.Syncing.Get),
						)
					})
				})

				kit.FlushCard(func() {
					ui.Dynamic(func() {
						rows := st.store.Presets.Installations.Get()
						for i, row := range rows {
							if i > 0 {
								kit.Divider()
							}
							renderInstallationRow(st, row)
						}
					})
					kit.Divider()
					kit.CardAddRow(i18n.T("presets.install"), st.openInstallDialog)
				})
			})
		})
	}, func() {
		kit.EmptyState(ds.IconFolder, i18n.T("skills.installation_empty"), "", func() {
			kit.Button(i18n.T("presets.install"), st.openInstallDialog, kit.WithIcon(ds.IconDownload))
		})
	})
}

func renderInstallationRow(st *presetsState, row app.PresetProjectSync) {
	proj := row.Installation.Project
	tone := syncStatusTone(row)
	tip := syncStatusTooltip(row)
	isGlobal := st.isGlobalProjectPath(proj)

	kit.FlushCardRow(func() {
		if isGlobal {
			kit.IconToned(ds.IconHouse, kit.ToneNeutral, 15)
		} else {
			kit.IconToned(ds.IconFolder, kit.ToneNeutral, 15)
		}

		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
				kit.MonoText(st.projectDisplayName(proj)).Style(s.SingleLine(true), s.FontWeight(s.Semibold))
				dot := kit.StatusDot(tone, 7)
				if tip != "" {
					kit.Tooltip(dot, tip)
				}
				renderTargetMarks(st, row.Installation.Targets)
			})
			if row.Err != "" {
				kit.FieldError(row.Err)
			} else {
				kit.MonoText(displayProjectPath(st, proj)).Style(s.SingleLine(true), s.Opacity(0.55))
			}
		})
	}, func() {
		kit.IconButton(
			ds.IconRotateCW,
			i18n.T("presets.sync"),
			func() { st.syncProject(proj) },
			kit.WithDisabledFunc(st.store.Presets.Syncing.Get),
		)
		kit.DangerIconButton(
			ds.IconTrash,
			i18n.T("common.remove"),
			func() { st.openUninstallDialog(row.Installation.Preset, proj) },
			kit.WithDisabledFunc(st.store.Presets.Syncing.Get),
		)
	}).Style(s.MinHeight(56))
}

func displayProjectPath(st *presetsState, proj string) string {
	if st.isGlobalProjectPath(proj) {
		return "~"
	}
	home := st.store.HomeDir()
	if home != "" {
		cleanHome := filepath.Clean(home)
		cleanProj := filepath.Clean(proj)
		prefix := cleanHome + string(filepath.Separator)
		if strings.HasPrefix(cleanProj, prefix) {
			return "~" + string(filepath.Separator) + strings.TrimPrefix(cleanProj, prefix)
		}
	}
	return proj
}

func renderTargetMarks(st *presetsState, targets []domain.InstallTarget) {
	if len(targets) == 0 {
		return
	}
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
		ui.Dynamic(func() {
			agents := agentItemMap(st.store.Settings.Agents.Get())
			var cluster []kit.AgentClusterItem
			hasUniversal := false
			for _, target := range targets {
				if target.IsUniversal() {
					hasUniversal = true
					continue
				}
				agID := domain.AgentID(target)
				if ag, ok := agents[agID]; ok {
					cluster = append(cluster, kit.AgentClusterItem{Name: ag.Name, Icon: ag.Icon})
				} else {
					cluster = append(cluster, kit.AgentClusterItem{Name: string(target)})
				}
			}
			if hasUniversal {
				kit.Tooltip(kit.IconToned(ds.IconLayers, kit.ToneNeutral, 13), i18n.T("install.universal"))
			}
			if len(cluster) > 0 {
				kit.AgentIconCluster(cluster, 5)
			}
		})
	})
}

func agentItemMap(list []app.AgentListItem) map[domain.AgentID]app.AgentListItem {
	m := make(map[domain.AgentID]app.AgentListItem, len(list))
	for _, ag := range list {
		m[ag.ID] = ag
	}
	return m
}

func syncStatusTone(row app.PresetProjectSync) kit.Tone {
	if row.Err != "" {
		return kit.ToneDanger
	}
	if row.Status.AgentsMdModified {
		return kit.ToneDanger
	}
	for _, f := range row.Status.Files {
		if f.State == domain.FileStateConflict || f.State == domain.FileStateModified {
			return kit.ToneDanger
		}
	}
	if row.Status.HasPendingChanges {
		return kit.ToneWarning
	}
	return kit.ToneSuccess
}

func syncStatusTooltip(row app.PresetProjectSync) string {
	if row.Err != "" {
		return row.Err
	}
	if row.Status.HasPendingChanges {
		return i18n.T("presets.sync")
	}
	return i18n.T("presets.synced")
}

func hasPendingInstallations(rows []app.PresetProjectSync) bool {
	for _, row := range rows {
		if row.Status.HasPendingChanges || row.Err != "" {
			return true
		}
	}
	return false
}

func (st *presetsState) moveSkillByID(storageName string, delta int) {
	presetID := st.store.Presets.SelectedID.Peek()
	if presetID == "" {
		return
	}
	skills := slices.Clone(st.store.Presets.Skills.Peek())
	index := slices.Index(skills, storageName)
	next := index + delta
	if index < 0 || next < 0 || next >= len(skills) {
		return
	}
	skills[index], skills[next] = skills[next], skills[index]
	st.store.Presets.ReorderSkills(presetID, skills)
}

func (st *presetsState) removeSkill(storageName string) {
	presetID := st.store.Presets.SelectedID.Peek()
	if presetID == "" || storageName == "" {
		return
	}
	st.store.Presets.RemoveSkill(presetID, storageName)
}

func (st *presetsState) syncProject(projectDir string) {
	presetID := st.store.Presets.SelectedID.Peek()
	if presetID == "" {
		return
	}
	st.store.Presets.Sync(presetID, projectDir)
}

func (st *presetsState) syncAllProjects() {
	presetID := st.store.Presets.SelectedID.Peek()
	if presetID == "" {
		return
	}
	rows := st.store.Presets.Installations.Peek()
	var targets []string
	for _, row := range rows {
		if row.Status.HasPendingChanges || row.Err != "" {
			targets = append(targets, row.Installation.Project)
		}
	}
	if len(targets) == 0 {
		return
	}
	go func() {
		for _, proj := range targets {
			if err := <-st.store.Presets.Sync(presetID, proj); err != nil {
				return
			}
		}
	}()
}
