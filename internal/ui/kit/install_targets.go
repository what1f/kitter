package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

// InstallTargetItem describes one display row for UniversalTargetCard or AgentSpecificTargetCard.
type InstallTargetItem struct {
	Target       domain.InstallTarget
	Name         string
	Icon         domain.AgentIcon
	RelativePath string
}

// UniversalTargetCard renders the Universal install card with a checkbox header and
// 3-column grid of Universal-compatible agents.
func UniversalTargetCard(relPath string, agents []InstallTargetItem, checked *ui.Signal[bool]) {
	FlushCard(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Width(s.Fill),
			s.MinHeight(48),
			s.Padding(0, 16),
			s.Gap(10),
		).Children(func() {
			Checkbox(checked, "")
			Text(i18n.T("install.universal")).Style(s.FontWeight(s.Medium), s.Grow(1))
			MonoMuted(relPath)
		})

		if len(agents) > 0 {
			Divider()
			for i := 0; i < len(agents); i += 3 {
				ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill)).Children(func() {
					for col := 0; col < 3; col++ {
						idx := i + col
						if col > 0 {
							VerticalDivider()
						}
						cell := ui.Row().Style(
							s.Direction(s.Horizontal),
							s.Align(s.Center),
							s.Grow(1),
							s.Basis(0),
							s.MinHeight(44),
							s.Padding(0, 12),
							s.Gap(8),
						)
						if idx < len(agents) {
							a := agents[idx]
							cell.Children(func() {
								AgentAvatar(a.Icon, a.Name, 22)
								Text(a.Name).Style(s.SingleLine(true), s.Grow(1))
							})
						}
					}
				})
				if i+3 < len(agents) {
					Divider()
				}
			}
		}
	})
}

// AgentSpecificTargetCard renders the selectable list of agent-specific install locations.
func AgentSpecificTargetCard(opts []InstallTargetItem, selectedAgents *ui.Signal[map[string]bool]) {
	FlushCard(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Align(s.Center),
			s.Width(s.Fill),
			s.Height(36),
			s.Padding(0, 16),
		).Children(func() {
			MutedText(i18n.T("install.agent_specific")).Style(s.FontWeight(s.Medium))
		})
		Divider()
		for i, opt := range opts {
			captured := opt
			aid := string(captured.Target)
			chk := ui.NewSignal(selectedAgents.Peek()[aid])
			ui.Watch(chk.Get, func(on, _ bool) {
				m := make(map[string]bool, len(selectedAgents.Peek())+1)
				for k, v := range selectedAgents.Peek() {
					m[k] = v
				}
				if on {
					m[aid] = true
				} else {
					delete(m, aid)
				}
				selectedAgents.Set(m)
			})
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Align(s.Center),
				s.Width(s.Fill),
				s.MinHeight(48),
				s.Padding(0, 16),
				s.Gap(10),
			).Children(func() {
				Checkbox(chk, "")
				AgentAvatar(captured.Icon, captured.Name, 24)
				Text(captured.Name).Style(s.FontWeight(s.Medium), s.Grow(1), s.SingleLine(true))
				MonoMuted(captured.RelativePath).Style(s.SingleLine(true))
			})
			if i < len(opts)-1 {
				Divider()
			}
		}
	})
}
