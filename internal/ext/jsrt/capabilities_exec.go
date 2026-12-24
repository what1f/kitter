package jsrt

import (
	"encoding/json"
	"errors"
	"fmt"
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

	extraEnv := sanitizeExecEnv(req.Env, h.bridge.ProxyURL)
	res, err := platform.RunCommandWithOptions(h.ctx, platform.CommandOptions{
		Name:           cmdName,
		Args:           req.Args,
		Dir:            cwd,
		Timeout:        timeout,
		ExtraEnv:       extraEnv,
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

func sanitizeExecEnv(env map[string]string, proxyURL string) []string {
	out := platform.ProxyEnv(nil)
	hasHTTPProxy := false
	hasHTTPSProxy := false
	for k, v := range env {
		key := strings.TrimSpace(k)
		if key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(v, '\x00') {
			continue
		}
		uk := strings.ToUpper(key)
		switch uk {
		case "LD_PRELOAD", "LD_LIBRARY_PATH", "DYLD_INSERT_LIBRARIES", "DYLD_LIBRARY_PATH", "DYLD_FRAMEWORK_PATH":
			continue
		case "HTTP_PROXY":
			out = append(out, "http_proxy="+v, "HTTP_PROXY="+v)
			hasHTTPProxy = true
			continue
		case "HTTPS_PROXY":
			out = append(out, "https_proxy="+v, "HTTPS_PROXY="+v)
			hasHTTPSProxy = true
			continue
		}
		out = append(out, key+"="+v)
	}
	if p := strings.TrimSpace(proxyURL); p != "" {
		if !hasHTTPProxy {
			out = append(out, "HTTP_PROXY="+p, "http_proxy="+p)
		}
		if !hasHTTPSProxy {
			out = append(out, "HTTPS_PROXY="+p, "https_proxy="+p)
		}
	}
	return out
}
