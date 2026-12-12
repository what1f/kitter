package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/what1f/kitter/internal/core/effective"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

type agentOutput struct {
	ID      domain.AgentID            `json:"id"`
	Name    string                    `json:"name"`
	Origin  string                    `json:"origin"`
	Enabled bool                      `json:"enabled"`
	Source  *domain.AgentSourceRecord `json:"source,omitempty"`
}

type diagnosticOutput struct {
	Origin  string  `json:"origin"`
	ID      *string `json:"id"`
	Message string  `json:"message"`
}

type agentsOutput struct {
	Agents      []agentOutput                 `json:"agents"`
	PluginDir   string                        `json:"pluginDir"`
	Diagnostics []diagnosticOutput            `json:"diagnostics"`
	Estimates   []domain.AgentContextEstimate `json:"estimates,omitempty"`
}

func (a *appCtx) cmdAgents(args []string) error {
	if len(args) == 0 {
		return a.cmdAgentsList(nil)
	}
	// If first token is a flag (e.g. `kitter agents --json` or `kitter agents --help`).
	if strings.HasPrefix(args[0], "-") {
		if wantsHelp(args) {
			printAgentsHelp(a.stdout)
			return errHelpRequested
		}
		return a.cmdAgentsList(args)
	}

	action := args[0]
	rest := args[1:]
	switch action {
	case "list", "ls":
		return a.cmdAgentsList(rest)
	case "add":
		return a.cmdAgentsAdd(rest)
	case "remove", "rm":
		return a.cmdAgentsRemove(rest)
	case "update":
		return a.cmdAgentsUpdate(rest)
	case "enable":
		return a.cmdAgentsSetEnabled(rest, true)
	case "disable":
		return a.cmdAgentsSetEnabled(rest, false)
	case "move":
		return a.cmdAgentsMove(rest)
	case "check":
		return a.cmdAgentsCheck(rest)
	default:
		return fmt.Errorf("unknown agents subcommand %q", action)
	}
}

func printAgentsHelp(w interface{ Write([]byte) (int, error) }) {
	fmt.Fprint(w, `Usage:
  kitter agents [list] [--json]
  kitter agents add <source> [--only <id>...]
  kitter agents remove <id>
  kitter agents update [<id>]
  kitter agents enable <id>
  kitter agents disable <id>
  kitter agents move <id> (--before <id> | --after <id>)
  kitter agents check [<file>] [--project <dir>] [--json]
`)
}

func (a *appCtx) cmdAgentsList(args []string) error {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		printAgentsHelp(a.stdout)
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(pos, " "))
	}

	reg, err := a.registry()
	if err != nil {
		return err
	}
	return a.renderAgentsReport(reg, "", nil, nil, jsonOut)
}

func (a *appCtx) cmdAgentsCheck(args []string) error {
	var projectPath string
	jsonOut := a.jsonOut
	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter agents check [<file>] [--project <dir>] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return fmt.Errorf("usage: kitter agents check [<file>] [--project <dir>] [--json]")
	}

	var reg *agent.Registry
	if len(pos) == 1 {
		exec, err := agent.NewExecutor()
		if err != nil {
			return err
		}
		reg, err = agent.Check(a.ctx, exec, a.dataDir, pos[0])
		if err != nil {
			return err
		}
	} else {
		reg, err = a.registry()
		if err != nil {
			return err
		}
	}

	if projectPath == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		projectPath = cwd
	}
	projDir, err := canonicalProject(projectPath)
	if err != nil {
		return err
	}
	home, _ := platform.UserHome()
	libDir := ""
	if lib, err := a.library(); err == nil {
		libDir = lib.LibraryDir()
	}

	eng := effective.New(reg)
	evalRes, err := eng.Evaluate(a.ctx, effective.EvalOptions{
		HomeDir:    home,
		ProjectDir: projDir,
		LibraryDir: libDir,
		View:       effective.ViewAll,
		Parallel:   true,
	})
	if err != nil {
		return err
	}
	return a.renderAgentsReport(reg, projDir, nonNilEstimates(evalRes.Estimates), evalRes.Diagnostics, jsonOut)
}

func (a *appCtx) renderAgentsReport(
	reg *agent.Registry,
	projectDir string,
	estimates []domain.AgentContextEstimate,
	extraDiags []domain.PluginDiagnostic,
	jsonOut bool,
) error {
	settings := reg.Settings()
	var listed []*agent.AgentDef
	if projectDir != "" {
		listed = reg.Agents()
	} else {
		listed = reg.AllAgents()
	}

	allDiags := append([]domain.PluginDiagnostic{}, reg.Diagnostics()...)
	allDiags = append(allDiags, extraDiags...)

	if jsonOut {
		items := make([]agentOutput, 0, len(listed))
		for _, d := range listed {
			var src *domain.AgentSourceRecord
			if rec, ok := settings.Sources[string(d.ID)]; ok {
				cp := rec
				src = &cp
			}
			items = append(items, agentOutput{
				ID:      d.ID,
				Name:    d.Spec.Name,
				Origin:  originName(d.Origin.Kind),
				Enabled: reg.IsEnabled(string(d.ID)),
				Source:  src,
			})
		}
		diags := make([]diagnosticOutput, 0, len(allDiags))
		for _, d := range allDiags {
			var idPtr *string
			if d.AgentID != "" {
				v := d.AgentID
				idPtr = &v
			}
			orig := "builtin"
			if d.File != "" {
				orig = "user"
			}
			diags = append(diags, diagnosticOutput{
				Origin:  orig,
				ID:      idPtr,
				Message: d.Message,
			})
		}
		out := agentsOutput{
			Agents:      items,
			PluginDir:   agent.PluginDir(a.dataDir),
			Diagnostics: diags,
		}
		if projectDir != "" {
			out.Estimates = estimates
		}
		return a.writeJSON(out)
	}

	fmt.Fprintln(a.stdout, i18n.T("cli.plugin_directory", "path", agent.PluginDir(a.dataDir)))
	for _, d := range listed {
		orig := i18n.T("cli.origin_" + originName(d.Origin.Kind))
		disabled := ""
		if !reg.IsEnabled(string(d.ID)) {
			disabled = "  " + i18n.T("agent_manage.disabled")
		}
		fmt.Fprintf(a.stdout, "  %-18s %-20s %s%s\n", d.ID, d.Spec.Name, orig, disabled)
	}
	for _, d := range allDiags {
		orig := d.File
		if orig == "" {
			orig = i18n.T("cli.origin_builtin")
		}
		fmt.Fprintln(a.stdout, i18n.T("cli.plugin_diagnostic", "origin", orig, "id", d.AgentID, "message", d.Message))
	}
	if projectDir != "" {
		fmt.Fprintln(a.stdout, i18n.T("cli.project", "path", projectDir))
		printEffective(a.stdout, estimates)
	}
	return nil
}

func (a *appCtx) cmdAgentsAdd(args []string) error {
	var only []string
	p := newArgParser()
	p.stringSliceFlag("only", "", &only)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter agents add <source> [--only <id>...]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter agents add <source> [--only <id>...]")
	}

	reg, err := a.registry()
	if err != nil {
		return err
	}
	srcInput, err := agent.ParseSource(pos[0])
	if err != nil {
		return err
	}
	fetched, err := agent.Fetch(a.ctx, reg.Executor(), a.dataDir, srcInput)
	if err != nil {
		return err
	}
	defer fetched.Close()

	var ids []string
	if len(only) > 0 {
		ids = only
	} else {
		for _, c := range fetched.Candidates {
			if c.Status == agent.CandidateReady {
				ids = append(ids, c.ID)
			}
		}
	}
	if len(ids) == 0 {
		return fmt.Errorf("no ready agent plugins found in %s", pos[0])
	}
	if err := agent.Add(a.dataDir, fetched, ids); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "Added %d agent plugin(s): %s\n", len(ids), strings.Join(ids, ", "))
	return nil
}

func (a *appCtx) cmdAgentsRemove(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter agents remove <id>")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter agents remove <id>")
	}
	if err := agent.Remove(a.dataDir, pos[0]); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "Removed agent %s\n", pos[0])
	return nil
}

func (a *appCtx) cmdAgentsUpdate(args []string) error {
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter agents update [<id>]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return fmt.Errorf("usage: kitter agents update [<id>]")
	}

	reg, err := a.registry()
	if err != nil {
		return err
	}
	var ids []string
	if len(pos) == 1 {
		ids = []string{pos[0]}
	} else {
		settings, err := agent.ReadSettings(a.dataDir)
		if err != nil {
			return err
		}
		for id := range settings.Sources {
			ids = append(ids, id)
		}
	}

	updated := 0
	var failures []string
	for _, id := range ids {
		changed, err := agent.Refresh(a.ctx, reg.Executor(), a.dataDir, id)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		if changed {
			updated++
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%s", i18n.TN("cli.operations_failed", len(failures), "failures", strings.Join(failures, "; ")))
	}
	fmt.Fprintf(a.stdout, "Updated %d agent plugin(s)\n", updated)
	return nil
}

func (a *appCtx) cmdAgentsSetEnabled(args []string, enabled bool) error {
	verb := "enable"
	if !enabled {
		verb = "disable"
	}
	p := newArgParser()
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintf(a.stdout, "Usage: kitter agents %s <id>\n", verb)
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter agents %s <id>", verb)
	}
	reg, err := a.registry()
	if err != nil {
		return err
	}
	if err := agent.SetEnabled(a.ctx, reg.Executor(), a.dataDir, pos[0], enabled); err != nil {
		return err
	}
	fmt.Fprintf(a.stdout, "%sd agent %s\n", strings.ToUpper(verb[:1])+verb[1:], pos[0])
	return nil
}

func (a *appCtx) cmdAgentsMove(args []string) error {
	var before, after string
	p := newArgParser()
	p.stringFlag("before", "", &before)
	p.stringFlag("after", "", &after)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter agents move <id> (--before <id> | --after <id>)")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 || (before == "" && after == "") || (before != "" && after != "") {
		return fmt.Errorf("usage: kitter agents move <id> (--before <id> | --after <id>)")
	}
	reg, err := a.registry()
	if err != nil {
		return err
	}
	target := before
	isAfter := false
	if after != "" {
		target = after
		isAfter = true
	}
	return agent.Move(a.ctx, reg.Executor(), a.dataDir, pos[0], target, isAfter)
}
