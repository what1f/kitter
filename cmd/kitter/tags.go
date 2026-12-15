package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

type tagOutput struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Parent      *string `json:"parent"`
	Assignments int     `json:"assignments"`
}

func (a *appCtx) cmdTag(args []string) error {
	if len(args) == 0 || (len(args) == 1 && wantsHelp(args)) {
		fmt.Fprint(a.stdout, `Usage:
  kitter tag list [--json]
  kitter tag create <name> [--parent <tag>]
  kitter tag rename <tag> <name>
  kitter tag delete <tag>
  kitter tag assign <tag> <skill>...
  kitter tag unassign <tag> <skill>...
  kitter tag move <tag> (--before <tag> | --after <tag>)
`)
		if wantsHelp(args) {
			return errHelpRequested
		}
		return fmt.Errorf("missing subcommand for `kitter tag`")
	}

	action := args[0]
	rest := args[1:]

	switch action {
	case "list", "ls":
		return a.cmdTagList(rest)
	case "create":
		return a.cmdTagCreate(rest)
	case "rename":
		return a.cmdTagRename(rest)
	case "delete", "rm":
		return a.cmdTagDelete(rest)
	case "assign":
		return a.cmdTagAssign(rest)
	case "unassign":
		return a.cmdTagUnassign(rest)
	case "move":
		return a.cmdTagMove(rest)
	default:
		return fmt.Errorf("unknown tag subcommand %q", action)
	}
}

func (a *appCtx) cmdTagList(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter tag list [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(pos, " "))
	}

	store, err := tags.Load(a.dataDir)
	if err != nil {
		return err
	}
	all := store.Skills.Tags()
	out := make([]tagOutput, 0, len(all))
	for _, t := range all {
		var parentName *string
		if t.Parent != nil {
			if pTag, ok := store.Skills.Tag(*t.Parent); ok {
				n := pTag.Name
				parentName = &n
			}
		}
		out = append(out, tagOutput{
			ID:          fmt.Sprintf("id:%d", t.ID),
			Name:        t.Name,
			Parent:      parentName,
			Assignments: store.Skills.Count(t.ID),
		})
	}
	if jsonOut {
		return a.writeJSON(out)
	}
	if len(out) == 0 {
		fmt.Fprintln(a.stdout, i18n.T("cli.no_tags"))
		return nil
	}
	for _, item := range out {
		label := item.Name
		if item.Parent != nil {
			label = *item.Parent + "/" + item.Name
		}
		fmt.Fprintf(a.stdout, "%-28s %-8s %s\n", label, item.ID, i18n.TN("cli.assignments", item.Assignments))
	}
	return nil
}

func (a *appCtx) cmdTagCreate(args []string) error {
	var parentSel string
	jsonOut := a.jsonOut
	p := newArgParser()
	p.stringFlag("parent", "", &parentSel)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter tag create <name> [--parent <tag>]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter tag create <name> [--parent <tag>]")
	}

	store, err := tags.Load(a.dataDir)
	if err != nil {
		return err
	}
	var parentID *domain.TagID
	if strings.TrimSpace(parentSel) != "" {
		pid, err := resolveTag(store.Skills, parentSel)
		if err != nil {
			return err
		}
		parentID = &pid
	}
	id, err := store.Skills.Add(pos[0], parentID)
	if err != nil {
		return err
	}
	if err := store.Save(); err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"id":   fmt.Sprintf("id:%d", id),
			"name": pos[0],
		})
	}
	fmt.Fprintf(a.stdout, "%s (id:%d)\n", pos[0], id)
	return nil
}

func (a *appCtx) cmdTagRename(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter tag rename <tag> <name>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return fmt.Errorf("usage: kitter tag rename <tag> <name>")
	}

	store, err := tags.Load(a.dataDir)
	if err != nil {
		return err
	}
	id, err := resolveTag(store.Skills, pos[0])
	if err != nil {
		return err
	}
	if err := store.Skills.Rename(id, pos[1]); err != nil {
		return err
	}
	if err := store.Save(); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "%s -> %s\n", pos[0], pos[1])
	return nil
}

func (a *appCtx) cmdTagDelete(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter tag delete <tag>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter tag delete <tag>")
	}

	store, err := tags.Load(a.dataDir)
	if err != nil {
		return err
	}
	id, err := resolveTag(store.Skills, pos[0])
	if err != nil {
		return err
	}
	store.Skills.Delete(id)
	if err := store.Save(); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "Deleted tag %s\n", pos[0])
	return nil
}

func (a *appCtx) cmdTagAssign(args []string) error {
	return a.cmdTagMembership(args, true)
}

func (a *appCtx) cmdTagUnassign(args []string) error {
	return a.cmdTagMembership(args, false)
}

func (a *appCtx) cmdTagMembership(args []string, assign bool) error {
	verb := "assign"
	if !assign {
		verb = "unassign"
	}
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintf(a.stdout, "Usage: kitter tag %s <tag> <skill>...\n", verb)
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		return fmt.Errorf("usage: kitter tag %s <tag> <skill>...", verb)
	}

	store, err := tags.Load(a.dataDir)
	if err != nil {
		return err
	}
	id, err := resolveTag(store.Skills, pos[0])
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
	for _, s := range skills {
		key := s.Record.EffectiveStorageName()
		if assign {
			store.Skills.Assign(key, id)
		} else {
			store.Skills.Unassign(key, id)
		}
	}
	if err := store.Save(); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "Updated tag %s on %d skill(s)\n", pos[0], len(skills))
	return nil
}

func (a *appCtx) cmdTagMove(args []string) error {
	var beforeSel, afterSel string
	p := newArgParser()
	p.stringFlag("before", "", &beforeSel)
	p.stringFlag("after", "", &afterSel)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter tag move <tag> (--before <tag> | --after <tag>)")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 || (beforeSel == "" && afterSel == "") || (beforeSel != "" && afterSel != "") {
		return fmt.Errorf("usage: kitter tag move <tag> (--before <tag> | --after <tag>)")
	}

	store, err := tags.Load(a.dataDir)
	if err != nil {
		return err
	}
	id, err := resolveTag(store.Skills, pos[0])
	if err != nil {
		return err
	}
	if beforeSel != "" {
		targetID, err := resolveTag(store.Skills, beforeSel)
		if err != nil {
			return err
		}
		store.Skills.MoveBefore(id, targetID)
	} else {
		targetID, err := resolveTag(store.Skills, afterSel)
		if err != nil {
			return err
		}
		store.Skills.MoveAfter(id, targetID)
	}
	return store.Save()
}

func resolveTag(ts *tags.TagSet, selector string) (domain.TagID, error) {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(selector), "#"))
	if rawID, ok := strings.CutPrefix(s, "id:"); ok {
		parsed, err := strconv.ParseUint(rawID, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%s", i18n.T("errors.tag_id_invalid", "id", selector))
		}
		tid := domain.TagID(parsed)
		if _, exists := ts.Tag(tid); !exists {
			return 0, fmt.Errorf("%s", i18n.T("errors.tag_not_found", "name", selector))
		}
		return tid, nil
	}
	if strings.Contains(s, "/") {
		if tid, ok := ts.FindPath(s); ok {
			return tid, nil
		}
	}
	var matches []domain.Tag
	for _, t := range ts.Tags() {
		if strings.EqualFold(t.Name, s) {
			matches = append(matches, t)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0].ID, nil
	case 0:
		return 0, fmt.Errorf("%s", i18n.T("errors.tag_not_found", "name", selector))
	default:
		return 0, fmt.Errorf("%s", i18n.T("errors.tag_ambiguous", "name", selector))
	}
}
