package settings

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type sourceUIState struct {
	addOpen    *ui.Signal[bool]
	addTab     *ui.Signal[int] // 0=GitHub/Git, 1=Local .js
	addInput   *ui.Signal[string]
	addBusy    *ui.Signal[bool]
	addError   *ui.Signal[string]
	removeOpen *ui.Signal[bool]
	removeID   *ui.Signal[string]
	removeName *ui.Signal[string]
}

func newSourceUIState() *sourceUIState {
	return &sourceUIState{
		addOpen:    ui.NewSignal(false),
		addTab:     ui.NewSignal(0),
		addInput:   ui.NewSignal(""),
		addBusy:    ui.NewSignal(false),
		addError:   ui.NewSignal(""),
		removeOpen: ui.NewSignal(false),
		removeID:   ui.NewSignal(""),
		removeName: ui.NewSignal(""),
	}
}

type sourceDragPayload struct {
	ID string
}

func pluginIconName(icon string) ds.IconName {
	switch strings.ToLower(strings.TrimSpace(icon)) {
	case "git", "git-branch":
		return ds.IconGitBranch
	case "github":
		return ds.IconGitHub
	case "package", "plugin":
		return ds.IconPackage
	case "archive":
		return ds.IconArchive
	case "folder", "folder-open":
		return ds.IconFolder
	case "search", "scan":
		return ds.IconSearch
	case "cloud":
		return ds.IconCloud
	case "globe":
		return ds.IconGlobe
	case "link":
		return ds.IconLink
	case "file":
		return ds.IconFile
	case "layers":
		return ds.IconLayers
	case "puzzle":
		return ds.IconPuzzle
	default:
		return ds.IconCloud
	}
}

func renderSourcesSection(store *app.Store, st *settingsState) {
	renderSectionTitle(i18n.T("settings.sources"), false, func() {
		kit.IconButton(ds.IconFolder, i18n.T("source_manage.open_dir"), func() {
			if _, err := store.Sources.OpenDir(); err != nil {
				kit.NotifyError(i18n.T("errors.generic"), err.Error())
			}
		}, kit.WithVariant(kit.ButtonSecondary), kit.WithSize(kit.SizeSM))

		kit.IconButton(ds.IconPlus, i18n.T("source_manage.add"), func() {
			openAddSourceDialog(st)
		}, kit.WithVariant(kit.ButtonSecondary), kit.WithSize(kit.SizeSM))
	})

	ui.Dynamic(func() {
		sources := store.Sources.Sources.Get()
		diags := store.Sources.Diagnostics.Get()

		kit.FlushCard(func() {
			for i, item := range sources {
				renderSourceRow(store, st, item, i == len(sources)-1 && len(diags) == 0)
			}
			for i, d := range diags {
				renderSourceDiagnosticRow(d, i == len(diags)-1)
			}
		})
	})
}

func renderSourceRow(store *app.Store, st *settingsState, item domain.SourcePluginDescriptor, isLast bool) {
	id := item.ID
	dragOver := ui.NewSignal(false)
	enabledSig := ui.NewSignal(item.Enabled)

	ui.Watch(enabledSig.Get, func(on, _ bool) {
		if on == item.Enabled {
			return
		}
		item.Enabled = on
		go func() {
			if err := <-store.Sources.Toggle(id, on); err != nil {
				store.Post(func() {
					enabledSig.Set(!on)
					kit.NotifyError(i18n.T("errors.generic"), err.Error())
				})
			}
		}()
	})

	wrap := ui.Column().Style(s.Width(s.Fill))
	wrap.Drag(sourceDragPayload{ID: id}).
		OnDragOver(func(v sourceDragPayload, over bool) {
			if v.ID != id {
				dragOver.Set(over)
			}
		}).
		OnDrop(func(v sourceDragPayload, _ ui.Point) {
			dragOver.Set(false)
			if v.ID == "" || v.ID == id {
				return
			}
			go func() {
				if err := <-store.Sources.Move(v.ID, id, false); err != nil {
					store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
				}
			}()
		})

	wrap.Children(func() {
		kit.DropLine(dragOver.Get)
		row := ui.Row().Group().Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Width(s.Fill),
			s.MinHeight(52),
			s.Padding(8, 16),
			s.Gap(12),
		)
		row.Children(func() {
			kit.Grip().Style(s.Opacity(0), s.GroupHover(s.Opacity(1)))
			kit.IconTile(pluginIconName(item.Icon), 32)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				kit.Text(item.Name).Style(s.SingleLine(true), s.FontWeight(s.Medium))
				if desc := domain.LocalizedText(item.Description, item.DescriptionI18n, i18n.LocaleFor(i18n.CurrentLanguage())); desc != "" {
					kit.MutedText(desc).Style(s.SingleLine(true))
				}
			})

			if item.Builtin {
				kit.Pill(i18n.T("projects.built_in"))
			}

			kit.Switch(enabledSig, "")

			if !item.Builtin {
				captured := item
				kit.EllipsisButton(i18n.T("agent_manage.more"), func(closeMenu func()) {
					kit.MenuAction(i18n.ShowInFileManagerLabel(), ds.IconFolder, false, func() {
						closeMenu()
						if _, err := store.Sources.OpenDir(); err != nil {
							kit.NotifyError(i18n.T("errors.generic"), err.Error())
						}
					})
					kit.MenuAction(i18n.T("source_manage.reload"), ds.IconRotateCW, false, func() {
						closeMenu()
						go func() {
							if err := <-store.Sources.Reload(); err != nil {
								store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
							}
						}()
					})
					kit.MenuSeparator()
					kit.MenuAction(i18n.T("source_manage.remove"), ds.IconTrash, true, func() {
						closeMenu()
						st.sources.removeID.Set(captured.ID)
						st.sources.removeName.Set(captured.Name)
						st.sources.removeOpen.Set(true)
					})
				})
			} else {
				// 28px spacer so built-in switches align vertically with user plugins.
				ui.Box().Style(s.Width(28), s.Height(28), s.NoShrink(true))
			}
		})
		if !isLast {
			kit.Divider()
		}
	})
}

func renderSourceDiagnosticRow(d domain.PluginDiagnostic, isLast bool) {
	name := strings.TrimSpace(d.AgentID)
	if name == "" && d.File != "" {
		name = filepath.Base(d.File)
	}
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Width(s.Fill),
			s.MinHeight(48),
			s.Padding(0, 16),
			s.Gap(12),
		).Children(func() {
			ui.Box().Style(s.Width(16), s.NoShrink(true))
			kit.IconTile(ds.IconCloud, 32)
			kit.Text(name).Style(s.Grow(1), s.SingleLine(true))
			kit.IconToned(ds.IconTriangleAlert, kit.ToneDanger, 14).Tooltip(d.Message)
			ui.Box().Style(s.Width(28), s.NoShrink(true))
		})
		if !isLast {
			kit.Divider()
		}
	})
}

func openAddSourceDialog(st *settingsState) {
	st.sources.addTab.Set(0)
	st.sources.addInput.Set("")
	st.sources.addBusy.Set(false)
	st.sources.addError.Set("")
	st.sources.addOpen.Set(true)
}

func renderAddSourceDialog(store *app.Store, st *settingsState) {
	renderAddPluginDialog(
		store,
		st.sources.addOpen, st.sources.addTab, st.sources.addInput, st.sources.addBusy, st.sources.addError,
		i18n.T("source_manage.add"),
		func(url string) <-chan error { return store.Sources.AddFromGit(url, "") },
		func(path string) <-chan error { return store.Sources.AddFromLocal(path) },
	)
}

func renderAddPluginDialog(
	store *app.Store,
	open *ui.Signal[bool], tab *ui.Signal[int], input *ui.Signal[string], busy *ui.Signal[bool], errSig *ui.Signal[string],
	title string,
	onGit func(string) <-chan error,
	onLocal func(string) <-chan error,
) {
	submit := func() {
		v := strings.TrimSpace(input.Peek())
		if v == "" || busy.Peek() {
			return
		}
		isGit := tab.Peek() == 0
		busy.Set(true)
		errSig.Set("")
		go func() {
			var err error
			if isGit {
				err = <-onGit(v)
			} else {
				err = <-onLocal(v)
			}
			store.Post(func() {
				busy.Set(false)
				if err != nil {
					errSig.Set(err.Error())
					return
				}
				open.Set(false)
			})
		}()
	}

	kit.DialogSized(open, 480, title, func() {
		kit.SegmentedFill(tab, i18n.T("agent_manage.github"), i18n.T("agent_manage.local"))

		ui.DynamicOn(tab.Get, func(t int) {
			if t == 0 {
				kit.TextInput(input, kit.WithPlaceholder(i18n.T("agent_manage.url_placeholder")), kit.WithOnSubmit(submit))
				return
			}
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).OnFileDrop(func(files []string) {
				if len(files) > 0 && strings.TrimSpace(files[0]) != "" {
					input.Set(files[0])
					errSig.Set("")
				}
			}).Children(func() {
				kit.Button(i18n.T("agent_manage.choose_file"), func() {
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: title})
					if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
						return
					}
					input.Set(paths[0])
					errSig.Set("")
				}, kit.WithIcon(ds.IconFile))
				kit.Button(i18n.T("common.local_folder"), func() {
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: title, Directory: true})
					if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
						return
					}
					input.Set(paths[0])
					errSig.Set("")
				}, kit.WithIcon(ds.IconFolder))
				kit.MonoMuted(func() string {
					if v := strings.TrimSpace(input.Get()); v != "" {
						return abbreviateHome(v, store.HomeDir())
					}
					return ""
				}).Style(s.Grow(1), s.SingleLine(true))
			})
		})

		kit.FieldError(errSig)
	}, func() {
		kit.GhostButton(i18n.T("common.cancel"), func() { open.Set(false) })
		kit.PrimaryButton(i18n.T("agent_manage.add_button"), submit, kit.WithDisabledFunc(func() bool {
			return busy.Get() || strings.TrimSpace(input.Get()) == ""
		}))
	})
}

func renderRemoveSourceDialog(store *app.Store, st *settingsState) {
	ui.DynamicOn(st.sources.removeOpen.Get, func(open bool) {
		if !open {
			return
		}
		id := st.sources.removeID.Peek()
		name := st.sources.removeName.Peek()
		kit.ConfirmDialog(st.sources.removeOpen, kit.ConfirmDialogOptions{
			Title:        i18n.T("source_manage.remove") + " " + name,
			ConfirmLabel: i18n.T("source_manage.remove"),
			CancelLabel:  i18n.T("common.cancel"),
			Danger:       true,
			OnConfirm: func() {
				go func() {
					if err := <-store.Sources.Remove(id); err != nil {
						store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
					}
				}()
			},
		})
	})
}
