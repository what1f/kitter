package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/core/updater"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// Version is the CLI semantic version; override at link time via:
// go build -ldflags "-X main.Version=2.0.0" ./cmd/kitter
var Version = "2.0.0"

// appCtx holds lazy-initialized CLI services for a single invocation.
type appCtx struct {
	ctx      context.Context
	stdout   io.Writer
	stderr   io.Writer
	stdin    io.Reader
	jsonOut  bool
	dataDir  string
	agentReg *agent.Registry
	lib      *library.Library
}

func newAppCtx(ctx context.Context, jsonOut bool) *appCtx {
	return &appCtx{
		ctx:     ctx,
		stdout:  os.Stdout,
		stderr:  os.Stderr,
		stdin:   os.Stdin,
		jsonOut: jsonOut,
		dataDir: config.CurrentDataDir(),
	}
}

func (a *appCtx) registry() (*agent.Registry, error) {
	if a.agentReg != nil {
		return a.agentReg, nil
	}
	reg, err := agent.Load(a.ctx, a.dataDir)
	if err != nil {
		return nil, err
	}
	a.agentReg = reg
	return reg, nil
}

func (a *appCtx) warnPluginDiagnostics() {
	if a.agentReg == nil || len(a.agentReg.Diagnostics()) == 0 {
		return
	}
	fmt.Fprintln(a.stderr, i18n.T("cli.plugin_warning"))
}

func (a *appCtx) library() (*library.Library, error) {
	if a.lib != nil {
		return a.lib, nil
	}
	reg, err := a.registry()
	if err != nil {
		return nil, err
	}
	lib, err := library.OpenWithAgents(a.dataDir, reg)
	if err != nil {
		return nil, err
	}
	a.lib = lib
	return lib, nil
}

func (a *appCtx) presetStore() (*preset.Store, error) {
	reg, err := a.registry()
	if err != nil {
		return nil, err
	}
	home, _ := platform.UserHome()
	store, err := preset.Open(a.dataDir, reg, &cliSkillLinker{reg: reg, home: home})
	if err != nil {
		return nil, err
	}
	if home != "" {
		store.WithHomeDir(home)
	}
	return store, nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, i18n.T("cli.error", "error", err.Error()))
		os.Exit(1)
	}
}

func run(rawArgs []string) error {
	_, _ = platform.EnsureValidTempDir()
	if exe, err := os.Executable(); err == nil && exe != "" {
		updater.CleanupPrevious(exe)
	}

	if cfg, err := config.Load(); err == nil {
		i18n.SetLanguage(cfg.Language)
	} else {
		i18n.SetLanguage(i18n.DetectSystemLanguage())
	}

	args, jsonOut, showVersion, showHelp := extractGlobalFlags(rawArgs)
	if showVersion {
		fmt.Printf("kitter %s\n", Version)
		return nil
	}
	if showHelp || len(args) == 0 {
		printRootHelp(os.Stdout)
		return nil
	}

	app := newAppCtx(context.Background(), jsonOut)
	cmd := args[0]
	sub := args[1:]

	err := dispatch(app, cmd, sub)
	if errors.Is(err, errHelpRequested) {
		return nil
	}
	return err
}

func dispatch(app *appCtx, cmd string, args []string) error {
	switch cmd {
	// Skill repository
	case "list", "ls":
		return app.cmdList(args)
	case "show":
		return app.cmdShow(args)
	case "files":
		return app.cmdFiles(args)
	case "read":
		return app.cmdRead(args)
	case "add":
		return app.cmdAdd(args)
	case "remove", "rm":
		return app.cmdRemove(args)
	case "rename", "mv":
		return app.cmdRename(args)
	case "describe":
		return app.cmdDescribe(args)
	case "trigger":
		return app.cmdTrigger(args)
	case "check":
		return app.cmdCheck(args)
	case "update":
		return app.cmdUpdate(args)

	// Install & projects
	case "install":
		return app.cmdInstall(args)
	case "uninstall":
		return app.cmdUninstall(args)
	case "projects":
		return app.cmdProjects(args)
	case "project":
		return app.cmdProject(args)
	case "effective":
		return app.cmdEffective(args)
	case "adopt":
		return app.cmdAdopt(args)

	// Groups & tags
	case "group":
		return app.cmdGroup(args)
	case "tag":
		return app.cmdTag(args)

	// Presets
	case "preset":
		return app.cmdPreset(args)

	// Extensions
	case "agents":
		return app.cmdAgents(args)
	case "theme":
		return app.cmdTheme(args)

	// Self-update & data directory
	case "self-update":
		return app.cmdSelfUpdate(args)
	case "location", "data":
		return app.cmdLocation(args)
	case "library":
		return app.cmdLibrary(args)

	case "help":
		printRootHelp(app.stdout)
		return nil
	default:
		return fmt.Errorf("unknown command %q (run `kitter --help` for usage)", cmd)
	}
}

func printRootHelp(w io.Writer) {
	fmt.Fprint(w, `kitter - Manage Agent Skills across projects

Usage:
  kitter [global options] <command> [options]

Global Options:
  --json                 Output JSON where supported
  -V, --version          Print version
  -h, --help             Show help

Skill Repository:
  list                   List skills saved in Kitter
  show <skill>           Show one skill by name or ID
  files <skill>          List files in a skill
  read <skill> <path>    Read one file from a skill
  add                    Add skills from local, git/github, npx, or claude sources
  remove <skill>...      Remove skills from Kitter and managed installations
  rename <skill> <name>  Rename a skill in the library
  describe <skill> ...   Set or reset a skill's display description
  trigger <skill> ...    Inspect or set a skill's trigger mode (follow|manual|auto)
  check                  Check managed skills for updates
  update                 Update selected skills or --all

Install & Projects:
  install <skill>...     Install skills into a project or --global scope
  uninstall ...          Remove skill installations from a project or --global scope
  projects               List remembered projects
  project <path>         Inspect direct and effective skills for a project
  effective              Inspect effective skills and context token estimates
  adopt                  Scan and adopt existing unmanaged skill installations

Organization & Presets:
  group                  Manage skill groups (list|create|rename|delete|assign|clear)
  tag                    Manage hierarchical tags (list|create|rename|delete|assign|unassign|move)
  preset                 Manage skill & instruction presets

Extensions & Maintenance:
  agents                 Manage agent plugins (list|add|remove|update|enable|disable|move|check)
  theme                  Manage desktop themes (list|create|check|use|show|icons|add|remove)
  self-update            Check for or install the latest Kitter CLI release
  location               Show or move Kitter's data directory (alias: data)
  library                Show Kitter's skill library path
`)
}
