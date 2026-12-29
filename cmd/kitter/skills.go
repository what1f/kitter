package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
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

	svc, err := a.service()
	if err != nil {
		return err
	}
	summaries, err := svc.ListSkills(a.ctx, tagFilter)
	if err != nil {
		return err
	}
	lib := svc.Library()
	tagStore := svc.TagStore()

	items := make([]skillOutput, 0, len(summaries))
	nameCounts := make(map[string]int, len(summaries))
	for _, s := range summaries {
		item := buildSkillOutput(lib, tagStore.Skills, s)
		items = append(items, item)
		nameCounts[item.Name]++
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
			group = "  [" + *item.Group + "]"
		}
		disambig := ""
		if nameCounts[item.Name] > 1 {
			disambig = "  " + item.ID
		}
		fmt.Fprintf(a.stdout, "%-28s %s%s%s\n", item.Name, item.Description, group, disambig)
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
	var dryRun bool
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("dry-run", "", &dryRun)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter remove <skill>... [--dry-run] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("usage: kitter remove <skill>...: %w", domain.ErrInvalidArgument)
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	if dryRun {
		skills, err := svc.ResolveSkills(a.ctx, pos)
		if err != nil {
			return err
		}
		targetStorages := make(map[string]string, len(skills))
		storageByNormPath := make(map[string]string, len(skills))
		actions := make([]DryRunAction, 0, len(skills))
		for _, sk := range skills {
			if sk.Record.Origin.IsBuiltin() {
				actions = append(actions, DryRunAction{
					Op:     "skip",
					Target: sk.Path,
					Detail: sk.Record.Name + " (builtin protected)",
				})
				continue
			}
			storage := sk.Record.EffectiveStorageName()
			targetStorages[storage] = sk.Record.Name
			if norm := platform.NormalizePath(sk.Path); norm != "" {
				storageByNormPath[norm] = storage
			}
			actions = append(actions, DryRunAction{
				Op:     "remove",
				Target: sk.Path,
				Detail: sk.Record.Name,
			})
		}
		roots := append([]string{svc.HomeDir()}, svc.RememberedProjects()...)
		if ps := svc.PresetStore(); ps != nil {
			roots = append(roots, ps.Projects()...)
		}
		seenPath := make(map[string]bool)
		for _, root := range roots {
			if root == "" {
				continue
			}
			installed, listErr := svc.ListInstalledSkills(a.ctx, root)
			if listErr != nil {
				continue
			}
			for _, ps := range installed {
				for _, inst := range ps.Installations {
					pk := project.InstallationKey(inst.Path)
					if !inst.Managed || seenPath[pk] {
						continue
					}
					if name, ok := targetStorages[inst.SkillStorage]; ok {
						seenPath[pk] = true
						op := "unlink"
						detail := fmt.Sprintf("%s, target=%s", name, inst.Target)
						if inst.InstallMode == domain.InstallModeCopy {
							op = "detach"
							detail += " (copy kept)"
						}
						actions = append(actions, DryRunAction{
							Op:     op,
							Target: inst.Path,
							Detail: detail,
						})
					}
				}
			}
		}
		if manifest, mErr := project.LoadManifest(project.ResolveManifestPath(a.dataDir)); mErr == nil {
			for _, rec := range manifest.Records {
				if rec.Path == "" {
					continue
				}
				pk := project.InstallationKey(rec.Path)
				if seenPath[pk] {
					continue
				}
				if rec.Mode == domain.InstallModeCopy {
					if name, ok := targetStorages[rec.SkillStorage]; ok {
						seenPath[pk] = true
						actions = append(actions, DryRunAction{
							Op:     "detach",
							Target: rec.Path,
							Detail: fmt.Sprintf("%s, target=%s (copy kept)", name, rec.Target),
						})
					}
					continue
				}
				if rec.Mode != domain.InstallModeSymlink {
					continue
				}
				if isLink, _ := platform.IsDirLink(rec.Path); !isLink {
					continue
				}
				resolved, rErr := platform.ResolvePath(rec.Path)
				var matchedName string
				if rErr == nil {
					if st, ok := storageByNormPath[platform.NormalizePath(resolved)]; ok {
						matchedName = targetStorages[st]
					}
				} else if errors.Is(rErr, os.ErrNotExist) {
					matchedName = targetStorages[rec.SkillStorage]
				}
				if matchedName != "" {
					seenPath[pk] = true
					actions = append(actions, DryRunAction{
						Op:     "unlink",
						Target: rec.Path,
						Detail: fmt.Sprintf("%s, target=%s", matchedName, rec.Target),
					})
				}
			}
		}
		return WriteDryRun(a.stdout, jsonOut, "remove", actions)
	}

	res, err := svc.RemoveSkills(a.ctx, pos)
	if err != nil {
		return err
	}
	if jsonOut {
		failures := res.Failures
		if failures == nil {
			failures = []string{}
		}
		payload := map[string]any{
			"removed":  res.Removed,
			"failures": failures,
		}
		if len(res.Warnings) > 0 {
			payload["warnings"] = res.Warnings
		}
		return a.writeJSON(payload)
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(a.stderr, "warning: %s\n", w)
	}
	return finishBatch(a.stdout, a.stderr, "cli.removed_skills", res.Removed, res.Failures)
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

	svc, err := a.service()
	if err != nil {
		return err
	}
	rec, err := svc.RenameSkill(pos[0], pos[1])
	if err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{
			"id":   "id:" + rec.EffectiveStorageName(),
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
