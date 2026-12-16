package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// UpdateFailure records a per-repository error encountered during update checks.
type UpdateFailure struct {
	Repo    string
	Message string
}

// UpdateCheckResult reports agents with newer remote commits and any repo check errors.
type UpdateCheckResult struct {
	Updates  []string
	Failures []UpdateFailure
}

// Refresh re-fetches and validates one managed agent plugin, returning true if
// the file contents or recorded GitHub commit changed.
func Refresh(ctx context.Context, exec *Executor, dataDir, id string) (bool, error) {
	return refreshWithURL(ctx, exec, dataDir, id, "")
}

func refreshWithURL(ctx context.Context, exec *Executor, dataDir, id, gitURLOverride string) (bool, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()

	if exec == nil {
		var err error
		exec, err = NewExecutor()
		if err != nil {
			return false, err
		}
	}
	settings, err := ReadSettings(dataDir)
	if err != nil {
		return false, err
	}
	rec, ok := settings.Sources[id]
	if !ok {
		return false, fmt.Errorf("agent %q is not managed", id)
	}

	var filePath, newCommit, tempDir string
	switch SourceKind(rec.Kind) {
	case SourceLocal:
		filePath = rec.Path
	case SourceGithub:
		url := gitURLOverride
		if url == "" {
			url = githubCloneURL(rec.Repo)
		}
		dir, err := gitShallowClone(ctx, url, rec.Branch)
		if err != nil {
			return false, err
		}
		tempDir = dir
		defer func() { _ = os.RemoveAll(tempDir) }()
		newCommit, err = gitOutput(ctx, dir, "rev-parse", "HEAD")
		if err != nil {
			return false, err
		}
		filePath = filepath.Join(dir, filepath.FromSlash(rec.Path))
	default:
		return false, fmt.Errorf("unsupported source kind %q", rec.Kind)
	}

	raw, err := os.ReadFile(filePath)
	if err != nil {
		return false, err
	}
	spec, diag := exec.Describe(ctx, PluginSource{Name: filePath, Code: string(raw)})
	if diag != nil {
		return false, errors.New(diag.Message)
	}
	if string(spec.ID) != id {
		return false, fmt.Errorf("plugin id changed from %q to %q", id, spec.ID)
	}

	dest := filepath.Join(PluginDir(dataDir), id+".js")
	existing, _ := os.ReadFile(dest)
	changed := !bytes.Equal(existing, raw)
	if SourceKind(rec.Kind) == SourceGithub {
		if rec.Commit != newCommit {
			changed = true
		}
		rec.Commit = newCommit
		settings.Sources[id] = rec
	}
	if err := atomicWriteFile(dest, raw, 0o644); err != nil {
		return false, err
	}
	if err := WriteSettings(dataDir, settings); err != nil {
		return false, err
	}
	return changed, nil
}

// CheckUpdates checks remote heads via git ls-remote for all GitHub-managed plugins.
func CheckUpdates(ctx context.Context, dataDir string) (UpdateCheckResult, error) {
	settings, err := ReadSettings(dataDir)
	if err != nil {
		return UpdateCheckResult{}, err
	}
	return checkUpdatesWithURL(ctx, settings, githubCloneURL), nil
}

func checkUpdatesWithURL(ctx context.Context, settings domain.AgentSettings, urlFn func(repo string) string) UpdateCheckResult {
	type repoBranch struct{ repo, branch string }
	heads := make(map[repoBranch]string)
	checked := make(map[repoBranch]bool)
	var result UpdateCheckResult

	ids := make([]string, 0, len(settings.Sources))
	for id := range settings.Sources {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, id := range ids {
		rec := settings.Sources[id]
		if SourceKind(rec.Kind) != SourceGithub {
			continue
		}
		key := repoBranch{rec.Repo, rec.Branch}
		if !checked[key] {
			checked[key] = true
			out, err := gitOutput(ctx, "", "ls-remote", urlFn(rec.Repo), "refs/heads/"+rec.Branch)
			if err != nil {
				result.Failures = append(result.Failures, UpdateFailure{Repo: rec.Repo, Message: err.Error()})
			} else if fields := strings.Fields(out); len(fields) > 0 {
				heads[key] = fields[0]
			}
		}
		if head := heads[key]; head != "" && head != rec.Commit {
			result.Updates = append(result.Updates, id)
		}
	}
	return result
}

// SetEnabled enables or disables an existing agent by id in <dataDir>/agents.json.
func SetEnabled(ctx context.Context, exec *Executor, dataDir, id string, enabled bool) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()

	reg, err := loadForMutation(ctx, exec, dataDir)
	if err != nil {
		return err
	}
	if _, ok := reg.AgentAny(id); !ok {
		return fmt.Errorf("unknown agent %q", id)
	}
	settings, err := ReadSettings(dataDir)
	if err != nil {
		return err
	}
	settings.Disabled = slices.DeleteFunc(settings.Disabled, func(s string) bool { return s == id })
	if !enabled {
		settings.Disabled = append(settings.Disabled, id)
		sort.Strings(settings.Disabled)
	}
	return WriteSettings(dataDir, settings)
}

// Move reorders agent id immediately before or after target in <dataDir>/agents.json.
func Move(ctx context.Context, exec *Executor, dataDir, id, target string, after bool) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()

	reg, err := loadForMutation(ctx, exec, dataDir)
	if err != nil {
		return err
	}
	if _, ok := reg.AgentAny(id); !ok {
		return fmt.Errorf("unknown agent %q", id)
	}
	if _, ok := reg.AgentAny(target); !ok {
		return fmt.Errorf("unknown agent %q", target)
	}
	if id == target {
		return nil
	}

	settings, err := ReadSettings(dataDir)
	if err != nil {
		return err
	}
	order := make([]string, 0, len(reg.AllAgents()))
	for _, a := range reg.AllAgents() {
		if string(a.ID) != id {
			order = append(order, string(a.ID))
		}
	}
	pos := slices.Index(order, target)
	if pos < 0 {
		return fmt.Errorf("unknown agent %q", target)
	}
	if after {
		pos++
	}
	order = slices.Insert(order, pos, id)
	settings.Order = order
	return WriteSettings(dataDir, settings)
}

func loadForMutation(ctx context.Context, exec *Executor, dataDir string) (*Registry, error) {
	if exec == nil {
		var err error
		exec, err = NewExecutor()
		if err != nil {
			return nil, err
		}
	}
	return LoadWithExecutor(ctx, exec, dataDir)
}

func githubCloneURL(repo string) string {
	return "https://github.com/" + repo + ".git"
}

func gitShallowClone(ctx context.Context, url, branch string) (string, error) {
	dir, err := os.MkdirTemp("", "kitter-agent-clone-*")
	if err != nil {
		return "", err
	}
	args := []string{"clone", "--depth", "1"}
	if branch != "" {
		args = append(args, "--branch", branch)
	}
	args = append(args, "--", url, dir)
	if _, err := gitOutput(ctx, "", args...); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(platform.ProxyEnv(os.Environ()), "GIT_TERMINAL_PROMPT=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

func isDirPath(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
