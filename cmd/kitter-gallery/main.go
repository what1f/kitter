package main

import (
	"log"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

type sampleSkill struct {
	ID   string
	Name string
	Path string
	Tone kit.Tone
}

type sampleBrand struct {
	Name  string
	Asset string
}

var sampleBrands = []sampleBrand{
	{Name: "Claude", Asset: "provider-claude.svg"},
	{Name: "Codex", Asset: "provider-codex.svg"},
	{Name: "Cursor", Asset: "provider-cursor.svg"},
	{Name: "Gemini", Asset: "provider-gemini.svg"},
	{Name: "Copilot", Asset: "provider-copilot.svg"},
	{Name: "OpenCode", Asset: "provider-opencode.svg"},
	{Name: "Pi", Asset: "provider-pi.svg"},
	{Name: "Antigravity", Asset: "provider-antigravity.svg"},
}

var initialSkills = []sampleSkill{
	{ID: "s1", Name: "go-architecture", Path: "skills/go-architecture/SKILL.md", Tone: kit.ToneSuccess},
	{ID: "s2", Name: "ui-design-review", Path: "skills/ui-design-review/SKILL.md", Tone: kit.ToneAccent},
	{ID: "s3", Name: "release-checklist", Path: "skills/release-checklist/SKILL.md", Tone: kit.ToneWarning},
	{ID: "s4", Name: "legacy-importer", Path: "skills/legacy-importer/SKILL.md", Tone: kit.ToneDanger},
	{ID: "s5", Name: "prompt-catalog", Path: "skills/prompt-catalog/SKILL.md", Tone: kit.ToneNeutral},
}

func main() {
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "Kitter Kit Gallery",
			Width:     1180,
			Height:    820,
			MinWidth:  880,
			MinHeight: 620,
			Content:   ui.View(galleryView),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func galleryView() {
	themes := galleryThemes()
	styleIdx := ui.NewSignal(0) // 0=Standard, 1=Solid Glass, 2=Liquid Glass
	modeIdx := ui.NewSignal(0)  // 0=Light, 1=Dark
	skin := ui.NewSignal(ds.Compile(themes[0], false))

	ui.Watch(func() [2]int { return [2]int{styleIdx.Get(), modeIdx.Get()} }, func(cur, _ [2]int) {
		idx := cur[0]
		if idx < 0 || idx >= len(themes) {
			idx = 0
		}
		skin.Set(ds.Compile(themes[idx], cur[1] == 1))
	})

	nav := ui.NewSignal("all")
	tabIdx := ui.NewSignal(0)
	search := ui.NewSignal("")
	nameVal := ui.NewSignal("kitter-skill")
	notesVal := ui.NewSignal("Reusable native UI built with MyGO 1.0 Retained Signals.")
	scopeVal := ui.NewSignal("Repository")
	autoSync := ui.NewSignal(true)
	strictMode := ui.NewSignal(false)
	tags := ui.NewSignalFunc([]string{"native", "mygo", "themes"}, slices.Equal[[]string])
	selectedSkill := ui.NewSignal("s1")
	showDrop := ui.NewSignal(false)
	dirExpanded := ui.NewSignal(true)
	selectedFile := ui.NewSignal("SKILL.md")

	dialogOpen := ui.NewSignal(false)
	confirmOpen := ui.NewSignal(false)
	popoverOpen := ui.NewSignal(false)

	filteredSkills := ui.NewMemoFunc(func() []sampleSkill {
		q := strings.ToLower(strings.TrimSpace(search.Get()))
		if q == "" {
			return initialSkills
		}
		var out []sampleSkill
		for _, item := range initialSkills {
			if strings.Contains(strings.ToLower(item.Name), q) {
				out = append(out, item)
			}
		}
		return out
	}, slices.Equal[[]sampleSkill])

	nameError := ui.NewMemo(func() string {
		if strings.TrimSpace(nameVal.Get()) == "" {
			return "Name is required."
		}
		return ""
	})

	kit.ProvideSkin(skin, func() {
		kit.WindowShell(func() {
			kit.PaneHeader("Kitter Kit")
			kit.Sidebar(nav, func() {
				kit.SidebarItem("all", ds.IconLayers, "Overview")
				kit.SidebarItem("controls", ds.IconSparkle, "Controls")
				kit.SidebarItem("lists", ds.IconFolder, "Lists")
				kit.SidebarItem("overlays", ds.IconSettings, "Overlays")
			})
		}, func() {
			kit.PaneHeader("Component Gallery", func() {
				kit.Segmented(styleIdx, "Standard", "Solid Glass", "Liquid Glass")
				kit.Segmented(modeIdx, "Light", "Dark")
			})

			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(16), s.Gap(16)).Children(func() {
				// Row 1: Buttons, Segmented, Tabs + Inputs & Form
				ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Start)).Children(func() {
					kit.Card(func() {
						kit.SectionHeader("Buttons & Navigation")
						ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
							kit.PrimaryButton("Primary", func() { kit.Notify("Primary clicked") }, kit.WithIcon(ds.IconPlus))
							kit.Button("Secondary", func() { kit.Notify("Secondary clicked") })
							kit.GhostButton("Ghost", func() { kit.Notify("Ghost clicked") })
							kit.DangerButton("Danger", func() { confirmOpen.Set(true) }, kit.WithIcon(ds.IconTrash))
							kit.Button("Disabled", nil, kit.WithDisabled(true))
						})
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							kit.Button("Small", nil, kit.WithSize(kit.SizeSM))
							kit.Button("Medium", nil, kit.WithSize(kit.SizeMD))
							kit.Button("Large", nil, kit.WithSize(kit.SizeLG))
							kit.IconButton(ds.IconRotateCW, "Refresh", func() { kit.Notify("Refreshed") })
							kit.IconButton(ds.IconSettings, "Settings", func() { dialogOpen.Set(true) })
						})
						kit.Divider()
						kit.Tabs(tabIdx, "General", "Manifest", "Preview")
						kit.TabPanels(tabIdx,
							func() { kit.MutedText("General panel driven by declarative TabsBase.") },
							func() { kit.MonoText("name: kitter-skill\nversion: 2.0.0") },
							func() { kit.MutedText("Live themed preview surface.") },
						)
					}).Style(s.Grow(1), s.Basis(0))

					kit.Card(func() {
						kit.SectionHeader("Form & Inputs")
						kit.Form(func() {
							kit.Field("Identifier", func() {
								kit.TextInput(nameVal, kit.WithPlaceholder("skill-id"), kit.WithMono())
							}, kit.WithDescription("Lowercase slug used for links."), kit.WithFieldError(nameError.Get))
							kit.FieldError(nameError)
							kit.Field("Scope", func() {
								kit.Select(scopeVal, []string{"Repository", "User", "System"}, kit.WithSelectLabel("Scope"))
							})
							kit.Field("Notes", func() {
								kit.TextArea(notesVal, kit.WithLines(2, 4))
							})
							ui.Row().Style(s.Gap(16), s.Align(s.Center)).Children(func() {
								kit.Checkbox(autoSync, "Auto sync")
								kit.Switch(strictMode, "Strict validation")
							})
							kit.FormFooter(func() {
								kit.Button("Reset", func() { nameVal.Set("kitter-skill") })
								kit.PrimaryButton("Save", func() { kit.Notify("Saved changes") })
							})
						})
					}).Style(s.Grow(1), s.Basis(0))
				})

				// Row 2: Status, Chips, Brand Marks + Lists & File Tree
				ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Start)).Children(func() {
					kit.Card(func() {
						kit.SectionHeader("Status, Chips & Brand Marks")
						kit.CardRow(func() {
							kit.Subheading("Status Dots")
							kit.MutedText("Pure semantic color dots")
						}, func() {
							kit.StatusDot(kit.ToneSuccess)
							kit.StatusDot(kit.ToneWarning)
							kit.StatusDot(kit.ToneDanger)
							kit.StatusDot(kit.ToneAccent)
							kit.StatusDot(kit.ToneNeutral)
						})
						kit.Divider()
						ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
							kit.Chip("Filter", kit.WithChipIcon(ds.IconListFilter), kit.WithChipOnClick(func() { kit.Notify("Filter toggled") }))
							kit.Chip("Synced", kit.WithChipDot(kit.ToneSuccess))
							kit.Chip("Review", kit.WithChipDot(kit.ToneWarning), kit.WithChipTone(kit.ToneWarning))
							ui.For(tags, func(t string) string { return t }, func(t string) {
								tag := t
								kit.TagChip(tag, func() {
									tags.Update(func(cur []string) []string {
										return slices.DeleteFunc(slices.Clone(cur), func(v string) bool { return v == tag })
									})
								})
							})
						})
						kit.Divider()
						kit.Caption("Official Brand Marks (Optical Balanced)")
						ui.Row().Style(s.Gap(10), s.Wrap(true), s.Align(s.Center)).Children(func() {
							for _, b := range sampleBrands {
								brand := b
								mark := kit.AgentMark(domain.AgentIcon{BuiltinName: brand.Asset}, brand.Name, 20)
								kit.Tooltip(mark, brand.Name)
							}
							kit.AgentMark(domain.AgentIcon{}, "Custom", 20)
						})
						kit.DangerNote("Destructive Action", "Removing a managed link cannot be undone.", func() {
							kit.Button("Review", func() { confirmOpen.Set(true) }, kit.WithSize(kit.SizeSM))
						})
					}).Style(s.Grow(1), s.Basis(0))

					kit.Card(func() {
						kit.SectionHeader("Virtual List & File Tree", func() {
							kit.SearchField(search, kit.WithPlaceholder("Filter skills")).Style(s.Width(160))
							kit.IconButton(ds.IconLayers, "Toggle drop guide", func() { showDrop.Set(!showDrop.Peek()) })
						})
						kit.DropLine(showDrop)
						ui.Box().Style(s.Width(s.Fill), s.Height(168)).Children(func() {
							kit.VirtualList(filteredSkills, func(it sampleSkill) string { return it.ID }, func(it sampleSkill, _ ui.ListRow) {
								item := it
								kit.ListRow(kit.ListRowOptions{
									Selected: func() bool { return selectedSkill.Get() == item.ID },
									OnClick:  func() { selectedSkill.Set(item.ID) },
									Content: func() {
										kit.StatusDot(item.Tone, 7)
										ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
											kit.Text(item.Name).Style(s.SingleLine(true))
											kit.Caption(item.Path).Style(s.SingleLine(true))
										})
									},
									Actions: func() {
										kit.IconButton(ds.IconPencil, "Edit", func() { kit.Notify("Edit " + item.Name) })
										kit.IconButton(ds.IconTrash, "Delete", func() { confirmOpen.Set(true) })
									},
								})
							}).Label("Skills")
						})
						kit.Divider()
						kit.FileTreeRow(kit.FileTreeRowOptions{
							Name:     "go-architecture",
							Depth:    0,
							IsDir:    true,
							Expanded: dirExpanded.Get,
							Selected: func() bool { return selectedFile.Get() == "go-architecture" },
							OnClick: func() {
								dirExpanded.Set(!dirExpanded.Peek())
								selectedFile.Set("go-architecture")
							},
						})
						ui.Show(dirExpanded, func() {
							kit.FileTreeRow(kit.FileTreeRowOptions{
								Name:     "SKILL.md",
								Depth:    1,
								Selected: func() bool { return selectedFile.Get() == "SKILL.md" },
								OnClick:  func() { selectedFile.Set("SKILL.md") },
								Actions: func() {
									kit.IconButton(ds.IconPencil, "Open", func() { kit.Notify("Opened SKILL.md") })
								},
							})
							kit.FileTreeRow(kit.FileTreeRowOptions{
								Name:     "references.md",
								Depth:    1,
								Selected: func() bool { return selectedFile.Get() == "references.md" },
								OnClick:  func() { selectedFile.Set("references.md") },
							})
						})
					}).Style(s.Grow(1), s.Basis(0))
				})

				// Row 3: Overlays, EmptyState & Side-by-Side ThemedSkin Preview
				ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Align(s.Start)).Children(func() {
					overlayCard := kit.Card(func() {
						kit.SectionHeader("Overlays & Context Menu")
						kit.MutedText("Right-click this card to inspect ContextMenu.")
						ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
							kit.Button("Open Dialog", func() { dialogOpen.Set(true) })
							kit.Button("Confirm Dialog", func() { confirmOpen.Set(true) })
							popBtn := kit.Button("Popover", func() { popoverOpen.Set(!popoverOpen.Peek()) })
							kit.Popover(popBtn, popoverOpen, func() {
								kit.Subheading("Quick Options")
								kit.MutedText("Rendered with MaterialPopover.")
								kit.PrimaryButton("Apply", func() {
									popoverOpen.Set(false)
									kit.Notify("Applied")
								}, kit.WithSize(kit.SizeSM))
							})
							kit.Button("Toast Action", func() {
								kit.NotifyAction("Skill removed", "Undo", func() { kit.Notify("Restored") })
							})
							kit.Button("Error Toast", func() {
								kit.NotifyError("Sync failed", "Check repository permissions.")
							})
						})
						kit.EmptyState(ds.IconPackage, "No pending changes", "Workspace matches active preset.")
					}).Style(s.Grow(1), s.Basis(0))

					kit.ContextMenu(overlayCard, func() []kit.ContextMenuItem {
						return []kit.ContextMenuItem{
							{Label: "Edit Skill", Icon: ds.IconPencil, OnClick: func() { kit.Notify("Edit triggered") }},
							{Label: "Pin to Preset", Icon: ds.IconCrown, Checked: true, OnClick: func() { kit.Notify("Toggled pin") }},
							{Separator: true},
							{Label: "Delete", Icon: ds.IconTrash, Danger: true, OnClick: func() { confirmOpen.Set(true) }},
						}
					})

					kit.Card(func() {
						kit.SectionHeader("Localized ThemedSkin Preview")
						ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
							for _, dark := range []bool{false, true} {
								isDark := dark
								previewSig := ui.NewSignal(ds.Compile(themes[0], isDark))
								ui.Watch(styleIdx.Get, func(i, _ int) {
									if i >= 0 && i < len(themes) {
										previewSig.Set(ds.Compile(themes[i], isDark))
									}
								})
								label := "Light Preview"
								if isDark {
									label = "Dark Preview"
								}
								kit.ThemedSkinSignal(previewSig, func() {
									kit.Pane(func() {
										ui.Column().Style(s.Padding(12), s.Gap(8)).Children(func() {
											ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
												kit.StatusDot(kit.ToneSuccess, 7)
												kit.Subheading(label)
											})
											kit.MutedText("Independent subtree theme via ui.Themed.")
											ui.Row().Style(s.Gap(6)).Children(func() {
												kit.PrimaryButton("Action", nil, kit.WithSize(kit.SizeSM))
												kit.Button("Cancel", nil, kit.WithSize(kit.SizeSM))
											})
										})
									}).Style(s.Width(s.Fill))
								}).Style(s.Grow(1), s.Basis(0))
							}
						})
					}).Style(s.Grow(1), s.Basis(0))
				})
			})
		})

		kit.Dialog(dialogOpen, "Edit Theme Preferences", func() {
			kit.MutedText("Dialogs automatically inherit MaterialDialog surface, shadows, and Liquid Glass.")
			kit.TextInput(nameVal, kit.WithPlaceholder("Theme name"))
		}, func() {
			kit.Button("Cancel", func() { dialogOpen.Set(false) })
			kit.PrimaryButton("Done", func() {
				dialogOpen.Set(false)
				kit.Notify("Preferences saved")
			})
		})

		kit.ConfirmDialog(confirmOpen, kit.ConfirmDialogOptions{
			Title:        "Remove Skill",
			Message:      "This unlinks the skill from the current workspace.",
			ConfirmLabel: "Remove",
			Danger:       true,
			OnConfirm:    func() { kit.Notify("Skill removed") },
		})

		kit.ToastHost()
	})
}
