package platform

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/http/httpproxy"
)

type networkProxy struct {
	resolve func(*url.URL) (*url.URL, error)
	env     []string
	manual  string
	system  bool
}

var activeProxy atomic.Pointer[networkProxy]

var (
	systemHTTPProxyMu sync.RWMutex
	systemHTTPProxyFn func(*http.Request) (*url.URL, error)
)

// SetSystemHTTPProxy registers a native system proxy resolver (for example
// mygo/netproxy.Proxy) used only when Kitter is in system-follow mode.
func SetSystemHTTPProxy(fn func(*http.Request) (*url.URL, error)) {
	systemHTTPProxyMu.Lock()
	systemHTTPProxyFn = fn
	systemHTTPProxyMu.Unlock()
}

func getSystemHTTPProxy() func(*http.Request) (*url.URL, error) {
	systemHTTPProxyMu.RLock()
	defer systemHTTPProxyMu.RUnlock()
	return systemHTTPProxyFn
}

// readMacProxy is replaceable in tests to isolate them from the host's
// macOS system proxy configuration.
var readMacProxy = func() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output()
}

func ValidProxyURL(value string) bool {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || strings.ContainsAny(value, "?#") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		return err == nil && port > 0
	}
	return true
}

func SetNetworkProxy(value string) {
	cfg := httpproxy.FromEnvironment()
	p := &networkProxy{system: value == ""}
	switch {
	case value == "off":
		cfg.HTTPProxy, cfg.HTTPSProxy, cfg.NoProxy = "", "", "*"
	case ValidProxyURL(value):
		cfg.HTTPProxy, cfg.HTTPSProxy = value, value
		p.manual = value
	case runtime.GOOS == "darwin" && (cfg.HTTPProxy == "" || cfg.HTTPSProxy == ""):
		if out, err := readMacProxy(); err == nil {
			macProxy(cfg, string(out))
		}
	}
	p.resolve = cfg.ProxyFunc()
	for key, v := range map[string]string{"http_proxy": cfg.HTTPProxy, "https_proxy": cfg.HTTPSProxy, "no_proxy": cfg.NoProxy} {
		if v != "" || value == "off" {
			p.env = append(p.env, key+"="+v, strings.ToUpper(key)+"="+v)
		}
	}
	if value == "off" {
		p.env = append(p.env, "all_proxy=", "ALL_PROXY=")
	}
	activeProxy.Store(p)
}

func macProxy(cfg *httpproxy.Config, text string) {
	fields := map[string]string{}
	var bypass []string
	depth, listDepth := 0, 0

	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "}" {
			if depth == listDepth {
				listDepth = 0
			}
			depth--
			continue
		}
		k, v, ok := strings.Cut(line, " : ")
		if strings.HasSuffix(line, "{") {
			depth++
			if depth == 2 && k == "ExceptionsList" {
				listDepth = depth
			}
			continue
		}
		if !ok || (depth != 1 && depth != listDepth) {
			continue
		}
		if listDepth != 0 {
			if v != "" && v != "<local>" {
				bypass = append(bypass, strings.TrimPrefix(v, "*."))
			}
			continue
		}
		fields[k] = v
	}
	// ProxyAutoDiscoveryEnable (WPAD) and ProxyAutoConfigEnable (PAC) can be
	// reported alongside explicit static proxies. Neither can be evaluated
	// here, so ignore them and still honor enabled static HTTP(S) proxies.
	for scheme, dest := range map[string]*string{"HTTP": &cfg.HTTPProxy, "HTTPS": &cfg.HTTPSProxy} {
		if *dest != "" || fields[scheme+"Enable"] != "1" {
			continue
		}
		host, port := fields[scheme+"Proxy"], fields[scheme+"Port"]
		if host == "" || port == "" {
			continue
		}
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			continue
		}
		addr := "http://" + net.JoinHostPort(host, port)
		if ValidProxyURL(addr) {
			*dest = addr
			if cfg.NoProxy == "" {
				cfg.NoProxy = strings.Join(bypass, ",")
			}
		}
	}
}

func NetworkProxy(req *http.Request) (*url.URL, error) {
	p := activeProxy.Load()
	if p == nil {
		if fn := getSystemHTTPProxy(); fn != nil {
			return fn(req)
		}
		return http.ProxyFromEnvironment(req)
	}
	if p.system {
		if fn := getSystemHTTPProxy(); fn != nil {
			if u, err := fn(req); u != nil || err != nil {
				return u, err
			}
		}
	}
	return p.resolve(req.URL)
}

func ProxyEnv(env []string) []string {
	if p := activeProxy.Load(); p != nil {
		return append(env, p.env...)
	}
	return env
}
