package presets

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func renderDialogs(st *presetsState) {
	renderTextInputDialog(textInputDialogSpec{
		open:        st.createOpen,
		title:       i18n.T("presets.new"),
		fieldLabel:  i18n.T("presets.name_placeholder"),
		placeholder: i18n.T("presets.name_placeholder"),
		confirmText: i18n.T("presets.create"),
		value:       st.createName,
		errMsg:      st.createErr,
		onSubmit:    st.submitCreate,
	})

	renderTextInputDialog(textInputDialogSpec{
		open:        st.renameOpen,
		title:       i18n.T("common.rename"),
		fieldLabel:  i18n.T("presets.name_placeholder"),
		placeholder: i18n.T("presets.name_placeholder"),
		confirmText: i18n.T("presets.save"),
		value:       st.renameName,
		errMsg:      st.renameErr,
		onSubmit:    st.submitRename,
	})

	renderDeletePresetDialog(st)
	renderAddSkillDialog(st)

	renderTextInputDialog(textInputDialogSpec{
		open:        st.newFileOpen,
		title:       i18n.T("presets.new_file"),
		fieldLabel:  i18n.T("agent_manage.path"),
		placeholder: i18n.T("presets.file_path_placeholder"),
		confirmText: i18n.T("presets.create"),
		value:       st.newFilePath,
		errMsg:      st.newFileErr,
		mono:        true,
		onSubmit:    st.submitNewFile,
	})

	renderTextInputDialog(textInputDialogSpec{
		open:        st.moveFileOpen,
		title:       i18n.T("common.rename"),
		fieldLabel:  i18n.T("agent_manage.path"),
		placeholder: i18n.T("presets.file_path_placeholder"),
		confirmText: i18n.T("presets.save"),
		value:       st.moveFileTo,
		errMsg:      st.moveFileErr,
		mono:        true,
		onSubmit:    st.submitMoveFile,
	})

	renderDeleteFileDialog(st)
	renderSyncDialogs(st)
}

type textInputDialogSpec struct {
	open        *ui.Signal[bool]
	title       string
	fieldLabel  string
	placeholder string
	confirmText string
	value       *ui.Signal[string]
	errMsg      *ui.Signal[string]
	mono        bool
	onSubmit    func()
}

func renderTextInputDialog(spec textInputDialogSpec) {
	kit.Dialog(spec.open, spec.title, func() {
		opts := []kit.InputOption{
			kit.WithPlaceholder(spec.placeholder),
			kit.WithInputLabel(spec.fieldLabel),
			kit.WithOnChange(func() { spec.errMsg.Set("") }),
			kit.WithOnSubmit(spec.onSubmit),
		}
		if spec.mono {
			opts = append(opts, kit.WithMono())
		}
		kit.Field(spec.fieldLabel, func() {
			kit.TextInput(spec.value, opts...).Style(s.Width(s.Fill))
		}, kit.WithFieldErrorSignal(spec.errMsg))
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { spec.open.Set(false) })
		kit.PrimaryButton(spec.confirmText, spec.onSubmit)
	})
}

func renderDeletePresetDialog(st *presetsState) {
	kit.Dialog(st.deleteOpen, i18n.T("presets.delete_title"), func() {
		kit.Text(func() string {
			return i18n.T("install.delete_confirm", "name", st.deleteTargetName.Get())
		})
		kit.MutedText(i18n.T("presets.delete_hint"))
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { st.deleteOpen.Set(false) })
		kit.DangerButton(i18n.T("common.delete"), st.submitDelete)
	})
}

func renderDeleteFileDialog(st *presetsState) {
	kit.Dialog(st.deleteFileOpen, i18n.T("presets.delete_file_title"), func() {
		kit.Text(func() string {
			return i18n.T("install.delete_confirm", "name", st.deleteFilePath.Get())
		})
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() { st.deleteFileOpen.Set(false) })
		kit.DangerButton(i18n.T("common.delete"), st.submitDeleteFile)
	})
}

func renderAddSkillDialog(st *presetsState) {
	kit.Dialog(st.addSkillOpen, i18n.T("common.add_skill"), func() {
		kit.SearchField(st.addSkillSearch, kit.WithPlaceholder(i18n.T("common.search_skills"))).Style(s.Width(s.Fill))

		ui.Box().Style(s.Width(s.Fill), s.Height(260), s.Overflow(s.Clip)).Children(func() {
			ui.Show(func() bool { return len(st.availableSkills.Get()) > 0 }, func() {
				kit.VirtualList(st.availableSkills, func(sk domain.SkillSummary) string {
					return sk.Record.EffectiveStorageName()
				}, func(sk domain.SkillSummary, _ ui.ListRow) {
					skill := sk
					storage := skill.Record.EffectiveStorageName()
					title := skill.Record.Name
					if title == "" {
						title = storage
					}
					source := skillSourceLabel(skill)
					kit.ListRow(kit.ListRowOptions{
						Height:  46,
						OnClick: func() { st.addSkillToPreset(storage) },
						Content: func() {
							if skill.Record.Origin.IsBuiltin() {
								kit.IconToned(ds.IconCrown, kit.ToneNeutral, 15)
							} else {
								kit.IconToned(ds.IconPackage, kit.ToneNeutral, 15)
							}
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
								kit.MonoText(title).Style(s.SingleLine(true), s.FontWeight(s.Semibold))
								if source != "" {
									kit.MonoText(source).Style(s.SingleLine(true), s.Opacity(0.55))
								}
							})
							kit.IconButton(ds.IconPlus, i18n.T("agent_manage.add_button"), func() {
								st.addSkillToPreset(storage)
							})
						},
					})
				}).Label(i18n.T("common.skills"))
			}, func() {
				kit.EmptyState(ds.IconPackage, i18n.T("presets.skills_empty"), "")
			})
		})
	}, func() {
		kit.Button(i18n.T("agent_manage.close"), func() { st.addSkillOpen.Set(false) })
	})
}

func (st *presetsState) openCreateDialog() {
	st.createName.Set("")
	st.createErr.Set("")
	st.createOpen.Set(true)
}

func (st *presetsState) submitCreate() {
	name := trimOrEmpty(st.createName.Peek())
	if name == "" {
		st.createErr.Set(i18n.T("errors.preset_name_required"))
		return
	}
	ch := st.store.Presets.Create(name)
	go func() {
		err := <-ch
		st.store.Post(func() {
			if err != nil {
				st.createErr.Set(err.Error())
				return
			}
			st.createOpen.Set(false)
		})
	}()
}

func (st *presetsState) openRenameDialog(id, currentName string) {
	st.renameTargetID.Set(id)
	st.renameName.Set(currentName)
	st.renameErr.Set("")
	st.renameOpen.Set(true)
}

func (st *presetsState) submitRename() {
	id := st.renameTargetID.Peek()
	name := trimOrEmpty(st.renameName.Peek())
	if id == "" {
		return
	}
	if name == "" {
		st.renameErr.Set(i18n.T("errors.preset_name_required"))
		return
	}
	ch := st.store.Presets.Rename(id, name)
	go func() {
		err := <-ch
		st.store.Post(func() {
			if err != nil {
				st.renameErr.Set(err.Error())
				return
			}
			st.renameOpen.Set(false)
		})
	}()
}

func (st *presetsState) openDeleteDialog(id, name string) {
	st.deleteTargetID.Set(id)
	st.deleteTargetName.Set(name)
	st.deleteOpen.Set(true)
}

func (st *presetsState) submitDelete() {
	id := st.deleteTargetID.Peek()
	if id == "" {
		return
	}
	st.deleteOpen.Set(false)
	st.store.Presets.Delete(id)
}

func (st *presetsState) openAddSkillDialog() {
	st.addSkillSearch.Set("")
	st.addSkillOpen.Set(true)
}

func (st *presetsState) addSkillToPreset(storageName string) {
	presetID := st.store.Presets.SelectedID.Peek()
	if presetID == "" || storageName == "" {
		return
	}
	st.store.Presets.AddSkill(presetID, storageName)
}

func (st *presetsState) openNewFileDialog() {
	st.newFilePath.Set("")
	st.newFileErr.Set("")
	st.newFileOpen.Set(true)
}

func (st *presetsState) submitNewFile() {
	presetID := st.store.Presets.SelectedID.Peek()
	rel := trimOrEmpty(st.newFilePath.Peek())
	if presetID == "" {
		return
	}
	if rel == "" {
		st.newFileErr.Set(i18n.T("errors.preset_file_path", "path", ""))
		return
	}
	if slices.Contains(st.store.Presets.Files.Peek(), rel) {
		st.newFileErr.Set(i18n.T("presets.file_exists"))
		return
	}
	ch := st.store.Presets.SetFile(presetID, rel, "")
	go func() {
		err := <-ch
		st.store.Post(func() {
			if err != nil {
				st.newFileErr.Set(err.Error())
				return
			}
			st.newFileOpen.Set(false)
		})
	}()
}

func (st *presetsState) openMoveFileDialog(fromRel string) {
	st.moveFileFrom.Set(fromRel)
	st.moveFileTo.Set(fromRel)
	st.moveFileErr.Set("")
	st.moveFileOpen.Set(true)
}

func (st *presetsState) submitMoveFile() {
	presetID := st.store.Presets.SelectedID.Peek()
	fromRel := st.moveFileFrom.Peek()
	toRel := trimOrEmpty(st.moveFileTo.Peek())
	if presetID == "" || fromRel == "" {
		return
	}
	if toRel == "" {
		st.moveFileErr.Set(i18n.T("errors.preset_file_path", "path", ""))
		return
	}
	if toRel == fromRel {
		st.moveFileOpen.Set(false)
		return
	}
	ch := st.store.Presets.MoveFile(presetID, fromRel, toRel)
	go func() {
		err := <-ch
		st.store.Post(func() {
			if err != nil {
				st.moveFileErr.Set(err.Error())
				return
			}
			st.moveFileOpen.Set(false)
		})
	}()
}

func (st *presetsState) openDeleteFileDialog(relPath string) {
	st.deleteFilePath.Set(relPath)
	st.deleteFileOpen.Set(true)
}

func (st *presetsState) submitDeleteFile() {
	presetID := st.store.Presets.SelectedID.Peek()
	relPath := st.deleteFilePath.Peek()
	if presetID == "" || relPath == "" {
		return
	}
	st.deleteFileOpen.Set(false)
	st.store.Presets.RemoveFile(presetID, relPath)
}
