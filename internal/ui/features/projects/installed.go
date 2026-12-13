package projects

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type installedRow struct {
	Key      string
	IsGlobal bool
	Skill    domain.ProjectSkill
}

func installedPanel(store *app.Store, quickInstallOpen *ui.Signal[bool]) {
	filterQuery := ui.NewSignal("")
	uninstallOpen := ui.NewSignal(false)
	uninstallTarget := ui.NewSignalFunc[*domain.ProjectSkill](nil, nil)
	homeDir := store.HomeDir()

	agentsMap := ui.NewMemoFunc(func() map[domain.AgentID]agentMeta {
		return agentLookupMap(store.Settings.Agents.Get())
	}, nil)

	filteredSkills := ui.NewMemoFunc(func() []installedRow {
		sel := store.Projects.SelectedProject.Get()
		isGlobal := sel == app.GlobalProjectPath
		all := store.Projects.InstalledSkills.Get()
		q := strings.ToLower(strings.TrimSpace(filterQuery.Get()))

		out := make([]installedRow, 0, len(all))
		for _, sk := range all {
			if q != "" && !strings.Contains(strings.ToLower(sk.Name), q) {
				continue
			}
			out = append(out, installedRow{
				Key:      sel + "::" + sk.Name,
				IsGlobal: isGlobal,
				Skill:    sk,
			})
		}
		return out
	}, nil)

	openUninstall := func(sk domain.ProjectSkill) {
		cp := sk
		cp.Installations = append([]domain.ProjectSkillInstallation(nil), sk.Installations...)
		uninstallTarget.Set(&cp)
		uninstallOpen.Set(true)
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.Grow(1),
		s.Padding(12, 16),
		s.Gap(10),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(8),
			s.NoShrink(true),
		).Children(func() {
			kit.SearchField(filterQuery, kit.WithPlaceholder(i18n.T("common.search_skills"))).
				Style(s.Grow(1), s.MaxWidth(320))
			ui.Box().Style(s.Grow(1))
			kit.Button(i18n.T("skills.install_skill"), func() {
				quickInstallOpen.Set(true)
			}, kit.WithIcon(ds.IconPlus), kit.WithSize(kit.SizeSM))
		})

		ui.Column().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Overflow(s.Clip),
		).Children(func() {
			ui.Show(func() bool { return len(filteredSkills.Get()) == 0 }, func() {
				kit.EmptyState(ds.IconPackage, i18n.T("skills.installation_empty"), "", func() {
					kit.PrimaryButton(i18n.T("skills.install_skill"), func() {
						quickInstallOpen.Set(true)
					}, kit.WithIcon(ds.IconPlus))
				})
			}, func() {
				kit.VirtualList(filteredSkills, func(r installedRow) string { return r.Key }, func(r installedRow, _ ui.ListRow) {
					installedSkillRow(r, agentsMap, homeDir, openUninstall)
				}).EstimatedRowHeight(60)
			})
		})
	})

	uninstallSkillDialog(store, uninstallOpen, uninstallTarget, agentsMap, homeDir)
}

func installedSkillRow(
	r installedRow,
	agentsMap *ui.Memo[map[domain.AgentID]agentMeta],
	homeDir string,
	onUninstall func(domain.ProjectSkill),
) {
	removeLabel := i18n.T("projects.remove_from_project")
	if r.IsGlobal {
		removeLabel = i18n.T("projects.global_remove")
	}

	kit.ListRow(kit.ListRowOptions{
		Height: 56,
		Content: func() {
			kit.StatusDot(projectSkillTone(r.Skill), 8)
			ui.Column().Style(s.Grow(1), s.Gap(4), s.Overflow(s.Clip)).Children(func() {
				kit.Subheading(r.Skill.Name).Style(s.SingleLine(true))
				ui.Dynamic(func() {
					lookup := agentsMap.Get()
					ui.Row().Style(
						s.Direction(s.Horizontal),
						s.Wrap(true),
						s.Align(s.Center),
						s.Gap(8),
					).Children(func() {
						for _, inst := range r.Skill.Installations {
							renderTargetMark(inst, lookup, homeDir)
						}
					})
				})
			})
		},
		Actions: func() {
			kit.IconButton(ds.IconTrash, removeLabel, func() {
				onUninstall(r.Skill)
			}, kit.WithSize(kit.SizeSM))
		},
	})
}

func renderTargetMark(inst domain.ProjectSkillInstallation, lookup map[domain.AgentID]agentMeta, homeDir string) {
	tip := shortenPath(inst.Path, homeDir)
	if inst.Target == domain.UniversalTarget {
		chip := kit.Chip(
			i18n.T("install.universal"),
			kit.WithChipIcon(ds.IconLayers),
			kit.WithChipDot(instTone(inst)),
		)
		kit.Tooltip(chip, tip)
		return
	}

	meta, ok := lookup[domain.AgentID(inst.Target)]
	name := string(inst.Target)
	var icon domain.AgentIcon
	if ok {
		name = meta.Name
		icon = meta.Icon
	}

	badge := ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Align(s.Center),
		s.Gap(4),
		s.NoShrink(true),
	).Children(func() {
		kit.AgentMark(icon, name, 16)
		kit.Caption(name).Style(s.NoWrap(true))
		kit.StatusDot(instTone(inst), 6)
	})
	kit.Tooltip(badge, tip)
}
