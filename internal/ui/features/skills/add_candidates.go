package skills

import (
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/ui/kit"
)

func trackedSourcesForPlugin(store *app.Store, sid string, reactive bool) []domain.TrackedSource {
	var all []domain.TrackedSource
	if reactive {
		all = store.Sources.TrackedSources.Get()
	} else {
		all = store.Sources.TrackedSources.Peek()
	}
	out := make([]domain.TrackedSource, 0, len(all))
	for _, ts := range all {
		if ts.SourceID == sid {
			out = append(out, ts)
		}
	}
	return out
}

func findTrackedSourceByKey(store *app.Store, key string, reactive bool) (domain.TrackedSource, bool) {
	var all []domain.TrackedSource
	if reactive {
		all = store.Sources.TrackedSources.Get()
	} else {
		all = store.Sources.TrackedSources.Peek()
	}
	for _, ts := range all {
		if ts.Key == key {
			return ts, true
		}
	}
	return domain.TrackedSource{}, false
}

func firstPendingTrackedSource(store *app.Store, reactive bool) (domain.TrackedSource, int) {
	var all []domain.TrackedSource
	if reactive {
		all = store.Sources.TrackedSources.Get()
	} else {
		all = store.Sources.TrackedSources.Peek()
	}
	var first domain.TrackedSource
	total := 0
	for _, ts := range all {
		if len(ts.PendingNewSkills) == 0 {
			continue
		}
		if first.Key == "" {
			first = ts
		}
		total += len(ts.PendingNewSkills)
	}
	return first, total
}

func singleTrackedSourceForGroup(store *app.Store, groupID string) (domain.TrackedSource, bool) {
	var matched domain.TrackedSource
	count := 0
	for _, ts := range store.Sources.TrackedSources.Peek() {
		if ts.GroupID == groupID {
			matched = ts
			count++
		}
	}
	if count == 1 {
		return matched, true
	}
	return domain.TrackedSource{}, false
}

func trackedSourceForSkill(store *app.Store, rec domain.SkillRecord, reactive bool) (domain.TrackedSource, bool) {
	if rec.Origin.IsBuiltin() || rec.Origin.Type != domain.OriginPlugin {
		return domain.TrackedSource{}, false
	}
	return findTrackedSourceByKey(store, rec.Origin.Source().Key(), reactive)
}

func renderTrackedSourceChips(
	store *app.Store,
	sourceID string,
	scanning *ui.Signal[bool],
	importing *ui.Signal[bool],
	onPick func(domain.TrackedSource),
) {
	tracked := trackedSourcesForPlugin(store, sourceID, true)
	if len(tracked) == 0 {
		return
	}
	kit.Field(i18n.T("add.tracked_sources"), func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Wrap(true), s.Gap(6), s.Width(s.Fill)).Children(func() {
			for _, item := range tracked {
				ts := item
				opts := []kit.ChipOption{
					kit.WithChipOnClick(func() {
						if !scanning.Peek() && !importing.Peek() {
							onPick(ts)
						}
					}),
				}
				if len(ts.PendingNewSkills) > 0 {
					opts = append(opts, kit.WithChipDot(kit.ToneAccent), kit.WithChipTone(kit.ToneAccent))
				}
				kit.Chip(ts.Label, opts...)
			}
		})
	})
}

func renderCandidateList(
	list []domain.SourceCandidate,
	isKnownSource bool,
	selected *ui.Signal[map[string]bool],
) {
	ordered := append([]domain.SourceCandidate(nil), list...)
	if isKnownSource {
		sort.SliceStable(ordered, func(i, j int) bool {
			return uiCandidateStatusRank(ordered[i].Status) < uiCandidateStatusRank(ordered[j].Status)
		})
	}
	kit.FlushCard(func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(220)).Children(func() {
			for i, cand := range ordered {
				item := cand
				installed := item.Status == domain.CandidateStatusInstalled
				isNew := item.Status == domain.CandidateStatusNew
				if installed {
					locked := ui.NewSignal(true)
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Width(s.Fill), s.MinHeight(40), s.Padding(0, 12), s.Gap(10)).Children(func() {
						kit.CheckboxDisabled(locked, "", true)
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							kit.MonoMuted(item.Name).Style(s.SingleLine(true))
							if d := strings.TrimSpace(item.Description); d != "" {
								kit.MutedText(d).Style(s.SingleLine(true))
							}
						})
						kit.Caption(i18n.T("add.added"))
					})
				} else {
					chk := ui.NewSignal(selected.Peek()[item.Name])
					ui.Watch(chk.Get, func(on, _ bool) {
						m := make(map[string]bool, len(selected.Peek())+1)
						for k, v := range selected.Peek() {
							m[k] = v
						}
						if on {
							m[item.Name] = true
						} else {
							delete(m, item.Name)
						}
						selected.Set(m)
					})
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Width(s.Fill), s.MinHeight(40), s.Padding(0, 12), s.Gap(10)).Children(func() {
						kit.Checkbox(chk, "")
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							kit.MonoLabel(item.Name).Style(s.SingleLine(true))
							if d := strings.TrimSpace(item.Description); d != "" {
								kit.MutedText(d).Style(s.SingleLine(true))
							}
						})
						if isKnownSource && isNew {
							kit.Chip(i18n.T("add.new_badge"), kit.WithChipTone(kit.ToneAccent))
						}
					})
				}
				if i < len(ordered)-1 {
					kit.Divider()
				}
			}
		})
	})
}

func uiCandidateStatusRank(st domain.SourceCandidateStatus) int {
	switch st {
	case domain.CandidateStatusNew:
		return 0
	case domain.CandidateStatusAvailable:
		return 1
	case domain.CandidateStatusInstalled:
		return 2
	default:
		return 0
	}
}
