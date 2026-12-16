package platform

import (
	"golang.org/x/net/http/httpproxy"
	"net/http"
	"slices"
	"testing"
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
	macProxy(cfg, "HTTPEnable : 1\nHTTPProxy : localhost\nHTTPPort : 9999\nHTTPSEnable : 1\nHTTPSProxy : localhost\nHTTPSPort : 7890\nExceptionsList : <array> {\n0 : *.example.org\n}")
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
