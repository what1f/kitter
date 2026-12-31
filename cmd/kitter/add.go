package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

func (a *appCtx) cmdAdd(args []string) error {
	if len(args) == 0 || (len(args) == 1 && wantsHelp(args)) {
		printAddHelp(a.stdout)
		if wantsHelp(args) {
			return errHelpRequested
		}
		return fmt.Errorf("missing source for `kitter add`: %w", domain.ErrInvalidArgument)
	}

	aliasSource := ""
	rest := args
	switch args[0] {
	case "local":
		aliasSource = "local"
		rest = args[1:]
	case "git", "github", "gitlab", "npx":
		aliasSource = "git"
		rest = args[1:]
	case "archive":
		aliasSource = "archive"
		rest = args[1:]
	case "claude", "claude-plugin":
		aliasSource = "claude-plugin"
		rest = args[1:]
	case "existing":
		aliasSource = "existing"
		rest = args[1:]
	}

	var sourceFlag string
	var copyMode bool
	var selectedSkills []string
	var groupName string
	jsonOut := a.jsonOut

	p := newArgParser()
	p.stringFlag("source", "s", &sourceFlag)
	p.boolFlag("copy", "", &copyMode)
	p.stringSliceFlag("skill", "", &selectedSkills)
	p.stringFlag("group", "", &groupName)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(rest)
	if errors.Is(err, errHelpRequested) {
		printAddHelp(a.stdout)
		return errHelpRequested
	}
	if err != nil {
		return err
	}

	sourceID := strings.TrimSpace(sourceFlag)
	if sourceID != "" && aliasSource != "" && sourceID != aliasSource {
		return fmt.Errorf("cannot combine %q with --source %s: %w", args[0], sourceID, domain.ErrInvalidArgument)
	}
	if sourceID == "" {
		sourceID = aliasSource
	}

	var input string
	switch len(pos) {
	case 0:
		if sourceID == "" {
			return fmt.Errorf("expected a source path, URL, or --source <id>: %w", domain.ErrInvalidArgument)
		}
		if sourceID != "existing" && sourceID != "claude-plugin" && sourceFlag == "" {
			return fmt.Errorf("expected a source path or URL for `kitter add %s`: %w", args[0], domain.ErrInvalidArgument)
		}
	case 1:
		input = normalizeAddInput(sourceID, pos[0])
	default:
		return fmt.Errorf("expected at most one source path or URL: %w", domain.ErrInvalidArgument)
	}

	svc, err := a.service()
	if err != nil {
		return err
	}

	sess, err := svc.ScanSource(a.ctx, sourceID, input)
	if err != nil {
		return err
	}
	defer func() { _ = sess.Close() }()

	summary, err := sess.Import(selectedSkills, groupName)
	if err != nil {
		return err
	}

	if jsonOut {
		return a.writeJSON(map[string]any{
			"source":  sess.Result.SourceID,
			"added":   summary.Added,
			"skipped": summary.Skipped,
		})
	}
	fmt.Fprintln(a.stdout, i18n.T("cli.added_summary", "added", summary.Added, "skipped", summary.Skipped))
	return nil
}

func normalizeAddInput(sourceID, raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, "://") {
		return trimmed
	}
	if sourceID == "claude-plugin" || sourceID == "existing" {
		return trimmed
	}
	if sourceID == "git" {
		return normalizeGitAddInput(trimmed)
	}
	if sourceID == "" {
		if _, _, hasFrag := strings.Cut(trimmed, "#"); hasFrag {
			if normalized := normalizeGitAddInput(trimmed); normalized != trimmed {
				return normalized
			}
		}
	}
	expanded, err := expandTilde(trimmed)
	if err != nil {
		return trimmed
	}
	if sourceID == "local" || sourceID == "archive" {
		if abs, err := filepath.Abs(expanded); err == nil {
			return filepath.Clean(abs)
		}
		return expanded
	}
	if abs, err := filepath.Abs(expanded); err == nil {
		if _, statErr := os.Stat(abs); statErr == nil {
			return filepath.Clean(abs)
		}
	}
	return trimmed
}

// normalizeGitAddInput resolves local repository paths (relative paths, `~/` home paths,
// and `#ref` fragments) to absolute paths while leaving remote URLs and owner/repo
// shorthands untouched.
func normalizeGitAddInput(raw string) string {
	base, fragment, hasFrag := strings.Cut(raw, "#")
	if base == "" || strings.Contains(base, "://") || strings.HasPrefix(base, "git@") {
		return raw
	}
	if strings.HasPrefix(base, "github:") || strings.HasPrefix(strings.ToLower(base), "skills.sh/") {
		return raw
	}
	explicit := hasLocalPathPrefix(base)
	if !explicit {
		if _, err := os.Stat(base); err != nil {
			return raw
		}
	}
	expanded := base
	if explicit {
		if v, err := expandTilde(base); err == nil {
			expanded = v
		}
	}
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return raw
	}
	abs = filepath.Clean(abs)
	if hasFrag {
		return abs + "#" + fragment
	}
	return abs
}

func hasLocalPathPrefix(path string) bool {
	switch {
	case path == "~", path == ".", path == "..":
		return true
	case strings.HasPrefix(path, "./"), strings.HasPrefix(path, "../"),
		strings.HasPrefix(path, `.\`), strings.HasPrefix(path, `..\`),
		strings.HasPrefix(path, "~/"), strings.HasPrefix(path, `~\`):
		return true
	default:
		return false
	}
}

func printAddHelp(w interface{ Write([]byte) (int, error) }) {
	fmt.Fprint(w, `Usage:
  kitter add <url|path> [--source <id>] [--skill <name>...] [--group <group>] [--json]
  kitter add local <dir> [--copy] [--skill <name>...] [--group <group>] [--json]
  kitter add git <repo|url> [--skill <name>...] [--group <group>] [--json]
  kitter add github <owner/repo> [--skill <name>...] [--group <group>] [--json]
  kitter add gitlab <url> [--skill <name>...] [--group <group>] [--json]
  kitter add npx <url> [--skill <name>...] [--group <group>] [--json]
  kitter add archive <file> [--skill <name>...] [--group <group>] [--json]
  kitter add claude [<plugin>] [--skill <name>...] [--group <group>] [--json]
  kitter add existing [--skill <name>...] [--group <group>] [--json]
`)
}
