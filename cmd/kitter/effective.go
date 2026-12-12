package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/what1f/kitter/internal/core/effective"
	"github.com/what1f/kitter/internal/core/project"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

type projectOutput struct {
	Path                string                        `json:"path"`
	DirectInstallations []domain.ProjectSkill         `json:"direct_installations"`
	Agents              []domain.AgentContextEstimate `json:"agents"`
}

type effectiveOutput struct {
	Scope       string                        `json:"scope"`
	Path        string                        `json:"path"`
	Agents      []domain.AgentContextEstimate `json:"agents"`
	Diagnostics []domain.PluginDiagnostic     `json:"diagnostics,omitempty"`
}

func (a *appCtx) cmdProject(args []string) error {
	var agentFilter string
	var viewArg string
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("agent", "", &agentFilter)
	p.stringFlag("view", "", &viewArg)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter project <path> [--agent <id>] [--view all|skills|plugins] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter project <path> [--agent <id>] [--view all|skills|plugins] [--json]")
	}

	projDir, err := canonicalProject(pos[0])
	if err != nil {
		return err
	}
	srcFilter, err := parseSourceFilter(viewArg)
	if err != nil {
		return err
	}

	reg, err := a.registry()
	if err != nil {
		return err
	}
	lib, err := a.library()
	if err != nil {
		return err
	}
	var agentIDs []string
	if strings.TrimSpace(agentFilter) != "" {
		id, err := parseAgentID(reg, agentFilter)
		if err != nil {
			return err
		}
		agentIDs = []string{string(id)}
	}

	home, _ := platform.UserHome()
	direct, err := project.List(a.ctx, reg, projDir, lib.LibraryDir())
	if err != nil {
		return err
	}
	if direct == nil {
		direct = []domain.ProjectSkill{}
	}

	eng := effective.New(reg)
	evalRes, err := eng.Evaluate(a.ctx, effective.EvalOptions{
		HomeDir:      home,
		ProjectDir:   projDir,
		LibraryDir:   lib.LibraryDir(),
		View:         effective.ViewAll,
		SourceFilter: srcFilter,
		AgentIDs:     agentIDs,
		Parallel:     true,
	})
	if err != nil {
		return err
	}

	out := projectOutput{
		Path:                projDir,
		DirectInstallations: direct,
		Agents:              nonNilEstimates(evalRes.Estimates),
	}
	if jsonOut {
		return a.writeJSON(out)
	}
	a.warnPluginDiagnostics()
	fmt.Fprintln(a.stdout, i18n.T("cli.project", "path", projDir))
	fmt.Fprintln(a.stdout, i18n.T("cli.direct_installations", "count", len(direct)))
	for _, skill := range direct {
		for _, inst := range skill.Installations {
			kind := i18n.T("cli.external")
			if inst.Managed {
				kind = i18n.T("cli.managed")
			}
			fmt.Fprintf(a.stdout, "  %-24s %-16s %-10s %s\n", skill.Name, inst.Target, kind, inst.Path)
		}
	}
	printEffective(a.stdout, out.Agents)
	return nil
}

func (a *appCtx) cmdEffective(args []string) error {
	var projectPath string
	var globalScope bool
	var agentFilters []string
	var viewArg string
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("project", "", &projectPath)
	p.boolFlag("global", "g", &globalScope)
	p.stringSliceFlag("agent", "", &agentFilters)
	p.stringFlag("view", "", &viewArg)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter effective [--project <dir> | --global] [--agent <id>...] [--view all|skills|plugins] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(pos[1:], " "))
	}
	if len(pos) == 1 {
		if projectPath != "" {
			return fmt.Errorf("specify project either positionally or with --project")
		}
		projectPath = pos[0]
	}
	if globalScope && projectPath != "" {
		return fmt.Errorf("cannot combine --global with --project")
	}

	srcFilter, err := parseSourceFilter(viewArg)
	if err != nil {
		return err
	}

	reg, err := a.registry()
	if err != nil {
		return err
	}
	lib, err := a.library()
	if err != nil {
		return err
	}

	var agentIDs []string
	for _, raw := range agentFilters {
		id, err := parseAgentID(reg, raw)
		if err != nil {
			return err
		}
		agentIDs = append(agentIDs, string(id))
	}

	home, err := platform.UserHome()
	if err != nil {
		return err
	}

	opts := effective.EvalOptions{
		HomeDir:      home,
		LibraryDir:   lib.LibraryDir(),
		SourceFilter: srcFilter,
		AgentIDs:     agentIDs,
		Parallel:     true,
	}

	scope := "project"
	displayPath := ""
	if globalScope {
		scope = "global"
		displayPath = home
		opts.View = effective.ViewGlobal
	} else {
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
		displayPath = projDir
		opts.ProjectDir = projDir
		opts.View = effective.ViewAll
	}

	eng := effective.New(reg)
	evalRes, err := eng.Evaluate(a.ctx, opts)
	if err != nil {
		return err
	}

	estimates := nonNilEstimates(evalRes.Estimates)
	if jsonOut {
		return a.writeJSON(effectiveOutput{
			Scope:       scope,
			Path:        displayPath,
			Agents:      estimates,
			Diagnostics: evalRes.Diagnostics,
		})
	}
	a.warnPluginDiagnostics()
	fmt.Fprintln(a.stdout, i18n.T("cli.project", "path", displayPath))
	printEffective(a.stdout, estimates)
	return nil
}

func parseSourceFilter(raw string) (effective.SourceFilter, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "all":
		return effective.SourceAll, nil
	case "skills":
		return effective.SourceSkills, nil
	case "plugins":
		return effective.SourcePlugins, nil
	default:
		return "", fmt.Errorf("invalid --view value %q (expected: all, skills, plugins)", raw)
	}
}

func nonNilEstimates(in []domain.AgentContextEstimate) []domain.AgentContextEstimate {
	if in == nil {
		return []domain.AgentContextEstimate{}
	}
	for i := range in {
		if in[i].Skills == nil {
			in[i].Skills = []domain.EffectiveSkill{}
		}
	}
	return in
}

func printEffective(w io.Writer, estimates []domain.AgentContextEstimate) {
	fmt.Fprintln(w, i18n.T("cli.agents"))
	for _, est := range estimates {
		name := est.AgentName
		if name == "" {
			name = string(est.AgentID)
		}
		fmt.Fprintln(w, i18n.T(
			"cli.agent_summary",
			"agent", name,
			"discovered", len(est.Skills),
			"visible", est.IncludedCount,
			"tokens", est.EstimatedTokens,
		))
	}
}
