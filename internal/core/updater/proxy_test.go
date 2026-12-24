package updater

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/what1f/kitter/internal/platform"
)

func TestClientUsesCurrentProxy(t *testing.T) {
	t.Cleanup(func() { platform.SetNetworkProxy("") })
	for _, key := range []string{
		"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy",
		"NO_PROXY", "no_proxy", "ALL_PROXY", "all_proxy", "REQUEST_METHOD",
	} {
		t.Setenv(key, "")
	}

	var proxyHits atomic.Int64
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v9.9.9","name":"Proxied","body":"notes","assets":[]}`))
	}))
	defer proxyServer.Close()

	var directHits atomic.Int64
	directServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		directHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v8.8.8","name":"Direct","body":"notes","assets":[]}`))
	}))
	defer directServer.Close()

	// httpproxy bypasses proxies for loopback hosts, so the proxied check uses
	// a non-loopback endpoint served by the test proxy.
	client := NewClient(WithEndpoint("http://updates.invalid/releases/latest"))

	platform.SetNetworkProxy(proxyServer.URL)
	rel, err := client.CheckLatest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "9.9.9" {
		t.Fatalf("proxied version = %q", rel.Version)
	}
	if proxyHits.Load() != 1 || directHits.Load() != 0 {
		t.Fatalf("proxied hits: proxy=%d direct=%d", proxyHits.Load(), directHits.Load())
	}

	platform.SetNetworkProxy("off")
	req, _ := http.NewRequest("GET", "http://updates.invalid/", nil)
	if got, err := client.HTTPClient.Transport.(*http.Transport).Proxy(req); got != nil || err != nil {
		t.Fatalf("proxy after off = %v, %v", got, err)
	}
	client.Endpoint = directServer.URL + "/releases/latest"
	rel, err = client.CheckLatest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rel.Version != "8.8.8" {
		t.Fatalf("direct version = %q", rel.Version)
	}
	if proxyHits.Load() != 1 || directHits.Load() != 1 {
		t.Fatalf("off hits: proxy=%d direct=%d", proxyHits.Load(), directHits.Load())
	}
}
