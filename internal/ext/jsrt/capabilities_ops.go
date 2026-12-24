package jsrt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

const (
	defaultGitHubOAuth = "https://github.com"
	envGitHubOAuthBase = "KITTER_GITHUB_OAUTH_BASE"
)

type capHandler struct {
	ctx        context.Context
	bridge     CapabilityBridge
	writeRoots []string
	readRoots  []string
}

func buildCapBridge(ctx context.Context, b CapabilityBridge) map[string]any {
	writeRoots := collectRoots(b.StagingDir, b.WriteRoots)
	readRoots := collectRoots("", append(append([]string(nil), writeRoots...), b.ReadRoots...))
	h := &capHandler{ctx: ctx, bridge: b, writeRoots: writeRoots, readRoots: readRoots}

	guard := func(fn func(*moejs.Realm, []moejs.Value) (moejs.Value, error)) moejs.NativeFunc {
		return moejs.NativeFunc(func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			if !h.bridge.AllowIO {
				return moejs.Undefined(), errors.New("capability I/O is disabled during plugin evaluation")
			}
			return fn(r, args)
		})
	}

	return map[string]any{
		"httpFetch":       guard(h.httpFetch),
		"gitRun":          guard(h.gitRun),
		"execRun":         guard(h.execRun),
		"execFind":        guard(h.execFind),
		"extractZip":      guard(h.extractZip),
		"createZip":       guard(h.createZip),
		"fsReadText":      guard(h.fsReadText),
		"fsWriteText":     guard(h.fsWriteText),
		"fsListDir":       guard(h.fsListDir),
		"fsExists":        guard(h.fsExists),
		"fsCopyDir":       guard(h.fsCopyDir),
		"fsHashDir":       guard(h.fsHashDir),
		"fsStat":          guard(h.fsStat),
		"fsMkdir":         guard(h.fsMkdir),
		"fsRemove":        guard(h.fsRemove),
		"secretGet":       guard(h.secretGet),
		"secretSet":       guard(h.secretSet),
		"secretDelete":    guard(h.secretDelete),
		"deviceFlowStart": guard(h.deviceFlowStart),
		"deviceFlowPoll":  guard(h.deviceFlowPoll),
		"scanUnmanaged":   guard(h.scanUnmanaged),
	}
}

func (h *capHandler) httpFetch(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	raw, err := jsArgToJSON(r, moejs.Arg(args, 0))
	if err != nil {
		return moejs.Undefined(), err
	}
	var req struct {
		Method             string            `json:"method"`
		URL                string            `json:"url"`
		Headers            map[string]string `json:"headers"`
		Body               string            `json:"body"`
		BodyFile           string            `json:"bodyFile"`
		SaveTo             string            `json:"saveTo"`
		TimeoutMs          int               `json:"timeoutMs"`
		MaxBytes           int64             `json:"maxBytes"`
		RequireHTTPS       bool              `json:"requireHTTPS"`
		FollowRedirects    *bool             `json:"followRedirects"`
		InsecureSkipVerify bool              `json:"insecureSkipVerify"`
		ProxyURL           string            `json:"proxyURL"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return moejs.Undefined(), err
	}
	bodyFile := strings.TrimSpace(req.BodyFile)
	if bodyFile != "" {
		if _, err := checkPathWithinRoots(bodyFile, h.readRoots); err != nil {
			return moejs.Undefined(), fmt.Errorf("http bodyFile denied: %w", err)
		}
	}
	saveTo := strings.TrimSpace(req.SaveTo)
	if saveTo != "" {
		if _, err := checkPathWithinRoots(saveTo, h.writeRoots); err != nil {
			return moejs.Undefined(), fmt.Errorf("http saveTo denied: %w", err)
		}
	}
	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		maxBytes = h.bridge.MaxHTTPBytes
	}
	proxyURL := req.ProxyURL
	if proxyURL == "" {
		proxyURL = h.bridge.ProxyURL
	}
	resp, err := platform.DoHTTP(h.ctx, platform.HTTPRequest{
		Method:             req.Method,
		URL:                req.URL,
		Headers:            req.Headers,
		Body:               req.Body,
		BodyFile:           bodyFile,
		SaveTo:             saveTo,
		Timeout:            time.Duration(req.TimeoutMs) * time.Millisecond,
		MaxBytes:           maxBytes,
		RequireHTTPS:       h.bridge.RequireHTTPS || req.RequireHTTPS,
		FollowRedirects:    req.FollowRedirects,
		InsecureSkipVerify: req.InsecureSkipVerify,
		ProxyURL:           proxyURL,
	})
	if err != nil {
		return moejs.Undefined(), err
	}
	return toJSJSON(r, resp)
}

func (h *capHandler) gitRun(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	rawArgs, err := jsArgToJSON(r, moejs.Arg(args, 0))
	if err != nil {
		return moejs.Undefined(), err
	}
	var gitArgs []string
	if err := json.Unmarshal(rawArgs, &gitArgs); err != nil {
		return moejs.Undefined(), err
	}
	cwd := ""
	if len(args) > 1 && !args[1].IsUndefined() && !args[1].IsNull() {
		s, err := r.ToString(args[1])
		if err != nil {
			return moejs.Undefined(), err
		}
		cwd = strings.TrimSpace(s.String())
	}
	if cwd != "" {
		if _, err := checkPathWithinRoots(cwd, h.readRoots); err != nil {
			return moejs.Undefined(), fmt.Errorf("git cwd denied: %w", err)
		}
	} else if h.bridge.StagingDir != "" {
		cwd = h.bridge.StagingDir
	}
	extraEnv := []string{"GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=Never"}
	if len(args) > 2 && !args[2].IsUndefined() && !args[2].IsNull() {
		rawEnv, err := jsArgToJSON(r, args[2])
		if err != nil {
			return moejs.Undefined(), err
		}
		var envMap map[string]string
		if err := json.Unmarshal(rawEnv, &envMap); err != nil {
			return moejs.Undefined(), err
		}
		extraEnv = append(extraEnv, filterSafeGitEnv(envMap)...)
	}
	res, err := platform.RunCommandWithEnv(h.ctx, cwd, 0, extraEnv, "git", gitArgs...)
	if err != nil {
		var cmdErr *platform.CommandError
		if errors.As(err, &cmdErr) && cmdErr.ExitCode >= 0 && h.ctx.Err() == nil {
			return toJSJSON(r, map[string]any{
				"ok": false, "exitCode": cmdErr.ExitCode,
				"stdout": string(res.Stdout), "stderr": string(res.Stderr),
			})
		}
		return moejs.Undefined(), err
	}
	return toJSJSON(r, map[string]any{
		"ok": true, "exitCode": 0,
		"stdout": string(res.Stdout), "stderr": string(res.Stderr),
	})
}

func (h *capHandler) secretGet(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	key, err := oneStringArg(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	val, err := platform.LoadSecret(h.bridge.PluginID, key)
	if errors.Is(err, domain.ErrNotFound) {
		return moejs.String(""), nil
	}
	if err != nil {
		return moejs.Undefined(), err
	}
	return moejs.String(val), nil
}

func (h *capHandler) secretSet(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	key, val, err := twoStringArgs(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	if err := platform.SaveSecret(h.bridge.PluginID, key, val); err != nil {
		return moejs.Undefined(), err
	}
	return moejs.Bool(true), nil
}

func (h *capHandler) secretDelete(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	key, err := oneStringArg(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	if err := platform.DeleteSecret(h.bridge.PluginID, key); err != nil {
		return moejs.Undefined(), err
	}
	return moejs.Bool(true), nil
}

func (h *capHandler) deviceFlowStart(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	clientID, scope, err := twoStringArgs(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	return callDeviceFlow(h.ctx, r, "/login/device/code", url.Values{
		"client_id": {clientID}, "scope": {scope},
	}, h.bridge.ProxyURL)
}

func (h *capHandler) deviceFlowPoll(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	clientID, deviceCode, err := twoStringArgs(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	return callDeviceFlow(h.ctx, r, "/login/oauth/access_token", url.Values{
		"client_id": {clientID}, "device_code": {deviceCode},
		"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"},
	}, h.bridge.ProxyURL)
}

func (h *capHandler) scanUnmanaged(r *moejs.Realm, _ []moejs.Value) (moejs.Value, error) {
	if h.bridge.ScanUnmanaged == nil {
		return r.FromGo(json.RawMessage("[]"))
	}
	raw, err := h.bridge.ScanUnmanaged(h.ctx)
	if err != nil {
		return moejs.Undefined(), err
	}
	if len(raw) == 0 {
		return r.FromGo(json.RawMessage("[]"))
	}
	return r.FromGo(json.RawMessage(raw))
}

func callDeviceFlow(ctx context.Context, r *moejs.Realm, endpoint string, form url.Values, proxyURL string) (moejs.Value, error) {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv(envGitHubOAuthBase)), "/")
	if base == "" {
		base = defaultGitHubOAuth
	}
	resp, err := platform.DoHTTP(ctx, platform.HTTPRequest{
		Method: "POST",
		URL:    base + endpoint,
		Headers: map[string]string{
			"Accept": "application/json", "Content-Type": "application/x-www-form-urlencoded",
		},
		Body:     form.Encode(),
		ProxyURL: proxyURL,
	})
	if err != nil {
		return moejs.Undefined(), err
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return moejs.Undefined(), fmt.Errorf("OAuth endpoint returned HTTP %d: %s", resp.Status, strings.TrimSpace(resp.Body))
	}
	return r.FromGo(json.RawMessage(resp.Body))
}

func jsArgToJSON(r *moejs.Realm, v moejs.Value) ([]byte, error) {
	if v.IsString() {
		s, err := r.ToString(v)
		if err != nil {
			return nil, err
		}
		return []byte(s.String()), nil
	}
	b, _, err := r.AppendJSON(nil, v)
	return b, err
}

func toJSJSON(r *moejs.Realm, v any) (moejs.Value, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return moejs.Undefined(), err
	}
	return r.FromGo(json.RawMessage(data))
}

func oneStringArg(r *moejs.Realm, args []moejs.Value) (string, error) {
	s, err := r.ToString(moejs.Arg(args, 0))
	if err != nil {
		return "", err
	}
	return s.String(), nil
}

func twoStringArgs(r *moejs.Realm, args []moejs.Value) (string, string, error) {
	a, err := r.ToString(moejs.Arg(args, 0))
	if err != nil {
		return "", "", err
	}
	b, err := r.ToString(moejs.Arg(args, 1))
	if err != nil {
		return "", "", err
	}
	return a.String(), b.String(), nil
}

func filterSafeGitEnv(env map[string]string) []string {
	var out []string
	for k, v := range env {
		uk := strings.ToUpper(strings.TrimSpace(k))
		if uk == "GIT_AUTHOR_NAME" || uk == "GIT_AUTHOR_EMAIL" ||
			uk == "GIT_COMMITTER_NAME" || uk == "GIT_COMMITTER_EMAIL" ||
			uk == "GIT_CONFIG_COUNT" || strings.HasPrefix(uk, "GIT_CONFIG_KEY_") ||
			strings.HasPrefix(uk, "GIT_CONFIG_VALUE_") ||
			uk == "HTTP_PROXY" || uk == "HTTPS_PROXY" || uk == "NO_PROXY" {
			out = append(out, uk+"="+v)
		}
	}
	return out
}
