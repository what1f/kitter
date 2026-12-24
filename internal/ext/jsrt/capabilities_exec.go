package jsrt

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

const (
	defaultExecMaxOutputBytes int64 = 16 << 20
	hardMaxExecOutputBytes    int64 = 32 << 20
)

type execRequest struct {
	Command        string            `json:"command"`
	Args           []string          `json:"args"`
	Cwd            string            `json:"cwd"`
	Env            map[string]string `json:"env"`
	Stdin          string            `json:"stdin"`
	TimeoutMs      int               `json:"timeoutMs"`
	MaxOutputBytes int64             `json:"maxOutputBytes"`
}

func (h *capHandler) execFind(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	name, err := oneStringArg(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return moejs.String(""), nil
	}
	if resolved, ok := platform.FindTool(name); ok {
		return moejs.String(resolved), nil
	}
	return moejs.String(""), nil
}

func (h *capHandler) execRun(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	raw, err := jsArgToJSON(r, moejs.Arg(args, 0))
	if err != nil {
		return moejs.Undefined(), err
	}
	var req execRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return moejs.Undefined(), err
	}
	cmdName := strings.TrimSpace(req.Command)
	if cmdName == "" {
		return moejs.Undefined(), fmt.Errorf("exec command is empty: %w", domain.ErrInvalidArgument)
	}

	cwd := strings.TrimSpace(req.Cwd)
	if cwd != "" {
		if _, err := checkPathWithinRoots(cwd, h.readRoots); err != nil {
			return moejs.Undefined(), fmt.Errorf("exec cwd denied: %w", err)
		}
	} else if h.bridge.StagingDir != "" {
		cwd = h.bridge.StagingDir
	}

	maxOutput := req.MaxOutputBytes
	if maxOutput <= 0 {
		maxOutput = defaultExecMaxOutputBytes
	} else if maxOutput > hardMaxExecOutputBytes {
		maxOutput = hardMaxExecOutputBytes
	}

	var timeout time.Duration
	if req.TimeoutMs > 0 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}

	extraEnv, proxyOverride := buildExecEnv(req.Env, h.bridge.ProxyURL)
	res, err := platform.RunCommandWithOptions(h.ctx, platform.CommandOptions{
		Name:           cmdName,
		Args:           req.Args,
		Dir:            cwd,
		Timeout:        timeout,
		ExtraEnv:       extraEnv,
		ProxyOverride:  proxyOverride,
		Stdin:          []byte(req.Stdin),
		MaxOutputBytes: maxOutput,
	})
	if err != nil {
		var cmdErr *platform.CommandError
		if errors.As(err, &cmdErr) && cmdErr.ExitCode >= 0 && h.ctx.Err() == nil {
			return toJSJSON(r, map[string]any{
				"ok":       false,
				"exitCode": cmdErr.ExitCode,
				"stdout":   string(res.Stdout),
				"stderr":   string(res.Stderr),
			})
		}
		return moejs.Undefined(), err
	}
	return toJSJSON(r, map[string]any{
		"ok":       true,
		"exitCode": 0,
		"stdout":   string(res.Stdout),
		"stderr":   string(res.Stderr),
	})
}

// pluginProxy resolves proxy settings with priority:
// explicit plugin env > plugin default bridge proxy > Kitter app global proxy.
type pluginProxy struct {
	http, https       string
	hasHTTP, hasHTTPS bool
	noProxy           string
	hasNoProxy        bool
	bridge            string
}

func newPluginProxy(env map[string]string, bridge string) pluginProxy {
	p := pluginProxy{bridge: strings.TrimSpace(bridge)}
	p.http, p.hasHTTP = pickEnvEntry(env, "HTTP_PROXY")
	p.https, p.hasHTTPS = pickEnvEntry(env, "HTTPS_PROXY")
	p.noProxy, p.hasNoProxy = pickEnvEntry(env, "NO_PROXY")
	return p
}

func pickEnvEntry(env map[string]string, target string) (string, bool) {
	chosen := ""
	chosenRank := 3
	found := false
	for rawKey, v := range env {
		key := strings.TrimSpace(rawKey)
		if key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(v, '\x00') {
			continue
		}
		if !strings.EqualFold(key, target) {
			continue
		}
		rank := 2
		if key == target {
			rank = 0
		} else if key == strings.ToLower(target) {
			rank = 1
		}
		if !found || rank < chosenRank || (rank == chosenRank && rawKey < chosen) {
			chosen, chosenRank, found = rawKey, rank, true
		}
	}
	if !found {
		return "", false
	}
	return env[chosen], true
}

func (p pluginProxy) effectiveHTTP() (string, bool) {
	if p.hasHTTP {
		return p.http, true
	}
	if p.bridge != "" {
		return p.bridge, true
	}
	return "", false
}

func (p pluginProxy) effectiveHTTPS() (string, bool) {
	if p.hasHTTPS {
		return p.https, true
	}
	if p.bridge != "" {
		return p.bridge, true
	}
	return "", false
}

func (p pluginProxy) hasEffectiveProxy() bool {
	httpVal, _ := p.effectiveHTTP()
	httpsVal, _ := p.effectiveHTTPS()
	return httpVal != "" || httpsVal != ""
}

// gitOverride returns per-scheme proxies for git -c injection using the same
// per-scheme precedence as exec/git env: explicit scheme env > bridge > global.
func (p pluginProxy) gitOverride() *platform.GitProxyOverride {
	httpVal, okHTTP := p.effectiveHTTP()
	httpsVal, okHTTPS := p.effectiveHTTPS()
	if !okHTTP && !okHTTPS {
		return nil
	}
	return &platform.GitProxyOverride{HTTP: httpVal, HTTPS: httpsVal, InheritHTTP: !okHTTP, InheritHTTPS: !okHTTPS}
}

// overrides returns env entries that override Kitter's global proxy env.
func (p pluginProxy) overrides(base []string) []string {
	var out []string
	if v, ok := p.effectiveHTTP(); ok {
		out = append(out, "http_proxy="+v, "HTTP_PROXY="+v)
	}
	if v, ok := p.effectiveHTTPS(); ok {
		out = append(out, "https_proxy="+v, "HTTPS_PROXY="+v)
	}
	switch {
	case p.hasNoProxy:
		out = append(out, "no_proxy="+p.noProxy, "NO_PROXY="+p.noProxy)
	case p.hasEffectiveProxy() && baseHasWildcardNoProxy(base):
		// Clear the NO_PROXY=* injected by the global "off" mode so the
		// plugin's proxy is actually used.
		out = append(out, "no_proxy=", "NO_PROXY=")
	}
	return out
}

func (p pluginProxy) dropOverriddenBaseKeys(base []string) []string {
	dropHTTP := p.hasHTTP || p.bridge != ""
	dropHTTPS := p.hasHTTPS || p.bridge != ""
	dropNoProxy := p.hasNoProxy || (p.hasEffectiveProxy() && baseHasWildcardNoProxy(base))
	if !dropHTTP && !dropHTTPS && !dropNoProxy {
		return base
	}
	out := make([]string, 0, len(base))
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			out = append(out, entry)
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "http_proxy":
			if dropHTTP {
				continue
			}
		case "https_proxy":
			if dropHTTPS {
				continue
			}
		case "no_proxy":
			if dropNoProxy {
				continue
			}
		}
		out = append(out, entry)
	}
	return out
}

func baseHasWildcardNoProxy(base []string) bool {
	value := ""
	for _, entry := range base {
		key, val, ok := strings.Cut(entry, "=")
		if ok && strings.EqualFold(strings.TrimSpace(key), "NO_PROXY") {
			value = strings.TrimSpace(val)
		}
	}
	return value == "*"
}

func buildExecEnv(env map[string]string, bridge string) ([]string, *platform.GitProxyOverride) {
	p := newPluginProxy(env, bridge)
	base := platform.ProxyEnv(nil)
	out := append([]string(nil), p.dropOverriddenBaseKeys(base)...)
	out = append(out, p.overrides(base)...)
	for _, rawKey := range slices.Sorted(maps.Keys(env)) {
		key := strings.TrimSpace(rawKey)
		v := env[rawKey]
		if key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(v, '\x00') {
			continue
		}
		switch strings.ToUpper(key) {
		case "LD_PRELOAD", "LD_LIBRARY_PATH", "DYLD_INSERT_LIBRARIES", "DYLD_LIBRARY_PATH", "DYLD_FRAMEWORK_PATH",
			"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY":
			continue
		}
		out = append(out, key+"="+v)
	}
	return out, p.gitOverride()
}

func sanitizeExecEnv(env map[string]string, proxyURL string) []string {
	out, _ := buildExecEnv(env, proxyURL)
	return out
}

// buildGitEnv applies proxy precedence to the safe git env allowlist and
// returns the proxy override for Kitter's git -c injection.
func buildGitEnv(env map[string]string, bridge string) ([]string, *platform.GitProxyOverride) {
	p := newPluginProxy(env, bridge)
	base := platform.ProxyEnv(nil)
	var out []string
	for _, rawKey := range slices.Sorted(maps.Keys(env)) {
		key := strings.TrimSpace(rawKey)
		v := env[rawKey]
		if key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(v, '\x00') {
			continue
		}
		uk := strings.ToUpper(key)
		if uk == "HTTP_PROXY" || uk == "HTTPS_PROXY" || uk == "NO_PROXY" {
			continue
		}
		if uk == "GIT_AUTHOR_NAME" || uk == "GIT_AUTHOR_EMAIL" ||
			uk == "GIT_COMMITTER_NAME" || uk == "GIT_COMMITTER_EMAIL" ||
			uk == "GIT_CONFIG_COUNT" || strings.HasPrefix(uk, "GIT_CONFIG_KEY_") ||
			strings.HasPrefix(uk, "GIT_CONFIG_VALUE_") {
			out = append(out, uk+"="+v)
		}
	}
	out = append(out, p.overrides(base)...)
	return out, p.gitOverride()
}

func filterSafeGitEnv(env map[string]string) []string {
	out, _ := buildGitEnv(env, "")
	return out
}
