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

// CommandOptions configures one subprocess execution.
type CommandOptions struct {
	Name     string
	Args     []string
	Dir      string
	Timeout  time.Duration
	ExtraEnv []string

	// ProxyOverride, when non-nil, replaces Kitter's manual proxy for git
	// `-c http.proxy=...` injection. HTTP/HTTPS apply per URL scheme, and empty
	// values disable that scheme (including suppressing Kitter's manual proxy).
	ProxyOverride *GitProxyOverride

	Stdin          []byte
	MaxOutputBytes int64
}

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int64
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.limit <= 0 {
		return b.buf.Write(p)
	}
	remaining := b.limit - int64(b.buf.Len())
	if remaining > 0 {
		if int64(len(p)) <= remaining {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:remaining])
			b.truncated = true
		}
	} else if len(p) > 0 {
		b.truncated = true
	}
	return len(p), nil
}

// RunCommand executes name directly with args (never through a shell), setting
// working directory to dir and applying timeout when > 0.
func RunCommand(ctx context.Context, dir string, timeout time.Duration, name string, args ...string) (CommandResult, error) {
	return RunCommandWithEnv(ctx, dir, timeout, nil, name, args...)
}

// RunCommandWithEnv executes name directly with args and additional KEY=VALUE
// environment entries (never through a shell).
func RunCommandWithEnv(ctx context.Context, dir string, timeout time.Duration, extraEnv []string, name string, args ...string) (CommandResult, error) {
	return RunCommandWithOptions(ctx, CommandOptions{
		Name:     name,
		Args:     args,
		Dir:      dir,
		Timeout:  timeout,
		ExtraEnv: extraEnv,
	})
}

// RunCommandWithOptions executes opts.Name directly with opts.Args (never through a shell),
// supporting optional working directory, timeout, extra environment variables, stdin, and
// stdout/stderr byte limits.
func RunCommandWithOptions(ctx context.Context, opts CommandOptions) (CommandResult, error) {
	if opts.Name == "" {
		return CommandResult{}, fmt.Errorf("command name is empty: %w", domain.ErrInvalidArgument)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var cancel context.CancelFunc
	if opts.Timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}

	executable := opts.Name
	if resolved, ok := FindTool(opts.Name); ok {
		executable = resolved
	}

	cmd := exec.CommandContext(ctx, executable, opts.Args...)
	if opts.Dir != "" {
		cmd.Dir = opts.Dir
	}

	env := os.Environ()
	if home, _ := UserHome(); home != "" || len(toolCandidateDirs(home)) > 0 {
		env = appendMissingPathDirs(env, toolCandidateDirs(home))
	}
	if binDir := filepath.Dir(executable); binDir != "" && binDir != "." {
		env = prependPathEnv(env, binDir)
	}
	proxy := activeProxy.Load()
	cmdBase := commandBasename(opts.Name)
	if cmdBase == "git" || cmdBase == "npx" || cmdBase == "claude" {
		if proxy != nil {
			env = append(env, proxy.env...)
		}
	}
	env = append(env, opts.ExtraEnv...)
	if cmdBase == "git" {
		if cfg := gitProxyConfig(proxy, opts); cfg != nil && (cfg.HTTP != "" || cfg.HTTPS != "") {
			keys := gitConfiguredProxyKeys(ctx, executable, gitRepoDir(cmd.Args, opts.Dir), env)
			cmd.Args = gitProxyArgs(cmd.Args, opts.Dir, cfg, keys...)
		}
	}
	cmd.Env = env

	if len(opts.Stdin) > 0 {
		cmd.Stdin = bytes.NewReader(opts.Stdin)
	}

	stdout := limitedBuffer{limit: opts.MaxOutputBytes}
	stderr := limitedBuffer{limit: opts.MaxOutputBytes}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	configureCommand(cmd)

	err := cmd.Run()
	res := CommandResult{
		Stdout: stdout.buf.Bytes(),
		Stderr: stderr.buf.Bytes(),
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
		Name:     opts.Name,
		Args:     append([]string(nil), opts.Args...),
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

// commandBasename normalizes executable names (absolute paths and Windows
// git.exe included) to the bare lowercase command name.
func commandBasename(name string) string {
	name = strings.ReplaceAll(strings.TrimSpace(name), `\`, "/")
	if name == "" {
		return ""
	}
	return strings.TrimSuffix(strings.ToLower(filepath.Base(name)), ".exe")
}

type extraProxyConfig struct {
	http, https       string
	hasHTTP, hasHTTPS bool
}

// gitProxyConfig decides the per-scheme proxy override for git -c injection.
// Explicit plugin/caller overrides win; in manual mode explicit ExtraEnv proxy
// values override Kitter's manual proxy, while system/off modes keep respecting
// user gitconfig unless the caller passed ProxyOverride explicitly.
func gitProxyConfig(p *networkProxy, opts CommandOptions) *GitProxyOverride {
	if opts.ProxyOverride != nil {
		override := &GitProxyOverride{
			HTTP:  strings.TrimSpace(opts.ProxyOverride.HTTP),
			HTTPS: strings.TrimSpace(opts.ProxyOverride.HTTPS),
		}
		if p != nil {
			if opts.ProxyOverride.InheritHTTP {
				override.HTTP = p.manual
			}
			if opts.ProxyOverride.InheritHTTPS {
				override.HTTPS = p.manual
			}
		}
		return override
	}
	if p == nil || p.manual == "" {
		return nil
	}
	override := &GitProxyOverride{HTTP: p.manual, HTTPS: p.manual}
	if envCfg, ok := extraEnvProxyConfig(opts.ExtraEnv); ok {
		if envCfg.hasHTTP {
			override.HTTP = envCfg.http
		}
		if envCfg.hasHTTPS {
			override.HTTPS = envCfg.https
		}
	}
	return override
}

// extraEnvProxyConfig reports explicit HTTP_PROXY/HTTPS_PROXY entries in
// extraEnv, preserving explicit empty values as disabled schemes.
func extraEnvProxyConfig(extraEnv []string) (extraProxyConfig, bool) {
	var cfg extraProxyConfig
	for _, entry := range extraEnv {
		key, val, hasValue := strings.Cut(entry, "=")
		if !hasValue {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "http_proxy":
			cfg.http, cfg.hasHTTP = strings.TrimSpace(val), true
		case "https_proxy":
			cfg.https, cfg.hasHTTPS = strings.TrimSpace(val), true
		}
	}
	return cfg, cfg.hasHTTP || cfg.hasHTTPS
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

func appendMissingPathDirs(env []string, dirs []string) []string {
	if len(dirs) == 0 {
		return env
	}
	sep := string(os.PathListSeparator)
	pathIdx := -1
	pathKey := "PATH"
	pathVal := ""
	for i, entry := range env {
		key, val, ok := strings.Cut(entry, "=")
		if ok && strings.EqualFold(key, "PATH") {
			pathIdx = i
			pathKey = key
			pathVal = val
			break
		}
	}
	existing := make(map[string]bool)
	if pathVal != "" {
		for _, part := range filepath.SplitList(pathVal) {
			if clean := filepath.Clean(strings.TrimSpace(part)); clean != "" {
				existing[clean] = true
			}
		}
	}
	var additions []string
	for _, d := range dirs {
		clean := filepath.Clean(strings.TrimSpace(d))
		if clean == "" || existing[clean] {
			continue
		}
		if info, err := os.Stat(clean); err != nil || !info.IsDir() {
			continue
		}
		existing[clean] = true
		additions = append(additions, clean)
	}
	if len(additions) == 0 {
		return env
	}
	joined := strings.Join(additions, sep)
	if pathIdx >= 0 {
		if pathVal == "" {
			env[pathIdx] = pathKey + "=" + joined
		} else {
			env[pathIdx] = pathKey + "=" + pathVal + sep + joined
		}
		return env
	}
	return append(env, "PATH="+joined)
}
