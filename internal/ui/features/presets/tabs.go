package presets

import (
	"path/filepath"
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

func renderPresetSkillsTab(store *app.Store, st *presetsState, presetID string) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Dynamic(func() {
			skills := store.Presets.Skills.Get()
			if len(skills) == 0 {
				ui.Column().Style(s.Width(s.Fill), s.Padding(48, 24)).Children(func() {
					kit.EmptyState(ds.IconPackage, "", i18n.T("presets.skills_empty"), func() {
						kit.Button(i18n.T("common.add_skill"), func() {
							st.addSkillsOpen.Set(true)
						}, kit.WithIcon(ds.IconPlus))
					})
				})
				return
			}

			byStorage := map[string]domain.SkillSummary{}
			for _, it := range store.Skills.Items.Get() {
				byStorage[it.Record.EffectiveStorageName()] = it
			}

			ui.Column().Style(s.Width(s.Fill), s.Padding(16, 24, 24, 24)).Children(func() {
				kit.FlushCard(func() {
					for _, storage := range skills {
						sn := storage
						sum, ok := byStorage[sn]
						name := sn
						src := ""
						ic := ds.IconPackage
						if ok {
							name = sum.Record.Name
							src = presetSkillSource(sum.Record)
							if sum.Record.Origin.IsBuiltin() {
								ic = ds.IconCrown
							}
						}
						ui.Row().Style(
							s.Direction(s.Horizontal),
							s.Align(s.Center),
							s.Width(s.Fill),
							s.MinHeight(56),
							s.Padding(0, 16),
							s.Gap(12),
						).Children(func() {
							kit.IconToned(ic, kit.ToneNeutral, 16)
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
								kit.MonoLabel(name).Style(s.SingleLine(true))
								if src != "" {
									kit.MonoMuted(src).Style(s.SingleLine(true))
								}
							})
							kit.IconButton(ds.IconX, i18n.T("common.remove"), func() {
								go func() { _ = <-store.Presets.RemoveSkill(presetID, sn) }()
							}, kit.WithSize(kit.SizeSM))
						})
						kit.Divider()
					}
					kit.CardAddRow(i18n.T("common.add_skill"), func() {
						st.addSkillsOpen.Set(true)
					})
				})
			})
		})
	})
}

func renderPresetInstructionsTab(store *app.Store, st *presetsState, presetID string) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
		// Left 220px file tree pane matching 25_presets_instructions_tab.png.
		ui.Column().Style(s.Width(220), s.Height(s.Fill), s.NoShrink(true)).OnFileDrop(func(files []string) {
			if len(files) == 0 {
				return
			}
			go func() {
				if err := <-store.Presets.ImportPaths(presetID, "", files); err == nil {
					store.Post(func() {
						sel := store.Presets.SelectedFile.Peek()
						if sel == "" {
							st.selectedDoc.Set("AGENTS.md")
							st.editorText.Set(store.Presets.AgentsMD.Peek())
						} else {
							st.selectedDoc.Set(sel)
							st.editorText.Set(store.Presets.SelectedFileContent.Peek())
						}
					})
				}
			}()
		}).Children(func() {
			kit.ColumnPane(func() {
				ui.Row().Style(
					s.Direction(s.Horizontal),
					s.Align(s.Center),
					s.Justify(s.End),
					s.Width(s.Fill),
					s.Height(40),
					s.Padding(0, 8),
					s.NoShrink(true),
				).Children(func() {
					kit.IconButton(ds.IconPlus, i18n.T("presets.new_file"), func() {
						st.nameDialogMode.Set("new_file")
						st.nameDialogTarget.Set("")
						st.nameDialogInput.Set("")
						st.nameDialogErr.Set("")
						st.nameDialogOpen.Set(true)
					}, kit.WithSize(kit.SizeSM))
				})

				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
					ui.Dynamic(func() {
						files := store.Presets.Files.Get()
						nodes := buildPresetTreeNodes(files, st.collapsed.Get())
						ui.Column().Style(s.Width(s.Fill), s.Padding(0, 8, 8, 8)).Children(func() {
							// AGENTS.md always pinned on top.
							kit.FileTreeRow(kit.FileTreeRowOptions{
								Name:     "AGENTS.md",
								Depth:    0,
								Selected: func() bool { return st.selectedDoc.Get() == "AGENTS.md" },
								OnClick:  func() { st.selectedDoc.Set("AGENTS.md") },
							})

							for _, n := range nodes {
								node := n
								if node.isDir {
									dropOver := ui.NewSignal(false)
									row := kit.FileTreeRow(kit.FileTreeRowOptions{
										Name:     node.name,
										Depth:    node.depth,
										IsDir:    true,
										Expanded: func() bool { return !st.collapsed.Get()[node.path] },
										OnClick: func() {
											m := make(map[string]bool, len(st.collapsed.Peek())+1)
											for k, v := range st.collapsed.Peek() {
												m[k] = v
											}
											m[node.path] = !m[node.path]
											st.collapsed.Set(m)
										},
									})
									row.OnDragOver(func(v presetFileDrag, over bool) {
										if v.RelPath != "" {
											dropOver.Set(over)
										}
									}).OnDrop(func(v presetFileDrag, _ ui.Point) {
										dropOver.Set(false)
										if v.RelPath == "" {
											return
										}
										dest := node.path + "/" + filepath.Base(v.RelPath)
										if dest != v.RelPath {
											go func() { _ = <-store.Presets.MoveFile(presetID, v.RelPath, dest) }()
										}
									}).OnFileDrop(func(files []string) {
										if len(files) == 0 {
											return
										}
										targetDir := node.path
										go func() {
											if err := <-store.Presets.ImportPaths(presetID, targetDir, files); err == nil {
												store.Post(func() {
													if sel := store.Presets.SelectedFile.Peek(); sel != "" {
														st.selectedDoc.Set(sel)
														st.editorText.Set(store.Presets.SelectedFileContent.Peek())
													}
												})
											}
										}()
									})
									ui.Show(dropOver.Get, func() { kit.DropLine(true) })
								} else {
									row := kit.FileTreeRow(kit.FileTreeRowOptions{
										Name:     node.name,
										Depth:    node.depth,
										Selected: func() bool { return st.selectedDoc.Get() == node.path },
										OnClick:  func() { st.selectedDoc.Set(node.path) },
									})
									row.Drag(presetFileDrag{RelPath: node.path})
									kit.ContextMenu(row, func() []kit.ContextMenuItem {
										return []kit.ContextMenuItem{
											{
												Label: i18n.T("common.rename"),
												Icon:  ds.IconPencil,
												OnClick: func() {
													st.nameDialogMode.Set("rename_file")
													st.nameDialogTarget.Set(node.path)
													st.nameDialogInput.Set(node.path)
													st.nameDialogErr.Set("")
													st.nameDialogOpen.Set(true)
												},
											},
											{Separator: true},
											{
												Label:  i18n.T("common.delete"),
												Icon:   ds.IconTrash,
												Danger: true,
												OnClick: func() {
													st.deleteKind.Set("file")
													st.deleteID.Set(node.path)
													st.deleteLabel.Set(node.path)
													st.deleteOpen.Set(true)
												},
											},
										}
									})
								}
							}
						})
					})
				})
			})
		})
		kit.VerticalDivider()
		// Right 40px FileBar + monospace editor.
		ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
			kit.FileBar(st.selectedDoc)
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Padding(12, 16)).Children(func() {
				kit.TextArea(st.editorText, kit.WithMono(), kit.WithLines(16, 40)).Style(s.Width(s.Fill), s.Grow(1))
			})
		})
	})
}

func renderPresetProjectsTab(store *app.Store, presetID string) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Dynamic(func() {
			rows := store.Presets.Installations.Get()
			if len(rows) == 0 {
				ui.Column().Style(s.Width(s.Fill), s.Padding(48, 24)).Children(func() {
					kit.EmptyState(ds.IconFolder, "", i18n.T("projects.empty_title"))
				})
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Padding(16, 24, 24, 24), s.Gap(12)).Children(func() {
				kit.FlushCard(func() {
					for i, row := range rows {
						r := row
						title := filepath.Base(r.Installation.Project)
						sub := abbreviateHome(r.Installation.Project, store.HomeDir())
						icon := ds.IconFolder
						if r.Installation.Project == "" {
							title = i18n.T("common.global")
							sub = "~"
							icon = ds.IconHouse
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
								kit.MonoLabel(title).Style(s.SingleLine(true))
								kit.MonoMuted(sub).Style(s.SingleLine(true))
							})
							kit.IconButton(ds.IconRotateCW, i18n.T("presets.sync"), func() {
								go func() { _ = <-store.Presets.Sync(presetID, r.Installation.Project) }()
							}, kit.WithSize(kit.SizeSM))
							kit.DangerIconButton(ds.IconTrash, i18n.T("common.remove"), func() {
								go func() { _ = <-store.Presets.Uninstall(presetID, r.Installation.Project) }()
							})
						})
						if i < len(rows)-1 {
							kit.Divider()
						}
					}
				})
			})
		})
	})
}

type presetTreeNode struct {
	name  string
	path  string
	depth int
	isDir bool
}

func buildPresetTreeNodes(files []string, collapsed map[string]bool) []presetTreeNode {
	type bucket struct {
		dirs  map[string]*bucket
		files []string
	}
	root := &bucket{dirs: map[string]*bucket{}}
	for _, f := range files {
		if f == "" || f == "AGENTS.md" {
			continue
		}
		parts := strings.Split(filepath.ToSlash(f), "/")
		cur := root
		for i := 0; i < len(parts)-1; i++ {
			if cur.dirs[parts[i]] == nil {
				cur.dirs[parts[i]] = &bucket{dirs: map[string]*bucket{}}
			}
			cur = cur.dirs[parts[i]]
		}
		cur.files = append(cur.files, parts[len(parts)-1])
	}
	var out []presetTreeNode
	var walk func(b *bucket, prefix string, depth int)
	walk = func(b *bucket, prefix string, depth int) {
		dirs := make([]string, 0, len(b.dirs))
		for k := range b.dirs {
			dirs = append(dirs, k)
		}
		sort.Strings(dirs)
		for _, dn := range dirs {
			p := dn
			if prefix != "" {
				p = prefix + "/" + dn
			}
			out = append(out, presetTreeNode{name: dn, path: p, depth: depth, isDir: true})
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
			out = append(out, presetTreeNode{name: fn, path: p, depth: depth})
		}
	}
	walk(root, "", 0)
	return out
}

func presetSkillSource(rec domain.SkillRecord) string {
	switch rec.Origin.Type {
	case domain.OriginBuiltin:
		return "Kitter"
	case domain.OriginNpx, domain.OriginGit:
		return rec.Origin.Repository
	case domain.OriginClaudeMarketplace:
		return rec.Origin.Plugin
	case domain.OriginLocal:
		if rec.Origin.SourceRoot != "" {
			return filepath.Base(rec.Origin.SourceRoot)
		}
		return filepath.Base(rec.Origin.Path)
	}
	return ""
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
