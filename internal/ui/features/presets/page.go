package presets

import (

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type presetsState struct {
	splitWidth  *ui.Signal[float32]
	activeTab   *ui.Signal[int] // 0: Skills, 1: Instructions, 2: Projects
	selectedDoc *ui.Signal[string]
	editorText  *ui.Signal[string]
	collapsed   *ui.Signal[map[string]bool]

	nameDialogOpen  *ui.Signal[bool]
	nameDialogMode  *ui.Signal[string] // "new_preset", "rename_preset", "new_file", "rename_file"
	nameDialogTarget *ui.Signal[string]
	nameDialogInput *ui.Signal[string]
	nameDialogErr   *ui.Signal[string]

	addSkillsOpen *ui.Signal[bool]
	installOpen   *ui.Signal[bool]

	deleteOpen  *ui.Signal[bool]
	deleteKind  *ui.Signal[string] // "preset", "file"
	deleteID    *ui.Signal[string]
	deleteLabel *ui.Signal[string]
}

type presetFileDrag struct {
	RelPath string
}

func newPresetsState() *presetsState {
	return &presetsState{
		splitWidth:       ui.NewSignal[float32](280),
		activeTab:        ui.NewSignal(0),
		selectedDoc:      ui.NewSignal("AGENTS.md"),
		editorText:       ui.NewSignal(""),
		collapsed:        ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil),
		nameDialogOpen:   ui.NewSignal(false),
		nameDialogMode:   ui.NewSignal("new_preset"),
		nameDialogTarget: ui.NewSignal(""),
		nameDialogInput:  ui.NewSignal(""),
		nameDialogErr:    ui.NewSignal(""),
		addSkillsOpen:    ui.NewSignal(false),
		installOpen:      ui.NewSignal(false),
		deleteOpen:       ui.NewSignal(false),
		deleteKind:       ui.NewSignal("preset"),
		deleteID:         ui.NewSignal(""),
		deleteLabel:      ui.NewSignal(""),
	}
}

// Page renders Presets matching 15_presets_main.png, 25_presets_instructions_tab.png, 28_dialog_preset_add_skills.png.
func Page(store *app.Store) ui.Element {
	store.BindCurrentUI()
	st := newPresetsState()
	st.editorText = ui.NewSignal(store.Presets.AgentsMD.Peek())

	syncingEditor := false
	loadDoc := func(rel string) {
		syncingEditor = true
		defer func() { syncingEditor = false }()
		if rel == "" || rel == "AGENTS.md" {
			st.editorText.Set(store.Presets.AgentsMD.Peek())
			return
		}
		_ = store.Presets.SelectFile(rel)
		st.editorText.Set(store.Presets.SelectedFileContent.Peek())
	}

	ui.Watch(store.Presets.SelectedID.Get, func(_, _ string) {
		st.selectedDoc.Set("AGENTS.md")
		loadDoc("AGENTS.md")
	})
	ui.Watch(st.selectedDoc.Get, func(rel, _ string) {
		loadDoc(rel)
	})
	ui.Watch(st.editorText.Get, func(val, prev string) {
		if syncingEditor || val == prev {
			return
		}
		id := store.Presets.SelectedID.Peek()
		if id == "" {
			return
		}
		doc := st.selectedDoc.Peek()
		if doc == "" || doc == "AGENTS.md" {
			go func() { _ = <-store.Presets.SetAgentsMD(id, val) }()
		} else {
			go func() { _ = <-store.Presets.SetFile(id, doc, val) }()
		}
	})

	// Initial editor content was seeded directly in st.editorText above.

	return ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.DynamicOn(store.LocaleVersion.Get, func(_ int) {
			kit.SplitPane(
				st.splitWidth,
				func() { renderPresetsSidebar(store, st) },
				func() { renderPresetsDetail(store, st) },
			).Limits(ui.SplitLimits{
				FirstMin:  220,
				FirstMax:  420,
				SecondMin: 380,
			})

			renderNameDialog(store, st)
			renderAddPresetSkillsDialog(store, st)
			renderInstallPresetDialog(store, st)
			renderDeleteConfirmDialog(store, st)
			renderConflictsDialog(store)
		})
	})
}

func renderPresetsSidebar(store *app.Store, st *presetsState) {
	openNew := func() {
		st.nameDialogMode.Set("new_preset")
		st.nameDialogTarget.Set("")
		st.nameDialogInput.Set("")
		st.nameDialogErr.Set("")
		st.nameDialogOpen.Set(true)
	}

	kit.ColumnPane(func() {
		kit.PaneHeader(i18n.T("presets.title"), func() {
			kit.IconButton(ds.IconPlus, i18n.T("presets.new"), openNew, kit.WithSize(kit.SizeSM))
		})

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Dynamic(func() {
				items := store.Presets.Presets.Get()
				ui.Column().Style(s.Width(s.Fill), s.Padding(8), s.Gap(2)).Children(func() {
					for _, pr := range items {
						p := pr
						row := kit.ListRow(kit.ListRowOptions{
							Height: 34,
							Selected: func() bool {
								return store.Presets.SelectedID.Get() == p.ID
							},
							OnClick: func() {
								_ = store.Presets.Select(p.ID)
							},
							Content: func() {
								kit.IconToned(ds.IconLayers, kit.ToneNeutral, 16)
								kit.MonoLabel(p.Name).Style(s.Grow(1), s.SingleLine(true))
							},
						})
						kit.ContextMenu(row, func() []kit.ContextMenuItem {
							return []kit.ContextMenuItem{
								{
									Label: i18n.T("common.rename"),
									Icon:  ds.IconPencil,
									OnClick: func() {
										st.nameDialogMode.Set("rename_preset")
										st.nameDialogTarget.Set(p.ID)
										st.nameDialogInput.Set(p.Name)
										st.nameDialogErr.Set("")
										st.nameDialogOpen.Set(true)
									},
								},
								{
									Label: i18n.T("common.install"),
									Icon:  ds.IconDownload,
									OnClick: func() {
										_ = store.Presets.Select(p.ID)
										st.installOpen.Set(true)
									},
								},
								{Separator: true},
								{
									Label:  i18n.T("common.delete"),
									Icon:   ds.IconTrash,
									Danger: true,
									OnClick: func() {
										st.deleteKind.Set("preset")
										st.deleteID.Set(p.ID)
										st.deleteLabel.Set(p.Name)
										st.deleteOpen.Set(true)
									},
								},
							}
						})
					}
				})
			})
		})
	})
}

func renderPresetsDetail(store *app.Store, st *presetsState) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
		ui.Dynamic(func() {
			pr := store.Presets.SelectedPreset.Get()
			if pr == nil {
				kit.EmptyState(ds.IconLayers, i18n.T("presets.title"), i18n.T("presets.empty"), func() {
					kit.Button(i18n.T("presets.new"), func() {
						st.nameDialogMode.Set("new_preset")
						st.nameDialogTarget.Set("")
						st.nameDialogInput.Set("")
						st.nameDialogErr.Set("")
						st.nameDialogOpen.Set(true)
					}, kit.WithIcon(ds.IconPlus))
				})
				return
			}

			ui.Box().Style(s.Width(s.Fill), s.Padding(24, 24, 16, 24), s.NoShrink(true)).Children(func() {
				kit.DetailHeader(kit.DetailHeaderOptions{
					Icon:  ds.IconLayers,
					Title: pr.Name,
					Actions: func() {
						kit.DangerIconButton(ds.IconTrash, i18n.T("common.delete"), func() {
							st.deleteKind.Set("preset")
							st.deleteID.Set(pr.ID)
							st.deleteLabel.Set(pr.Name)
							st.deleteOpen.Set(true)
						})
						kit.IconButton(ds.IconDownload, i18n.T("common.install"), func() {
							st.installOpen.Set(true)
						}, kit.WithSize(kit.SizeSM))
					},
				})
			})

			kit.Tabs(
				st.activeTab,
				i18n.T("common.skills"),
				i18n.T("presets.instructions"),
				i18n.T("common.projects"),
			)

			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Overflow(s.Clip)).Children(func() {
				kit.TabPanels(
					st.activeTab,
					func() { renderPresetSkillsTab(store, st, pr.ID) },
					func() { renderPresetInstructionsTab(store, st, pr.ID) },
					func() { renderPresetProjectsTab(store, pr.ID) },
				)
			})
		})
		kit.WindowDragStrip(24)
	})
}

