package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
)

func clickTextWithMods(t *testing.T, tt *ui.Tester, text string, mods ui.Modifiers) {
	t.Helper()
	rect, ok := tt.Find(text)
	if !ok {
		t.Fatalf("could not find text %q to click (texts: %v)", text, tt.Texts())
	}
	p := rect.Center()
	tt.Press(p, mods)
	tt.Release(p)
}

func assertReactiveHygiene(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("unexpected untracked signal reads: %v", u)
	}
	if d := tt.DisposedMemos(); len(d) > 0 {
		t.Errorf("unexpected disposed memo accesses: %v", d)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Errorf("unexpected owned signal writes: %v", ow)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("unexpected static effects: %v", se)
	}
}

func TestSkillsBatchMultiSelectAndActions(t *testing.T) {
	store, projectDir, localSrc := openIsolatedDesktopStore(t)
	defer store.Close()

	for _, name := range []string{"alpha-skill", "beta-skill", "gamma-skill"} {
		writeAppTestSkill(t, localSrc, name, name, "Batch test skill "+name)
	}
	if err := <-store.Skills.AddFromLocal(localSrc, nil, "", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal failed: %v", err)
	}
	if err := <-store.Skills.CreateGroup("Batch Group"); err != nil {
		t.Fatalf("CreateGroup failed: %v", err)
	}
	if err := <-store.Skills.CreateTag("batch-tag", nil); err != nil {
		t.Fatalf("CreateTag failed: %v", err)
	}
	if err := <-store.Projects.AddProject(projectDir); err != nil {
		t.Fatalf("AddProject failed: %v", err)
	}

	// The range assertions below use alphabetical endpoints, not import times.
	store.Skills.SetSortMode(app.SkillSortName)
	tt, _, _ := mountDesktopShell(t, store)

	// 1. Cmd+A selects all visible skills and opens the batch bar + multi-skill detail pane.
	totalVisible := len(store.Skills.FilteredItems.Peek())
	if totalVisible < 3 {
		t.Fatalf("expected at least 3 visible skills, got %d", totalVisible)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	drainTester(tt, store)
	wantAllLabel := fmt.Sprintf("%d skills selected", totalVisible)
	if !tt.HasText(wantAllLabel) {
		t.Fatalf("expected %q after Cmd+A, texts: %v", wantAllLabel, tt.Texts())
	}
	if !tt.HasText("Batch actions apply to all selected skills") {
		t.Fatalf("expected multi-select detail hint, texts: %v", tt.Texts())
	}

	// 2. Escape clears multi-selection.
	tt.Key(0, ui.KeyEscape)
	drainTester(tt, store)
	if tt.HasText("Batch actions apply to all selected skills") {
		t.Fatalf("expected Escape to exit multi-select mode, texts: %v", tt.Texts())
	}

	// 3. Cmd-click toggles individual items into multi-selection.
	if err := tt.Click("alpha-skill"); err != nil {
		t.Fatalf("click alpha-skill: %v", err)
	}
	drainTester(tt, store)
	clickTextWithMods(t, tt, "beta-skill", ui.Cmd)
	drainTester(tt, store)
	if !tt.HasText("2 skills selected") {
		t.Fatalf("expected 2 skills selected after Cmd-click, texts: %v", tt.Texts())
	}

	// 4. Shift-click selects contiguous range (from beta-skill anchor to gamma-skill).
	clickTextWithMods(t, tt, "gamma-skill", ui.Shift)
	drainTester(tt, store)
	if !tt.HasText("2 skills selected") && !tt.HasText("3 skills selected") {
		t.Fatalf("expected range selection after Shift-click, texts: %v", tt.Texts())
	}

	// Reset cleanly to alpha-skill + beta-skill + gamma-skill via alpha-skill click + Shift-click gamma-skill.
	if err := tt.Click("alpha-skill"); err != nil {
		t.Fatalf("click alpha-skill: %v", err)
	}
	drainTester(tt, store)
	clickTextWithMods(t, tt, "gamma-skill", ui.Shift)
	drainTester(tt, store)
	if !tt.HasText("3 skills selected") {
		t.Fatalf("expected 3 skills selected for alpha..gamma range, texts: %v", tt.Texts())
	}

	// 5. Batch Move to Group via UI dialog.
	if err := tt.Click("Move to group"); err != nil {
		t.Fatalf("click Move to group: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)
	if err := tt.Click("Batch Group"); err != nil {
		t.Fatalf("click Batch Group in dialog: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)
	movedCount := 0
	for _, it := range store.Skills.Items.Peek() {
		if it.Record.GroupID != nil && *it.Record.GroupID != "" {
			if strings.HasSuffix(it.Record.Name, "-skill") {
				movedCount++
			}
		}
	}
	if movedCount != 3 {
		t.Fatalf("expected all 3 selected skills moved into Batch Group, got %d", movedCount)
	}

	// 6. Batch Assign Tags via UI dialog.
	if err := tt.Click("Set tags"); err != nil {
		t.Fatalf("click Set tags: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)
	if err := tt.Click("#batch-tag"); err != nil {
		t.Fatalf("click #batch-tag in dialog: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)
	tt.Key(0, ui.KeyEscape)
	drainTester(tt, store)
	taggedCount := 0
	assigns := store.Skills.TagAssignments.Peek()
	for _, it := range store.Skills.Items.Peek() {
		if strings.HasSuffix(it.Record.Name, "-skill") && len(assigns[it.Record.EffectiveStorageName()]) > 0 {
			taggedCount++
		}
	}
	if taggedCount != 3 {
		t.Fatalf("expected all 3 selected skills assigned #batch-tag, got %d", taggedCount)
	}

	// 7. Batch Install via UI dialog into demo-workspace (Universal target).
	if err := tt.Click("Install Skills"); err != nil {
		t.Fatalf("click Install Skills: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)
	if err := tt.Click("Global"); err != nil {
		t.Fatalf("open install target dropdown: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)
	if err := tt.Click("demo-workspace"); err != nil {
		t.Fatalf("select demo-workspace: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)
	if err := tt.Click("Install"); err != nil {
		t.Fatalf("confirm batch Install: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)
	if tt.HasText("Install 3 skills") {
		t.Fatalf("expected batch install dialog to close after install (lastErr=%q texts=%v)", store.Skills.LastError.Peek(), tt.Texts())
	}
	for _, name := range []string{"alpha-skill", "beta-skill", "gamma-skill"} {
		installed := filepath.Join(projectDir, ".agents", "skills", name, "SKILL.md")
		if _, err := os.Stat(installed); err != nil {
			t.Fatalf("expected batch-installed skill at %s: %v (lastErr=%q texts=%v)", installed, err, store.Skills.LastError.Peek(), tt.Texts())
		}
	}

	// 8. Batch Delete via UI dialog removes non-builtin skills while protecting builtins.
	builtinCountBefore := 0
	for _, it := range store.Skills.Items.Peek() {
		if it.Record.Origin.IsBuiltin() {
			builtinCountBefore++
		}
	}
	tt.Key(ui.Cmd, ui.KeyA)
	drainTester(tt, store)
	if !tt.HasText(wantAllLabel) {
		t.Fatalf("expected %q after Cmd+A before batch delete, texts: %v", wantAllLabel, tt.Texts())
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("click Delete button: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)
	if !tt.HasText("Delete 3 skills?") {
		t.Fatalf("expected batch delete confirmation dialog, texts: %v", tt.Texts())
	}
	// Click the confirm Delete button inside the dialog.
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("confirm Delete in dialog: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)

	builtinCountAfter := 0
	remainingNonBuiltin := 0
	for _, it := range store.Skills.Items.Peek() {
		if it.Record.Origin.IsBuiltin() {
			builtinCountAfter++
		} else if strings.HasSuffix(it.Record.Name, "-skill") {
			remainingNonBuiltin++
		}
	}
	if remainingNonBuiltin != 0 {
		t.Fatalf("expected all 3 non-builtin skills deleted, got %d remaining", remainingNonBuiltin)
	}
	if builtinCountAfter != builtinCountBefore {
		t.Fatalf("expected builtin skills protected (%d -> %d)", builtinCountBefore, builtinCountAfter)
	}

	assertReactiveHygiene(t, tt)
}

func TestProjectsBatchUninstallPreservesIssue53AgentFilter(t *testing.T) {
	store, projectDir, localSrc := openIsolatedDesktopStore(t)
	defer store.Close()

	for _, name := range []string{"proj-alpha", "proj-beta"} {
		writeAppTestSkill(t, localSrc, name, name, "Project batch skill "+name)
	}
	if err := <-store.Skills.AddFromLocal(localSrc, nil, "", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal failed: %v", err)
	}
	if err := <-store.Projects.AddProject(projectDir); err != nil {
		t.Fatalf("AddProject failed: %v", err)
	}

	// Pick two real non-universal agent targets from the registry.
	var agents []app.InstallTargetOption
	for _, opt := range store.InstallTargetOptions(false) {
		if !opt.Target.IsUniversal() && opt.RelativePath != "" {
			agents = append(agents, opt)
		}
		if len(agents) == 2 {
			break
		}
	}
	if len(agents) < 2 {
		t.Fatalf("expected at least 2 non-universal agent targets, got %d", len(agents))
	}
	agentA, agentB := agents[0], agents[1]

	targets := []domain.InstallTarget{agentA.Target, agentB.Target}
	var storages []string
	for _, it := range store.Skills.Items.Peek() {
		if it.Record.Name == "proj-alpha" || it.Record.Name == "proj-beta" {
			st := it.Record.EffectiveStorageName()
			storages = append(storages, st)
			if err := <-store.Skills.InstallToTargets(st, projectDir, false, targets); err != nil {
				t.Fatalf("InstallToTargets(%s) failed: %v", st, err)
			}
		}
	}
	if len(storages) != 2 {
		t.Fatalf("expected 2 imported skills, got %d", len(storages))
	}

	tt, _, _ := mountDesktopShell(t, store)

	// Navigate to Projects and select demo-workspace.
	tt.Key(ui.Cmd, ui.Key2)
	drainTester(tt, store)
	if err := tt.Click("demo-workspace"); err != nil {
		t.Fatalf("click demo-workspace: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)

	// Filter to agentA by clicking its context budget tile.
	if err := tt.Click(agentA.Name); err != nil {
		t.Fatalf("click agent filter %q: %v (texts: %v)", agentA.Name, err, tt.Texts())
	}
	drainTester(tt, store)

	// Cmd+A selects both removable skills under agentA.
	tt.Key(ui.Cmd, ui.KeyA)
	drainTester(tt, store)
	if !tt.HasText("2 skills selected") {
		t.Fatalf("expected 2 skills selected on filtered agent view, texts: %v", tt.Texts())
	}

	// Open batch remove confirmation dialog (Issue #53: must NOT show an all-agents selector).
	if err := tt.Click("Remove"); err != nil {
		t.Fatalf("click Remove in batch bar: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)
	if !tt.HasText("Remove selected skills from this project?") {
		t.Fatalf("expected project batch remove confirmation dialog, texts: %v", tt.Texts())
	}

	// Confirm removal.
	if err := tt.Click("Remove"); err != nil {
		t.Fatalf("confirm Remove in dialog: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)

	if !tt.HasText("Removed from project") {
		t.Fatalf("expected 'Removed from project' toast, texts: %v", tt.Texts())
	}

	// Verify agentA skill directories are gone while agentB skill directories remain intact.
	for _, name := range []string{"proj-alpha", "proj-beta"} {
		pathA := filepath.Join(projectDir, filepath.FromSlash(agentA.RelativePath), name)
		if _, err := os.Stat(pathA); !os.IsNotExist(err) {
			t.Fatalf("expected %s removed for filtered agent %s (stat err: %v)", pathA, agentA.Target, err)
		}
		pathB := filepath.Join(projectDir, filepath.FromSlash(agentB.RelativePath), name)
		if _, err := os.Stat(pathB); err != nil {
			t.Fatalf("expected %s preserved for unfiltered agent %s: %v", pathB, agentB.Target, err)
		}
	}

	assertReactiveHygiene(t, tt)
}
