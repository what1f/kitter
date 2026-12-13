package presets

import (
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
	Description string
	Missing     bool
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
		}
		if summary, ok := byStorage[id]; ok {
			if summary.Record.Name != "" {
				item.DisplayName = summary.Record.Name
			}
			item.Description = summary.DisplayDescription()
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
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(12, 16),
		s.Gap(10),
		s.Overflow(s.Clip),
	).Children(func() {
		kit.SectionHeader(i18n.T("common.skills"), func() {
			kit.PrimaryButton(
				i18n.T("common.add_skill"),
				st.openAddSkillDialog,
				kit.WithIcon(ds.IconPlus),
				kit.WithSize(kit.SizeSM),
			)
		})

		ui.Show(func() bool { return len(st.presetSkills.Get()) > 0 }, func() {
			ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Overflow(s.Clip)).Children(func() {
				kit.VirtualList(st.presetSkills, func(it presetSkillItem) string {
					return it.StorageName
				}, func(it presetSkillItem, _ ui.ListRow) {
					item := it
					kit.ListRow(kit.ListRowOptions{
						Height: 44,
						Content: func() {
							if item.Missing {
								kit.StatusDot(kit.ToneWarning, 7)
							} else {
								kit.Icon(ds.IconSparkle, 15)
							}
							ui.Column().Style(s.Grow(1), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
								kit.Text(item.DisplayName).Style(s.SingleLine(true))
								if item.Description != "" {
									kit.Caption(item.Description).Style(s.SingleLine(true))
								} else if item.DisplayName != item.StorageName {
									kit.Caption(item.StorageName).Style(s.SingleLine(true))
								}
							})
						},
						Actions: func() {
							kit.IconButton(
								ds.IconChevronUp,
								i18n.T("settings.data_move"),
								func() { st.moveSkillByID(item.StorageName, -1) },
								kit.WithDisabledFunc(func() bool {
									idx, _ := st.skillPosition(item.StorageName)
									return idx <= 0
								}),
							)
							kit.IconButton(
								ds.IconChevronDown,
								i18n.T("settings.data_move"),
								func() { st.moveSkillByID(item.StorageName, 1) },
								kit.WithDisabledFunc(func() bool {
									idx, n := st.skillPosition(item.StorageName)
									return idx < 0 || idx >= n-1
								}),
							)
							kit.IconButton(
								ds.IconTrash,
								i18n.T("common.remove"),
								func() { st.removeSkill(item.StorageName) },
							)
						},
					})
				}).Label(i18n.T("common.skills"))
			})
		}, func() {
			kit.EmptyState(ds.IconSparkle, i18n.T("presets.skills_empty"), "", func() {
				kit.Button(i18n.T("common.add_skill"), st.openAddSkillDialog, kit.WithIcon(ds.IconPlus))
			})
		})
	})
}

func renderProjectsTab(st *presetsState) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(12, 16),
		s.Gap(10),
		s.Overflow(s.Clip),
	).Children(func() {
		kit.SectionHeader(i18n.T("common.projects"), func() {
			kit.Button(
				i18n.T("presets.sync_all"),
				st.syncAllProjects,
				kit.WithIcon(ds.IconRotateCW),
				kit.WithSize(kit.SizeSM),
				kit.WithDisabledFunc(func() bool {
					return st.store.Presets.Syncing.Get() || !hasPendingInstallations(st.store.Presets.Installations.Get())
				}),
			)
			kit.PrimaryButton(
				i18n.T("presets.install"),
				st.openInstallDialog,
				kit.WithIcon(ds.IconDownload),
				kit.WithSize(kit.SizeSM),
			)
		})

		ui.Show(func() bool { return len(st.store.Presets.Installations.Get()) > 0 }, func() {
			ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Overflow(s.Clip)).Children(func() {
				kit.VirtualList(st.store.Presets.Installations, func(row app.PresetProjectSync) string {
					return row.Installation.Project
				}, func(row app.PresetProjectSync, _ ui.ListRow) {
					syncRow := row
					renderInstallationRow(st, syncRow)
				}).Label(i18n.T("common.projects"))
			})
		}, func() {
			kit.EmptyState(ds.IconFolder, i18n.T("skills.installation_empty"), "", func() {
				kit.PrimaryButton(i18n.T("presets.install"), st.openInstallDialog, kit.WithIcon(ds.IconDownload))
			})
		})
	})
}

func renderInstallationRow(st *presetsState, row app.PresetProjectSync) {
	proj := row.Installation.Project
	tone := syncStatusTone(row)
	tip := syncStatusTooltip(row)
	isGlobal := st.isGlobalProjectPath(proj)

	kit.ListRow(kit.ListRowOptions{
		Height: 52,
		Content: func() {
			dot := kit.StatusDot(tone, 8)
			if tip != "" {
				kit.Tooltip(dot, tip)
			}

			ui.Column().Style(s.Grow(1), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					kit.Text(st.projectDisplayName(proj)).Style(s.SingleLine(true))
					renderTargetMarks(st, row.Installation.Targets)
				})
				if row.Err != "" {
					kit.FieldError(row.Err)
				} else if !isGlobal {
					kit.Caption(proj).Style(s.SingleLine(true))
				}
			})

			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
				kit.Button(
					i18n.T("presets.sync"),
					func() { st.syncProject(proj) },
					kit.WithIcon(ds.IconRotateCW),
					kit.WithSize(kit.SizeSM),
					kit.WithDisabledFunc(st.store.Presets.Syncing.Get),
				)
				kit.IconButton(
					ds.IconTrash,
					i18n.T("common.remove"),
					func() { st.openUninstallDialog(row.Installation.Preset, proj) },
					kit.WithDisabledFunc(st.store.Presets.Syncing.Get),
				)
			})
		},
	})
}

func renderTargetMarks(st *presetsState, targets []domain.InstallTarget) {
	if len(targets) == 0 {
		return
	}
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
		ui.Dynamic(func() {
			agents := agentItemMap(st.store.Settings.Agents.Get())
			for _, target := range targets {
				if target.IsUniversal() {
					kit.Tooltip(kit.Icon(ds.IconLayers, 14), i18n.T("install.universal"))
					continue
				}
				agID := domain.AgentID(target)
				if ag, ok := agents[agID]; ok {
					kit.Tooltip(kit.AgentMark(ag.Icon, ag.Name, 16), ag.Name)
				} else {
					kit.Tooltip(kit.AgentMark(domain.AgentIcon{}, string(target), 16), string(target))
				}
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

func (st *presetsState) skillPosition(storageName string) (int, int) {
	skills := st.store.Presets.Skills.Get()
	return slices.Index(skills, storageName), len(skills)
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
