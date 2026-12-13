package presets

import (
	"maps"
	"path"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type fileTreeNode struct {
	Path  string
	Name  string
	Depth int
	IsDir bool
}

func (n fileTreeNode) key() string {
	if n.IsDir {
		return "d:" + n.Path
	}
	return "f:" + n.Path
}

type dirTreeBucket struct {
	name     string
	fullPath string
	dirs     map[string]*dirTreeBucket
	files    []string
}

func buildVisibleFileTree(paths []string, collapsed map[string]bool) []fileTreeNode {
	if len(paths) == 0 {
		return nil
	}
	root := &dirTreeBucket{dirs: map[string]*dirTreeBucket{}}
	for _, raw := range paths {
		clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(raw, "\\", "/")), "/")
		if clean == "" || clean == "." {
			continue
		}
		parts := strings.Split(clean, "/")
		cur := root
		prefix := ""
		for i := 0; i < len(parts)-1; i++ {
			seg := parts[i]
			if prefix == "" {
				prefix = seg
			} else {
				prefix = prefix + "/" + seg
			}
			child, ok := cur.dirs[seg]
			if !ok {
				child = &dirTreeBucket{
					name:     seg,
					fullPath: prefix,
					dirs:     map[string]*dirTreeBucket{},
				}
				cur.dirs[seg] = child
			}
			cur = child
		}
		cur.files = append(cur.files, clean)
	}

	var out []fileTreeNode
	var walk func(b *dirTreeBucket, depth int)
	walk = func(b *dirTreeBucket, depth int) {
		dirNames := make([]string, 0, len(b.dirs))
		for name := range b.dirs {
			dirNames = append(dirNames, name)
		}
		sort.Strings(dirNames)
		for _, name := range dirNames {
			sub := b.dirs[name]
			out = append(out, fileTreeNode{
				Path:  sub.fullPath,
				Name:  sub.name,
				Depth: depth,
				IsDir: true,
			})
			if !collapsed[sub.fullPath] {
				walk(sub, depth+1)
			}
		}

		files := append([]string(nil), b.files...)
		sort.Strings(files)
		for _, full := range files {
			out = append(out, fileTreeNode{
				Path:  full,
				Name:  path.Base(full),
				Depth: depth,
				IsDir: false,
			})
		}
	}
	walk(root, 0)
	return out
}

func renderAgentsMDTab(st *presetsState) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Padding(12, 24),
			s.Align(s.Center),
			s.Gap(8),
			s.NoShrink(true),
		).Children(func() {
			kit.IconToned(ds.IconFile, kit.ToneNeutral, 14)
			kit.MonoText("AGENTS.md").Style(s.SingleLine(true), s.FontWeight(s.Semibold))
			ui.Show(st.agentsDirty, func() {
				kit.StatusDot(kit.ToneAccent, 6)
			})
			ui.Box().Style(s.Grow(1))
			kit.PrimaryButton(
				i18n.T("presets.save"),
				st.saveAgentsMD,
				kit.WithIcon(ds.IconCheck),
				kit.WithSize(kit.SizeSM),
				kit.WithDisabledFunc(func() bool { return !st.agentsDirty.Get() }),
			)
		})
		kit.Divider()

		ui.Box().Style(
			s.Width(s.Fill),
			s.Grow(1),
			s.Padding(16, 24, 24, 24),
			s.Overflow(s.Clip),
		).Children(func() {
			kit.TextArea(
				st.agentsDraft,
				kit.WithMono(),
				kit.WithInputLabel("AGENTS.md"),
				kit.WithOnChange(func() {
					st.agentsDirty.Set(st.agentsDraft.Peek() != st.store.Presets.AgentsMD.Peek())
				}),
				kit.WithOnSubmit(st.saveAgentsMD),
			).Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	})
}

func renderFilesTab(st *presetsState) {
	kit.SplitPane(st.filesSplitWidth, func() {
		renderFileTreePane(st)
	}, func() {
		renderFileEditorPane(st)
	}).Limits(ui.SplitLimits{
		FirstMin:  180,
		FirstMax:  360,
		SecondMin: 260,
	})
}

func renderFileTreePane(st *presetsState) {
	kit.ColumnPane(func() {
		ui.Box().Style(s.Width(s.Fill), s.Padding(8, 12), s.NoShrink(true)).Children(func() {
			kit.SectionHeader(i18n.T("presets.instructions"), func() {
				kit.IconButton(ds.IconPlus, i18n.T("presets.new_file"), st.openNewFileDialog)
			})
		})
		kit.Divider()

		ui.Show(func() bool { return len(st.store.Presets.Files.Get()) > 0 }, func() {
			ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Padding(8), s.Overflow(s.Clip)).Children(func() {
				kit.VirtualList(st.fileTreeNodes, func(n fileTreeNode) string {
					return n.key()
				}, func(n fileTreeNode, _ ui.ListRow) {
					node := n
					if node.IsDir {
						kit.FileTreeRow(kit.FileTreeRowOptions{
							Name:     node.Name,
							Depth:    node.Depth,
							IsDir:    true,
							Expanded: func() bool { return !st.isDirCollapsed(node.Path) },
							OnClick:  func() { st.toggleDir(node.Path) },
						})
						return
					}
					row := kit.FileTreeRow(kit.FileTreeRowOptions{
						Name:     node.Name,
						Depth:    node.Depth,
						IsDir:    false,
						Selected: func() bool { return st.store.Presets.SelectedFile.Get() == node.Path },
						OnClick:  func() { st.selectFile(node.Path) },
						Actions: func() {
							kit.IconButton(ds.IconPencil, i18n.T("common.rename"), func() {
								st.openMoveFileDialog(node.Path)
							})
							kit.DangerIconButton(ds.IconTrash, i18n.T("common.delete"), func() {
								st.openDeleteFileDialog(node.Path)
							})
						},
					})
					kit.ContextMenu(row, func() []kit.ContextMenuItem {
						return []kit.ContextMenuItem{
							{
								Label:   i18n.T("common.rename"),
								Icon:    ds.IconPencil,
								OnClick: func() { st.openMoveFileDialog(node.Path) },
							},
							{Separator: true},
							{
								Label:   i18n.T("common.delete"),
								Icon:    ds.IconTrash,
								Danger:  true,
								OnClick: func() { st.openDeleteFileDialog(node.Path) },
							},
						}
					})
				}).Label(i18n.T("presets.instructions"))
			})
		}, func() {
			kit.EmptyState(ds.IconFolder, i18n.T("presets.instructions"), "", func() {
				kit.Button(i18n.T("presets.new_file"), st.openNewFileDialog, kit.WithIcon(ds.IconPlus), kit.WithSize(kit.SizeSM))
			})
		})
	}).Style(s.Width(s.Fill), s.Height(s.Fill))
}

func renderFileEditorPane(st *presetsState) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.Show(func() bool { return st.store.Presets.SelectedFile.Get() != "" }, func() {
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Width(s.Fill),
				s.Padding(10, 20),
				s.Align(s.Center),
				s.Gap(8),
				s.NoShrink(true),
			).Children(func() {
				kit.IconToned(ds.IconFile, kit.ToneNeutral, 14)
				kit.MonoText(st.store.Presets.SelectedFile).Style(s.Grow(1), s.SingleLine(true), s.FontWeight(s.Medium))
				ui.Show(st.fileDirty, func() {
					kit.StatusDot(kit.ToneAccent, 6)
				})
				kit.IconButton(ds.IconPencil, i18n.T("common.rename"), func() {
					if rel := st.store.Presets.SelectedFile.Peek(); rel != "" {
						st.openMoveFileDialog(rel)
					}
				})
				kit.DangerIconButton(ds.IconTrash, i18n.T("common.delete"), func() {
					if rel := st.store.Presets.SelectedFile.Peek(); rel != "" {
						st.openDeleteFileDialog(rel)
					}
				})
				kit.PrimaryButton(
					i18n.T("presets.save"),
					st.saveSelectedFile,
					kit.WithIcon(ds.IconCheck),
					kit.WithSize(kit.SizeSM),
					kit.WithDisabledFunc(func() bool { return !st.fileDirty.Get() }),
				)
			})
			kit.Divider()

			ui.Box().Style(
				s.Width(s.Fill),
				s.Grow(1),
				s.Padding(16, 20, 20, 20),
				s.Overflow(s.Clip),
			).Children(func() {
				kit.TextArea(
					st.fileDraft,
					kit.WithMono(),
					kit.WithInputLabel(i18n.T("skills.content")),
					kit.WithOnChange(func() {
						st.fileDirty.Set(st.fileDraft.Peek() != st.store.Presets.SelectedFileContent.Peek())
					}),
					kit.WithOnSubmit(st.saveSelectedFile),
				).Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		}, func() {
			kit.EmptyState(ds.IconFile, i18n.T("presets.instructions"), "", func() {
				kit.Button(i18n.T("presets.new_file"), st.openNewFileDialog, kit.WithIcon(ds.IconPlus))
			})
		})
	})
}

func (st *presetsState) isDirCollapsed(dirPath string) bool {
	return st.collapsedDirs.Get()[dirPath]
}

func (st *presetsState) toggleDir(dirPath string) {
	next := maps.Clone(st.collapsedDirs.Peek())
	if next == nil {
		next = map[string]bool{}
	}
	if next[dirPath] {
		delete(next, dirPath)
	} else {
		next[dirPath] = true
	}
	st.collapsedDirs.Set(next)
}

func (st *presetsState) saveAgentsMD() {
	presetID := st.store.Presets.SelectedID.Peek()
	if presetID == "" {
		return
	}
	content := st.agentsDraft.Peek()
	ch := st.store.Presets.SetAgentsMD(presetID, content)
	go func() {
		if err := <-ch; err == nil {
			st.store.Post(func() {
				st.agentsDirty.Set(false)
			})
		}
	}()
}

func (st *presetsState) saveSelectedFile() {
	presetID := st.store.Presets.SelectedID.Peek()
	relPath := st.store.Presets.SelectedFile.Peek()
	if presetID == "" || relPath == "" {
		return
	}
	content := st.fileDraft.Peek()
	ch := st.store.Presets.SetFile(presetID, relPath, content)
	go func() {
		if err := <-ch; err == nil {
			st.store.Post(func() {
				st.fileDirty.Set(false)
			})
		}
	}()
}
