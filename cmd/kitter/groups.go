package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

type groupOutput struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Skills int    `json:"skills"`
}

func (a *appCtx) cmdGroup(args []string) error {
	if len(args) == 0 || (len(args) == 1 && wantsHelp(args)) {
		fmt.Fprint(a.stdout, `Usage:
  kitter group list [--json]
  kitter group create <name>
  kitter group rename <group> <name>
  kitter group delete <group> [--delete-skills]
  kitter group assign <group> <skill>...
  kitter group clear <skill>...
`)
		if wantsHelp(args) {
			return errHelpRequested
		}
		return fmt.Errorf("missing subcommand for `kitter group`")
	}

	action := args[0]
	rest := args[1:]

	switch action {
	case "list", "ls":
		return a.cmdGroupList(rest)
	case "create":
		return a.cmdGroupCreate(rest)
	case "rename":
		return a.cmdGroupRename(rest)
	case "delete", "rm":
		return a.cmdGroupDelete(rest)
	case "assign":
		return a.cmdGroupAssign(rest)
	case "clear":
		return a.cmdGroupClear(rest)
	default:
		return fmt.Errorf("unknown group subcommand %q", action)
	}
}

func (a *appCtx) cmdGroupList(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter group list [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(pos, " "))
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	summaries, err := lib.ListSummaries(a.ctx)
	if err != nil {
		return err
	}
	counts := map[string]int{}
	for _, s := range summaries {
		if s.Record.GroupID != nil && *s.Record.GroupID != "" {
			counts[*s.Record.GroupID]++
		}
	}

	groups := lib.Groups()
	out := make([]groupOutput, 0, len(groups))
	for _, g := range groups {
		out = append(out, groupOutput{
			ID:     g.ID,
			Name:   g.Name,
			Skills: counts[g.ID],
		})
	}
	if jsonOut {
		return a.writeJSON(out)
	}
	if len(out) == 0 {
		fmt.Fprintln(a.stdout, i18n.T("cli.no_groups"))
		return nil
	}
	for _, g := range out {
		fmt.Fprintf(a.stdout, "%-24s %-16s %d\n", g.Name, g.ID, g.Skills)
	}
	return nil
}

func (a *appCtx) cmdGroupCreate(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter group create <name>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter group create <name>")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	g, err := lib.CreateGroup(pos[0])
	if err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(groupOutput{ID: g.ID, Name: g.Name, Skills: 0})
	}
	fmt.Fprintf(a.stdout, "%s (%s)\n", g.Name, g.ID)
	return nil
}

func (a *appCtx) cmdGroupRename(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter group rename <group> <name>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return fmt.Errorf("usage: kitter group rename <group> <name>")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	g, err := resolveGroup(lib, pos[0])
	if err != nil {
		return err
	}
	if err := lib.RenameGroup(g.ID, pos[1]); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "%s -> %s\n", g.Name, pos[1])
	return nil
}

func (a *appCtx) cmdGroupDelete(args []string) error {
	var deleteSkills bool
	p := newArgParser()
	p.boolFlag("delete-skills", "", &deleteSkills)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter group delete <group> [--delete-skills]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter group delete <group> [--delete-skills]")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	g, err := resolveGroup(lib, pos[0])
	if err != nil {
		return err
	}
	var extraProjects []string
	if ps, err := a.presetStore(); err == nil {
		extraProjects = ps.Projects()
	}
	removed, err := lib.DeleteGroup(a.ctx, g.ID, deleteSkills, extraProjects...)
	if err != nil {
		return err
	}
	if deleteSkills && len(removed) > 0 {
		if ps, err := a.presetStore(); err == nil {
			for _, st := range removed {
				_ = ps.ForgetSkill(st)
			}
		}
	}
	fmt.Fprintf(a.stdout, "Deleted group %s\n", g.Name)
	return nil
}

func (a *appCtx) cmdGroupAssign(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter group assign <group> <skill>...")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		return fmt.Errorf("usage: kitter group assign <group> <skill>...")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	g, err := resolveGroup(lib, pos[0])
	if err != nil {
		return err
	}
	skills, err := resolveSkills(a.ctx, lib, pos[1:])
	if err != nil {
		return err
	}
	gid := g.ID
	for _, s := range skills {
		if err := lib.MoveToGroupByStorage(s.Record.EffectiveStorageName(), &gid); err != nil {
			return err
		}
	}
	fmt.Fprintf(a.stdout, "Assigned %d skill(s) to %s\n", len(skills), g.Name)
	return nil
}

func (a *appCtx) cmdGroupClear(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter group clear <skill>...")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("usage: kitter group clear <skill>...")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	skills, err := resolveSkills(a.ctx, lib, pos)
	if err != nil {
		return err
	}
	for _, s := range skills {
		if err := lib.MoveToGroupByStorage(s.Record.EffectiveStorageName(), nil); err != nil {
			return err
		}
	}
	fmt.Fprintf(a.stdout, "Cleared group for %d skill(s)\n", len(skills))
	return nil
}

func resolveGroup(lib *library.Library, selector string) (domain.SkillGroup, error) {
	for _, g := range lib.Groups() {
		if g.ID == selector || strings.EqualFold(g.Name, selector) {
			return g, nil
		}
	}
	return domain.SkillGroup{}, fmt.Errorf("%s", i18n.T("errors.group_not_found", "name", selector))
}
