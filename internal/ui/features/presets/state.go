package presets

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

type presetsState struct {
	store *app.Store

	splitWidth      *ui.Signal[float32]
	filesSplitWidth *ui.Signal[float32]
	activeTab       *ui.Signal[int]

	// Create / Rename / Delete preset dialogs.
	createOpen       *ui.Signal[bool]
	createName       *ui.Signal[string]
	createErr        *ui.Signal[string]
	renameOpen       *ui.Signal[bool]
	renameTargetID   *ui.Signal[string]
	renameName       *ui.Signal[string]
	renameErr        *ui.Signal[string]
	deleteOpen       *ui.Signal[bool]
	deleteTargetID   *ui.Signal[string]
	deleteTargetName *ui.Signal[string]

	// Add skill dialog.
	addSkillOpen   *ui.Signal[bool]
	addSkillSearch *ui.Signal[string]

	// Install / Uninstall preset dialogs.
	installOpen       *ui.Signal[bool]
	installProject    *ui.Signal[string]
	installTargets    *ui.Signal[map[domain.InstallTarget]bool]
	installErr        *ui.Signal[string]
	uninstallOpen     *ui.Signal[bool]
	uninstallPresetID *ui.Signal[string]
	uninstallProject  *ui.Signal[string]

	// AGENTS.md and instruction files editors.
	agentsDraft    *ui.Signal[string]
	agentsDirty    *ui.Signal[bool]
	collapsedDirs  *ui.Signal[map[string]bool]
	fileDraft      *ui.Signal[string]
	fileDirty      *ui.Signal[bool]
	newFileOpen    *ui.Signal[bool]
	newFilePath    *ui.Signal[string]
	newFileErr     *ui.Signal[string]
	moveFileOpen   *ui.Signal[bool]
	moveFileFrom   *ui.Signal[string]
	moveFileTo     *ui.Signal[string]
	moveFileErr    *ui.Signal[string]
	deleteFileOpen *ui.Signal[bool]
	deleteFilePath *ui.Signal[string]

	// File sync conflict resolution dialog.
	conflictOpen      *ui.Signal[bool]
	conflictDecisions *ui.Signal[map[string]domain.FileConflictDecision]

	// Reactive derived views.
	presetSkills      *ui.Memo[[]presetSkillItem]
	availableSkills   *ui.Memo[[]domain.SkillSummary]
	fileTreeNodes     *ui.Memo[[]fileTreeNode]
	installTargetOpts *ui.Memo[[]app.InstallTargetOption]
	conflictPaths     *ui.Memo[[]string]
}

func newPresetsState(store *app.Store) *presetsState {
	st := &presetsState{
		store:             store,
		splitWidth:        ui.NewSignal[float32](250),
		filesSplitWidth:   ui.NewSignal[float32](230),
		activeTab:         ui.NewSignal(0),
		createOpen:        ui.NewSignal(false),
		createName:        ui.NewSignal(""),
		createErr:         ui.NewSignal(""),
		renameOpen:        ui.NewSignal(false),
		renameTargetID:    ui.NewSignal(""),
		renameName:        ui.NewSignal(""),
		renameErr:         ui.NewSignal(""),
		deleteOpen:        ui.NewSignal(false),
		deleteTargetID:    ui.NewSignal(""),
		deleteTargetName:  ui.NewSignal(""),
		addSkillOpen:      ui.NewSignal(false),
		addSkillSearch:    ui.NewSignal(""),
		installOpen:       ui.NewSignal(false),
		installProject:    ui.NewSignal(""),
		installTargets:    ui.NewSignalFunc[map[domain.InstallTarget]bool](map[domain.InstallTarget]bool{}, nil),
		installErr:        ui.NewSignal(""),
		uninstallOpen:     ui.NewSignal(false),
		uninstallPresetID: ui.NewSignal(""),
		uninstallProject:  ui.NewSignal(""),
		agentsDraft:       ui.NewSignal(store.Presets.AgentsMD.Peek()),
		agentsDirty:       ui.NewSignal(false),
		collapsedDirs:     ui.NewSignalFunc[map[string]bool](map[string]bool{}, nil),
		fileDraft:         ui.NewSignal(store.Presets.SelectedFileContent.Peek()),
		fileDirty:         ui.NewSignal(false),
		newFileOpen:       ui.NewSignal(false),
		newFilePath:       ui.NewSignal(""),
		newFileErr:        ui.NewSignal(""),
		moveFileOpen:      ui.NewSignal(false),
		moveFileFrom:      ui.NewSignal(""),
		moveFileTo:        ui.NewSignal(""),
		moveFileErr:       ui.NewSignal(""),
		deleteFileOpen:    ui.NewSignal(false),
		deleteFilePath:    ui.NewSignal(""),
		conflictOpen:      ui.NewSignal(false),
		conflictDecisions: ui.NewSignalFunc[map[string]domain.FileConflictDecision](map[string]domain.FileConflictDecision{}, nil),
	}

	st.presetSkills = ui.NewMemoFunc(func() []presetSkillItem {
		return computePresetSkills(store.Presets.Skills.Get(), store.Skills.Items.Get())
	}, slices.Equal)

	st.availableSkills = ui.NewMemoFunc(func() []domain.SkillSummary {
		return computeAvailableSkills(store.Skills.Items.Get(), store.Presets.Skills.Get(), st.addSkillSearch.Get())
	}, nil)

	st.fileTreeNodes = ui.NewMemoFunc(func() []fileTreeNode {
		return buildVisibleFileTree(store.Presets.Files.Get(), st.collapsedDirs.Get())
	}, slices.Equal)

	st.installTargetOpts = ui.NewMemoFunc(func() []app.InstallTargetOption {
		_ = store.Settings.Agents.Get()
		isGlobal := st.isGlobalProjectPath(st.installProject.Get())
		return store.InstallTargetOptions(isGlobal)
	}, nil)

	st.conflictPaths = ui.NewMemoFunc(func() []string {
		pc := store.Presets.PendingConflicts.Get()
		if pc == nil {
			return nil
		}
		return pc.Paths
	}, slices.Equal)

	return st
}

func bindStateWatchers(st *presetsState) {
	type presetSelectionKey struct {
		selectedID string
		firstID    string
	}
	ui.Watch(func() presetSelectionKey {
		all := st.store.Presets.Presets.Get()
		first := ""
		if len(all) > 0 {
			first = all[0].ID
		}
		return presetSelectionKey{
			selectedID: st.store.Presets.SelectedID.Get(),
			firstID:    first,
		}
	}, func(cur, _ presetSelectionKey) {
		if cur.selectedID == "" && cur.firstID != "" {
			st.selectPreset(cur.firstID)
		}
	})

	type agentsSyncKey struct {
		presetID string
		content  string
	}
	ui.Watch(func() agentsSyncKey {
		return agentsSyncKey{
			presetID: st.store.Presets.SelectedID.Get(),
			content:  st.store.Presets.AgentsMD.Get(),
		}
	}, func(cur, _ agentsSyncKey) {
		st.agentsDraft.Set(cur.content)
		st.agentsDirty.Set(false)
	})

	type fileSyncKey struct {
		presetID string
		path     string
		content  string
	}
	ui.Watch(func() fileSyncKey {
		return fileSyncKey{
			presetID: st.store.Presets.SelectedID.Get(),
			path:     st.store.Presets.SelectedFile.Get(),
			content:  st.store.Presets.SelectedFileContent.Get(),
		}
	}, func(cur, _ fileSyncKey) {
		st.fileDraft.Set(cur.content)
		st.fileDirty.Set(false)
	})

	ui.Watch(func() *app.PendingConflict {
		return st.store.Presets.PendingConflicts.Get()
	}, func(pc, _ *app.PendingConflict) {
		if pc == nil {
			st.conflictOpen.Set(false)
			return
		}
		dec := make(map[string]domain.FileConflictDecision, len(pc.Paths))
		for _, p := range pc.Paths {
			dec[p] = domain.FileDecisionSkip
		}
		st.conflictDecisions.Set(dec)
		st.conflictOpen.Set(true)
	})

	ui.Watch(st.conflictOpen.Get, func(open, prev bool) {
		if prev && !open && st.store.Presets.PendingConflicts.Peek() != nil {
			st.store.Presets.ClearPendingConflicts()
		}
	})
}

func (st *presetsState) selectPreset(id string) {
	go func() {
		_ = st.store.Presets.Select(id)
	}()
}

func (st *presetsState) selectFile(relPath string) {
	go func() {
		_ = st.store.Presets.SelectFile(relPath)
	}()
}

func (st *presetsState) isGlobalProjectPath(proj string) bool {
	if proj == "" || proj == app.GlobalProjectPath {
		return true
	}
	home := st.store.HomeDir()
	return home != "" && filepath.Clean(proj) == filepath.Clean(home)
}

func (st *presetsState) projectDisplayName(proj string) string {
	if st.isGlobalProjectPath(proj) {
		return i18n.T("common.global")
	}
	base := filepath.Base(proj)
	if base == "" || base == "." || base == "/" {
		return proj
	}
	return base
}

func (st *presetsState) isInstallTargetSelected(target domain.InstallTarget) bool {
	return st.installTargets.Get()[target]
}

func (st *presetsState) toggleInstallTarget(target domain.InstallTarget) {
	next := maps.Clone(st.installTargets.Peek())
	if next == nil {
		next = map[domain.InstallTarget]bool{}
	}
	if next[target] {
		delete(next, target)
	} else {
		next[target] = true
	}
	st.installTargets.Set(next)
	st.installErr.Set("")
}

func (st *presetsState) normalizedConflictDecision(path string) domain.FileConflictDecision {
	if dec, ok := st.conflictDecisions.Get()[path]; ok && (dec == domain.FileDecisionOverwrite || dec == domain.FileDecisionSkip) {
		return dec
	}
	return domain.FileDecisionSkip
}

func (st *presetsState) setConflictDecision(path string, decision domain.FileConflictDecision) {
	next := maps.Clone(st.conflictDecisions.Peek())
	if next == nil {
		next = map[string]domain.FileConflictDecision{}
	}
	next[path] = decision
	st.conflictDecisions.Set(next)
}

func trimOrEmpty(v string) string {
	return strings.TrimSpace(v)
}
