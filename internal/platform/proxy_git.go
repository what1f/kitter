package platform

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// GitProxyOverride carries per-scheme proxy values for git -c injection.
// Empty HTTP/HTTPS values disable injection for that scheme; a non-nil value
// also suppresses Kitter's global manual proxy fallback unless InheritHTTP or
// InheritHTTPS is set for a scheme the caller did not specify.
type GitProxyOverride struct {
	HTTP         string
	HTTPS        string
	InheritHTTP  bool
	InheritHTTPS bool
}

// Git 优先使用按 URL/scheme 配置的代理。仅对本次命令覆盖仓库地址，不写入用户配置。
func gitProxyArgs(argv []string, dir string, proxies *GitProxyOverride, configuredKeys ...string) []string {
	if len(argv) == 0 || proxies == nil {
		return argv
	}
	httpProxy, httpsProxy := strings.TrimSpace(proxies.HTTP), strings.TrimSpace(proxies.HTTPS)
	if httpProxy == "" && httpsProxy == "" {
		return argv
	}
	proxyForScheme := func(scheme string) string {
		if strings.EqualFold(scheme, "https") {
			return httpsProxy
		}
		return httpProxy
	}
	args := []string{argv[0]}
	seen := map[string]bool{}
	add := func(key, proxy string) {
		if proxy == "" || seen[key] {
			return
		}
		seen[key] = true
		args = append(args, "-c", key+"="+proxy)
	}
	if httpProxy != "" && httpsProxy != "" && httpProxy == httpsProxy {
		add("http.proxy", httpProxy)
	}
	// Git matches URL-specific settings ahead of http.proxy. Override the
	// actual configured keys as well as the input URL, which may be rewritten
	// by insteadOf or match a username-specific setting.
	for _, key := range configuredKeys {
		if strings.Contains(key, "=") {
			continue
		}
		scheme := strings.ToLower(strings.TrimPrefix(key, "http."))
		switch {
		case strings.HasPrefix(scheme, "https://"):
			add(key, httpsProxy)
		case strings.HasPrefix(scheme, "http://"):
			add(key, httpProxy)
		}
	}
	addURL := func(raw string) {
		key, scheme, ok := gitProxyConfigKey(raw)
		if ok {
			add(key, proxyForScheme(scheme))
		}
	}
	for _, arg := range argv[1:] {
		addURL(arg)
	}
	repo := readGitRepoRemotes(gitRepoDir(argv, dir))
	for _, raw := range repo.urls {
		addURL(raw)
	}
	for _, remote := range repo.remotes {
		if remote.name != "" {
			add("remote."+remote.name+".proxy", remoteGitProxy(remote, httpProxy, httpsProxy))
		}
	}
	if len(args) == 1 {
		return argv
	}
	return append(args, argv[1:]...)
}

// gitConfiguredProxyKeys reads just the existing URL-specific proxy keys
// using Git's config parser so includes and username-qualified keys work.
func gitConfiguredProxyKeys(ctx context.Context, executable, dir string, env []string) []string {
	cmd := exec.CommandContext(ctx, executable, "config", "--includes", "--null", "--name-only", "--get-regexp", `^http\..*\.proxy$`)
	cmd.Dir = dir
	cmd.Env = env
	configureCommand(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil // No matching config keys (or Git will report its own config error).
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

func remoteGitProxy(remote gitRemoteConfig, httpProxy, httpsProxy string) string {
	if httpProxy == httpsProxy {
		return httpProxy
	}
	proxy := ""
	sawHTTPURL := false
	for _, raw := range remote.urls {
		_, scheme, ok := gitProxyConfigKey(raw)
		if !ok {
			continue
		}
		sawHTTPURL = true
		p := httpProxy
		if scheme == "https" {
			p = httpsProxy
		}
		if p == "" {
			return ""
		}
		if proxy == "" {
			proxy = p
		} else if proxy != p {
			return ""
		}
	}
	if sawHTTPURL {
		return proxy
	}
	return ""
}

func gitProxyConfigKey(raw string) (key, scheme string, ok bool) {
	raw = strings.TrimSpace(raw)
	lower := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(lower, "https://"):
		scheme = "https"
	case strings.HasPrefix(lower, "http://"):
		scheme = "http"
	default:
		return "", "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", "", false
	}
	return "http." + scheme + "://" + u.Host + u.EscapedPath() + ".proxy", scheme, true
}

// gitRepoDir resolves the repository directory from opts.Dir and any leading
// global `-C <dir>` arguments (each relative to the previous one).
func gitRepoDir(argv []string, dir string) string {
	base := dir
	if base == "" {
		base = "."
	}
	if abs, err := filepath.Abs(base); err == nil {
		base = abs
	}
	cur := base
	for i := 1; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			break
		}
		switch {
		case arg == "-C":
			if i+1 < len(argv) {
				cur = resolveGitPath(cur, argv[i+1])
				i++
			}
			continue
		case strings.HasPrefix(arg, "-C") && len(arg) > 2:
			cur = resolveGitPath(cur, arg[2:])
			continue
		case gitGlobalOptionTakesArg(arg):
			if i+1 < len(argv) {
				i++
			}
			continue
		case strings.HasPrefix(arg, "-"):
			continue
		default:
			return cur
		}
	}
	return cur
}

func resolveGitPath(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(base, p))
}

func gitGlobalOptionTakesArg(arg string) bool {
	switch arg {
	case "-c", "--config-env", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--attr-source":
		return true
	}
	return false
}

type gitRemoteConfig struct {
	name string
	urls []string
}

type gitRepoRemotes struct {
	urls    []string
	remotes []gitRemoteConfig
}

// readGitRepoRemotes reads remote.<name>.url and pushurl entries from the
// repository's .git/config (following a .git gitfile and worktree commondir).
// It only reads files and never runs git or modifies any configuration.
func readGitRepoRemotes(repoDir string) gitRepoRemotes {
	if repoDir == "" {
		return gitRepoRemotes{}
	}
	dotGit := filepath.Join(repoDir, ".git")
	info, err := os.Stat(dotGit)
	var gitDir string
	switch {
	case err == nil && info.IsDir():
		gitDir = dotGit
	case err == nil:
		data, readErr := os.ReadFile(dotGit)
		if readErr != nil {
			return gitRepoRemotes{}
		}
		line := strings.TrimSpace(string(data))
		if len(line) < len("gitdir:") || !strings.EqualFold(line[:len("gitdir:")], "gitdir:") {
			return gitRepoRemotes{}
		}
		gitDir = strings.TrimSpace(line[len("gitdir:"):])
		if gitDir == "" {
			return gitRepoRemotes{}
		}
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(repoDir, gitDir)
		}
		gitDir = filepath.Clean(gitDir)
	default:
		return gitRepoRemotes{}
	}
	configPath := filepath.Join(gitDir, "config")
	if _, err := os.Stat(configPath); err != nil {
		if data, readErr := os.ReadFile(filepath.Join(gitDir, "commondir")); readErr == nil {
			common := strings.TrimSpace(string(data))
			if common != "" {
				if !filepath.IsAbs(common) {
					common = filepath.Join(gitDir, common)
				}
				configPath = filepath.Join(filepath.Clean(common), "config")
			}
		}
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return gitRepoRemotes{}
	}
	return parseGitConfigRemotes(string(data))
}

func parseGitConfigRemoteURLs(text string) []string {
	return parseGitConfigRemotes(text).urls
}

func parseGitConfigRemotes(text string) gitRepoRemotes {
	var out gitRepoRemotes
	remoteIndex := map[string]int{}
	current := -1
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if idx := strings.Index(line, "]"); idx > 0 {
				section := strings.TrimSpace(line[1:idx])
				if name, ok := parseGitRemoteSectionName(section); ok {
					if existing, found := remoteIndex[name]; found {
						current = existing
					} else {
						remoteIndex[name] = len(out.remotes)
						current = len(out.remotes)
						out.remotes = append(out.remotes, gitRemoteConfig{name: name})
					}
				} else {
					current = -1
				}
			}
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok || current < 0 {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "url", "pushurl":
		default:
			continue
		}
		val = unquoteGitConfigValue(stripGitConfigComment(strings.TrimSpace(val)))
		if val == "" {
			continue
		}
		out.urls = append(out.urls, val)
		out.remotes[current].urls = append(out.remotes[current].urls, val)
	}
	return out
}

func parseGitRemoteSectionName(section string) (string, bool) {
	s := strings.TrimSpace(section)
	const prefix = "remote"
	if len(s) <= len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return "", false
	}
	rest := strings.TrimSpace(s[len(prefix):])
	if strings.HasPrefix(rest, `"`) {
		end := strings.LastIndex(rest, `"`)
		if end <= 0 {
			return "", false
		}
		name := strings.TrimSpace(unquoteGitConfigValue(rest[:end+1]))
		return name, name != ""
	}
	if strings.HasPrefix(rest, ".") {
		name := strings.TrimSpace(unquoteGitConfigValue(strings.TrimSpace(rest[1:])))
		return name, name != ""
	}
	return "", false
}

func stripGitConfigComment(v string) string {
	inQuotes := false
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '"':
			inQuotes = !inQuotes
		case '\\':
			if inQuotes && i+1 < len(v) {
				i++
			}
		case '#', ';':
			if !inQuotes {
				return strings.TrimSpace(v[:i])
			}
		}
	}
	return v
}

func unquoteGitConfigValue(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		if unq, err := strconv.Unquote(v); err == nil {
			return unq
		}
		return v[1 : len(v)-1]
	}
	return v
}
