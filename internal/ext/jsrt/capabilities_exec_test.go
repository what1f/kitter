package jsrt

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/what1f/kitter/internal/platform"
)

const testProxyPrelude = `
export function __describe() { return null; }
export function __callAction(def, action, args) {
  const fn = def && def[action];
  if (typeof fn !== "function") throw new Error("missing action: " + action);
  return fn(...(Array.isArray(args) ? args : []));
}
`

const testProxyPlugin = `
import { execRun, gitRun } from "kitter-cap";
export default {
  runExec(req) { return execRun(req); },
  runGit(args, cwd, env) { return gitRun(args, cwd, env); },
};
`

func isolateTestProxyEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy",
		"NO_PROXY", "no_proxy", "ALL_PROXY", "all_proxy", "REQUEST_METHOD",
		"GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func printProxyChildEnv() {
	if os.Getenv("KITTER_PRINT_PROXY") != "1" {
		return
	}
	b, _ := json.Marshal(map[string]string{
		"http_proxy":  os.Getenv("http_proxy"),
		"HTTP_PROXY":  os.Getenv("HTTP_PROXY"),
		"https_proxy": os.Getenv("https_proxy"),
		"HTTPS_PROXY": os.Getenv("HTTPS_PROXY"),
		"no_proxy":    os.Getenv("no_proxy"),
		"NO_PROXY":    os.Getenv("NO_PROXY"),
		"all_proxy":   os.Getenv("all_proxy"),
		"ALL_PROXY":   os.Getenv("ALL_PROXY"),
	})
	fmt.Println(string(b))
}

func TestPluginProxyEnv(t *testing.T) {
	if os.Getenv("KITTER_PRINT_PROXY") == "1" {
		printProxyChildEnv()
		return
	}
	isolateTestProxyEnv(t)
	t.Cleanup(func() { platform.SetNetworkProxy("off") })
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const (
		globalURL   = "http://localhost:7890"
		bridgeURL   = "http://localhost:1234"
		explicitURL = "http://localhost:5678"
	)
	for _, tc := range []struct {
		name     string
		mode     string
		bridge   string
		explicit map[string]string
		want     map[string]string
	}{
		{
			name: "manual global", mode: globalURL,
			want: map[string]string{"http_proxy": globalURL, "HTTP_PROXY": globalURL, "https_proxy": globalURL, "HTTPS_PROXY": globalURL},
		},
		{
			name: "bridge beats global", mode: globalURL, bridge: bridgeURL,
			want: map[string]string{"http_proxy": bridgeURL, "HTTP_PROXY": bridgeURL, "https_proxy": bridgeURL, "HTTPS_PROXY": bridgeURL},
		},
		{
			name: "explicit beats bridge and global", mode: globalURL, bridge: bridgeURL, explicit: map[string]string{"HTTPS_PROXY": explicitURL},
			want: map[string]string{"http_proxy": bridgeURL, "HTTP_PROXY": bridgeURL, "https_proxy": explicitURL, "HTTPS_PROXY": explicitURL},
		},
		{
			name: "off clears external proxies", mode: "off",
			want: map[string]string{
				"http_proxy": "", "HTTP_PROXY": "", "https_proxy": "", "HTTPS_PROXY": "",
				"no_proxy": "*", "NO_PROXY": "*", "all_proxy": "", "ALL_PROXY": "",
			},
		},
		{
			name: "off bridge clears wildcard no_proxy", mode: "off", bridge: bridgeURL,
			want: map[string]string{
				"http_proxy": bridgeURL, "HTTP_PROXY": bridgeURL, "https_proxy": bridgeURL, "HTTPS_PROXY": bridgeURL,
				"no_proxy": "", "NO_PROXY": "",
			},
		},
		{
			name: "off explicit https clears wildcard no_proxy", mode: "off", bridge: bridgeURL, explicit: map[string]string{"HTTPS_PROXY": explicitURL},
			want: map[string]string{
				"http_proxy": bridgeURL, "HTTP_PROXY": bridgeURL, "https_proxy": explicitURL, "HTTPS_PROXY": explicitURL,
				"no_proxy": "", "NO_PROXY": "",
			},
		},
		{
			name: "off explicit https only", mode: "off", explicit: map[string]string{"HTTPS_PROXY": explicitURL},
			want: map[string]string{
				"http_proxy": "", "HTTP_PROXY": "", "https_proxy": explicitURL, "HTTPS_PROXY": explicitURL,
				"no_proxy": "", "NO_PROXY": "",
			},
		},
		{
			name: "off explicit uppercase no_proxy paired", mode: "off", explicit: map[string]string{
				"HTTPS_PROXY": explicitURL, "NO_PROXY": "localhost,example.org",
			},
			want: map[string]string{
				"http_proxy": "", "HTTP_PROXY": "", "https_proxy": explicitURL, "HTTPS_PROXY": explicitURL,
				"no_proxy": "localhost,example.org", "NO_PROXY": "localhost,example.org",
			},
		},
		{
			name: "off explicit lowercase paired", mode: "off", explicit: map[string]string{
				"https_proxy": explicitURL, "no_proxy": "localhost",
			},
			want: map[string]string{
				"http_proxy": "", "HTTP_PROXY": "", "https_proxy": explicitURL, "HTTPS_PROXY": explicitURL,
				"no_proxy": "localhost", "NO_PROXY": "localhost",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			platform.SetNetworkProxy(tc.mode)
			env := map[string]string{"KITTER_PRINT_PROXY": "1"}
			for k, v := range tc.explicit {
				env[k] = v
			}
			res, err := platform.RunCommandWithOptions(t.Context(), platform.CommandOptions{
				Name:     exe,
				Args:     []string{"-test.run=^TestPluginProxyEnv$"},
				ExtraEnv: sanitizeExecEnv(env, tc.bridge),
			})
			if err != nil {
				t.Fatalf("run child: %v\n%s", err, res.Stderr)
			}
			got := parseProxyJSON(t, res.Stdout)
			for k, want := range tc.want {
				if got[k] != want {
					t.Errorf("%s = %q, want %q (all: %v)", k, got[k], want, got)
				}
			}
		})
	}
}

func parseProxyJSON(t *testing.T, output []byte) map[string]string {
	t.Helper()
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var got map[string]string
		if err := json.Unmarshal([]byte(line), &got); err != nil {
			continue
		}
		return got
	}
	t.Fatalf("child did not print proxy env JSON:\n%s", output)
	return nil
}

func TestSanitizeExecEnvClearsOffWildcard(t *testing.T) {
	isolateTestProxyEnv(t)
	t.Cleanup(func() { platform.SetNetworkProxy("off") })

	platform.SetNetworkProxy("off")
	env := sanitizeExecEnv(nil, "")
	for _, want := range []string{"NO_PROXY=*", "no_proxy=*", "HTTP_PROXY=", "http_proxy="} {
		if !slices.Contains(env, want) {
			t.Errorf("off without plugin proxy: missing %q in %v", want, env)
		}
	}

	env = sanitizeExecEnv(map[string]string{"HTTPS_PROXY": "http://localhost:5678"}, "")
	for _, bad := range []string{"NO_PROXY=*", "no_proxy=*"} {
		if slices.Contains(env, bad) {
			t.Errorf("off with plugin proxy: residual %q in %v", bad, env)
		}
	}
	for _, want := range []string{"HTTPS_PROXY=http://localhost:5678", "https_proxy=http://localhost:5678", "NO_PROXY=", "no_proxy="} {
		if !slices.Contains(env, want) {
			t.Errorf("off with plugin proxy: missing %q in %v", want, env)
		}
	}
}

func TestFilterSafeGitEnvProxyPairs(t *testing.T) {
	env := filterSafeGitEnv(map[string]string{
		"https_proxy":     "http://localhost:1234",
		"no_proxy":        "localhost",
		"GIT_AUTHOR_NAME": "A",
		"UNSAFE":          "x",
	})
	for _, want := range []string{
		"https_proxy=http://localhost:1234",
		"HTTPS_PROXY=http://localhost:1234",
		"no_proxy=localhost",
		"NO_PROXY=localhost",
		"GIT_AUTHOR_NAME=A",
	} {
		if !slices.Contains(env, want) {
			t.Errorf("missing %q in %v", want, env)
		}
	}
	for _, bad := range []string{"UNSAFE=x"} {
		if slices.Contains(env, bad) {
			t.Errorf("unexpected %q in %v", bad, env)
		}
	}
}

func TestBuildGitEnvExplicitEmptyDoesNotUseBridge(t *testing.T) {
	isolateTestProxyEnv(t)
	t.Cleanup(func() { platform.SetNetworkProxy("off") })
	platform.SetNetworkProxy("http://global:7890")
	env, override := buildGitEnv(map[string]string{"HTTP_PROXY": "", "HTTPS_PROXY": ""}, "http://bridge:1234")
	for _, bad := range []string{"http_proxy=http://bridge:1234", "HTTP_PROXY=http://bridge:1234", "https_proxy=http://bridge:1234", "HTTPS_PROXY=http://bridge:1234"} {
		if slices.Contains(env, bad) {
			t.Errorf("unexpected bridge env %q in %v", bad, env)
		}
	}
	for _, want := range []string{"http_proxy=", "HTTP_PROXY=", "https_proxy=", "HTTPS_PROXY="} {
		if !slices.Contains(env, want) {
			t.Errorf("missing cleared env %q in %v", want, env)
		}
	}
	if override == nil || *override != (platform.GitProxyOverride{}) {
		t.Fatalf("override = %+v, want empty non-nil", override)
	}
}

func TestPluginGitProxyOverride(t *testing.T) {
	const bridge = "http://bridge:1234"
	for _, tc := range []struct {
		name   string
		env    map[string]string
		bridge string
		want   *platform.GitProxyOverride
	}{
		{"bridge default", nil, bridge, &platform.GitProxyOverride{HTTP: bridge, HTTPS: bridge}},
		{"no proxy no bridge", nil, "", nil},
		{"explicit empty both disables bridge", map[string]string{"HTTP_PROXY": "", "HTTPS_PROXY": ""}, bridge, &platform.GitProxyOverride{}},
		{"explicit empty https keeps bridge for http", map[string]string{"HTTPS_PROXY": ""}, bridge, &platform.GitProxyOverride{HTTP: bridge}},
		{"explicit empty http keeps bridge for https", map[string]string{"HTTP_PROXY": ""}, bridge, &platform.GitProxyOverride{HTTPS: bridge}},
		{"explicit http keeps bridge for https", map[string]string{"HTTP_PROXY": "http://h:1"}, bridge, &platform.GitProxyOverride{HTTP: "http://h:1", HTTPS: bridge}},
		{"HTTP only without bridge", map[string]string{"HTTP_PROXY": "http://h:1"}, "", &platform.GitProxyOverride{HTTP: "http://h:1", InheritHTTPS: true}},
		{"HTTPS only without bridge", map[string]string{"HTTPS_PROXY": "http://s:2"}, "", &platform.GitProxyOverride{HTTPS: "http://s:2", InheritHTTP: true}},
		{"different schemes", map[string]string{"HTTP_PROXY": "http://h:1", "HTTPS_PROXY": "http://s:2"}, bridge, &platform.GitProxyOverride{HTTP: "http://h:1", HTTPS: "http://s:2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := newPluginProxy(tc.env, tc.bridge).gitOverride()
			if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
			_, execOverride := buildExecEnv(tc.env, tc.bridge)
			_, gitOverride := buildGitEnv(tc.env, tc.bridge)
			if (execOverride == nil) != (gitOverride == nil) || (execOverride != nil && *execOverride != *gitOverride) {
				t.Fatalf("execOverride %+v != gitOverride %+v", execOverride, gitOverride)
			}
		})
	}
}

func newProxyTestEngine(t *testing.T) *CapabilityEngine {
	t.Helper()
	eng, err := NewCapabilityEngine(CapabilityOptions{
		PreludeModule: "kitter-proxy-test",
		PreludeSource: testProxyPrelude,
		Timeout:       30 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	return eng
}

func runProxyPluginAction(t *testing.T, eng *CapabilityEngine, bridge CapabilityBridge, action string, args ...any) map[string]any {
	t.Helper()
	argsJSON := make([][]byte, 0, len(args))
	for _, arg := range args {
		raw, err := json.Marshal(arg)
		if err != nil {
			t.Fatal(err)
		}
		argsJSON = append(argsJSON, raw)
	}
	out, err := eng.RunModuleAction(t.Context(), "proxy-test", testProxyPlugin, action, argsJSON, bridge)
	if err != nil {
		t.Fatalf("run %s: %v", action, err)
	}
	var res map[string]any
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("decode %s result %q: %v", action, out, err)
	}
	return res
}

func TestCapabilityExecProxyPrecedence(t *testing.T) {
	if os.Getenv("KITTER_PRINT_PROXY") == "1" {
		printProxyChildEnv()
		return
	}
	isolateTestProxyEnv(t)
	t.Cleanup(func() { platform.SetNetworkProxy("off") })
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	eng := newProxyTestEngine(t)
	staging := t.TempDir()
	const (
		globalURL   = "http://localhost:7890"
		bridgeURL   = "http://localhost:1234"
		explicitURL = "http://localhost:5678"
		systemURL   = "http://localhost:9999"
	)
	runExec := func(t *testing.T, mode, bridgeURL string, reqEnv map[string]string) map[string]string {
		t.Helper()
		platform.SetNetworkProxy(mode)
		bridge := CapabilityBridge{
			PluginID:   "proxy-test",
			StagingDir: staging,
			ReadRoots:  []string{staging},
			ProxyURL:   bridgeURL,
			AllowIO:    true,
		}
		env := map[string]string{"KITTER_PRINT_PROXY": "1"}
		for k, v := range reqEnv {
			env[k] = v
		}
		res := runProxyPluginAction(t, eng, bridge, "runExec", map[string]any{
			"command": exe,
			"args":    []string{"-test.run=^TestCapabilityExecProxyPrecedence$"},
			"env":     env,
		})
		if ok, _ := res["ok"].(bool); !ok {
			t.Fatalf("exec failed: %v", res)
		}
		stdout, _ := res["stdout"].(string)
		return parseProxyJSON(t, []byte(stdout))
	}

	for _, tc := range []struct {
		name     string
		mode     string
		bridge   string
		explicit map[string]string
		want     map[string]string
	}{
		{
			name: "manual bridge beats global", mode: globalURL, bridge: bridgeURL,
			want: map[string]string{"http_proxy": bridgeURL, "HTTP_PROXY": bridgeURL, "https_proxy": bridgeURL, "HTTPS_PROXY": bridgeURL},
		},
		{
			name: "manual explicit beats bridge", mode: globalURL, bridge: bridgeURL, explicit: map[string]string{"HTTPS_PROXY": explicitURL},
			want: map[string]string{"http_proxy": bridgeURL, "HTTP_PROXY": bridgeURL, "https_proxy": explicitURL, "HTTPS_PROXY": explicitURL},
		},
		{
			name: "off without plugin proxy clears external", mode: "off",
			want: map[string]string{
				"http_proxy": "", "HTTP_PROXY": "", "https_proxy": "", "HTTPS_PROXY": "",
				"no_proxy": "*", "NO_PROXY": "*", "all_proxy": "", "ALL_PROXY": "",
			},
		},
		{
			name: "off bridge clears wildcard", mode: "off", bridge: bridgeURL,
			want: map[string]string{
				"http_proxy": bridgeURL, "HTTP_PROXY": bridgeURL, "https_proxy": bridgeURL, "HTTPS_PROXY": bridgeURL,
				"no_proxy": "", "NO_PROXY": "",
			},
		},
		{
			name: "off explicit beats bridge", mode: "off", bridge: bridgeURL, explicit: map[string]string{"HTTPS_PROXY": explicitURL},
			want: map[string]string{
				"http_proxy": bridgeURL, "HTTP_PROXY": bridgeURL, "https_proxy": explicitURL, "HTTPS_PROXY": explicitURL,
				"no_proxy": "", "NO_PROXY": "",
			},
		},
		{
			name: "off explicit https only", mode: "off", explicit: map[string]string{"HTTPS_PROXY": explicitURL},
			want: map[string]string{
				"http_proxy": "", "HTTP_PROXY": "", "https_proxy": explicitURL, "HTTPS_PROXY": explicitURL,
				"no_proxy": "", "NO_PROXY": "",
			},
		},
		{
			name: "system bridge beats system proxy", mode: "", bridge: bridgeURL,
			want: map[string]string{"http_proxy": bridgeURL, "HTTP_PROXY": bridgeURL, "https_proxy": bridgeURL, "HTTPS_PROXY": bridgeURL},
		},
		{
			name: "system explicit beats bridge", mode: "", bridge: bridgeURL, explicit: map[string]string{"HTTPS_PROXY": explicitURL},
			want: map[string]string{"http_proxy": bridgeURL, "HTTP_PROXY": bridgeURL, "https_proxy": explicitURL, "HTTPS_PROXY": explicitURL},
		},
		{
			name: "system without plugin proxy uses system env", mode: "",
			want: map[string]string{"http_proxy": systemURL, "HTTP_PROXY": systemURL, "https_proxy": systemURL, "HTTPS_PROXY": systemURL},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mode == "" {
				for _, key := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
					t.Setenv(key, systemURL)
				}
			} else {
				// Simulate an external proxy in the parent environment; Kitter off
				// must clear it while plugin overrides should still win.
				t.Setenv("HTTP_PROXY", "http://external.invalid:9000")
				t.Setenv("http_proxy", "http://external.invalid:9000")
				t.Setenv("HTTPS_PROXY", "http://external.invalid:9000")
				t.Setenv("https_proxy", "http://external.invalid:9000")
			}
			got := runExec(t, tc.mode, tc.bridge, tc.explicit)
			for k, want := range tc.want {
				if got[k] != want {
					t.Errorf("%s = %q, want %q (all: %v)", k, got[k], want, got)
				}
			}
		})
	}
}

type trackedTestServer struct {
	*httptest.Server
	name string
	hits atomic.Int64
}

func newTrackedTestServer(t *testing.T, name string) *trackedTestServer {
	t.Helper()
	s := &trackedTestServer{name: name}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		http.Error(w, name, http.StatusForbidden)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *trackedTestServer) reset() { s.hits.Store(0) }

func TestCapabilityGitProxyPrecedence(t *testing.T) {
	isolateTestProxyEnv(t)
	t.Cleanup(func() { platform.SetNetworkProxy("off") })
	dir := t.TempDir()
	direct := newTrackedTestServer(t, "direct")
	configured := newTrackedTestServer(t, "configured")
	globalProxy := newTrackedTestServer(t, "global")
	systemProxy := newTrackedTestServer(t, "system")
	bridgeProxy := newTrackedTestServer(t, "bridge")
	explicitProxy := newTrackedTestServer(t, "explicit")
	targetURL := direct.URL + "/team/repo.git"

	gitConfig := filepath.Join(dir, "gitconfig")
	content := "[http]\n proxy = http://127.0.0.1:1\n[http \"" + direct.URL + "/team/\"]\n proxy = " + configured.URL + "\n"
	if err := os.WriteFile(gitConfig, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", gitConfig)

	repoDir := filepath.Join(dir, "repo")
	runSetupGit(t, dir, "init", "--quiet", "--template=", repoDir)
	runSetupGit(t, repoDir, "remote", "add", "origin", targetURL)

	eng := newProxyTestEngine(t)
	allServers := []*trackedTestServer{direct, configured, globalProxy, systemProxy, bridgeProxy, explicitProxy}

	runGitAction := func(t *testing.T, action string, mode, bridgeURL string, envMap map[string]string) *trackedTestServer {
		t.Helper()
		platform.SetNetworkProxy(mode)
		if action == "runGit" {
			bridge := CapabilityBridge{
				PluginID:   "proxy-test",
				StagingDir: repoDir,
				ReadRoots:  []string{repoDir},
				ProxyURL:   bridgeURL,
				AllowIO:    true,
			}
			runProxyPluginAction(t, eng, bridge, "runGit", []string{"fetch", "origin"}, repoDir, envMap)
		} else {
			bridge := CapabilityBridge{
				PluginID:   "proxy-test",
				StagingDir: repoDir,
				ReadRoots:  []string{repoDir},
				ProxyURL:   bridgeURL,
				AllowIO:    true,
			}
			req := map[string]any{
				"command": "git",
				"args":    []string{"fetch", "origin"},
				"cwd":     repoDir,
			}
			if envMap != nil {
				req["env"] = envMap
			}
			runProxyPluginAction(t, eng, bridge, "runExec", req)
		}
		var hit []*trackedTestServer
		for _, s := range allServers {
			if s.hits.Swap(0) > 0 {
				hit = append(hit, s)
			}
		}
		if len(hit) != 1 {
			names := make([]string, 0, len(hit))
			for _, s := range hit {
				names = append(names, s.name)
			}
			t.Fatalf("%s: expected exactly one proxy/target hit, got %v", action, names)
		}
		return hit[0]
	}

	explicitEnv := func(url string) map[string]string {
		if url == "" {
			return nil
		}
		return map[string]string{"HTTP_PROXY": url, "HTTPS_PROXY": url}
	}

	for _, tc := range []struct {
		name   string
		action string
		mode   string
		bridge string
		env    map[string]string
		want   *trackedTestServer
	}{
		{"gitRun manual uses global over gitconfig", "runGit", globalProxy.URL, "", nil, globalProxy},
		{"gitRun manual bridge beats global", "runGit", globalProxy.URL, bridgeProxy.URL, nil, bridgeProxy},
		{"gitRun manual explicit beats bridge", "runGit", globalProxy.URL, bridgeProxy.URL, explicitEnv(explicitProxy.URL), explicitProxy},
		{"gitRun manual explicit beats global", "runGit", globalProxy.URL, "", explicitEnv(explicitProxy.URL), explicitProxy},
		{"gitRun off bridge", "runGit", "off", bridgeProxy.URL, nil, bridgeProxy},
		{"gitRun off explicit beats bridge", "runGit", "off", bridgeProxy.URL, explicitEnv(explicitProxy.URL), explicitProxy},
		{"gitRun off explicit only", "runGit", "off", "", explicitEnv(explicitProxy.URL), explicitProxy},
		{"gitRun off no plugin proxy direct", "runGit", "off", "", nil, direct},
		{"gitRun explicit empty disables bridge", "runGit", globalProxy.URL, bridgeProxy.URL, map[string]string{"HTTP_PROXY": "", "HTTPS_PROXY": ""}, configured},
		{"gitRun explicit http with empty https", "runGit", globalProxy.URL, bridgeProxy.URL, map[string]string{"HTTP_PROXY": explicitProxy.URL, "HTTPS_PROXY": ""}, explicitProxy},
		{"gitRun system respects gitconfig", "runGit", "", "", nil, configured},
		{"gitRun system bridge beats gitconfig", "runGit", "", bridgeProxy.URL, nil, bridgeProxy},
		{"gitRun system explicit beats bridge", "runGit", "", bridgeProxy.URL, explicitEnv(explicitProxy.URL), explicitProxy},
		{"execRun manual bridge beats global", "runExec", globalProxy.URL, bridgeProxy.URL, nil, bridgeProxy},
		{"execRun manual explicit beats bridge", "runExec", globalProxy.URL, bridgeProxy.URL, explicitEnv(explicitProxy.URL), explicitProxy},
		{"execRun manual explicit beats global -c", "runExec", globalProxy.URL, "", explicitEnv(explicitProxy.URL), explicitProxy},
		{"execRun off bridge", "runExec", "off", bridgeProxy.URL, nil, bridgeProxy},
		{"execRun off explicit beats bridge", "runExec", "off", bridgeProxy.URL, explicitEnv(explicitProxy.URL), explicitProxy},
		{"execRun off no plugin proxy direct", "runExec", "off", "", nil, direct},
		{"execRun explicit empty disables bridge", "runExec", globalProxy.URL, bridgeProxy.URL, map[string]string{"HTTP_PROXY": "", "HTTPS_PROXY": ""}, configured},
		{"execRun system respects gitconfig", "runExec", "", "", nil, configured},
		{"execRun system bridge beats gitconfig", "runExec", "", bridgeProxy.URL, nil, bridgeProxy},
		{"execRun system explicit beats bridge", "runExec", "", bridgeProxy.URL, explicitEnv(explicitProxy.URL), explicitProxy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.mode == "" {
				for _, key := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
					t.Setenv(key, systemProxy.URL)
				}
			}
			for _, s := range allServers {
				s.reset()
			}
			got := runGitAction(t, tc.action, tc.mode, tc.bridge, tc.env)
			if got != tc.want {
				t.Fatalf("hit %s, want %s", got.name, tc.want.name)
			}
		})
	}
}

func TestCapabilityGitProxySchemeSelection(t *testing.T) {
	isolateTestProxyEnv(t)
	t.Cleanup(func() { platform.SetNetworkProxy("off") })
	dir := t.TempDir()
	gitConfig := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(gitConfig, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", gitConfig)

	httpProxy := newTrackedTestServer(t, "http-proxy")
	httpsProxy := newTrackedTestServer(t, "https-proxy")
	globalProxy := newTrackedTestServer(t, "global-proxy")
	httpRepo := filepath.Join(dir, "http-repo")
	httpsRepo := filepath.Join(dir, "https-repo")
	runSetupGit(t, dir, "init", "--quiet", "--template=", httpRepo)
	runSetupGit(t, httpRepo, "remote", "add", "origin", "http://example.invalid/repo.git")
	runSetupGit(t, dir, "init", "--quiet", "--template=", httpsRepo)
	runSetupGit(t, httpsRepo, "remote", "add", "origin", "https://example.invalid/repo.git")

	eng := newProxyTestEngine(t)
	env := map[string]string{"HTTP_PROXY": httpProxy.URL, "HTTPS_PROXY": httpsProxy.URL}
	run := func(t *testing.T, repo string) *trackedTestServer {
		t.Helper()
		platform.SetNetworkProxy(globalProxy.URL)
		bridge := CapabilityBridge{
			PluginID:   "proxy-test",
			StagingDir: repo,
			ReadRoots:  []string{repo},
			AllowIO:    true,
		}
		runProxyPluginAction(t, eng, bridge, "runGit", []string{"fetch", "origin"}, repo, env)
		var hits []*trackedTestServer
		for _, s := range []*trackedTestServer{httpProxy, httpsProxy, globalProxy} {
			if s.hits.Swap(0) > 0 {
				hits = append(hits, s)
			}
		}
		if len(hits) != 1 {
			t.Fatalf("expected exactly one proxy hit, got %d", len(hits))
		}
		return hits[0]
	}

	if got := run(t, httpRepo); got != httpProxy {
		t.Fatalf("http remote hit %s, want %s", got.name, httpProxy.name)
	}
	if got := run(t, httpsRepo); got != httpsProxy {
		t.Fatalf("https remote hit %s, want %s", got.name, httpsProxy.name)
	}
}

func runSetupGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestCapabilityGitProxyInheritsUnspecifiedScheme(t *testing.T) {
	isolateTestProxyEnv(t)
	t.Cleanup(func() { platform.SetNetworkProxy("off") })
	dir := t.TempDir()
	global := newTrackedTestServer(t, "global")
	explicit := newTrackedTestServer(t, "explicit")
	configured := newTrackedTestServer(t, "configured")
	httpURL := "http://example.invalid/repo.git"
	httpsURL := "https://example.invalid/repo.git"
	config := "[http \"" + httpURL + "\"]\n proxy = " + configured.URL + "\n[http \"" + httpsURL + "\"]\n proxy = " + configured.URL + "\n"
	file := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(file, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", file)
	platform.SetNetworkProxy(global.URL)
	eng := newProxyTestEngine(t)
	bridge := CapabilityBridge{PluginID: "proxy-test", StagingDir: dir, ReadRoots: []string{dir}, AllowIO: true}
	for _, tc := range []struct {
		input string
		env   map[string]string
	}{
		{httpURL, map[string]string{"HTTPS_PROXY": explicit.URL}},
		{httpsURL, map[string]string{"HTTP_PROXY": explicit.URL}},
	} {
		for _, action := range []string{"runGit", "runExec"} {
			for _, srv := range []*trackedTestServer{global, explicit, configured} {
				srv.hits.Store(0)
			}
			if action == "runGit" {
				runProxyPluginAction(t, eng, bridge, action, []string{"ls-remote", tc.input}, dir, tc.env)
			} else {
				runProxyPluginAction(t, eng, bridge, action, map[string]any{"command": "git", "args": []string{"ls-remote", tc.input}, "cwd": dir, "env": tc.env})
			}
			if global.hits.Load() == 0 || configured.hits.Load() != 0 || explicit.hits.Load() != 0 {
				t.Fatalf("%s %s: global=%d configured=%d explicit=%d", action, tc.input, global.hits.Load(), configured.hits.Load(), explicit.hits.Load())
			}
		}
	}
}
