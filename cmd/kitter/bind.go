package main

import (
	"errors"
	"fmt"
	"io"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

type bindOutput struct {
	ID              string             `json:"id"`
	Name            string             `json:"name"`
	Origin          domain.SkillOrigin `json:"origin"`
	UpdateAvailable bool               `json:"update_available"`
	MatchedSubpath  string             `json:"matched_subpath"`
}

func (a *appCtx) cmdBind(args []string) error {
	var ref, subpath, skillName string
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("ref", "", &ref)
	p.stringFlag("subpath", "", &subpath)
	p.stringFlag("skill", "", &skillName)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		printBindHelp(a.stdout)
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) == 0 && len(args) == 0 {
		printBindHelp(a.stdout)
		return fmt.Errorf("missing skill and repository for `kitter bind`: %w", domain.ErrInvalidArgument)
	}
	if len(pos) != 2 {
		return fmt.Errorf("usage: kitter bind <skill> <repo> [--ref <branch>] [--subpath <path>] [--skill <name>] [--json]: %w", domain.ErrInvalidArgument)
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	res, err := svc.BindGitRepo(a.ctx, pos[0], core.BindGitRequest{
		RepoURL:   pos[1],
		Ref:       ref,
		Subpath:   subpath,
		SkillName: skillName,
	})
	if err != nil {
		return err
	}

	if jsonOut {
		return a.writeJSON(bindOutput{
			ID:              "id:" + res.Record.EffectiveStorageName(),
			Name:            res.Record.Name,
			Origin:          res.Record.Origin,
			UpdateAvailable: res.Record.UpdateAvailable,
			MatchedSubpath:  res.MatchedSubpath,
		})
	}

	source := skillOriginSummary(res.Record.Origin)
	if res.Record.UpdateAvailable {
		fmt.Fprintln(a.stdout, i18n.T("cli.bind_bound_update", "name", res.Record.Name, "source", source))
	} else {
		fmt.Fprintln(a.stdout, i18n.T("cli.bind_bound_current", "name", res.Record.Name, "source", source))
	}
	return nil
}

func printBindHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  kitter bind <skill> <repo> [--ref <branch>] [--subpath <path>] [--skill <name>] [--json]

Bind a locally installed skill (local, unknown, or local/existing/archive source)
to an upstream Git repository so `+"`kitter check`"+` and `+"`kitter update`"+` can track it.
Existing local skill files are never overwritten.
`)
}
