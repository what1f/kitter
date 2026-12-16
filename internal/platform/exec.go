package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/domain"
)

// CommandResult captures the outputs and exit status of an executed subprocess.
type CommandResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// StdoutString returns stdout decoded as a trimmed UTF-8 string.
func (r CommandResult) StdoutString() string {
	return strings.TrimSpace(string(r.Stdout))
}

// StderrString returns stderr decoded as a trimmed UTF-8 string.
func (r CommandResult) StderrString() string {
	return strings.TrimSpace(string(r.Stderr))
}

// CommandError reports a non-zero exit code or execution failure from RunCommand / RunGit.
type CommandError struct {
	Name     string
	Args     []string
	ExitCode int
	Stderr   string
	Err      error
}

func (e *CommandError) Error() string {
	if e.Stderr != "" {
		return fmt.Sprintf("%s exited with code %d: %s", e.Name, e.ExitCode, e.Stderr)
	}
	if e.Err != nil {
		return fmt.Sprintf("%s failed: %v", e.Name, e.Err)
	}
	return fmt.Sprintf("%s exited with code %d", e.Name, e.ExitCode)
}

func (e *CommandError) Unwrap() error { return e.Err }

// FindTool locates an executable by searching PATH first and then common
// platform-specific installation directories (useful when launched from a GUI
// environment with a minimal PATH).
func FindTool(name string) (string, bool) {
	if name == "" {
		return "", false
	}
	if filepath.IsAbs(name) || strings.ContainsAny(name, `/\`) {
		if info, err := os.Stat(name); err == nil && !info.IsDir() {
			return name, true
		}
		return "", false
	}
	if found, err := exec.LookPath(name); err == nil {
		return found, true
	}

	home, _ := UserHome()
	dirs := toolCandidateDirs(home)
	names := toolNames(name)
	for _, dir := range dirs {
		for _, candidateName := range names {
			candidate := filepath.Join(dir, candidateName)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate, true
			}
		}
	}
	return "", false
}

// RunCommand executes name directly with args (never through a shell), setting
// working directory to dir and applying timeout when > 0.
func RunCommand(ctx context.Context, dir string, timeout time.Duration, name string, args ...string) (CommandResult, error) {
	return RunCommandWithEnv(ctx, dir, timeout, nil, name, args...)
}

// RunCommandWithEnv executes name directly with args and additional KEY=VALUE
// environment entries (never through a shell).
func RunCommandWithEnv(ctx context.Context, dir string, timeout time.Duration, extraEnv []string, name string, args ...string) (CommandResult, error) {
	if name == "" {
		return CommandResult{}, fmt.Errorf("command name is empty: %w", domain.ErrInvalidArgument)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	executable := name
	if resolved, ok := FindTool(name); ok {
		executable = resolved
	}

	cmd := exec.CommandContext(ctx, executable, args...)
	if dir != "" {
		cmd.Dir = dir
	}

	env := os.Environ()
	if binDir := filepath.Dir(executable); binDir != "" && binDir != "." {
		env = prependPathEnv(env, binDir)
	}
	if len(extraEnv) > 0 {
		env = append(env, extraEnv...)
	}
	if name == "git" || name == "npx" || name == "claude" {
		env = ProxyEnv(env)
	}
	cmd.Env = env

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	configureCommand(cmd)

	err := cmd.Run()
	res := CommandResult{
		Stdout: stdout.Bytes(),
		Stderr: stderr.Bytes(),
	}
	if err == nil {
		return res, nil
	}

	res.ExitCode = -1
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
	}
	wrapped := err
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			wrapped = fmt.Errorf("%w: %v", domain.ErrCanceled, ctx.Err())
		} else {
			wrapped = ctx.Err()
		}
	}
	return res, &CommandError{
		Name:     name,
		Args:     append([]string(nil), args...),
		ExitCode: res.ExitCode,
		Stderr:   res.StderrString(),
		Err:      wrapped,
	}
}

// RunGit executes git non-interactively in dir with the given argument vector
// (no shell interpolation). Caller controls deadlines/cancellation through ctx.
func RunGit(ctx context.Context, dir string, args ...string) (CommandResult, error) {
	gitEnv := []string{
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=Never",
	}
	return RunCommandWithEnv(ctx, dir, 0, gitEnv, "git", args...)
}

func prependPathEnv(env []string, dir string) []string {
	sep := string(os.PathListSeparator)
	for i, entry := range env {
		key, val, ok := strings.Cut(entry, "=")
		if !ok || !strings.EqualFold(key, "PATH") {
			continue
		}
		if val == "" {
			env[i] = key + "=" + dir
		} else {
			env[i] = key + "=" + dir + sep + val
		}
		return env
	}
	return append(env, "PATH="+dir)
}
