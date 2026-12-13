package projects

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func presetsTabPanel(store *app.Store) {
	homeDir := store.HomeDir()

	ui.Column().Style(
		s.Width(s.Fill),
		s.Grow(1),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.Show(func() bool { return len(store.Presets.Presets.Get()) == 0 }, func() {
			kit.EmptyState(ds.IconLayers, i18n.T("presets.empty"), "")
		}, func() {
			kit.VirtualList(store.Presets.Presets, func(p domain.Preset) string { return p.ID }, func(p domain.Preset, _ ui.ListRow) {
				projectPresetRow(store, p, homeDir)
			}).EstimatedRowHeight(60)
		})
	})
}

func projectPresetRow(store *app.Store, p domain.Preset, homeDir string) {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(12),
			s.Padding(12, 20),
		).Children(func() {
			kit.Icon(ds.IconLayers, 15).Style(s.Opacity(0.65))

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
					kit.MonoText(p.Name).Style(
						s.FontWeight(s.Semibold),
						s.SingleLine(true),
					)
				})
				kit.MonoText(i18n.TN("common.skill_count", len(p.Skills))).Style(
					s.Opacity(0.55),
					s.SingleLine(true),
				)
			})

			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Gap(6),
				s.NoShrink(true),
			).Children(func() {
				ui.Dynamic(func() {
					selProj := store.Projects.SelectedProject.Get()
					targetPath := homeDir
					if selProj != "" && selProj != app.GlobalProjectPath {
						targetPath = selProj
					}

					isInstalled := false
					needsSync := false
					if store.Presets.SelectedID.Get() == p.ID {
						for _, inst := range store.Presets.Installations.Get() {
							if platform.SamePath(inst.Installation.Project, targetPath) {
								isInstalled = true
								needsSync = inst.Status.HasPendingChanges
								break
							}
						}
					}

					if isInstalled {
						if needsSync {
							kit.Button(i18n.T("presets.sync"), func() {
								store.Presets.Sync(p.ID, store.Projects.SelectedProject.Peek())
							}, kit.WithIcon(ds.IconRotateCW), kit.WithSize(kit.SizeSM), kit.WithDisabledFunc(store.Presets.Syncing.Get))
						} else {
							kit.Pill(i18n.T("common.installed"))
						}
						kit.DangerIconButton(ds.IconTrash, i18n.T("common.remove"), func() {
							store.Presets.Uninstall(p.ID, store.Projects.SelectedProject.Peek())
						}, kit.WithSize(kit.SizeSM), kit.WithDisabledFunc(store.Presets.Syncing.Get))
						return
					}

					kit.Button(i18n.T("common.install"), func() {
						store.Presets.Install(p.ID, store.Projects.SelectedProject.Peek(), []domain.InstallTarget{domain.UniversalTarget})
					}, kit.WithIcon(ds.IconPlus), kit.WithSize(kit.SizeSM), kit.WithDisabledFunc(store.Presets.Syncing.Get))
				})
			})
		})
		kit.Divider()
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
