package e2e

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

func TestSkillInstallCountExcludesSourceDirAndIncludesCopyMode(t *testing.T) {
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "data")
	homeDir := filepath.Join(tmp, "home")
	t.Setenv("HOME", homeDir)

	// Replicate ~/skills-mono/skills/gocto colliding with OpenClaw's project target "skills".
	skillsMono := filepath.Join(tmp, "skills-mono")
	goctoSrc := filepath.Join(skillsMono, "skills", "gocto")
	pricesettle := filepath.Join(tmp, "pricesettle")
	copyProj := filepath.Join(tmp, "copy-proj")
	for _, dir := range []string{homeDir, goctoSrc, pricesettle, copyProj} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	skillMD := "---\nname: gocto\ndescription: Gocto CLI helper\n---\n# Gocto\n"
	if err := os.WriteFile(filepath.Join(goctoSrc, "SKILL.md"), []byte(skillMD), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}

	svc, err := core.Open(dataDir, core.WithHomeDir(homeDir))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}

	ctx := context.Background()
	if _, err := svc.ImportSource(ctx, core.ImportSourceRequest{
		Kind:     "local",
		Target:   goctoSrc,
		CopyMode: false,
	}); err != nil {
		t.Fatalf("ImportSource(local link): %v", err)
	}
	for _, proj := range []string{skillsMono, pricesettle, copyProj} {
		if _, err := svc.AddProject(proj); err != nil {
			t.Fatalf("AddProject(%s): %v", proj, err)
		}
	}

	findGocto := func() domain.SkillSummary {
		t.Helper()
		list, err := svc.ListSkills(ctx, "")
		if err != nil {
			t.Fatalf("ListSkills: %v", err)
		}
		for _, item := range list {
			if item.Record.EffectiveStorageName() == "gocto" {
				return item
			}
		}
		t.Fatalf("gocto not found in ListSkills")
		return domain.SkillSummary{}
	}

	// 1. Source repo added as recent project must NOT be counted as an installation.
	gocto := findGocto()
	if got := gocto.InstalledProjects; got != 0 {
		t.Fatalf("expected 0 installed projects before install (source dir must not count), got %d", got)
	}

	// 2. Install via symlink to pricesettle -> count is 1 (not 2).
	if _, err := svc.InstallSkills(ctx, core.InstallSkillsRequest{
		Skills:     []domain.SkillSummary{gocto},
		ProjectDir: pricesettle,
		Targets:    []domain.InstallTarget{domain.UniversalTarget},
		Mode:       domain.InstallModeSymlink,
	}); err != nil {
		t.Fatalf("InstallSkills(symlink): %v", err)
	}
	if got := findGocto().InstalledProjects; got != 1 {
		t.Fatalf("expected 1 installed project after symlink install, got %d", got)
	}

	lib := svc.Library()
	reg := svc.AgentRegistry()
	manifestPath := project.ResolveManifestPath(dataDir)
	normGocto := platform.NormalizePath(filepath.Join(lib.LibraryDir(), "gocto"))

	monoSources := project.InstalledSourcesWithManifest(ctx, reg, skillsMono, lib.LibraryDir(), manifestPath)
	if monoSources[normGocto] {
		t.Fatalf("InstalledSourcesWithManifest falsely included source dir %s", normGocto)
	}

	// 3. Install via copy mode to copy-proj -> count becomes 2 and InstalledSourcesWithManifest detects it.
	if _, err := svc.InstallSkills(ctx, core.InstallSkillsRequest{
		Skills:     []domain.SkillSummary{gocto},
		ProjectDir: copyProj,
		Targets:    []domain.InstallTarget{domain.UniversalTarget},
		Mode:       domain.InstallModeCopy,
	}); err != nil {
		t.Fatalf("InstallSkills(copy): %v", err)
	}
	if got := findGocto().InstalledProjects; got != 2 {
		t.Fatalf("expected 2 installed projects after copy install, got %d", got)
	}
	copySources := project.InstalledSourcesWithManifest(ctx, reg, copyProj, lib.LibraryDir(), manifestPath)
	if !copySources[normGocto] {
		t.Fatalf("InstalledSourcesWithManifest missed copy deployment for %s", normGocto)
	}

	// 4. Removing SKILL.md from the copy deployment drops the count back to 1.
	if err := os.Remove(filepath.Join(copyProj, ".agents", "skills", "gocto", "SKILL.md")); err != nil {
		t.Fatalf("remove copied SKILL.md: %v", err)
	}
	if got := findGocto().InstalledProjects; got != 1 {
		t.Fatalf("expected 1 installed project after copied SKILL.md removal, got %d", got)
	}
}

func TestDesktopSkillDescriptionEditSelectAndAddGroupSelector(t *testing.T) {
	store, _, localSrc := openIsolatedDesktopStore(t)
	defer store.Close()

	const origDesc = "Manage reusable skills across coding agents cleanly"
	writeAppTestSkill(t, localSrc, "alpha-skill", "alpha-skill", origDesc)
	if err := <-store.Skills.AddFromLocal(localSrc, nil, "", domain.LocalInstallCopy); err != nil {
		t.Fatalf("AddFromLocal: %v", err)
	}
	if err := <-store.Skills.CreateGroup("Existing Group"); err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}

	tt, _, _ := mountDesktopShell(t, store)

	// Select alpha-skill.
	if err := tt.Click("alpha-skill"); err != nil {
		t.Fatalf("click alpha-skill: %v", err)
	}
	drainTester(tt, store)

	// 1. No separate "Edit description" button exists.
	if _, ok := tt.Find("Edit description"); ok {
		t.Fatalf("unexpected separate Edit description button found")
	}

	// 2. Drag-selecting description text selects text without entering edit mode.
	descRect, ok := tt.Find(origDesc)
	if !ok {
		t.Fatalf("could not find description text %q (texts: %v)", origDesc, tt.Texts())
	}
	dragStart := ui.Point{X: descRect.X + 8, Y: descRect.Center().Y}
	dragEnd := ui.Point{X: descRect.X + 90, Y: descRect.Center().Y}
	tt.Press(dragStart, 0)
	tt.MoveTo(dragEnd)
	tt.Release(dragEnd)
	drainTester(tt, store)
	if tt.HasText("Cancel") || tt.HasText("Save") {
		t.Fatalf("drag-selecting description must not enter edit mode or render Cancel/Save buttons")
	}
	// Verify Copy copies a non-empty substring of the description.
	tt.Key(ui.Cmd, ui.KeyC)
	drainTester(tt, store)
	if clip := tt.Clipboard(); clip == "" || !strings.Contains(origDesc, clip) {
		t.Fatalf("expected dragged description text in clipboard, got %q", clip)
	}

	// 3. Single-clicking description directly enters inline edit mode; Escape cancels without saving.
	tt.Press(descRect.Center(), 0)
	tt.Release(descRect.Center())
	drainTester(tt, store)
	tt.Type(" draft-ignored")
	tt.Key(0, ui.KeyEscape)
	drainTester(tt, store)
	if got := store.Skills.SelectedDetail.Peek().Summary.DisplayDescription(); got != origDesc {
		t.Fatalf("expected Escape to discard edit, got %q", got)
	}

	// 4. Single-clicking description again, editing, and blurring saves automatically.
	descRect, ok = tt.Find(origDesc)
	if !ok {
		t.Fatalf("description missing after Escape cancel")
	}
	tt.Press(descRect.Center(), 0)
	tt.Release(descRect.Center())
	drainTester(tt, store)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Updated custom description")
	// Click outside (on skill title) to blur and commit.
	titleRect, ok := tt.Find("alpha-skill")
	if !ok {
		t.Fatalf("could not find title to blur description editor")
	}
	tt.Press(titleRect.Center(), 0)
	tt.Release(titleRect.Center())
	drainTester(tt, store)
	if got := store.Skills.SelectedDetail.Peek().Summary.DisplayDescription(); got != "Updated custom description" {
		t.Fatalf("expected blur to save custom description, got %q", got)
	}

	// 5. Skill content tab body text is selectable and copyable.
	if err := tt.Click("Content"); err != nil {
		t.Fatalf("click Content tab: %v", err)
	}
	drainTester(tt, store)
	var contentText string
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "# alpha-skill") {
			contentText = txt
			break
		}
	}
	if contentText == "" {
		t.Fatalf("could not find skill markdown content in Content tab (texts: %v)", tt.Texts())
	}
	contentRect, ok := tt.Find(contentText)
	if !ok {
		t.Fatalf("could not locate skill markdown content rect")
	}
	cStart := ui.Point{X: contentRect.X + 2, Y: contentRect.Y + 8}
	cEnd := ui.Point{X: contentRect.X + 90, Y: contentRect.Y + 8}
	tt.Press(cStart, 0)
	tt.MoveTo(cEnd)
	tt.Release(cEnd)
	tt.Key(ui.Cmd, ui.KeyC)
	drainTester(tt, store)
	if clip := tt.Clipboard(); strings.TrimSpace(clip) == "" || !strings.Contains(contentText, clip) {
		t.Fatalf("expected selected skill content in clipboard, got %q", clip)
	}

	// 6. Add Skill dialog renders interactive Group dropdown selector with inline create.
	unmanagedDir := filepath.Join(store.HomeDir(), ".agents", "skills")
	writeAppTestSkill(t, unmanagedDir, "discovered-skill", "discovered-skill", "Unmanaged skill for group picker")

	if err := tt.Click("Add Skill"); err != nil {
		t.Fatalf("click Add Skill: %v", err)
	}
	drainTester(tt, store)
	// Switch Source to "Existing" (scan input kind) to populate candidates without file picker.
	if err := tt.Click("skills.sh / GitHub"); err != nil {
		t.Fatalf("open source select: %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)
	pickedExisting := false
	for _, label := range tt.Texts() {
		if strings.Contains(strings.ToLower(label), "existing") {
			if err := tt.Click(label); err != nil {
				t.Fatalf("select existing source %q: %v", label, err)
			}
			pickedExisting = true
			break
		}
	}
	if !pickedExisting {
		t.Fatalf("could not find Existing source option, texts: %v", tt.Texts())
	}
	drainTester(tt, store)
	if !tt.HasText("discovered-skill") {
		t.Fatalf("expected scanned candidate discovered-skill in Add Skill dialog, texts: %v", tt.Texts())
	}
	// Open Group selector dropdown (existing scan defaults to suggested group "Adopted").
	if err := tt.Click("Adopted"); err != nil {
		t.Fatalf("expected interactive Group selector trigger showing 'Adopted': %v (texts: %v)", err, tt.Texts())
	}
	drainTester(tt, store)
	if !tt.HasText("No group") || !tt.HasText("Existing Group") || !tt.HasText("New group") {
		t.Fatalf("expected group dropdown options 'No group', 'Existing Group', and 'New group', texts: %v", tt.Texts())
	}
	// Choose existing group.
	if err := tt.Click("Existing Group"); err != nil {
		t.Fatalf("select Existing Group: %v", err)
	}
	drainTester(tt, store)
	if !tt.HasText("Existing Group") {
		t.Fatalf("expected trigger to reflect selected group 'Existing Group'")
	}
	// Re-open group selector and create a new group inline.
	if err := tt.Click("Existing Group"); err != nil {
		t.Fatalf("re-open group dropdown: %v", err)
	}
	drainTester(tt, store)
	if err := tt.Click("New group"); err != nil {
		t.Fatalf("click New group action: %v", err)
	}
	drainTester(tt, store)
	tt.Type("Fresh Group")
	tt.Key(0, ui.KeyEnter)
	drainTester(tt, store)
	if !tt.HasText("Fresh Group") {
		t.Fatalf("expected newly created group 'Fresh Group' selected on trigger, texts: %v", tt.Texts())
	}

	assertReactiveHygiene(t, tt)
}
