package settings

import (
	"context"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/ui/kit"
)

// Page builds the Settings feature view (Agents, Appearance, Data, and Updates).
func Page(store *app.Store) ui.Element {
	store.BindCurrentUI()

	ctx, cancel := context.WithCancel(context.Background())
	st := newSettingsState()
	ui.OnCleanup(func() {
		cancel()
		st.close()
	})

	return ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.DynamicOn(store.LocaleVersion.Get, func(_ int) {
			// Subtle top drag strip aligned with hiddenInset window chrome.
			ui.Box().Style(
				s.Width(s.Fill),
				s.Height(24),
				s.NoShrink(true),
			).DragWindow()

			ui.ScrollView().Style(
				s.Width(s.Fill),
				s.Grow(1),
			).Children(func() {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Padding(12, 32, 48, 32),
				).Children(func() {
					ui.Column().Style(
						s.Width(s.Fill),
						s.MaxWidth(760),
						s.Gap(28),
					).Children(func() {
						renderAgentsSection(ctx, store, st)
						renderAppearanceSection(ctx, store)
						renderSystemSection(ctx, store, st)
					})
				})
			})

			renderAddAgentDialog(ctx, store, st)
			renderRemoveAgentDialog(store, st)
			renderMoveDataDirDialog(store, st)
		})
	})
}

func settingsSectionHeader(title string, trailing ...func()) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(8),
		s.Padding(0, 2),
	).Children(func() {
		kit.Subheading(title).Style(
			s.FontWeight(s.Semibold),
			s.Grow(1),
			s.SingleLine(true),
		)
		if len(trailing) > 0 && trailing[0] != nil {
			ui.Row().Style(
				s.Align(s.Center),
				s.Gap(6),
				s.NoShrink(true),
			).Children(trailing[0])
		}
	})
}

func settingsRowLabel(title string, description string) {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
		kit.Text(title).Style(s.FontWeight(s.Medium))
		if description != "" {
			kit.MutedText(description)
		}
	})
}

type settingsState struct {
	addAgent addAgentDialogState

	removeAgentOpen *ui.Signal[bool]
	removeAgentID   *ui.Signal[string]
	removeAgentName *ui.Signal[string]

	moveDirOpen   *ui.Signal[bool]
	moveDirTarget *ui.Signal[string]
	moveDirKind   *ui.Signal[app.DataFolder]
}

type addAgentDialogState struct {
	open        *ui.Signal[bool]
	mode        *ui.Signal[int]
	sourceInput *ui.Signal[string]
	scanning    *ui.Signal[bool]
	installing  *ui.Signal[bool]
	scanErr     *ui.Signal[string]
	candidates  *ui.Signal[[]app.AgentCandidate]
	selectedIDs *ui.Signal[[]string]

	mu         sync.Mutex
	session    *app.AgentFetchSession
	scanCancel context.CancelFunc
}

func newSettingsState() *settingsState {
	return &settingsState{
		addAgent: addAgentDialogState{
			open:        ui.NewSignal(false),
			mode:        ui.NewSignal(0),
			sourceInput: ui.NewSignal(""),
			scanning:    ui.NewSignal(false),
			installing:  ui.NewSignal(false),
			scanErr:     ui.NewSignal(""),
			candidates:  ui.NewSignalFunc[[]app.AgentCandidate](nil, nil),
			selectedIDs: ui.NewSignalFunc[[]string](nil, nil),
		},
		removeAgentOpen: ui.NewSignal(false),
		removeAgentID:   ui.NewSignal(""),
		removeAgentName: ui.NewSignal(""),
		moveDirOpen:     ui.NewSignal(false),
		moveDirTarget:   ui.NewSignal(""),
		moveDirKind:     ui.NewSignal(app.DataFolderEmpty),
	}
}

func (st *settingsState) close() {
	st.addAgent.clearSession()
}

func (a *addAgentDialogState) reset() {
	a.clearSession()
	a.mode.Set(0)
	a.sourceInput.Set("")
	a.scanning.Set(false)
	a.installing.Set(false)
	a.scanErr.Set("")
	a.candidates.Set(nil)
	a.selectedIDs.Set(nil)
}

func (a *addAgentDialogState) clearSession() {
	a.mu.Lock()
	cancel := a.scanCancel
	sess := a.session
	a.scanCancel = nil
	a.session = nil
	a.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if sess != nil {
		_ = sess.Close()
	}
}

func postUI(store *app.Store, c *ui.Context, fn func()) {
	if fn == nil {
		return
	}
	if c != nil {
		c.Post(fn)
		return
	}
	store.Post(fn)
}
