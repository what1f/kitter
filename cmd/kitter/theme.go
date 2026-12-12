package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/theme"
	"github.com/what1f/kitter/internal/i18n"
)

type themeListOutput struct {
	Active string              `json:"active"`
	Dir    string              `json:"dir"`
	Themes []themeOutputItem   `json:"themes"`
	Errors []themeErrorOutput  `json:"errors"`
}

type themeOutputItem struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Builtin bool    `json:"builtin"`
	Path    *string `json:"path"`
	Active  bool    `json:"active"`
}

type themeErrorOutput struct {
	ID    string `json:"id"`
	Path  string `json:"path"`
	Error string `json:"error"`
}

type themeCheckOutput struct {
	ID          string                   `json:"id"`
	Error       *string                  `json:"error"`
	Problems    []string                 `json:"problems"`
	Diagnostics []domain.ThemeDiagnostic `json:"diagnostics"`
	Icons       map[string]string        `json:"icons"`
	Fonts       []string                 `json:"fonts"`
}

type themeIconOutput struct {
	Name  string  `json:"name"`
	Path  *string `json:"path"`
	Color bool    `json:"color"`
}

func (a *appCtx) cmdTheme(args []string) error {
	if len(args) == 0 {
		return a.cmdThemeList(nil)
	}
	if strings.HasPrefix(args[0], "-") {
		if wantsHelp(args) {
			printThemeHelp(a.stdout)
			return errHelpRequested
		}
		return a.cmdThemeList(args)
	}

	action := args[0]
	rest := args[1:]
	switch action {
	case "list", "ls":
		return a.cmdThemeList(rest)
	case "show":
		return a.cmdThemeShow(rest)
	case "check":
		return a.cmdThemeCheck(rest)
	case "use":
		return a.cmdThemeUse(rest)
	case "create":
		return a.cmdThemeCreate(rest)
	case "add":
		return a.cmdThemeAdd(rest)
	case "remove", "rm":
		return a.cmdThemeRemove(rest)
	case "icons":
		return a.cmdThemeIcons(rest)
	default:
		return fmt.Errorf("unknown theme subcommand %q", action)
	}
}

func printThemeHelp(w interface{ Write([]byte) (int, error) }) {
	fmt.Fprint(w, `Usage:
  kitter theme [list] [--json]
  kitter theme show <id>
  kitter theme check <id|path> [--json]
  kitter theme use <id>
  kitter theme create <id> [--from <id>] [--name <name>]
  kitter theme add <path> [--id <id>] [--force] [--json]
  kitter theme remove <id>
  kitter theme icons [--theme <id>] [--json]
`)
}

func (a *appCtx) cmdThemeList(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		printThemeHelp(a.stdout)
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(pos, " "))
	}

	cfg, err := config.LoadFrom(a.dataDir)
	if err != nil {
		return err
	}
	entries, err := theme.List(a.dataDir)
	if err != nil {
		return err
	}

	active := theme.Standard
	for _, e := range entries {
		if e.ID == cfg.ThemeStyle {
			active = e.ID
			break
		}
	}

	items := make([]themeOutputItem, 0, len(entries))
	for _, e := range entries {
		var pPtr *string
		if e.Path != "" {
			v := e.Path
			pPtr = &v
		}
		items = append(items, themeOutputItem{
			ID:      e.ID,
			Name:    e.Name,
			Builtin: e.Builtin,
			Path:    pPtr,
			Active:  e.ID == active,
		})
	}

	out := themeListOutput{
		Active: active,
		Dir:    theme.ThemesDir(a.dataDir),
		Themes: items,
		Errors: []themeErrorOutput{},
	}
	if jsonOut {
		return a.writeJSON(out)
	}
	fmt.Fprintln(a.stdout, i18n.T("cli.theme_directory", "path", out.Dir))
	for _, item := range out.Themes {
		marker := " "
		if item.Active {
			marker = "*"
		}
		fmt.Fprintf(a.stdout, "%s %-24s %s\n", marker, item.ID, item.Name)
	}
	return nil
}

func (a *appCtx) cmdThemeShow(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter theme show <id>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter theme show <id>")
	}
	text, err := theme.ShowJSON(a.dataDir, pos[0])
	if err != nil {
		return err
	}
	fmt.Fprint(a.stdout, text)
	if !strings.HasSuffix(text, "\n") {
		fmt.Fprintln(a.stdout)
	}
	return nil
}

func (a *appCtx) cmdThemeCheck(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter theme check <id|path> [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter theme check <id|path> [--json]")
	}

	resolved, diags, checkErr := theme.Check(a.dataDir, pos[0])
	problems := make([]string, 0, len(diags))
	for _, d := range diags {
		if d.Key != "" {
			problems = append(problems, fmt.Sprintf("[%s] %s: %s", d.Severity, d.Key, d.Message))
		} else {
			problems = append(problems, fmt.Sprintf("[%s] %s", d.Severity, d.Message))
		}
	}
	if diags == nil {
		diags = []domain.ThemeDiagnostic{}
	}

	icons := map[string]string{}
	fonts := []string{}
	themeID := pos[0]
	if resolved != nil {
		themeID = resolved.ID
		for name, ov := range resolved.Icons {
			icons[name] = ov.FilePath
		}
		if len(resolved.FontFiles) > 0 {
			fonts = append(fonts, resolved.FontFiles...)
		}
	}

	var errPtr *string
	if checkErr != nil {
		s := checkErr.Error()
		errPtr = &s
	}

	if jsonOut {
		if err := a.writeJSON(themeCheckOutput{
			ID:          themeID,
			Error:       errPtr,
			Problems:    problems,
			Diagnostics: diags,
			Icons:       icons,
			Fonts:       fonts,
		}); err != nil {
			return err
		}
		return checkErr
	}

	for _, prob := range problems {
		fmt.Fprintln(a.stdout, prob)
	}
	if checkErr == nil && len(problems) == 0 {
		fmt.Fprintln(a.stdout, i18n.T("cli.theme_no_problems"))
	}
	return checkErr
}

func (a *appCtx) cmdThemeUse(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter theme use <id>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter theme use <id>")
	}

	resolved, err := theme.Load(a.dataDir, pos[0])
	if err != nil {
		return err
	}
	cfg, err := config.LoadFrom(a.dataDir)
	if err != nil {
		return err
	}
	cfg.ThemeStyle = resolved.ID
	if err := config.SaveTo(a.dataDir, cfg); err != nil {
		return err
	}
	fmt.Fprintln(a.stdout, i18n.T("cli.theme_applied", "name", resolved.Name))
	return nil
}

func (a *appCtx) cmdThemeCreate(args []string) error {
	fromID := theme.Standard
	var name string
	p := newArgParser()
	p.stringFlag("from", "", &fromID)
	p.stringFlag("name", "", &name)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter theme create <id> [--from <id>] [--name <name>]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter theme create <id> [--from <id>] [--name <name>]")
	}

	dir, err := theme.CreateFrom(a.dataDir, pos[0], name, fromID)
	if err != nil {
		return err
	}
	fmt.Fprintln(a.stdout, dir)
	return nil
}

func (a *appCtx) cmdThemeAdd(args []string) error {
	var idOverride string
	var force bool
	jsonOut := a.jsonOut
	p := newArgParser()
	p.stringFlag("id", "", &idOverride)
	p.boolFlag("force", "", &force)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter theme add <path> [--id <id>] [--force] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter theme add <path> [--id <id>] [--force] [--json]")
	}

	entry, diags, err := theme.Add(a.dataDir, pos[0], idOverride, force)
	if err != nil {
		return err
	}
	if jsonOut {
		if diags == nil {
			diags = []domain.ThemeDiagnostic{}
		}
		return a.writeJSON(map[string]any{
			"theme":       entry,
			"diagnostics": diags,
		})
	}
	for _, d := range diags {
		fmt.Fprintf(a.stderr, "[%s] %s\n", d.Severity, d.Message)
	}
	fmt.Fprintln(a.stdout, entry.Path)
	return nil
}

func (a *appCtx) cmdThemeRemove(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter theme remove <id>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter theme remove <id>")
	}

	if err := theme.Remove(a.dataDir, pos[0]); err != nil {
		return err
	}
	cfg, err := config.LoadFrom(a.dataDir)
	if err == nil && cfg.ThemeStyle == pos[0] {
		cfg.ThemeStyle = theme.Standard
		_ = config.SaveTo(a.dataDir, cfg)
	}
	fmt.Fprintln(a.stdout, i18n.T("cli.theme_removed", "id", pos[0]))
	return nil
}

func (a *appCtx) cmdThemeIcons(args []string) error {
	var themeID string
	jsonOut := a.jsonOut
	p := newArgParser()
	p.stringFlag("theme", "", &themeID)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter theme icons [--theme <id>] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(pos, " "))
	}

	entries, err := theme.ListIcons(a.dataDir, themeID)
	if err != nil {
		return err
	}
	out := make([]themeIconOutput, 0, len(entries))
	for _, e := range entries {
		var pPtr *string
		if e.FilePath != "" {
			v := e.FilePath
			pPtr = &v
		}
		out = append(out, themeIconOutput{
			Name:  e.Name,
			Path:  pPtr,
			Color: e.Color,
		})
	}
	if jsonOut {
		return a.writeJSON(out)
	}
	for _, icon := range out {
		if icon.Path != nil {
			fmt.Fprintf(a.stdout, "* %-16s %s\n", icon.Name, *icon.Path)
		} else {
			fmt.Fprintf(a.stdout, "  %s\n", icon.Name)
		}
	}
	return nil
}
