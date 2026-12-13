package skills

import (
	"path/filepath"
	"slices"
	"sort"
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
							state.addOpen.Set(true)
						}, kit.WithIcon(ds.IconPlus))
					},
				)
			},
		)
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
							go func() {
								if err := <-store.Skills.UpdateSkill(storage); err != nil {
									store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
								}
							}()
						}, kit.WithIcon(ds.IconRotateCW), kit.WithSize(kit.SizeSM))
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
					go func() {
						if err := <-store.Skills.SetCustomDescription(storage, next); err != nil {
							store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
						}
					}()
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

		triggerLabel := i18n.T("skills.add_tag")
		if len(d.Tags) > 0 {
			triggerLabel = i18n.T("skills.edit")
		}
		trigger := kit.GhostButton(triggerLabel, func() {
			tagPopoverOpen.Set(!tagPopoverOpen.Peek())
		}, kit.WithIcon(ds.IconPlus), kit.WithSize(kit.SizeSM))

		kit.Popover(trigger, tagPopoverOpen, func() {
			ui.Column().Style(s.Width(232), s.Gap(2)).Children(func() {
				for _, t := range allTags {
					tid := t.ID
					ic := ds.IconName("")
					if assigned[tid] {
						ic = ds.IconCheck
					}
					kit.MenuAction("#"+formatTagPath(t, allTags), ic, false, func() {
						go func() {
							if err := <-store.Skills.ToggleTag(storage, tid); err != nil {
								store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
							}
						}()
					})
				}
				if len(allTags) > 0 {
					kit.Divider()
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
							icon = ds.IconHouse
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
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
								kit.MonoLabel(title).Style(s.SingleLine(true))
								kit.MonoMuted(sub).Style(s.SingleLine(true))
							})
							kit.AgentIconCluster(cluster, 5)
							kit.DangerIconButton(ds.IconTrash, i18n.T("common.remove"), func() {
								go func() {
									if err := <-store.Skills.UninstallFromProject(storage, captured.Project, captured.IsGlobal, captured.Targets); err != nil {
										store.Post(func() { kit.NotifyError(i18n.T("errors.generic"), err.Error()) })
									}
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

func renderSkillContentTab(
	store *app.Store,
	selectedFile *ui.Signal[string],
	fileContentSig *ui.Signal[string],
	collapsedDirs *ui.Signal[map[string]bool],
) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
		// Left 220px file tree pane matching skills_page.rs.
		ui.Column().Style(s.Width(220), s.Height(s.Fill), s.NoShrink(true)).Children(func() {
			kit.ColumnPane(func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					ui.Dynamic(func() {
						d := store.Skills.SelectedDetail.Get()
						if d == nil {
							return
						}
						files := append([]string(nil), d.Files...)
						if len(files) == 0 {
							files = []string{"SKILL.md"}
						}
						nodes := buildContentTreeNodes(files, collapsedDirs.Get())
						ui.Column().Style(s.Width(s.Fill), s.Padding(8)).Children(func() {
							for _, n := range nodes {
								node := n
								if node.isDir {
									kit.FileTreeRow(kit.FileTreeRowOptions{
										Name:     node.name,
										Depth:    node.depth,
										IsDir:    true,
										Expanded: func() bool { return !collapsedDirs.Get()[node.path] },
										OnClick: func() {
											cur := make(map[string]bool, len(collapsedDirs.Peek())+1)
											for k, v := range collapsedDirs.Peek() {
												cur[k] = v
											}
											cur[node.path] = !cur[node.path]
											collapsedDirs.Set(cur)
										},
									})
								} else {
									kit.FileTreeRow(kit.FileTreeRowOptions{
										Name:     node.name,
										Depth:    node.depth,
										Selected: func() bool { return selectedFile.Get() == node.path },
										OnClick:  func() { selectedFile.Set(node.path) },
									})
								}
							}
						})
					})
				})
			})
		})
		kit.VerticalDivider()
		// Right file_bar (40px) + mono 13px code preview.
		ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
			kit.FileBar(selectedFile)
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(24)).Children(func() {
					kit.MonoText(fileContentSig).Style(s.LineHeight(1.6))
				})
			})
		})
	})
}

type contentTreeNode struct {
	name  string
	path  string
	depth int
	isDir bool
}

func buildContentTreeNodes(files []string, collapsed map[string]bool) []contentTreeNode {
	type dirBucket struct {
		dirs  map[string]*dirBucket
		files []string
	}
	root := &dirBucket{dirs: map[string]*dirBucket{}}
	for _, f := range files {
		parts := strings.Split(filepath.ToSlash(f), "/")
		cur := root
		for i := 0; i < len(parts)-1; i++ {
			if cur.dirs[parts[i]] == nil {
				cur.dirs[parts[i]] = &dirBucket{dirs: map[string]*dirBucket{}}
			}
			cur = cur.dirs[parts[i]]
		}
		cur.files = append(cur.files, parts[len(parts)-1])
	}
	var out []contentTreeNode
	var walk func(b *dirBucket, prefix string, depth int)
	walk = func(b *dirBucket, prefix string, depth int) {
		dirNames := make([]string, 0, len(b.dirs))
		for k := range b.dirs {
			dirNames = append(dirNames, k)
		}
		sort.Strings(dirNames)
		for _, dn := range dirNames {
			p := dn
			if prefix != "" {
				p = prefix + "/" + dn
			}
			out = append(out, contentTreeNode{name: dn, path: p, depth: depth, isDir: true})
			if !collapsed[p] {
				walk(b.dirs[dn], p, depth+1)
			}
		}
		sort.Strings(b.files)
		for _, fn := range b.files {
			p := fn
			if prefix != "" {
				p = prefix + "/" + fn
			}
			out = append(out, contentTreeNode{name: fn, path: p, depth: depth})
		}
	}
	walk(root, "", 0)
	return out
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
