package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/core/updater"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// Version is the CLI semantic version; override at link time via:
// go build -ldflags "-X main.Version=2.1.2" ./cmd/kitter
var Version = "2.1.2"

// appCtx holds the thin CLI context delegating all business operations to the unified core.Service.
type appCtx struct {
	ctx     context.Context
	stdout  io.Writer
	stderr  io.Writer
	stdin   io.Reader
	jsonOut bool
	dataDir string
	svc     *core.Service
}

func newAppCtx(ctx context.Context, jsonOut bool, dataDir string) *appCtx {
	if dataDir == "" {
		dataDir = config.CurrentDataDir()
	}
	return &appCtx{
		ctx:     ctx,
		stdout:  os.Stdout,
		stderr:  os.Stderr,
		stdin:   os.Stdin,
		jsonOut: jsonOut,
		dataDir: dataDir,
	}
}

func (a *appCtx) service() (*core.Service, error) {
	if a.svc != nil {
		return a.svc, nil
	}
	svc, err := core.Open(
		a.dataDir,
		core.WithDefaultDataDir(platform.DefaultDataDir()),
		core.WithCurrentVersion(Version),
	)
	if err != nil {
		return nil, err
	}
	a.svc = svc
	return svc, nil
}

func (a *appCtx) registry() (*agent.Registry, error) {
	svc, err := a.service()
	if err != nil {
		return nil, err
	}
	return svc.AgentRegistry(), nil
}

func (a *appCtx) warnPluginDiagnostics() {
	if a.svc == nil {
		return
	}
	reg := a.svc.AgentRegistry()
	if reg == nil || len(reg.Diagnostics()) == 0 {
		return
	}
	fmt.Fprintln(a.stderr, i18n.T("cli.plugin_warning"))
}

func (a *appCtx) library() (*library.Library, error) {
	svc, err := a.service()
	if err != nil {
		return nil, err
	}
	return svc.Library(), nil
}

func (a *appCtx) presetStore() (*preset.Store, error) {
	svc, err := a.service()
	if err != nil {
		return nil, err
	}
	return svc.PresetStore(), nil
}

func main() {
	if jsonOut, err := run(os.Args[1:]); err != nil {
		WriteCLIError(os.Stderr, jsonOut, err)
		os.Exit(1)
	}
}

func run(rawArgs []string) (bool, error) {
	_, _ = platform.EnsureValidTempDir()
	if exe, err := os.Executable(); err == nil && exe != "" {
		updater.CleanupPrevious(exe)
	}

	if cfg, err := config.Load(); err == nil {
		platform.SetNetworkProxy(cfg.NetworkProxy)
		i18n.SetLanguage(cfg.Language)
	} else {
		i18n.SetLanguage(i18n.DetectSystemLanguage())
	}

	args, gf, err := extractGlobalFlags(rawArgs)
	if err != nil {
		return gf.jsonOut || hasJSONFlag(rawArgs), err
	}
	if gf.showVersion {
		fmt.Printf("kitter %s\n", Version)
		return gf.jsonOut, nil
	}
	if gf.showHelp || len(args) == 0 {
		printRootHelp(os.Stdout)
		return gf.jsonOut, nil
	}

	dataDir := config.CurrentDataDir()
	if gf.hasSkillsRoot {
		extDataDir, _, err := ResolveExternalSkillsRoot(dataDir, gf.skillsRoot)
		if err != nil {
			return gf.jsonOut, err
		}
		dataDir = extDataDir
	}

	app := newAppCtx(context.Background(), gf.jsonOut, dataDir)
	cmd := args[0]
	sub := args[1:]

	err = dispatch(app, cmd, sub)
	if errors.Is(err, errHelpRequested) {
		return gf.jsonOut, nil
	}
	return gf.jsonOut, err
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
	case "rename":
		return app.cmdRename(args)
	case "describe":
		return app.cmdDescribe(args)
	case "trigger":
		return app.cmdTrigger(args)
	case "check":
		return app.cmdCheck(args)
	case "rescan":
		return app.cmdRescan(args)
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

	// Organization & presets
	case "group":
		return app.cmdGroup(args)
	case "tag":
		return app.cmdTag(args)
	case "preset":
		return app.cmdPreset(args)

	// Extensions & maintenance
	case "sources", "source":
		return app.cmdSources(args)
	case "sync":
		return app.cmdSync(args)
	case "agents":
		return app.cmdAgents(args)
	case "theme":
		return app.cmdTheme(args)
	case "self-update":
		return app.cmdSelfUpdate(args)
	case "location", "data":
		return app.cmdLocation(args)
	case "library":
		return app.cmdLibrary(args)

	case "help":
		if len(args) == 0 {
			printRootHelp(app.stdout)
			return nil
		}
		return dispatch(app, args[0], append(args[1:], "--help"))
	default:
		return fmt.Errorf("unknown command %q (run `kitter --help` for usage): %w", cmd, domain.ErrInvalidArgument)
	}
}

func printRootHelp(w io.Writer) {
	fmt.Fprint(w, `kitter - Manage Agent Skills across projects

Usage:
  kitter [global options] <command> [options]

Global Options:
  --skills-root <path>   Use an external skills directory with isolated Kitter state
  --json                 Output JSON where supported
  -V, --version          Print version
  -h, --help             Show help

Skill Repository:
  list                   List skills saved in Kitter
  show <skill>           Show one skill by name or ID
  files <skill>          List files in a skill
  read <skill> <path>    Read one file from a skill
  add                    Add skills via Source plugins (git, local, archive, claude, existing)
  remove <skill>...      Remove skills from Kitter and managed installations
  rename <skill> <name>  Rename a skill in the library
  describe <skill> ...   Set or reset a skill's display description
  trigger <skill> ...    Inspect or set a skill's trigger mode (follow|manual|auto)
  check                  Check managed skills for updates
  rescan                 Rescan tracked sources for newly added skills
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
  sources                Manage skill source plugins (list|enable|disable|add|remove|reorder|reload)
  sync                   Sync & back up skills (status|plugins|connect|now|snapshot|versions|restore|conflicts|resolve|auto|device)
  agents                 Manage agent plugins (list|add|remove|update|enable|disable|move|check)
  theme                  Manage desktop themes (list|create|check|use|show|icons|add|remove)
  self-update            Check for or install the latest Kitter CLI release
  location               Show or move Kitter's data directory (alias: data)
  library                Show Kitter's skill library path
`)
}
