package presets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

// Page renders the Presets feature page with a split preset list, tabbed detail editor,
// project sync controls, and modal workflows.
func Page(store *app.Store) ui.Element {
	st := newPresetsState(store)
	bindStateWatchers(st)

	return ui.Box().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.Dynamic(func() {
			_ = store.LocaleVersion.Get()
			renderPage(st)
		})
	})
}

func renderPage(st *presetsState) {
	kit.SplitPane(st.splitWidth, func() {
		renderPresetListPane(st)
	}, func() {
		renderDetailPane(st)
	}).Limits(ui.SplitLimits{
		FirstMin:  200,
		FirstMax:  380,
		SecondMin: 400,
	})

	renderDialogs(st)
}

func renderPresetListPane(st *presetsState) {
	kit.ColumnPane(func() {
		kit.PaneHeader(i18n.T("presets.title"), func() {
			kit.IconButton(ds.IconPlus, i18n.T("presets.new"), st.openCreateDialog)
		})

		ui.Show(func() bool { return len(st.store.Presets.Presets.Get()) > 0 }, func() {
			ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Padding(8)).Children(func() {
				kit.VirtualList(st.store.Presets.Presets, func(p domain.Preset) string {
					return p.ID
				}, func(p domain.Preset, _ ui.ListRow) {
					preset := p
					row := kit.ListRow(kit.ListRowOptions{
						Height:   36,
						Selected: func() bool { return st.store.Presets.SelectedID.Get() == preset.ID },
						OnClick:  func() { st.selectPreset(preset.ID) },
						Content: func() {
							kit.IconToned(ds.IconLayers, kit.ToneNeutral, 15)
							kit.MonoText(preset.Name).Style(s.Grow(1), s.SingleLine(true), s.FontWeight(s.Semibold))
						},
					})
					kit.ContextMenu(row, func() []kit.ContextMenuItem {
						return []kit.ContextMenuItem{
							{
								Label: i18n.T("presets.install"),
								Icon:  ds.IconDownload,
								OnClick: func() {
									st.selectPreset(preset.ID)
									st.openInstallDialog()
								},
							},
							{
								Label:   i18n.T("common.rename"),
								Icon:    ds.IconPencil,
								OnClick: func() { st.openRenameDialog(preset.ID, preset.Name) },
							},
							{Separator: true},
							{
								Label:   i18n.T("common.delete"),
								Icon:    ds.IconTrash,
								Danger:  true,
								OnClick: func() { st.openDeleteDialog(preset.ID, preset.Name) },
							},
						}
					})
				}).Label(i18n.T("presets.title"))
			})
		}, func() {
			kit.EmptyState(ds.IconLayers, i18n.T("presets.empty"), "", func() {
				kit.Button(i18n.T("presets.new"), st.openCreateDialog, kit.WithIcon(ds.IconPlus))
			})
		})
	}).Style(s.Width(s.Fill), s.Height(s.Fill))
}

func renderDetailPane(st *presetsState) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
		ui.Show(func() bool { return st.store.Presets.SelectedPreset.Get() != nil }, func() {
			renderDetailHeader(st)
			kit.Tabs(
				st.activeTab,
				i18n.T("common.skills"),
				"AGENTS.md",
				i18n.T("presets.instructions"),
				i18n.T("common.projects"),
			).Style(s.Padding(0, 24, 10, 24), s.NoShrink(true))
			ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Overflow(s.Clip)).Children(func() {
				kit.TabPanels(
					st.activeTab,
					func() { renderSkillsTab(st) },
					func() { renderAgentsMDTab(st) },
					func() { renderFilesTab(st) },
					func() { renderProjectsTab(st) },
				)
			})
		}, func() {
			kit.EmptyState(ds.IconLayers, i18n.T("presets.empty"), "", func() {
				kit.Button(i18n.T("presets.new"), st.openCreateDialog, kit.WithIcon(ds.IconPlus))
			})
		})
	})
}

func renderDetailHeader(st *presetsState) {
	ui.Row().Style(
		s.Direction(s.Horizontal),
		s.Width(s.Fill),
		s.Padding(20, 24, 14, 24),
		s.Align(s.Center),
		s.Gap(12),
		s.NoShrink(true),
	).DragWindow().Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Gap(12),
			s.Grow(1),
			s.MinWidth(0),
		).Children(func() {
			kit.IconTile(ds.IconLayers, 36)
			kit.Title(func() string {
				if p := st.store.Presets.SelectedPreset.Get(); p != nil {
					return p.Name
				}
				return ""
			}).Style(s.Grow(1), s.SingleLine(true))
		})

		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
			kit.IconButton(ds.IconPencil, i18n.T("common.rename"), func() {
				if p := st.store.Presets.SelectedPreset.Peek(); p != nil {
					st.openRenameDialog(p.ID, p.Name)
				}
			})
			kit.DangerIconButton(ds.IconTrash, i18n.T("common.delete"), func() {
				if p := st.store.Presets.SelectedPreset.Peek(); p != nil {
					st.openDeleteDialog(p.ID, p.Name)
				}
			})
			kit.IconButton(ds.IconDownload, i18n.T("presets.install"), st.openInstallDialog)
		})
	})
}
