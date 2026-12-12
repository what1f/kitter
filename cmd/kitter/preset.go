package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/what1f/kitter/internal/i18n"
)

func (a *appCtx) cmdPreset(args []string) error {
	if len(args) == 0 || (len(args) == 1 && wantsHelp(args)) {
		fmt.Fprint(a.stdout, `Usage:
  kitter preset list [--json]
  kitter preset show <preset> [--json]
  kitter preset create <name>
  kitter preset rename <preset> <name>
  kitter preset delete <preset>
  kitter preset add <preset> <skill>...
  kitter preset remove <preset> <skill>...
  kitter preset file (list|set|remove|show|rename) ...
  kitter preset agents-md <preset> [--set <file> | --clear]
  kitter preset install <preset> (--project <dir> | --global) --target <target>... [-y] [--overwrite-conflicts | --skip-conflicts]
  kitter preset sync [<preset>] [--project <dir> | --global] [--force] [--overwrite-conflicts | --skip-conflicts]
  kitter preset uninstall <preset> (--project <dir> | --global)
  kitter preset status [<preset>] [--project <dir> | --global] [--json]
`)
		if wantsHelp(args) {
			return errHelpRequested
		}
		return fmt.Errorf("missing subcommand for `kitter preset`")
	}

	action := args[0]
	rest := args[1:]

	switch action {
	case "list", "ls":
		return a.cmdPresetList(rest)
	case "show":
		return a.cmdPresetShow(rest)
	case "create":
		return a.cmdPresetCreate(rest)
	case "rename":
		return a.cmdPresetRename(rest)
	case "delete", "rm":
		return a.cmdPresetDelete(rest)
	case "add":
		return a.cmdPresetAdd(rest)
	case "remove":
		return a.cmdPresetRemove(rest)
	case "agents-md":
		return a.cmdPresetAgentsMD(rest)
	case "file":
		return a.cmdPresetFile(rest)
	case "install", "apply":
		return a.cmdPresetInstall(rest)
	case "sync":
		return a.cmdPresetSync(rest)
	case "uninstall":
		return a.cmdPresetUninstall(rest)
	case "status":
		return a.cmdPresetStatus(rest)
	default:
		return fmt.Errorf("unknown preset subcommand %q", action)
	}
}

func (a *appCtx) cmdPresetList(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset list [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(pos, " "))
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	lib, err := a.library()
	if err != nil {
		return err
	}
	skills, err := lib.ListSummaries(a.ctx)
	if err != nil {
		return err
	}

	list := store.List()
	out := make([]presetOutput, 0, len(list))
	for _, pr := range list {
		item, err := a.buildPresetOutput(store, pr, skills, false)
		if err != nil {
			return err
		}
		out = append(out, item)
	}
	if jsonOut {
		return a.writeJSON(out)
	}
	if len(out) == 0 {
		fmt.Fprintln(a.stdout, i18n.T("cli.no_presets"))
		return nil
	}
	for _, item := range out {
		summary := i18n.T(
			"cli.preset_summary",
			"skills", fmt.Sprintf("%d %s", len(item.Skills), i18n.T("cli.skill")),
			"projects", i18n.TN("cli.project_count", len(item.Projects)),
		)
		fmt.Fprintf(a.stdout, "%-24s %-16s %s\n", item.Name, item.ID, summary)
	}
	return nil
}

func (a *appCtx) cmdPresetShow(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset show <preset> [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter preset show <preset> [--json]")
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Resolve(pos[0])
	if err != nil {
		return err
	}
	lib, err := a.library()
	if err != nil {
		return err
	}
	skills, err := lib.ListSummaries(a.ctx)
	if err != nil {
		return err
	}

	out, err := a.buildPresetOutput(store, pr, skills, true)
	if err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(out)
	}
	fmt.Fprintln(a.stdout, out.Name)
	fmt.Fprintln(a.stdout, i18n.T("cli.id", "id", out.ID))
	fmt.Fprintln(a.stdout, i18n.T("cli.skills_heading"))
	for _, s := range out.Skills {
		fmt.Fprintf(a.stdout, "  %s\n", s)
	}
	if len(out.Files) > 0 {
		fmt.Fprintln(a.stdout, i18n.T("cli.files_heading"))
		for _, f := range out.Files {
			fmt.Fprintf(a.stdout, "  %s\n", f)
		}
	}
	if len(out.Projects) > 0 {
		fmt.Fprintln(a.stdout, i18n.T("cli.projects_heading"))
		for _, proj := range out.Projects {
			suffix := ""
			if proj.NeedsSync {
				suffix += " " + i18n.T("cli.needs_sync")
			}
			if proj.AgentsMDModified {
				suffix += " " + i18n.T("cli.agents_md_edited")
			}
			fmt.Fprintf(a.stdout, "  %s%s\n", proj.Path, suffix)
		}
	}
	return nil
}

func (a *appCtx) cmdPresetCreate(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset create <name>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter preset create <name>")
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Create(pos[0])
	if err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(pr)
	}
	fmt.Fprintln(a.stdout, i18n.T("cli.preset_created", "name", pr.Name, "id", pr.ID))
	return nil
}

func (a *appCtx) cmdPresetRename(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset rename <preset> <name>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return fmt.Errorf("usage: kitter preset rename <preset> <name>")
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Resolve(pos[0])
	if err != nil {
		return err
	}
	if err := store.Rename(pr.ID, pos[1]); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "%s -> %s\n", pr.Name, pos[1])
	return nil
}

func (a *appCtx) cmdPresetDelete(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset delete <preset>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter preset delete <preset>")
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Resolve(pos[0])
	if err != nil {
		return err
	}
	lib, err := a.library()
	if err != nil {
		return err
	}
	skills, err := lib.ListSummaries(a.ctx)
	if err != nil {
		return err
	}
	report, err := store.Delete(a.ctx, pr.ID, skills)
	if err != nil {
		return err
	}
	if len(report.Failures) > 0 {
		return fmt.Errorf("%s", strings.Join(presetFailureStrings(report.Failures), "; "))
	}
	fmt.Fprintf(a.stdout, "Deleted preset %s\n", pr.Name)
	return nil
}

func (a *appCtx) cmdPresetAdd(args []string) error {
	return a.cmdPresetSkills(args, true)
}

func (a *appCtx) cmdPresetRemove(args []string) error {
	return a.cmdPresetSkills(args, false)
}

func (a *appCtx) cmdPresetSkills(args []string, add bool) error {
	verb := "add"
	if !add {
		verb = "remove"
	}
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintf(a.stdout, "Usage: kitter preset %s <preset> <skill>...\n", verb)
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		return fmt.Errorf("usage: kitter preset %s <preset> <skill>...", verb)
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Resolve(pos[0])
	if err != nil {
		return err
	}
	lib, err := a.library()
	if err != nil {
		return err
	}
	skills, err := resolveSkills(a.ctx, lib, pos[1:])
	if err != nil {
		return err
	}
	storages := make([]string, 0, len(skills))
	for _, s := range skills {
		storages = append(storages, s.Record.EffectiveStorageName())
	}
	if add {
		err = store.AddSkills(pr.ID, storages)
	} else {
		err = store.RemoveSkills(pr.ID, storages)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "Updated preset %s (%d skill(s))\n", pr.Name, len(storages))
	return nil
}

func (a *appCtx) cmdPresetAgentsMD(args []string) error {
	var setPath string
	var clear bool
	p := newArgParser()
	p.stringFlag("set", "", &setPath)
	p.boolFlag("clear", "", &clear)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter preset agents-md <preset> [--set <file|-> | --clear]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 || (setPath != "" && clear) {
		return fmt.Errorf("usage: kitter preset agents-md <preset> [--set <file|-> | --clear]")
	}

	store, err := a.presetStore()
	if err != nil {
		return err
	}
	pr, err := store.Resolve(pos[0])
	if err != nil {
		return err
	}
	if clear {
		return store.SetAgentsMD(pr.ID, "")
	}
	if setPath != "" {
		data, err := readInputSource(a.stdin, setPath)
		if err != nil {
			return err
		}
		return store.SetAgentsMDBytes(pr.ID, data)
	}
	content, err := store.AgentsMD(pr.ID)
	if err != nil {
		return err
	}
	fmt.Fprint(a.stdout, content)
	return nil
}

func readInputSource(stdin io.Reader, source string) ([]byte, error) {
	if source == "-" {
		return io.ReadAll(stdin)
	}
	return os.ReadFile(source)
}
