package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

type presetOutput struct {
	ID       string                `json:"id"`
	Name     string                `json:"name"`
	Skills   []string              `json:"skills"`
	AgentsMD *string               `json:"agents_md,omitempty"`
	Files    []string              `json:"files"`
	Projects []presetProjectOutput `json:"projects"`
}

type presetProjectOutput struct {
	Path             string                 `json:"path"`
	Targets          []domain.InstallTarget `json:"targets"`
	NeedsSync        bool                   `json:"needs_sync"`
	AgentsMDModified bool                   `json:"agents_md_modified"`
	Files            []domain.FileStatus    `json:"files"`
}

func (a *appCtx) cmdPresetFile(args []string) error {
	if len(args) == 0 || (len(args) == 1 && wantsHelp(args)) {
		fmt.Fprint(a.stdout, `Usage:
  kitter preset file list <preset> [--json]
  kitter preset file show <preset> <path>               (alias: read)
  kitter preset file set <preset> <path> (<file>|-)     (alias: write; or --content <text>)
  kitter preset file rename <preset> <from> <to>
  kitter preset file remove <preset> <path>             (alias: delete)
`)
		if wantsHelp(args) {
			return errHelpRequested
		}
		return fmt.Errorf("missing subcommand for `kitter preset file`")
	}

	action := args[0]
	rest := args[1:]

	switch action {
	case "list", "ls":
		return a.cmdPresetFileList(rest)
	case "show", "read":
		return a.cmdPresetFileShow(rest)
	case "set", "write":
		return a.cmdPresetFileSet(rest)
	case "rename", "mv":
		return a.cmdPresetFileRename(rest)
	case "remove", "delete", "rm":
		return a.cmdPresetFileRemove(rest)
	default:
		return fmt.Errorf("unknown preset file subcommand %q", action)
	}
}

func (a *appCtx) cmdPresetFileList(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset file list <preset> [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter preset file list <preset> [--json]")
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Resolve(pos[0])
	if err != nil {
		return err
	}
	files, err := store.ListFiles(pr.ID)
	if err != nil {
		return err
	}
	if files == nil {
		files = []string{}
	}
	if jsonOut {
		return a.writeJSON(files)
	}
	for _, f := range files {
		fmt.Fprintln(a.stdout, f)
	}
	return nil
}

func (a *appCtx) cmdPresetFileShow(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset file show <preset> <path>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return fmt.Errorf("usage: kitter preset file show <preset> <path>")
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Resolve(pos[0])
	if err != nil {
		return err
	}
	content, err := store.ReadFile(pr.ID, pos[1])
	if err != nil {
		return err
	}
	fmt.Fprint(a.stdout, content)
	return nil
}

func (a *appCtx) cmdPresetFileSet(args []string) error {
	var inlineContent string
	hasContentFlag := false
	// Detect explicit --content flag presence.
	for _, tok := range args {
		if tok == "--" {
			break
		}
		if tok == "--content" || strings.HasPrefix(tok, "--content=") {
			hasContentFlag = true
			break
		}
	}

	p := newArgParser()
	p.stringFlag("content", "", &inlineContent)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset file set <preset> <path> (<source-file> | - | --content <text>)")
		return errHelpRequested
	}
	if err != nil {
		return err
	}

	var data []byte
	if hasContentFlag {
		if len(pos) != 2 {
			return fmt.Errorf("usage: kitter preset file set <preset> <path> --content <text>")
		}
		data = []byte(inlineContent)
	} else {
		if len(pos) != 3 {
			return fmt.Errorf("usage: kitter preset file set <preset> <path> (<source-file> | -)")
		}
		data, err = readInputSource(a.stdin, pos[2])
		if err != nil {
			return err
		}
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Resolve(pos[0])
	if err != nil {
		return err
	}
	return store.SetFile(pr.ID, pos[1], data)
}

func (a *appCtx) cmdPresetFileRename(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset file rename <preset> <from> <to>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 3 {
		return fmt.Errorf("usage: kitter preset file rename <preset> <from> <to>")
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Resolve(pos[0])
	if err != nil {
		return err
	}
	return store.MoveFile(pr.ID, pos[1], pos[2])
}

func (a *appCtx) cmdPresetFileRemove(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset file remove <preset> <path>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return fmt.Errorf("usage: kitter preset file remove <preset> <path>")
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Resolve(pos[0])
	if err != nil {
		return err
	}
	return store.RemoveFile(pr.ID, pos[1])
}

func (a *appCtx) buildPresetOutput(store *preset.Store, pr domain.Preset, skills []domain.SkillSummary, includeAgentsMD bool) (presetOutput, error) {
	byStorage := map[string]string{}
	for _, s := range skills {
		byStorage[s.Record.EffectiveStorageName()] = s.Record.Name
	}
	names := make([]string, 0, len(pr.Skills))
	for _, st := range pr.Skills {
		if name, ok := byStorage[st]; ok {
			names = append(names, name)
		} else {
			names = append(names, st)
		}
	}

	files, err := store.ListFiles(pr.ID)
	if err != nil {
		return presetOutput{}, err
	}
	if files == nil {
		files = []string{}
	}

	installs := store.Installations(pr.ID)
	projects := make([]presetProjectOutput, 0, len(installs))
	for _, inst := range installs {
		st, err := store.Status(a.ctx, pr.ID, inst.Project, skills)
		if err != nil {
			return presetOutput{}, err
		}
		fStatus := st.Files
		if fStatus == nil {
			fStatus = []domain.FileStatus{}
		}
		targets := inst.Targets
		if targets == nil {
			targets = []domain.InstallTarget{}
		}
		projects = append(projects, presetProjectOutput{
			Path:             inst.Project,
			Targets:          targets,
			NeedsSync:        st.HasPendingChanges,
			AgentsMDModified: st.AgentsMdModified,
			Files:            fStatus,
		})
	}

	var agentsMD *string
	if includeAgentsMD {
		if text, err := store.AgentsMD(pr.ID); err == nil && strings.TrimSpace(text) != "" {
			agentsMD = &text
		}
	}

	return presetOutput{
		ID:       pr.ID,
		Name:     pr.Name,
		Skills:   names,
		AgentsMD: agentsMD,
		Files:    files,
		Projects: projects,
	}, nil
}

func buildPresetFileDecisions(store *preset.Store, presetID, projectDir string, overwrite, skip bool) (preset.FileDecisions, error) {
	conflicts, err := store.FileConflicts(presetID, projectDir)
	if err != nil {
		return nil, err
	}
	if len(conflicts) == 0 {
		return nil, nil
	}
	if !overwrite && !skip {
		return nil, fmt.Errorf("file conflict(s) in %s: %s (%s)", projectDir, strings.Join(conflicts, ", "), i18n.T("cli.file_conflict_hint"))
	}
	decision := domain.FileDecisionSkip
	if overwrite {
		decision = domain.FileDecisionOverwrite
	}
	out := make(preset.FileDecisions, len(conflicts))
	for _, rel := range conflicts {
		out[rel] = decision
	}
	return out, nil
}

func resolvePresetTargetDir(projectPath string, globalScope bool) (string, error) {
	if globalScope {
		return platform.UserHome()
	}
	return canonicalProject(projectPath)
}

func presetFailureStrings(failures []preset.SkillFailure) []string {
	out := make([]string, 0, len(failures))
	for _, f := range failures {
		out = append(out, fmt.Sprintf("%s: %s", f.Skill, f.Error))
	}
	return out
}
