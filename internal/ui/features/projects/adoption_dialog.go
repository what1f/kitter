package projects

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/ds"
	"github.com/what1f/kitter/internal/ui/kit"
)

func adoptionDialog(store *app.Store, open *ui.Signal[bool]) {
	homeDir := store.HomeDir()

	ui.Watch(open.Get, func(isOpen, prev bool) {
		if prev && !isOpen {
			store.Adoption.CancelScan()
		}
	})

	selectedCount := ui.NewMemo(func() int {
		sel := store.Adoption.SelectedIDs.Get()
		n := 0
		for _, on := range sel {
			if on {
				n++
			}
		}
		return n
	})

	kit.Dialog(open, i18n.T("common.existing_installations"), func() {
		// Scan controls bar
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(8),
			s.NoShrink(true),
		).Children(func() {
			ui.Show(store.Adoption.Scanning, func() {
				kit.StatusDot(kit.ToneAccent, 8)
				kit.SecondaryText(i18n.T("add.scanning_skills")).Style(s.Grow(1))
				kit.Button(i18n.T("common.cancel"), func() {
					store.Adoption.CancelScan()
				}, kit.WithIcon(ds.IconX), kit.WithSize(kit.SizeSM))
			}, func() {
				kit.Button(i18n.T("add.scan"), func() {
					store.Adoption.StartScan()
				}, kit.WithIcon(ds.IconRotateCW), kit.WithSize(kit.SizeSM))
				ui.Box().Style(s.Grow(1))
				kit.GhostButton(i18n.T("common.select_all"), func() {
					store.Adoption.SelectAll()
				}, kit.WithSize(kit.SizeSM), kit.WithDisabledFunc(func() bool {
					return len(store.Adoption.Candidates.Get()) == 0
				}))
				kit.GhostButton(i18n.T("add.clear_all"), func() {
					store.Adoption.ClearSelection()
				}, kit.WithSize(kit.SizeSM), kit.WithDisabledFunc(func() bool {
					return selectedCount.Get() == 0
				}))
			})
		})

		// Scan / adopt error banner
		ui.Show(func() bool { return strings.TrimSpace(store.Adoption.LastError.Get()) != "" }, func() {
			ui.Dynamic(func() {
				if errText := strings.TrimSpace(store.Adoption.LastError.Get()); errText != "" {
					kit.DangerNote("", errText)
				}
			})
		})

		// Adoption outcome report banner
		ui.Show(func() bool { return store.Adoption.LastReport.Get() != nil }, func() {
			ui.Dynamic(func() {
				rep := store.Adoption.LastReport.Get()
				if rep == nil {
					return
				}
				if len(rep.Adopted) > 0 {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
						kit.StatusDot(kit.ToneSuccess, 8)
						kit.SecondaryText(i18n.TN("common.adopted_skills", len(rep.Adopted)))
					})
				}
				if len(rep.Failures) > 0 {
					msgs := make([]string, 0, len(rep.Failures))
					for _, f := range rep.Failures {
						label := f.Name
						if label == "" {
							label = shortenPath(f.Path, homeDir)
						}
						msgs = append(msgs, i18n.T("errors.item_detail", "item", label, "error", f.Error))
					}
					kit.DangerNote("", strings.Join(msgs, i18n.T("errors.separator")))
				}
			})
		})

		// Candidate virtual list
		ui.Column().Style(
			s.Width(s.Fill),
			s.Height(300),
			s.Overflow(s.Clip),
		).Children(func() {
			ui.Show(func() bool {
				return store.Adoption.Scanning.Get() && len(store.Adoption.Candidates.Get()) == 0
			}, func() {
				kit.EmptyState(ds.IconClock, i18n.T("add.scanning_skills"), "")
			}, func() {
				ui.Show(func() bool { return len(store.Adoption.Candidates.Get()) == 0 }, func() {
					kit.EmptyState(ds.IconPackage, i18n.T("add.adoption_empty"), "")
				}, func() {
					kit.VirtualList(store.Adoption.Candidates, func(c domain.AdoptionCandidate) string {
						return c.ID
					}, func(c domain.AdoptionCandidate, _ ui.ListRow) {
						adoptionCandidateRow(store, c, homeDir)
					}).EstimatedRowHeight(72)
				})
			})
		})

		// Skipped paths footnote
		ui.Show(func() bool { return len(store.Adoption.Skipped.Get()) > 0 }, func() {
			ui.Dynamic(func() {
				skipped := store.Adoption.Skipped.Get()
				if len(skipped) == 0 {
					return
				}
				kit.Caption(shortenPath(skipped[0], homeDir)).Style(s.SingleLine(true))
			})
		})
	}, func() {
		kit.Button(i18n.T("common.cancel"), func() {
			store.Adoption.CancelScan()
			open.Set(false)
		})
		ui.Dynamic(func() {
			adopting := store.Adoption.Adopting.Get()
			scanning := store.Adoption.Scanning.Get()
			count := selectedCount.Get()
			label := i18n.T("add.adopt", "count", count)
			if adopting {
				label = i18n.T("add.adopting")
			}
			kit.PrimaryButton(label, func() {
				store.Adoption.AdoptSelected()
			}, kit.WithDisabled(adopting || scanning || count == 0))
		})
	})
}

func adoptionCandidateRow(store *app.Store, cand domain.AdoptionCandidate, homeDir string) {
	checked := ui.NewSignal(store.Adoption.SelectedIDs.Peek()[cand.ID])

	ui.Watch(func() bool {
		return store.Adoption.SelectedIDs.Get()[cand.ID]
	}, func(want, _ bool) {
		if checked.Peek() != want {
			checked.Set(want)
		}
	})

	ui.Watch(checked.Get, func(v, prev bool) {
		if v == prev {
			return
		}
		if store.Adoption.SelectedIDs.Peek()[cand.ID] != v {
			store.Adoption.SetCandidateSelected(cand.ID, v)
		}
	})

	refKinds := uniqueRefKinds(cand.References)

	kit.ListRow(kit.ListRowOptions{
		Height: 70,
		Content: func() {
			kit.Checkbox(checked, "")
			ui.Column().Style(s.Grow(1), s.Gap(3), s.Overflow(s.Clip)).OnClick(func() {
				store.Adoption.ToggleCandidate(cand.ID)
			}).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
					kit.Subheading(cand.Name).Style(s.SingleLine(true))
					if cand.InLibrary {
						kit.Chip(i18n.T("adoption.managed"), kit.WithChipDot(kit.ToneSuccess))
					}
				})
				kit.Caption(shortenPath(cand.Source, homeDir)).Style(s.SingleLine(true))
				if len(cand.References) > 0 {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Wrap(true), s.Gap(4)).Children(func() {
						kit.Caption(i18n.TN("adoption.reference_count", len(cand.References)))
						for _, kind := range refKinds {
							if lbl := refKindLabel(kind); lbl != "" {
								kit.TagChip(lbl)
							}
						}
					})
				}
			})
		},
	})
}

func uniqueRefKinds(refs []domain.SkillReference) []domain.ReferenceKind {
	seen := make(map[domain.ReferenceKind]bool, len(refs))
	out := make([]domain.ReferenceKind, 0, len(refs))
	for _, r := range refs {
		if !seen[r.Kind] {
			seen[r.Kind] = true
			out = append(out, r.Kind)
		}
	}
	return out
}
