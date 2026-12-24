package platform

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/net/http/httpproxy"
)

func preserveActiveProxy(t *testing.T) {
	t.Helper()
	prev := activeProxy.Load()
	t.Cleanup(func() { activeProxy.Store(prev) })
}

func isolateProxyEnv(t *testing.T) {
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

func preserveSystemHTTPProxy(t *testing.T) {
	t.Helper()
	prev := getSystemHTTPProxy()
	t.Cleanup(func() { SetSystemHTTPProxy(prev) })
}

func stubMacProxy(t *testing.T, output string) *int {
	t.Helper()
	calls := new(int)
	prev := readMacProxy
	readMacProxy = func() ([]byte, error) {
		*calls = *calls + 1
		return []byte(output), nil
	}
	t.Cleanup(func() { readMacProxy = prev })
	return calls
}

type trackedProxyServer struct {
	*httptest.Server
	name string
	hits atomic.Int64
}

func newTrackedProxyServer(t *testing.T, name string) *trackedProxyServer {
	t.Helper()
	s := &trackedProxyServer{name: name}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		http.Error(w, name, http.StatusForbidden)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *trackedProxyServer) reset() { s.hits.Store(0) }

func TestNetworkProxyModes(t *testing.T) {
	const addr = "http://127.0.0.1:7890"
	preserveActiveProxy(t)
	isolateProxyEnv(t)
	stubMacProxy(t, "")
	t.Setenv("HTTP_PROXY", addr)
	t.Setenv("HTTPS_PROXY", addr)
	req, _ := http.NewRequest("GET", "https://example.org", nil)
	for _, mode := range []string{"http://localhost:8080", "off", ""} {
		SetNetworkProxy(mode)
		got, err := defaultHTTPTransport.Proxy(req)
		if err != nil {
			t.Fatal(err)
		}
		want := mode
		if mode == "" {
			want = addr
		}
		if mode == "off" {
			if got != nil {
				t.Fatalf("off: %v", got)
			}
			continue
		}
		if got == nil || got.String() != want {
			t.Fatalf("%q: got %v, want %s", mode, got, want)
		}
	}
}

func TestMacProxy(t *testing.T) {
	cfg := &httpproxy.Config{HTTPProxy: "http://existing"}
	macProxy(cfg, "<dictionary> {\nHTTPEnable : 1\nHTTPProxy : localhost\nHTTPPort : 9999\nHTTPSEnable : 1\nHTTPSProxy : localhost\nHTTPSPort : 7890\nExceptionsList : <array> {\n0 : *.example.org\n}\n}")
	if cfg.HTTPProxy != "http://existing" || cfg.HTTPSProxy != "http://localhost:7890" || cfg.NoProxy != "example.org" {
		t.Fatal(cfg)
	}
}

func TestMacProxyEdges(t *testing.T) {
	const scoped = `
  __SCOPED__ : <dictionary> {
    en0 : <dictionary> {
      ExceptionsList : <array> {
        0 : scoped.local
      }
      HTTPEnable : 1
      HTTPPort : 8080
      HTTPProxy : scoped.proxy
      HTTPSEnable : 1
      HTTPSPort : 8443
      HTTPSProxy : scoped.proxy
    }
    utun3 : <dictionary> {
      ProxyAutoConfigEnable : 1
    }
  }
`
	for _, tc := range []struct {
		name       string
		text       string
		wantHTTP   string
		wantHTTPS  string
		wantNoPrxy string
	}{
		{
			name: "static proxy with auto discovery and exceptions",
			text: `<dictionary> {` + scoped + `
  ExceptionsList : <array> {
    0 : <local>
    1 : *.example.org
    2 : .internal
  }
  HTTPEnable : 1
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7891
  HTTPSProxy : 127.0.0.1
  ProxyAutoDiscoveryEnable : 1
}`,
			wantHTTP: "http://127.0.0.1:7890", wantHTTPS: "http://127.0.0.1:7891", wantNoPrxy: "example.org,.internal",
		},
		{
			name: "pac only",
			text: `<dictionary> {
  ProxyAutoConfigEnable : 1
  ProxyAutoConfigURLString : http://pac.example/proxy.pac
}`,
		},
		{
			name: "pac with static proxy still uses static",
			text: `<dictionary> {
  ProxyAutoConfigEnable : 1
  ProxyAutoConfigURLString : http://pac.example/proxy.pac
  HTTPEnable : 1
  HTTPProxy : 10.0.0.1
  HTTPPort : 3128
}`,
			wantHTTP: "http://10.0.0.1:3128",
		},
		{
			name: "missing and invalid ports ignored",
			text: `<dictionary> {
  HTTPEnable : 1
  HTTPProxy : no-port
  HTTPSEnable : 1
  HTTPSProxy : bad-port
  HTTPSPort : notaport
}`,
		},
		{
			name: "out of range and zero ports ignored",
			text: `<dictionary> {
  HTTPEnable : 1
  HTTPProxy : too-big
  HTTPPort : 70000
  HTTPSEnable : 1
  HTTPSProxy : zero
  HTTPSPort : 0
}`,
		},
		{
			name: "disabled proxies ignored",
			text: `<dictionary> {
  HTTPEnable : 0
  HTTPProxy : disabled
  HTTPPort : 8080
  HTTPSEnable : 0
  HTTPSProxy : disabled
  HTTPSPort : 8443
}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := new(httpproxy.Config)
			macProxy(cfg, tc.text)
			if cfg.HTTPProxy != tc.wantHTTP || cfg.HTTPSProxy != tc.wantHTTPS || cfg.NoProxy != tc.wantNoPrxy {
				t.Fatalf("got http=%q https=%q no_proxy=%q; want http=%q https=%q no_proxy=%q",
					cfg.HTTPProxy, cfg.HTTPSProxy, cfg.NoProxy, tc.wantHTTP, tc.wantHTTPS, tc.wantNoPrxy)
			}
		})
	}
}

func TestNetworkProxyEnv(t *testing.T) {
	preserveActiveProxy(t)
	isolateProxyEnv(t)
	stubMacProxy(t, "")
	for _, value := range []string{"http://localhost:7890", "off"} {
		SetNetworkProxy(value)
		env := ProxyEnv(nil)
		want := "HTTPS_PROXY=" + value
		if value == "off" {
			want = "NO_PROXY=*"
		}
		if !slices.Contains(env, want) {
			t.Fatal(want)
		}
	}
}

func TestMacProxyIgnoresScopedInterfaces(t *testing.T) {
	cfg := new(httpproxy.Config)
	macProxy(cfg, `<dictionary> {
 __SCOPED__ : <dictionary> {
 en0 : <dictionary> {
 HTTPEnable : 1
 HTTPProxy : scoped
 HTTPPort : 1234
 ExceptionsList : <array> {
 0 : vpn.test
 }
 }
 utun3 : <dictionary> {
 ProxyAutoConfigEnable : 1
 }
 }
 HTTPSEnable : 1
 HTTPSProxy : global
 HTTPSPort : 7890
 ExceptionsList : <array> {
 0 : *.example.org
 }
}`)
	if cfg.HTTPProxy != "" || cfg.HTTPSProxy != "http://global:7890" || cfg.NoProxy != "example.org" {
		t.Fatal(cfg)
	}
}

func TestNetworkProxySystemEnvAndMacFallback(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS system proxy fallback only applies on darwin")
	}
	const macOutput = `<dictionary> {
 HTTPEnable : 1
 HTTPProxy : mac-http.example
 HTTPPort : 7890
 HTTPSEnable : 1
 HTTPSProxy : mac-https.example
 HTTPSPort : 7891
}`
	t.Run("missing scheme falls back to mac proxy", func(t *testing.T) {
		preserveActiveProxy(t)
		isolateProxyEnv(t)
		calls := stubMacProxy(t, macOutput)
		t.Setenv("HTTP_PROXY", "http://env-http.example:8080")
		SetNetworkProxy("")
		if *calls != 1 {
			t.Fatalf("readMacProxy calls = %d, want 1", *calls)
		}
		httpReq, _ := http.NewRequest("GET", "http://example.org", nil)
		httpsReq, _ := http.NewRequest("GET", "https://example.org", nil)
		httpGot, err := NetworkProxy(httpReq)
		if err != nil || httpGot == nil || httpGot.String() != "http://env-http.example:8080" {
			t.Fatalf("http proxy = %v, %v", httpGot, err)
		}
		httpsGot, err := NetworkProxy(httpsReq)
		if err != nil || httpsGot == nil || httpsGot.String() != "http://mac-https.example:7891" {
			t.Fatalf("https proxy = %v, %v", httpsGot, err)
		}
	})
	t.Run("both env proxies skip mac lookup", func(t *testing.T) {
		preserveActiveProxy(t)
		isolateProxyEnv(t)
		calls := stubMacProxy(t, macOutput)
		t.Setenv("HTTP_PROXY", "http://env-http.example:8080")
		t.Setenv("HTTPS_PROXY", "https://env-https.example:8443")
		SetNetworkProxy("")
		if *calls != 0 {
			t.Fatalf("readMacProxy calls = %d, want 0", *calls)
		}
		httpsReq, _ := http.NewRequest("GET", "https://example.org", nil)
		httpsGot, err := NetworkProxy(httpsReq)
		if err != nil || httpsGot == nil || httpsGot.String() != "https://env-https.example:8443" {
			t.Fatalf("https proxy = %v, %v", httpsGot, err)
		}
	})
}

func TestGitProxyPriority(t *testing.T) {
	preserveActiveProxy(t)
	isolateProxyEnv(t)
	stubMacProxy(t, "")
	dir := t.TempDir()
	direct := newTrackedProxyServer(t, "direct")
	manual := newTrackedProxyServer(t, "manual")
	configured := newTrackedProxyServer(t, "configured")
	repoURL := direct.URL + "/team/repo.git"

	gitConfigPath := filepath.Join(dir, "gitconfig")
	content := "[http]\n proxy = http://127.0.0.1:1\n[http \"" + direct.URL + "/team/\"]\n proxy = " + configured.URL + "\n"
	if err := os.WriteFile(gitConfigPath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", gitConfigPath)

	repoDir := filepath.Join(dir, "work")
	runGitSetup(t, dir, "init", "--quiet", "--template=", repoDir)
	runGitSetup(t, repoDir, "remote", "add", "origin", repoURL)

	checkHits := func(t *testing.T, label string, want *trackedProxyServer) {
		t.Helper()
		for _, s := range []*trackedProxyServer{direct, manual, configured} {
			n := s.hits.Swap(0)
			if s == want {
				if n == 0 {
					t.Errorf("%s: expected %s to be hit", label, s.name)
				}
			} else if n != 0 {
				t.Errorf("%s: unexpected hit on %s (%d)", label, s.name, n)
			}
		}
	}

	for _, tc := range []struct {
		name string
		mode string
		want *trackedProxyServer
	}{
		{"system", "", configured},
		{"manual", manual.URL, manual},
		{"off", "off", direct},
	} {
		t.Run("ls-remote/"+tc.name, func(t *testing.T) {
			for _, s := range []*trackedProxyServer{direct, manual, configured} {
				s.reset()
			}
			SetNetworkProxy(tc.mode)
			_, _ = RunGit(t.Context(), dir, "ls-remote", repoURL)
			checkHits(t, "ls-remote", tc.want)
		})
	}

	for _, tc := range []struct {
		name string
		mode string
		want *trackedProxyServer
	}{
		{"system", "", configured},
		{"manual", manual.URL, manual},
		{"off", "off", direct},
	} {
		t.Run("fetch-origin/"+tc.name, func(t *testing.T) {
			for _, s := range []*trackedProxyServer{direct, manual, configured} {
				s.reset()
			}
			SetNetworkProxy(tc.mode)
			_, _ = RunGit(t.Context(), repoDir, "fetch", "origin")
			checkHits(t, "fetch origin", tc.want)
		})
	}
}

func runGitSetup(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestGitProxyArgsResolvesRepoConfig(t *testing.T) {
	const proxy = "http://127.0.0.1:7890"
	const remoteURL = "https://github.com/example/repo.git"
	const pushURL = "https://push.example.com/repo.git"
	override := &GitProxyOverride{HTTP: proxy, HTTPS: proxy}
	wantKey := "http.https://github.com/example/repo.git.proxy=" + proxy
	wantPushKey := "http.https://push.example.com/repo.git.proxy=" + proxy
	wantRemoteKey := "remote.origin.proxy=" + proxy

	writeRepoConfig := func(t *testing.T, dir string) string {
		t.Helper()
		config := "[core]\n\trepositoryformatversion = 0\n[remote \"origin\"]\n\turl = " + remoteURL + "\n\tpushurl = " + pushURL + "\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n"
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "config")
		if err := os.WriteFile(path, []byte(config), 0600); err != nil {
			t.Fatal(err)
		}
		return config
	}
	containsPair := func(args []string, key, value string) bool {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == key && args[i+1] == value {
				return true
			}
		}
		return false
	}
	assertProxyArgs := func(t *testing.T, args []string) {
		t.Helper()
		for _, want := range []string{wantKey, wantPushKey, wantRemoteKey} {
			if !containsPair(args, "-c", want) {
				t.Fatalf("missing %q in %v", want, args)
			}
		}
	}

	t.Run("relative -C", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "nested", "repo")
		config := writeRepoConfig(t, filepath.Join(repo, ".git"))
		args := gitProxyArgs([]string{"git", "-C", "nested/repo", "fetch", "origin"}, root, override)
		assertProxyArgs(t, args)
		got, err := os.ReadFile(filepath.Join(repo, ".git", "config"))
		if err != nil || string(got) != config {
			t.Fatalf("repo config was modified: %v %q", err, got)
		}
	})

	t.Run("multiple -C relative to previous", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "nested", "repo")
		writeRepoConfig(t, filepath.Join(repo, ".git"))
		args := gitProxyArgs([]string{"git", "-C", "nested", "-C", "repo", "fetch", "origin"}, root, override)
		assertProxyArgs(t, args)
	})

	t.Run("dot git file", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "worktree")
		gitDir := filepath.Join(root, "gitdirs", "wt")
		if err := os.MkdirAll(repo, 0o755); err != nil {
			t.Fatal(err)
		}
		writeRepoConfig(t, gitDir)
		if err := os.WriteFile(filepath.Join(repo, ".git"), []byte("gitdir: ../gitdirs/wt\n"), 0600); err != nil {
			t.Fatal(err)
		}
		args := gitProxyArgs([]string{"git", "-C", "worktree", "fetch", "origin"}, root, override)
		assertProxyArgs(t, args)
	})

	t.Run("dot git file with commondir", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "worktree")
		gitDir := filepath.Join(root, "gitdirs", "wt")
		commonDir := filepath.Join(root, "gitdirs", "common")
		if err := os.MkdirAll(repo, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(gitDir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeRepoConfig(t, commonDir)
		if err := os.WriteFile(filepath.Join(gitDir, "commondir"), []byte("../common\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".git"), []byte("gitdir: ../gitdirs/wt\n"), 0600); err != nil {
			t.Fatal(err)
		}
		args := gitProxyArgs([]string{"git", "-C", "worktree", "fetch", "origin"}, root, override)
		assertProxyArgs(t, args)
	})

	t.Run("does not treat subcommand -C as repo path", func(t *testing.T) {
		root := t.TempDir()
		repo := filepath.Join(root, "repo")
		writeRepoConfig(t, filepath.Join(repo, ".git"))
		args := gitProxyArgs([]string{"git", "-C", "repo", "log", "-C"}, root, override)
		assertProxyArgs(t, args)
	})
}

func TestUpdateClientUsesCurrentProxy(t *testing.T) {
	preserveActiveProxy(t)
	isolateProxyEnv(t)
	stubMacProxy(t, "")
	var proxyHits atomic.Int64
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer proxyServer.Close()
	var directHits atomic.Int64
	directServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		directHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer directServer.Close()

	client := NewUpdateHTTPClient()
	SetNetworkProxy(proxyServer.URL)
	// httpproxy bypasses proxies for loopback hosts, so use a non-loopback URL
	// to verify the request actually goes through the configured proxy.
	res, err := client.Get("http://updates.invalid/feed.json")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("proxied status = %s", res.Status)
	}
	if proxyHits.Load() != 1 || directHits.Load() != 0 {
		t.Fatalf("proxied hits: proxy=%d direct=%d", proxyHits.Load(), directHits.Load())
	}

	SetNetworkProxy("off")
	res, err = client.Get(directServer.URL + "/update.zip")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("direct status = %s", res.Status)
	}
	if proxyHits.Load() != 1 || directHits.Load() != 1 {
		t.Fatalf("off hits: proxy=%d direct=%d", proxyHits.Load(), directHits.Load())
	}
	req, _ := http.NewRequest("GET", "https://updates.invalid", nil)
	if got, err := client.Transport.(*http.Transport).Proxy(req); got != nil || err != nil {
		t.Fatal(got, err)
	}
}

func TestGitProxyArgsWithURL(t *testing.T) {
	const proxy = "http://127.0.0.1:7890"
	override := &GitProxyOverride{HTTP: proxy, HTTPS: proxy}
	args := gitProxyArgs([]string{"git", "ls-remote", "https://github.com/example/repo.git"}, t.TempDir(), override)
	if !slices.Contains(args, "http.proxy="+proxy) ||
		!slices.Contains(args, "http.https://github.com/example/repo.git.proxy="+proxy) {
		t.Fatalf("unexpected args: %v", args)
	}
	argv := []string{"git", "status"}
	if got := gitProxyArgs(argv, "", nil); !slices.Equal(got, argv) {
		t.Fatalf("nil proxy should keep argv unchanged: %v", got)
	}
	if got := gitProxyArgs(argv, "", &GitProxyOverride{}); !slices.Equal(got, argv) {
		t.Fatalf("empty override should not inject args: %v", got)
	}
}

func TestGitProxyArgsPerScheme(t *testing.T) {
	const httpProxy = "http://http.example:1111"
	const httpsProxy = "http://https.example:2222"
	dir := t.TempDir()
	args := gitProxyArgs([]string{
		"git", "ls-remote",
		"http://a.example/repo.git",
		"https://b.example/repo.git",
	}, dir, &GitProxyOverride{HTTP: httpProxy, HTTPS: httpsProxy})
	if slices.Contains(args, "http.proxy="+httpProxy) || slices.Contains(args, "http.proxy="+httpsProxy) {
		t.Fatalf("scheme-specific proxies must not be mixed into generic http.proxy: %v", args)
	}
	if !slices.Contains(args, "http.http://a.example/repo.git.proxy="+httpProxy) {
		t.Fatalf("missing http scheme proxy: %v", args)
	}
	if !slices.Contains(args, "http.https://b.example/repo.git.proxy="+httpsProxy) {
		t.Fatalf("missing https scheme proxy: %v", args)
	}

	onlyHTTP := gitProxyArgs([]string{"git", "ls-remote", "http://a.example/repo.git", "https://b.example/repo.git"}, dir, &GitProxyOverride{HTTP: httpProxy})
	if !slices.Contains(onlyHTTP, "http.http://a.example/repo.git.proxy="+httpProxy) ||
		slices.Contains(onlyHTTP, "http.https://b.example/repo.git.proxy=") ||
		slices.Contains(onlyHTTP, "http.proxy="+httpProxy) {
		t.Fatalf("unexpected http-only args: %v", onlyHTTP)
	}
}

func TestGitProxyConfig(t *testing.T) {
	manual := &networkProxy{manual: "http://kitter:7890"}
	system := &networkProxy{}
	for _, tc := range []struct {
		name string
		p    *networkProxy
		opts CommandOptions
		want *GitProxyOverride
	}{
		{"explicit override wins", manual, CommandOptions{ProxyOverride: &GitProxyOverride{HTTP: "http://plugin:1111", HTTPS: "http://plugin:1111"}}, &GitProxyOverride{HTTP: "http://plugin:1111", HTTPS: "http://plugin:1111"}},
		{"inherit unspecified HTTP", manual, CommandOptions{ProxyOverride: &GitProxyOverride{HTTPS: "http://plugin:1111", InheritHTTP: true}}, &GitProxyOverride{HTTP: "http://kitter:7890", HTTPS: "http://plugin:1111"}},
		{"inherit unspecified HTTPS", manual, CommandOptions{ProxyOverride: &GitProxyOverride{HTTP: "http://plugin:1111", InheritHTTPS: true}}, &GitProxyOverride{HTTP: "http://plugin:1111", HTTPS: "http://kitter:7890"}},
		{"explicit empty suppresses manual", manual, CommandOptions{ProxyOverride: &GitProxyOverride{}}, &GitProxyOverride{}},
		{"extra env overrides manual", manual, CommandOptions{ExtraEnv: []string{"HTTPS_PROXY=http://plugin:2222"}}, &GitProxyOverride{HTTP: "http://kitter:7890", HTTPS: "http://plugin:2222"}},
		{"empty extra env disables http", manual, CommandOptions{ExtraEnv: []string{"HTTP_PROXY="}}, &GitProxyOverride{HTTP: "", HTTPS: "http://kitter:7890"}},
		{"both empty extra env disables manual", manual, CommandOptions{ExtraEnv: []string{"HTTP_PROXY=", "HTTPS_PROXY="}}, &GitProxyOverride{}},
		{"manual default", manual, CommandOptions{ExtraEnv: []string{"GIT_TERMINAL_PROMPT=0"}}, &GitProxyOverride{HTTP: "http://kitter:7890", HTTPS: "http://kitter:7890"}},
		{"system ignores extra env", system, CommandOptions{ExtraEnv: []string{"HTTPS_PROXY=http://plugin:2222"}}, nil},
		{"nil proxy uses explicit override", nil, CommandOptions{ProxyOverride: &GitProxyOverride{HTTP: "http://plugin:3333", HTTPS: "http://plugin:3333"}}, &GitProxyOverride{HTTP: "http://plugin:3333", HTTPS: "http://plugin:3333"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := gitProxyConfig(tc.p, tc.opts)
			if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCommandBasename(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"git", "git"},
		{"/usr/bin/git", "git"},
		{"/usr/local/bin/git.exe", "git"},
		{`C:\Program Files\Git\cmd\git.exe`, "git"},
		{`C:\Program Files\Git\cmd\GIT.EXE`, "git"},
		{"/usr/bin/npx", "npx"},
		{"claude.EXE", "claude"},
		{"/usr/bin/notgit", "notgit"},
	} {
		if got := commandBasename(tc.in); got != tc.want {
			t.Errorf("commandBasename(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSystemHTTPProxyRouting(t *testing.T) {
	preserveActiveProxy(t)
	preserveSystemHTTPProxy(t)
	isolateProxyEnv(t)
	stubMacProxy(t, "")
	const systemURL = "http://system.example:7890"
	calls := 0
	SetSystemHTTPProxy(func(req *http.Request) (*url.URL, error) {
		calls++
		return url.Parse(systemURL)
	})
	req, _ := http.NewRequest("GET", "https://example.org", nil)
	client := NewUpdateHTTPClient()
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatal("unexpected transport type")
	}

	SetNetworkProxy("")
	if got, err := NetworkProxy(req); err != nil || got == nil || got.String() != systemURL {
		t.Fatalf("system NetworkProxy = %v, %v", got, err)
	}
	if got, err := transport.Proxy(req); err != nil || got == nil || got.String() != systemURL {
		t.Fatalf("system update client proxy = %v, %v", got, err)
	}
	if calls != 2 {
		t.Fatalf("system resolver calls = %d, want 2", calls)
	}

	calls = 0
	const manualURL = "http://manual.example:8080"
	SetNetworkProxy(manualURL)
	if got, err := NetworkProxy(req); err != nil || got == nil || got.String() != manualURL {
		t.Fatalf("manual NetworkProxy = %v, %v", got, err)
	}
	if got, err := transport.Proxy(req); err != nil || got == nil || got.String() != manualURL {
		t.Fatalf("manual update client proxy = %v, %v", got, err)
	}
	if calls != 0 {
		t.Fatalf("manual mode should not call system resolver, calls = %d", calls)
	}

	calls = 0
	SetNetworkProxy("off")
	if got, err := NetworkProxy(req); err != nil || got != nil {
		t.Fatalf("off NetworkProxy = %v, %v", got, err)
	}
	if got, err := transport.Proxy(req); err != nil || got != nil {
		t.Fatalf("off update client proxy = %v, %v", got, err)
	}
	if calls != 0 {
		t.Fatalf("off mode should not call system resolver, calls = %d", calls)
	}
}

func TestParseGitConfigRemoteURLs(t *testing.T) {
	text := `# comment
[core]
	repositoryformatversion = 0
[remote "origin"]
	url = https://github.com/example/repo.git # trailing comment
	pushurl = https://push.example.com/origin.git
	fetch = +refs/heads/*:refs/remotes/origin/*
[remote "quoted"]
	url = "https://git.example.com/a/b.git"
[remote.upstream]
	url = http://upstream.example/repo.git
	pushurl = "http://upstream.example/push.git"
[branch "main"]
	remote = origin
	url = https://ignored.example.com/repo.git
`
	got := parseGitConfigRemoteURLs(text)
	want := []string{
		"https://github.com/example/repo.git",
		"https://push.example.com/origin.git",
		"https://git.example.com/a/b.git",
		"http://upstream.example/repo.git",
		"http://upstream.example/push.git",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	remotes := parseGitConfigRemotes(text)
	var names []string
	for _, r := range remotes.remotes {
		names = append(names, r.name)
	}
	if !slices.Equal(names, []string{"origin", "quoted", "upstream"}) {
		t.Fatalf("remote names = %q", names)
	}
	if !slices.Equal(remotes.remotes[0].urls, []string{
		"https://github.com/example/repo.git",
		"https://push.example.com/origin.git",
	}) {
		t.Fatalf("origin urls = %q", remotes.remotes[0].urls)
	}
}

func TestManualGitProxyOverridesRewrittenAndUserURLs(t *testing.T) {
	preserveActiveProxy(t)
	isolateProxyEnv(t)
	stubMacProxy(t, "")
	dir := t.TempDir()
	direct := newTrackedProxyServer(t, "direct")
	manual := newTrackedProxyServer(t, "manual")
	configured := newTrackedProxyServer(t, "configured")
	rewritten := direct.URL + "/team/repo.git"
	userURL := "http://alice@" + strings.TrimPrefix(direct.URL, "http://") + "/team/repo.git"
	for _, tc := range []struct{ name, input, matchingURL, extra string }{
		{"insteadOf", "https://example.invalid/team/repo.git", rewritten, "[url \"" + direct.URL + "/\"]\n insteadOf = https://example.invalid/\n"},
		{"username", userURL, userURL, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Exercise include processing through Git rather than a custom parser.
			included := filepath.Join(dir, "included")
			config := "[http \"" + tc.matchingURL + "\"]\n proxy = " + configured.URL + "\n"
			if err := os.WriteFile(included, []byte(config), 0600); err != nil {
				t.Fatal(err)
			}
			global := filepath.Join(dir, "gitconfig")
			globalConfig := "[include]\n path = included\n" + tc.extra
			if err := os.WriteFile(global, []byte(globalConfig), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_CONFIG_GLOBAL", global)
			for _, mode := range []struct {
				value string
				want  *trackedProxyServer
			}{
				{"", configured}, {manual.URL, manual}, {"off", direct},
			} {
				for _, server := range []*trackedProxyServer{direct, manual, configured} {
					server.reset()
				}
				SetNetworkProxy(mode.value)
				_, _ = RunGit(t.Context(), dir, "ls-remote", tc.input)
				for _, server := range []*trackedProxyServer{direct, manual, configured} {
					if (server.hits.Load() > 0) != (server == mode.want) {
						t.Fatalf("mode %q: %s hits = %d, expected %s only", mode.value, server.name, server.hits.Load(), mode.want.name)
					}
				}
			}
			for path, want := range map[string]string{included: config, global: globalConfig} {
				got, err := os.ReadFile(path)
				if err != nil || string(got) != want {
					t.Fatalf("Git config modified: %s (%v)", path, err)
				}
			}
		})
	}
}
