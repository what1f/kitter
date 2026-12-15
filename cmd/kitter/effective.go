package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/core/effective"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

type projectOutput struct {
	Path                string                `json:"path"`
	DirectInstallations []domain.ProjectSkill `json:"direct_installations"`
	Agents              []agentEstimateOutput `json:"agents"`
}

type effectiveOutput struct {
	Scope       string                    `json:"scope"`
	Path        string                    `json:"path"`
	Agents      []agentEstimateOutput     `json:"agents"`
	Diagnostics []domain.PluginDiagnostic `json:"diagnostics,omitempty"`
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

	srcFilter, err := parseSourceFilter(viewArg)
	if err != nil {
		return err
	}

	svc, err := a.service()
	if err != nil {
		return err
	}
	var agentIDs []string
	if strings.TrimSpace(agentFilter) != "" {
		id, err := svc.ParseAgentID(agentFilter)
		if err != nil {
			return err
		}
		agentIDs = []string{string(id)}
	}

	insp, err := svc.InspectProject(a.ctx, pos[0], agentIDs, srcFilter)
	if err != nil {
		return err
	}

	if jsonOut {
		return a.writeJSON(projectOutput{
			Path:                insp.Path,
			DirectInstallations: insp.DirectInstallations,
			Agents:              toAgentEstimateOutputs(insp.Estimates),
		})
	}
	a.warnPluginDiagnostics()
	fmt.Fprintln(a.stdout, i18n.T("cli.project", "path", insp.Path))
	fmt.Fprintln(a.stdout, i18n.T("cli.direct_installations", "count", len(insp.DirectInstallations)))
	for _, skill := range insp.DirectInstallations {
		for _, inst := range skill.Installations {
			kind := i18n.T("cli.external")
			if inst.Managed {
				kind = i18n.T("cli.managed")
			}
			fmt.Fprintf(a.stdout, "  %-24s %-16s %-10s %s\n", skill.Name, inst.Target, kind, inst.Path)
		}
	}
	printEffective(a.stdout, insp.Estimates)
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

	svc, err := a.service()
	if err != nil {
		return err
	}

	var agentIDs []string
	for _, raw := range agentFilters {
		id, err := svc.ParseAgentID(raw)
		if err != nil {
			return err
		}
		agentIDs = append(agentIDs, string(id))
	}

	opts := effective.EvalOptions{
		SourceFilter: srcFilter,
		AgentIDs:     agentIDs,
		Parallel:     true,
	}

	scope := "project"
	displayPath := ""
	if globalScope {
		scope = "global"
		displayPath = svc.HomeDir()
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

	evalRes, err := svc.EvaluateEffective(a.ctx, opts)
	if err != nil {
		return err
	}

	estimates := nonNilEstimates(evalRes.Estimates)
	if jsonOut {
		return a.writeJSON(effectiveOutput{
			Scope:       scope,
			Path:        displayPath,
			Agents:      toAgentEstimateOutputs(estimates),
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
	type groupedSkill struct {
		name   string
		scope  domain.RootScope
		path   string
		agents []string
	}
	grouped := map[string]*groupedSkill{}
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
		for _, sk := range est.Skills {
			key := sk.Name + "\x00" + sk.File
			entry, ok := grouped[key]
			if !ok {
				entry = &groupedSkill{name: sk.Name, scope: sk.Scope, path: sk.File}
				grouped[key] = entry
			}
			entry.agents = append(entry.agents, string(est.AgentID))
		}
	}
	if len(grouped) > 0 {
		list := make([]*groupedSkill, 0, len(grouped))
		for _, g := range grouped {
			list = append(list, g)
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].name != list[j].name {
				return list[i].name < list[j].name
			}
			return list[i].path < list[j].path
		})
		fmt.Fprintln(w, i18n.T("cli.effective_skills", "count", len(list)))
		for _, g := range list {
			fmt.Fprintf(w, "  %-24s %-12s %-28s %s\n", g.name, g.scope, strings.Join(g.agents, ","), g.path)
		}
	}
}
