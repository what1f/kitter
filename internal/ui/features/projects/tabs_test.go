package projects

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/what1f/kitter/internal/app"
	"github.com/what1f/kitter/internal/domain"
)

func TestAggregateEffectiveSkillsDuplicateNameIsolation(t *testing.T) {
	tmpRoot := t.TempDir()
	dataDir := filepath.Join(tmpRoot, "data")
	homeDir := filepath.Join(tmpRoot, "home")
	projectDir := filepath.Join(tmpRoot, "project")
	srcA := filepath.Join(tmpRoot, "src-a")
	srcB := filepath.Join(tmpRoot, "src-b")
	for _, d := range []string{homeDir, projectDir, filepath.Join(srcA, "understand"), filepath.Join(srcB, "understand")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", homeDir)
	if err := os.WriteFile(filepath.Join(srcA, "understand", "SKILL.md"), []byte("---\nname: understand\ndescription: source A\n---\n# A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcB, "understand", "SKILL.md"), []byte("---\nname: understand\ndescription: source B\n---\n# B\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := app.Open(dataDir, app.WithHomeDir(homeDir), app.WithDirOpener(func(string) error { return nil }))
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer store.Close()

	if err := <-store.Skills.AddFromLocal(srcA, nil, "group-a", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal A: %v", err)
	}
	if err := <-store.Skills.AddFromLocal(srcB, nil, "group-b", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal B: %v", err)
	}

	var storageA, storageB string
	for _, sk := range store.Skills.Items.Peek() {
		if sk.Record.Name != "understand" {
			continue
		}
		if sk.OriginalDescription == "source A" {
			storageA = sk.Record.EffectiveStorageName()
		} else if sk.OriginalDescription == "source B" {
			storageB = sk.Record.EffectiveStorageName()
		}
	}
	if storageA == "" || storageB == "" || storageA == storageB {
		t.Fatalf("expected distinct storages, got A=%q B=%q", storageA, storageB)
	}

	if err := <-store.Projects.AddProject(projectDir); err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	// Create two flatMarkdown commands in the same .claude/commands directory to ensure
	// non-managed same-directory commands stay as distinct rows.
	cmdDir := filepath.Join(projectDir, ".claude", "commands")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "review.md"), []byte("---\ndescription: review cmd\n---\n# review\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "deploy.md"), []byte("---\ndescription: deploy cmd\n---\n# deploy\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := <-store.Skills.InstallWithMode(storageA, projectDir, []domain.InstallTarget{"claude-code"}, domain.InstallModeCopy, false); err != nil {
		t.Fatalf("install A: %v", err)
	}
	if err := <-store.Skills.InstallWithMode(storageB, projectDir, []domain.InstallTarget{"cursor"}, domain.InstallModeCopy, false); err != nil {
		t.Fatalf("install B: %v", err)
	}

	// EffectiveEstimates must already be refreshed by InstallWithMode without a manual RefreshEffective call.
	estimates := store.Projects.EffectiveEstimates.Peek()
	rows := aggregateEffectiveSkills(store, estimates, "")
	byStorage := map[string]aggregatedProjectSkill{}
	seenCommands := map[string]bool{}
	for _, r := range rows {
		if r.name == "understand" {
			byStorage[r.storage] = r
		}
		if r.name == "review" || r.name == "deploy" {
			seenCommands[r.name] = true
		}
	}
	if !seenCommands["review"] || !seenCommands["deploy"] {
		t.Fatalf("expected both flatMarkdown commands 'review' and 'deploy' to remain distinct rows, got %+v", rows)
	}
	if len(byStorage) != 2 {
		t.Fatalf("expected 2 separate rows for duplicate 'understand' skills, got %+v", rows)
	}
	rowA, okA := byStorage[storageA]
	rowB, okB := byStorage[storageB]
	if !okA || !okB {
		t.Fatalf("expected rows keyed by real storage A=%q and B=%q, got %+v", storageA, storageB, byStorage)
	}
	if len(rowA.targets) != 1 || rowA.targets[0] != "claude-code" {
		t.Fatalf("expected rowA targets [claude-code], got %+v", rowA.targets)
	}
	if len(rowB.targets) != 1 || rowB.targets[0] != "cursor" {
		t.Fatalf("expected rowB targets [cursor], got %+v", rowB.targets)
	}

	// Install storageA to both universal (.agents/skills) and codex (.codex/skills);
	// filtering by codex must ONLY target codex (not universal).
	if err := <-store.Skills.InstallWithMode(storageA, projectDir, []domain.InstallTarget{domain.UniversalTarget, "codex"}, domain.InstallModeCopy, false); err != nil {
		t.Fatalf("install A universal+codex: %v", err)
	}
	codexRows := aggregateEffectiveSkills(store, store.Projects.EffectiveEstimates.Peek(), "codex")
	var foundCodex *aggregatedProjectSkill
	for i := range codexRows {
		if codexRows[i].storage == storageA {
			foundCodex = &codexRows[i]
			break
		}
	}
	if foundCodex == nil || len(foundCodex.targets) != 1 || foundCodex.targets[0] != "codex" {
		t.Fatalf("expected codex filter to target only [codex] without universal, got %+v", codexRows)
	}

	// Filtering by cursor must yield only rowB with real storageB and uninstall cleanly without touching A.
	cursorRows := aggregateEffectiveSkills(store, store.Projects.EffectiveEstimates.Peek(), "cursor")
	var foundCursor *aggregatedProjectSkill
	for i := range cursorRows {
		if cursorRows[i].name == "understand" {
			foundCursor = &cursorRows[i]
			break
		}
	}
	if foundCursor == nil || foundCursor.storage != storageB {
		t.Fatalf("expected cursor filter to yield storageB (%q), got %+v", storageB, cursorRows)
	}
	if err := <-store.Projects.UninstallSkill(foundCursor.storage, foundCursor.targets); err != nil {
		t.Fatalf("Projects.UninstallSkill(B): %v", err)
	}
	afterRows := aggregateEffectiveSkills(store, store.Projects.EffectiveEstimates.Peek(), "")
	var remaining []string
	for _, r := range afterRows {
		if r.name == "understand" {
			remaining = append(remaining, r.storage)
		}
	}
	if len(remaining) != 1 || remaining[0] != storageA {
		t.Fatalf("expected only storageA (%q) remaining after uninstalling B, got %+v", storageA, remaining)
	}
}
