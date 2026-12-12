package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

func (a *appCtx) cmdList(args []string) error {
	var tagFilter string
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("tag", "", &tagFilter)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter list [--tag <tag>] [--json]")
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
	tagStore, err := tags.Load(a.dataDir)
	if err != nil {
		return err
	}

	if strings.TrimSpace(tagFilter) != "" {
		tid, err := resolveTag(tagStore.Skills, tagFilter)
		if err != nil {
			return err
		}
		filtered := make([]domain.SkillSummary, 0, len(summaries))
		for _, s := range summaries {
			if tagStore.Skills.MatchesFilter(s.Record.EffectiveStorageName(), tid) {
				filtered = append(filtered, s)
			}
		}
		summaries = filtered
	}

	items := make([]skillOutput, 0, len(summaries))
	for _, s := range summaries {
		items = append(items, buildSkillOutput(lib, tagStore.Skills, s))
	}

	if jsonOut {
		return a.writeJSON(items)
	}
	if len(items) == 0 {
		fmt.Fprintln(a.stdout, i18n.T("cli.no_skills_found"))
		return nil
	}
	for _, item := range items {
		group := ""
		if item.Group != nil {
			group = " [" + *item.Group + "]"
		}
		flag := ""
		if item.UpdateAvailable {
			flag = " *"
		}
		fmt.Fprintf(a.stdout, "%-28s %s%s%s\n", item.Name, item.Description, group, flag)
	}
	return nil
}

func (a *appCtx) cmdShow(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter show <skill> [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter show <skill> [--json]")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	s, err := lib.Resolve(a.ctx, pos[0])
	if err != nil {
		return err
	}
	tagStore, err := tags.Load(a.dataDir)
	if err != nil {
		return err
	}
	out := buildSkillOutput(lib, tagStore.Skills, s)
	if jsonOut {
		return a.writeJSON(out)
	}
	fmt.Fprintln(a.stdout, out.Name)
	fmt.Fprintln(a.stdout, i18n.T("cli.id", "id", out.ID))
	fmt.Fprintln(a.stdout, i18n.T("cli.path", "path", out.Path))
	fmt.Fprintln(a.stdout, i18n.T("cli.source", "source", skillOriginSummary(out.Origin)))
	if out.Group != nil {
		fmt.Fprintln(a.stdout, i18n.T("cli.group", "group", *out.Group))
	}
	if len(out.Tags) > 0 {
		fmt.Fprintln(a.stdout, i18n.T("cli.tags", "tags", strings.Join(out.Tags, ", ")))
	}
	if out.Description != "" {
		fmt.Fprintln(a.stdout, out.Description)
	}
	return nil
}

func (a *appCtx) cmdFiles(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter files <skill> [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter files <skill> [--json]")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	files, err := lib.Files(pos[0])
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

func (a *appCtx) cmdRead(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter read <skill> <path>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return fmt.Errorf("usage: kitter read <skill> <path>")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	content, err := lib.ReadFile(pos[0], pos[1])
	if err != nil {
		return err
	}
	fmt.Fprint(a.stdout, content)
	return nil
}

func (a *appCtx) cmdRemove(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter remove <skill>...")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("usage: kitter remove <skill>...")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	skills, err := resolveSkills(a.ctx, lib, pos)
	if err != nil {
		return err
	}
	presets, err := a.presetStore()
	if err != nil {
		return err
	}
	tagStore, err := tags.Load(a.dataDir)
	if err != nil {
		return err
	}

	extraProjects := presets.Projects()
	removed := 0
	var failures []string
	for _, s := range skills {
		storage := s.Record.EffectiveStorageName()
		if err := lib.RemoveByStorage(a.ctx, storage, extraProjects...); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", s.Record.Name, err))
			continue
		}
		_ = presets.ForgetSkill(storage)
		tagStore.Skills.RemoveItem(storage)
		removed++
	}
	_ = tagStore.Save()
	return finishBatch(a.stdout, a.stderr, "cli.removed_skills", removed, failures)
}

func (a *appCtx) cmdRename(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter rename <skill> <new-name>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return fmt.Errorf("usage: kitter rename <skill> <new-name>")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	rec, err := lib.Rename(pos[0], pos[1])
	if err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"id":   rec.EffectiveStorageName(),
			"name": rec.Name,
		})
	}
	fmt.Fprintf(a.stdout, "%s -> %s\n", pos[0], rec.Name)
	return nil
}

func (a *appCtx) cmdDescribe(args []string) error {
	var reset bool
	p := newArgParser()
	p.boolFlag("reset", "", &reset)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter describe <skill> (<text> | --reset)")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if reset {
		if len(pos) != 1 {
			return fmt.Errorf("usage: kitter describe <skill> --reset")
		}
	} else if len(pos) != 2 {
		return fmt.Errorf("usage: kitter describe <skill> (<text> | --reset)")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	text := ""
	if !reset {
		text = pos[1]
	}
	if err := lib.SetCustomDescription(pos[0], text); err != nil {
		return err
	}
	fmt.Fprintln(a.stdout, i18n.T("cli.description_saved"))
	return nil
}

func (a *appCtx) cmdTrigger(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter trigger <skill> [follow|manual|auto] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) < 1 || len(pos) > 2 {
		return fmt.Errorf("usage: kitter trigger <skill> [follow|manual|auto] [--json]")
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	summary, err := lib.Resolve(a.ctx, pos[0])
	if err != nil {
		return err
	}
	storage := summary.Record.EffectiveStorageName()

	if len(pos) == 2 {
		mode, err := parseTriggerMode(pos[1])
		if err != nil {
			return err
		}
		if err := lib.SetTriggerModeByStorage(storage, mode); err != nil {
			return err
		}
		summary, err = lib.Resolve(a.ctx, "id:"+storage)
		if err != nil {
			return err
		}
	}

	mode := lib.TriggerMode(storage)
	if jsonOut {
		return a.writeJSON(map[string]any{
			"id":          storage,
			"name":        summary.Record.Name,
			"mode":        mode,
			"manual_only": summary.ManualOnly,
		})
	}
	fmt.Fprintf(a.stdout, "%s: %s\n", summary.Record.Name, mode)
	return nil
}

func parseTriggerMode(raw string) (domain.TriggerMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "follow", "follow_skill", "follow-skill":
		return domain.TriggerFollowSkill, nil
	case "manual":
		return domain.TriggerManual, nil
	case "auto", "automatic":
		return domain.TriggerAutomatic, nil
	default:
		return "", fmt.Errorf("invalid trigger mode %q (expected: follow, manual, auto)", raw)
	}
}
