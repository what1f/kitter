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
	"sync/atomic"
	"time"

	"golang.org/x/net/http/httpproxy"
)

type networkProxy struct {
	resolve func(*url.URL) (*url.URL, error)
	env     []string
}

var activeProxy atomic.Pointer[networkProxy]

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
	switch {
	case value == "off":
		cfg.HTTPProxy, cfg.HTTPSProxy, cfg.NoProxy = "", "", "*"
	case ValidProxyURL(value):
		cfg.HTTPProxy, cfg.HTTPSProxy = value, value
	case runtime.GOOS == "darwin" && (cfg.HTTPProxy == "" || cfg.HTTPSProxy == ""):
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "/usr/sbin/scutil", "--proxy").Output(); err == nil {
			macProxy(cfg, string(out))
		}
	}
	p := &networkProxy{resolve: cfg.ProxyFunc()}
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
	inList := false
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "}" {
			inList = false
			continue
		}
		k, v, ok := strings.Cut(line, " : ")
		if !ok {
			continue
		}
		if k == "ExceptionsList" {
			inList = true
			continue
		}
		if inList {
			if v != "<local>" {
				bypass = append(bypass, strings.TrimPrefix(v, "*."))
			}
			continue
		}
		fields[k] = v
	}
	if fields["ProxyAutoConfigEnable"] == "1" || fields["ProxyAutoDiscoveryEnable"] == "1" {
		return
	}
	for scheme, dest := range map[string]*string{"HTTP": &cfg.HTTPProxy, "HTTPS": &cfg.HTTPSProxy} {
		if *dest != "" || fields[scheme+"Enable"] != "1" {
			continue
		}
		addr := "http://" + net.JoinHostPort(fields[scheme+"Proxy"], fields[scheme+"Port"])
		if ValidProxyURL(addr) {
			*dest = addr
			if cfg.NoProxy == "" {
				cfg.NoProxy = strings.Join(bypass, ",")
			}
		}
	}
}

func NetworkProxy(req *http.Request) (*url.URL, error) {
	if p := activeProxy.Load(); p != nil {
		return p.resolve(req.URL)
	}
	return http.ProxyFromEnvironment(req)
}

func ProxyEnv(env []string) []string {
	if p := activeProxy.Load(); p != nil {
		return append(env, p.env...)
	}
	return env
}
