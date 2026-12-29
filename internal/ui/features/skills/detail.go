package skills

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

func skillDetailPane(store *app.Store, state *pageState) {
	activeTab := ui.NewSignal(0) // 0: Installs, 1: Content
	descExpanded := ui.NewSignal(false)
	editingDesc := ui.NewSignal(false)
	descDraft := ui.NewSignal("")
	tagPopoverOpen := ui.NewSignal(false)
	selectedFile := ui.NewSignal("SKILL.md")
	fileContentSig := ui.NewSignal("")
	collapsedDirs := ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil)

	lastStorage := ""
	loadSkillFile := func(d *app.SkillDetail, rel string) {
		if d == nil {
			fileContentSig.Set("")
			return
		}
		if rel == "" || rel == "SKILL.md" {
			fileContentSig.Set(d.Markdown)
			return
		}
		content, err := store.Skills.ReadSkillFile(d.Summary.Record.EffectiveStorageName(), rel)
		if err != nil {
			fileContentSig.Set(d.Markdown)
			return
		}
		fileContentSig.Set(content)
	}

	ui.Watch(
		func() *app.SkillDetail { return store.Skills.SelectedDetail.Get() },
		func(d, _ *app.SkillDetail) {
			if d == nil {
				lastStorage = ""
				descExpanded.Set(false)
				editingDesc.Set(false)
				selectedFile.Set("SKILL.md")
				fileContentSig.Set("")
				tagPopoverOpen.Set(false)
				return
			}
			storage := d.Summary.Record.EffectiveStorageName()
			if storage != lastStorage {
				lastStorage = storage
				descExpanded.Set(false)
				editingDesc.Set(false)
				tagPopoverOpen.Set(false)
				selectedFile.Set("SKILL.md")
			}
			cur := selectedFile.Peek()
			if cur == "" || (cur != "SKILL.md" && !slices.Contains(d.Files, cur)) {
				cur = "SKILL.md"
				selectedFile.Set(cur)
			}
			loadSkillFile(d, cur)
		},
	)

	ui.Watch(selectedFile.Get, func(rel, _ string) {
		loadSkillFile(store.Skills.SelectedDetail.Peek(), rel)
	})

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
		ui.Show(
			state.selection.isMultiActive,
			func() {
				skillMultiDetailPane(store, state)
			},
			func() {
				ui.Show(
					func() bool { return store.Skills.SelectedDetail.Get() != nil },
					func() {
						renderSkillDetailHeader(store, state, descExpanded, editingDesc, descDraft, tagPopoverOpen)
						kit.Tabs(activeTab, i18n.T("skills.installs"), i18n.T("skills.content"))
						ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Overflow(s.Clip)).Children(func() {
							kit.TabPanels(
								activeTab,
								func() { renderSkillInstallsTab(store, state) },
								func() { renderSkillContentTab(store, selectedFile, fileContentSig, collapsedDirs) },
							)
						})
					},
				)
				ui.Show(
					func() bool { return store.Skills.SelectedDetail.Get() == nil },
					func() {
						kit.EmptyState(
							ds.IconPackage,
							i18n.T("common.skills"),
							i18n.T("skills.empty_hint"),
							func() {
								kit.PrimaryButton(i18n.T("common.add_skill"), func() {
									state.openAdd()
								}, kit.WithIcon(ds.IconPlus))
							},
						)
					},
				)
			},
		)
		kit.WindowDragStrip(24)
	})
}

func renderSkillDetailHeader(
	store *app.Store,
	state *pageState,
	descExpanded *ui.Signal[bool],
	editingDesc *ui.Signal[bool],
	descDraft *ui.Signal[string],
	tagPopoverOpen *ui.Signal[bool],
) {
	ui.Dynamic(func() {
		d := store.Skills.SelectedDetail.Get()
		if d == nil {
			return
		}
		storage := d.Summary.Record.EffectiveStorageName()
		name := d.Summary.Record.Name
		builtin := d.Summary.Record.Origin.IsBuiltin()
		sourceLabel := skillSourceSubtitle(d.Summary.Record)
		manual := d.Summary.ManualOnly || d.TriggerMode == domain.TriggerManual

		ui.Column().Style(s.Width(s.Fill), s.Padding(24, 24, 16, 24), s.Gap(14), s.NoShrink(true)).Children(func() {
			var badgeFn func()
			if manual {
				badgeFn = func() { kit.ManualBadge(i18n.T("common.manual")) }
			}
			kit.DetailHeader(kit.DetailHeaderOptions{
				Icon:     ds.IconPackage,
				Title:    name,
				Badge:    badgeFn,
				Subtitle: sourceLabel,
				OnSubtitleClick: func() {
					if url := originURL(d.Summary.Record.Origin); url != "" {
						_ = store.OpenPath(url)
					} else if dir := store.Skills.SkillDir(storage); dir != "" {
						_ = store.OpenPath(dir)
					}
				},
				Actions: func() {
					if d.CanUpdate && d.Summary.Record.UpdateAvailable {
						kit.GhostButton(i18n.T("skills.update"), func() {
							runSkillUpdate(store, state, storage)
						}, kit.WithIcon(ds.IconRotateCW), kit.WithSize(kit.SizeSM))
					}
					if ts, ok := trackedSourceForSkill(store, d.Summary.Record, true); ok {
						key := ts.Key
						if len(ts.PendingNewSkills) > 0 {
							kit.GhostButton(i18n.T("updates.review_new_skills"), func() {
								state.openAddRescan(key)
							}, kit.WithIcon(ds.IconPlus), kit.WithSize(kit.SizeSM))
						} else {
							kit.IconButton(ds.IconRotateCW, i18n.T("skills.rescan_source"), func() {
								state.openAddRescan(key)
							}, kit.WithSize(kit.SizeSM))
						}
					}
					if !builtin {
						kit.DangerIconButton(ds.IconTrash, i18n.T("skills.delete_skill"), func() {
							state.openDeleteSkill(storage, name)
						})
					}
					kit.IconButton(ds.IconDownload, i18n.T("skills.install_skill"), func() {
						state.openInstall(storage, name)
					}, kit.WithSize(kit.SizeSM))
				},
			})

			kit.DescriptionClampBlock(kit.DescriptionBlockOptions{
				Text:        d.Summary.DisplayDescription(),
				Placeholder: i18n.T("skills.description_empty"),
				MoreLabel:   i18n.T("skills.more"),
				LessLabel:   i18n.T("skills.less"),
				Expanded:    descExpanded,
				Editing:     editingDesc,
				EditDraft:   descDraft,
				OnSave: func(next string) {
					store.Go(func() {
						if err := <-store.Skills.SetCustomDescription(storage, next); err != nil {
							store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
						}
					})
				},
			})

			renderSkillTagRow(store, state, d, tagPopoverOpen)
		})
	})
}

func renderSkillTagRow(store *app.Store, state *pageState, d *app.SkillDetail, tagPopoverOpen *ui.Signal[bool]) {
	storage := d.Summary.Record.EffectiveStorageName()
	allTags := store.Skills.Tags.Peek()
	assigned := map[domain.TagID]bool{}
	for _, t := range d.Tags {
		assigned[t.ID] = true
	}

	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Wrap(true), s.Gap(6), s.Width(s.Fill)).Children(func() {
		for _, t := range d.Tags {
			tid := t.ID
			label := "#" + formatTagPath(t, allTags)
			chip := kit.TagChip(label)
			chip.OnClick(func() { store.Skills.ToggleFilterTag(tid) })
		}

		hasAssigned := len(d.Tags) > 0
		triggerLabel := i18n.T("skills.add_tag")
		var triggerIcon ds.IconName
		if hasAssigned {
			triggerLabel = i18n.T("skills.edit")
		} else {
			triggerIcon = ds.IconPlus
		}
		trigger := kit.CompactGhostButton(triggerLabel, triggerIcon, func() {
			tagPopoverOpen.Set(!tagPopoverOpen.Peek())
		})

		kit.MenuPopover(trigger, tagPopoverOpen, func() {
			ui.Column().Style(s.Width(224), s.Gap(2)).Children(func() {
				for _, t := range allTags {
					tid := t.ID
					kit.MenuItem("#"+formatTagPath(t, allTags), assigned[tid], func() {
						go func() {
							if err := <-store.Skills.ToggleTag(storage, tid); err != nil {
								store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
							}
						}()
					})
				}
				if len(allTags) > 0 {
					kit.MenuSeparator()
				}
				kit.MenuAction(i18n.T("organize.new_tag"), ds.IconPlus, false, func() {
					tagPopoverOpen.Set(false)
					state.tagsOpen.Set(true)
				})
			})
		}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 4})
	})
}

func renderSkillInstallsTab(store *app.Store, state *pageState) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Dynamic(func() {
			d := store.Skills.SelectedDetail.Get()
			if d == nil {
				return
			}
			storage := d.Summary.Record.EffectiveStorageName()
			if len(d.Installations) == 0 {
				ui.Column().Style(s.Width(s.Fill), s.Padding(32, 24)).Children(func() {
					kit.EmptyState(ds.IconPackage, "", i18n.T("skills.installation_empty"))
				})
				return
			}

			ui.Column().Style(s.Width(s.Fill), s.Padding(24)).Children(func() {
				kit.FlushCard(func() {
					for i, inst := range d.Installations {
						captured := inst
						title := filepath.Base(captured.Project)
						sub := abbreviateHome(captured.Project, store.HomeDir())
						icon := ds.IconFolder
						if captured.IsGlobal {
							title = i18n.T("common.global")
							sub = "~"
						}
						cluster := make([]kit.AgentClusterItem, 0, len(captured.AgentNames))
						for idx, an := range captured.AgentNames {
							var aic domain.AgentIcon
							if idx < len(captured.AgentIcons) {
								aic = captured.AgentIcons[idx]
							}
							cluster = append(cluster, kit.AgentClusterItem{Name: an, Icon: aic})
						}
						ui.Row().Style(
							s.Direction(s.Horizontal),
							s.Align(s.Center),
							s.Width(s.Fill),
							s.MinHeight(56),
							s.Padding(0, 16),
							s.Gap(12),
						).Children(func() {
							kit.IconToned(icon, kit.ToneNeutral, 16)
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Selectable().Children(func() {
								kit.MonoText(title).Style(s.SingleLine(true))
								kit.MonoMuted(sub).Style(s.SingleLine(true))
							})
							kit.AgentIconCluster(cluster, 5)
							kit.DangerIconButton(ds.IconTrash, i18n.T("common.remove"), func() {
								projDir := captured.Project
								if captured.IsGlobal {
									projDir = app.GlobalProjectPath
								}
								go func() {
									err := <-store.Skills.UninstallWithForce(storage, projDir, captured.Targets, false)
									store.Post(func() {
										if err == nil {
											return
										}
										if handleLocalModConflict(err, state, func() <-chan error {
											return store.Skills.UninstallWithForce(storage, projDir, captured.Targets, true)
										}) {
											return
										}
										kit.NotifyError(i18n.T("errors.generic"), err.Error())
									})
								}()
							})
						})
						if i < len(d.Installations)-1 {
							kit.Divider()
						}
					}
				})
			})
		})
	})
}

func skillSourceSubtitle(rec domain.SkillRecord) string {
	switch rec.Origin.Type {
	case domain.OriginBuiltin:
		return "Kitter"
	case domain.OriginNpx, domain.OriginGit:
		if rec.Origin.Repository != "" {
			return rec.Origin.Repository
		}
	case domain.OriginClaudeMarketplace:
		if rec.Origin.Plugin != "" {
			return rec.Origin.Plugin
		}
	case domain.OriginPlugin:
		if rec.Origin.Locator != "" {
			return rec.Origin.Locator
		}
		if rec.Origin.SourceID != "" {
			return rec.Origin.SourceID
		}
	case domain.OriginLocal:
		if rec.Origin.SourceRoot != "" {
			return filepath.Base(rec.Origin.SourceRoot)
		}
		if rec.Origin.Path != "" {
			return filepath.Base(rec.Origin.Path)
		}
	}
	return rec.EffectiveStorageName()
}

func originURL(o domain.SkillOrigin) string {
	if o.WebURL != "" {
		return o.WebURL
	}
	if (o.Type == domain.OriginNpx || o.Type == domain.OriginGit) && o.Repository != "" {
		if strings.HasPrefix(o.Repository, "http://") || strings.HasPrefix(o.Repository, "https://") {
			return o.Repository
		}
		return "https://github.com/" + o.Repository
	}
	return ""
}

func formatTagPath(t domain.Tag, all []domain.Tag) string {
	if t.Parent == nil {
		return t.Name
	}
	for _, p := range all {
		if p.ID == *t.Parent {
			return p.Name + "/" + t.Name
		}
	}
	return t.Name
}

func abbreviateHome(p, home string) string {
	p = filepath.Clean(p)
	if home != "" && strings.HasPrefix(p, home) {
		rest := strings.TrimPrefix(p, home)
		if rest == "" {
			return "~"
		}
		if strings.HasPrefix(rest, string(filepath.Separator)) {
			return "~" + rest
		}
	}
	return p
}
