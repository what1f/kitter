package skills

import (
	"path/filepath"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/ui/kit"
)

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
					kit.MonoText(fileContentSig).Style(s.LineHeight(1.6)).Selectable()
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
