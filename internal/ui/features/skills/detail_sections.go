package skills

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func detailTagPopover(
	store *app.Store,
	state *pageState,
	anchor ui.Element,
	popoverOpen *ui.Signal[bool],
) {
	kit.Popover(anchor, popoverOpen, func() {
		ui.Column().Style(s.Width(220), s.Gap(8)).Children(func() {
			kit.SectionHeader(i18n.T("organize.skill_tags"), func() {
				kit.GhostButton(i18n.T("common.manage_tags"), func() {
					popoverOpen.Set(false)
					state.tagsOpen.Set(true)
				}, kit.WithSize(kit.SizeSM))
			})
			ui.Show(
				func() bool { return len(store.Skills.Tags.Get()) > 0 },
				func() {
					ui.Row().Style(
						s.Direction(s.Horizontal),
						s.Width(s.Fill),
						s.Wrap(true),
						s.Gap(6),
					).Children(func() {
						ui.For(
							store.Skills.Tags,
							func(t domain.Tag) domain.TagID { return t.ID },
							func(t domain.Tag) {
								tag := t
								ui.Dynamic(func() {
									d := store.Skills.SelectedDetail.Get()
									assigned := false
									if d != nil {
										for _, at := range d.Tags {
											if at.ID == tag.ID {
												assigned = true
												break
											}
										}
									}
									tone := kit.ToneNeutral
									if assigned {
										tone = kit.ToneAccent
									}
									kit.Chip(
										tag.Name,
										kit.WithChipIcon(ds.IconHash),
										kit.WithChipTone(tone),
										kit.WithChipOnClick(func() {
											if cur := store.Skills.SelectedDetail.Peek(); cur != nil {
												store.Skills.ToggleTag(cur.Summary.Record.EffectiveStorageName(), tag.ID)
											}
										}),
									)
								})
							},
						)
					})
				},
				func() {
					kit.MutedText(i18n.T("common.no_tags_yet"))
				},
			)
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 6})
}

func detailInstallsTab(store *app.Store, state *pageState) {
	homeDir := store.HomeDir()
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(18, 24, 24, 24),
			s.Gap(12),
		).Children(func() {
			ui.Dynamic(func() {
				d := store.Skills.SelectedDetail.Get()
				if d == nil || len(d.Installations) == 0 {
					kit.EmptyState(
						ds.IconDownload,
						i18n.T("skills.installation_empty"),
						"",
						func() {
							kit.Button(
								i18n.T("common.install"),
								func() {
									if cur := store.Skills.SelectedDetail.Peek(); cur != nil {
										state.openInstall(cur.Summary.Record.EffectiveStorageName(), cur.Summary.Record.Name)
									}
								},
								kit.WithIcon(ds.IconDownload),
								kit.WithSize(kit.SizeSM),
							)
						},
					)
					return
				}

				storage := d.Summary.Record.EffectiveStorageName()
				projects := store.Projects.Projects.Get()

				kit.FlushCard(func() {
					for i, item := range d.Installations {
						inst := item
						if i > 0 {
							kit.Divider()
						}
						title := projectDisplayName(projects, inst.Project)
						pathLabel := shortenHomePath(inst.Project, homeDir)
						if inst.IsGlobal {
							title = i18n.T("common.global")
							pathLabel = "~"
						}
						cluster := buildAgentCluster(inst.AgentNames, inst.AgentIcons)

						kit.FlushCardRow(
							func() {
								kit.IconToned(ds.IconFolder, kit.ToneNeutral, 15)
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Overflow(s.Clip)).Children(func() {
									kit.MonoText(title).Style(s.FontWeight(s.Semibold), s.SingleLine(true))
									kit.MonoText(pathLabel).Style(s.SingleLine(true), s.Opacity(0.55))
								})
							},
							func() {
								if len(cluster) > 0 {
									kit.AgentIconCluster(cluster, 5)
								}
								kit.DangerIconButton(
									ds.IconTrash,
									i18n.T("common.remove"),
									func() {
										ch := store.Skills.UninstallFromProject(storage, inst.Project, inst.IsGlobal, nil)
										go func() {
											if err := <-ch; err == nil {
												msgKey := "install.project_removed"
												if inst.IsGlobal {
													msgKey = "install.global_removed"
												}
												store.Notify(app.ToastSuccess, i18n.T(msgKey), "")
											}
										}()
									},
								)
							},
						)
					}
				})
			})
		})
	})
}

func detailContentTab(
	store *app.Store,
	state *pageState,
	selectedFile *ui.Signal[string],
	fileContentSig *ui.Signal[string],
	triggerIdx *ui.Signal[int],
	groupSel *ui.Signal[string],
	editingDesc *ui.Signal[bool],
	descDraft *ui.Signal[string],
) {
	saveDesc := func(val string) {
		d := store.Skills.SelectedDetail.Peek()
		if d == nil {
			return
		}
		storage := d.Summary.Record.EffectiveStorageName()
		ch := store.Skills.SetCustomDescription(storage, val)
		go func() {
			if err := <-ch; err == nil {
				store.Post(func() { editingDesc.Set(false) })
				store.Notify(app.ToastSuccess, i18n.T("cli.description_saved"), "")
			}
		}()
	}

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(18, 24, 24, 24),
			s.Gap(16),
		).Children(func() {
			// File switcher when skill contains multiple files.
			ui.Dynamic(func() {
				d := store.Skills.SelectedDetail.Get()
				if d == nil || len(d.Files) <= 1 {
					return
				}
				cur := selectedFile.Get()
				ui.Row().Style(
					s.Direction(s.Horizontal),
					s.Width(s.Fill),
					s.Wrap(true),
					s.Gap(6),
				).Children(func() {
					for _, f := range d.Files {
						rel := f
						tone := kit.ToneNeutral
						if rel == cur {
							tone = kit.ToneAccent
						}
						kit.Chip(
							rel,
							kit.WithChipIcon(ds.IconFile),
							kit.WithChipTone(tone),
							kit.WithChipOnClick(func() { selectedFile.Set(rel) }),
						)
					}
				})
			})

			kit.TextArea(
				fileContentSig,
				kit.WithReadOnly(true),
				kit.WithMono(),
				kit.WithLines(12, 26),
			).Style(s.Width(s.Fill))

			// Compact metadata & editing controls tucked cleanly under Content.
			kit.FlushCard(func() {
				kit.FlushCardRow(
					func() { kit.SecondaryText(i18n.T("skills.trigger_timing")) },
					func() {
						kit.Segmented(
							triggerIdx,
							i18n.T("skills.follow_skill"),
							i18n.T("skills.manual_trigger"),
							i18n.T("skills.automatic_trigger"),
						)
					},
				)
				kit.Divider()
				kit.FlushCardRow(
					func() { kit.SecondaryText(i18n.T("common.group")) },
					func() {
						kit.SelectNamed(
							groupSel,
							func() []string { return groupOptionIDs(store.Skills.Groups.Peek()) },
							func(id string) string { return groupOptionLabel(store.Skills.Groups.Get(), id) },
							kit.WithSelectPlaceholder(i18n.T("organize.no_group")),
							kit.WithSelectLabel(i18n.T("common.group")),
						)
					},
				)
				kit.Divider()
				kit.FlushCardRow(
					func() { kit.SecondaryText(tr("skills.custom_description", "Description", "描述")) },
					func() {
						ui.Show(func() bool {
							d := store.Skills.SelectedDetail.Get()
							return !editingDesc.Get() && d != nil && d.Summary.Record.CustomDescription != nil &&
								strings.TrimSpace(*d.Summary.Record.CustomDescription) != ""
						}, func() {
							kit.GhostButton(i18n.T("skills.clear"), func() { saveDesc("") }, kit.WithSize(kit.SizeSM))
						})
						ui.Show(func() bool { return !editingDesc.Get() }, func() {
							kit.GhostButton(i18n.T("skills.edit"), func() {
								if d := store.Skills.SelectedDetail.Peek(); d != nil {
									descDraft.Set(d.Summary.DisplayDescription())
								}
								editingDesc.Set(true)
							}, kit.WithIcon(ds.IconPencil), kit.WithSize(kit.SizeSM))
						})
					},
				)
				ui.Show(editingDesc, func() {
					ui.Column().Style(
						s.Width(s.Fill),
						s.Padding(0, 14, 12, 14),
						s.Gap(8),
					).Children(func() {
						kit.TextArea(
							descDraft,
							kit.WithPlaceholder(i18n.T("skills.description_empty")),
							kit.WithLines(2, 5),
						).Style(s.Width(s.Fill))
						ui.Row().Style(
							s.Direction(s.Horizontal),
							s.Width(s.Fill),
							s.Justify(s.End),
							s.Gap(6),
						).Children(func() {
							kit.Button(i18n.T("common.cancel"), func() {
								editingDesc.Set(false)
							}, kit.WithSize(kit.SizeSM))
							kit.PrimaryButton(i18n.T("presets.save"), func() {
								saveDesc(strings.TrimSpace(descDraft.Peek()))
							}, kit.WithSize(kit.SizeSM))
						})
					})
				})
				ui.Show(func() bool {
					d := store.Skills.SelectedDetail.Get()
					return d != nil && !d.Summary.Record.Origin.IsBuiltin()
				}, func() {
					kit.Divider()
					kit.FlushCardRow(
						func() { kit.SecondaryText(i18n.T("install.skill")) },
						func() {
							kit.GhostButton(
								i18n.T("common.rename"),
								func() {
									if d := store.Skills.SelectedDetail.Peek(); d != nil {
										state.openRenameSkill(d.Summary.Record.EffectiveStorageName(), d.Summary.Record.Name)
									}
								},
								kit.WithIcon(ds.IconPencil),
								kit.WithSize(kit.SizeSM),
							)
						},
					)
				})
			})
		})
	})
}

func buildAgentCluster(names []string, icons []domain.AgentIcon) []kit.AgentClusterItem {
	n := len(names)
	if len(icons) < n {
		n = len(icons)
	}
	if n == 0 {
		return nil
	}
	out := make([]kit.AgentClusterItem, n)
	for i := 0; i < n; i++ {
		out[i] = kit.AgentClusterItem{
			Name: names[i],
			Icon: icons[i],
		}
	}
	return out
}

func shortenHomePath(p, homeDir string) string {
	clean := filepath.Clean(strings.TrimSpace(p))
	if clean == "" || clean == "." {
		return ""
	}
	if homeDir == "" {
		return filepath.ToSlash(clean)
	}
	cleanHome := filepath.Clean(homeDir)
	if clean == cleanHome {
		return "~"
	}
	prefix := cleanHome + string(filepath.Separator)
	if strings.HasPrefix(clean, prefix) {
		return "~/" + filepath.ToSlash(strings.TrimPrefix(clean, prefix))
	}
	return filepath.ToSlash(clean)
}

func isLongDescription(desc string) bool {
	return utf8.RuneCountInString(desc) > 180 || strings.Count(desc, "\n") >= 2
}

func truncateDescription(desc string, maxRunes int) string {
	if idx := strings.IndexByte(desc, '\n'); idx >= 0 {
		second := strings.IndexByte(desc[idx+1:], '\n')
		if second >= 0 && idx+1+second < maxRunes {
			return strings.TrimSpace(desc[:idx+1+second]) + "…"
		}
	}
	runes := []rune(desc)
	if len(runes) <= maxRunes {
		return desc
	}
	return strings.TrimSpace(string(runes[:maxRunes])) + "…"
}

func groupOptionIDs(groups []domain.SkillGroup) []string {
	ids := make([]string, 0, len(groups)+1)
	ids = append(ids, "")
	for _, g := range groups {
		ids = append(ids, g.ID)
	}
	return ids
}

func groupOptionLabel(groups []domain.SkillGroup, id string) string {
	if id == "" {
		return i18n.T("organize.no_group")
	}
	idx := slices.IndexFunc(groups, func(g domain.SkillGroup) bool { return g.ID == id })
	if idx >= 0 {
		return groups[idx].Name
	}
	return id
}

func triggerModeToIndex(m domain.TriggerMode) int {
	switch m {
	case domain.TriggerManual:
		return 1
	case domain.TriggerAutomatic:
		return 2
	default:
		return 0
	}
}

func indexToTriggerMode(idx int) domain.TriggerMode {
	switch idx {
	case 1:
		return domain.TriggerManual
	case 2:
		return domain.TriggerAutomatic
	default:
		return domain.TriggerFollowSkill
	}
}
