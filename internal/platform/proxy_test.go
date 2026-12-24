package platform

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/http/httpproxy"
)

func TestNetworkProxyModes(t *testing.T) {
	const addr = "http://127.0.0.1:7890"
	t.Setenv("HTTPS_PROXY", addr)
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	defer activeProxy.Store(activeProxy.Load())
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

func TestNetworkProxyEnv(t *testing.T) {
	old := activeProxy.Load()
	defer activeProxy.Store(old)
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

func TestGitProxyPriority(t *testing.T) {
	defer activeProxy.Store(activeProxy.Load())
	for _, key := range []string{"NO_PROXY", "no_proxy", "ALL_PROXY", "all_proxy"} {
		t.Setenv(key, "")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	server := func(name string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, name, http.StatusForbidden) }))
		t.Cleanup(s.Close)
		return s
	}
	direct, manual, configured := server("direct"), server("manual"), server("configured")
	repo := direct.URL + "/team/repo.git"
	path := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(path, []byte("[http]\n proxy = http://127.0.0.1:1\n[http \""+direct.URL+"/team/\"]\n proxy = "+configured.URL+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", path)
	for _, tc := range []struct{ mode, want string }{{"", "configured"}, {manual.URL, "manual"}, {"off", "direct"}} {
		SetNetworkProxy(tc.mode)
		res, err := RunGit(t.Context(), dir, "ls-remote", repo)
		if !strings.Contains(string(res.Stderr), tc.want) {
			t.Errorf("mode %q: %s %v", tc.mode, res.Stderr, err)
		}
	}
}

func TestUpdateClientUsesCurrentProxy(t *testing.T) {
	defer activeProxy.Store(activeProxy.Load())
	client := NewUpdateHTTPClient()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer proxy.Close()
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	SetNetworkProxy(proxy.URL)
	for _, path := range []string{"feed.json", "update.zip"} {
		res, err := client.Get("http://updates.invalid/" + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNoContent {
			t.Fatal(res.Status)
		}
	}
	SetNetworkProxy("off")
	req, _ := http.NewRequest("GET", "https://updates.invalid", nil)
	if got, err := client.Transport.(*http.Transport).Proxy(req); got != nil || err != nil {
		t.Fatal(got, err)
	}
}
