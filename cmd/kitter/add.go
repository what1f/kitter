package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

func (a *appCtx) cmdAdd(args []string) error {
	if len(args) == 0 || (len(args) == 1 && wantsHelp(args)) {
		fmt.Fprint(a.stdout, `Usage:
  kitter add local <path> [--copy] [--skill <name>...] [--group <group>]
  kitter add git <repo|url> [--skill <name>...] [--group <group>]
  kitter add github <owner/repo> [--skill <name>...] [--group <group>]
  kitter add npx <repository> [--skill <name>...] [--group <group>]
  kitter add claude <plugin> [--skill <name>...] [--group <group>]
  kitter add <local-path|git-url> [--copy] [--skill <name>...] [--group <group>]
`)
		if wantsHelp(args) {
			return errHelpRequested
		}
		return fmt.Errorf("missing source for `kitter add`")
	}

	kind := args[0]
	rest := args[1:]
	switch kind {
	case "local", "git", "github", "npx", "claude":
	default:
		rest = args
		kind = "auto"
	}

	var copyMode bool
	var selectedSkills []string
	var groupName string
	jsonOut := a.jsonOut

	p := newArgParser()
	p.boolFlag("copy", "", &copyMode)
	p.stringSliceFlag("skill", "", &selectedSkills)
	p.stringFlag("group", "", &groupName)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(rest)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter add [local|git|github|npx|claude] <source> [--copy] [--skill <name>...] [--group <group>]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("expected exactly one source path or URL")
	}
	target := pos[0]

	if kind == "auto" {
		if _, statErr := os.Stat(target); statErr == nil {
			kind = "local"
		} else {
			kind = "git"
		}
	}

	lib, err := a.library()
	if err != nil {
		return err
	}
	reg, err := a.registry()
	if err != nil {
		return err
	}

	mode := domain.LocalInstallLink
	if copyMode {
		mode = domain.LocalInstallCopy
	}

	var summary source.ImportSummary
	switch kind {
	case "local":
		summary, err = source.ImportLocal(lib, target, selectedSkills, groupName, mode)
		if err != nil {
			return err
		}
	case "git", "github":
		scan, err := source.ScanGit(a.ctx, target, reg)
		if err != nil {
			return err
		}
		defer scan.Close()
		summary, err = scan.ImportSelected(lib, selectedSkills, groupName, domain.LocalInstallCopy)
		if err != nil {
			return err
		}
	case "npx":
		scan, err := source.ScanNpx(a.ctx, target, reg)
		if err != nil {
			return err
		}
		defer scan.Close()
		summary, err = scan.ImportSelected(lib, selectedSkills, groupName, domain.LocalInstallCopy)
		if err != nil {
			return err
		}
	case "claude":
		scan, err := source.ScanClaude(a.ctx, target)
		if err != nil {
			return err
		}
		defer scan.Close()
		summary, err = scan.ImportSelected(lib, selectedSkills, groupName, domain.LocalInstallCopy)
		if err != nil {
			return err
		}
	}

	if jsonOut {
		return a.writeJSON(map[string]any{
			"added":   summary.Added,
			"skipped": summary.Skipped,
		})
	}
	fmt.Fprintln(a.stdout, i18n.T("cli.import_summary", "added", summary.Added, "skipped", summary.Skipped))
	return nil
}
