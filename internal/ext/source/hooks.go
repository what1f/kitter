package source

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/jsrt"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

const preludeModuleName = "kitter-source"

//go:embed prelude.js
var preludeJS string

// Callbacks supplies optional host hooks and constraints for Source plugin invocations.
type Callbacks struct {
	ReadRoots     []string
	ProxyURL      string
	RequireHTTPS  bool
	ScanUnmanaged func(ctx context.Context) ([]domain.SourceCandidate, error)
}

// Executor runs Source plugin specs and actions on a shared CapabilityEngine.
type Executor struct {
	engine *jsrt.CapabilityEngine
}

// NewExecutor creates a Source plugin executor with default resource limits.
func NewExecutor() (*Executor, error) {
	return NewExecutorWithOptions(jsrt.DefaultCapabilityMemoryLimit, jsrt.DefaultCapabilityTimeout)
}

// NewExecutorWithOptions creates a Source plugin executor with custom limits.
func NewExecutorWithOptions(memoryLimit int64, timeout time.Duration) (*Executor, error) {
	eng, err := jsrt.NewCapabilityEngine(jsrt.CapabilityOptions{
		PreludeModule: preludeModuleName,
		PreludeSource: preludeJS,
		MemoryLimit:   memoryLimit,
		Timeout:       timeout,
	})
	if err != nil {
		return nil, err
	}
	return &Executor{engine: eng}, nil
}

// Describe evaluates a Source plugin with I/O disabled and returns its validated Spec.
func (e *Executor) Describe(ctx context.Context, src PluginSource) (*Spec, error) {
	raw, err := e.engine.EvalCapabilityPlugin(ctx, src.Name, src.Code)
	if err != nil {
		return nil, err
	}
	return ParseSpec(raw)
}

// Match executes a Source plugin's pure match(input) predicate with I/O disabled.
func (e *Executor) Match(ctx context.Context, def *PluginDef, input string) (bool, error) {
	if def == nil || def.Spec == nil || !def.Spec.HasMatch {
		return false, nil
	}
	arg, err := json.Marshal(input)
	if err != nil {
		return false, err
	}
	raw, err := e.engine.RunModuleAction(ctx, def.Source.Name, def.Source.Code, "match", [][]byte{arg}, jsrt.CapabilityBridge{
		PluginID: def.ID,
		AllowIO:  false,
	})
	if err != nil {
		return false, err
	}
	var matched bool
	if err := json.Unmarshal(raw, &matched); err != nil {
		return false, fmt.Errorf("source %q match returned non-boolean: %w", def.ID, err)
	}
	return matched, nil
}

// Fetch invokes a Source plugin's fetch(ctx, input) hook inside stagingDir.
func (e *Executor) Fetch(
	ctx context.Context,
	def *PluginDef,
	input string,
	stagingDir string,
	cb Callbacks,
) (*domain.SourceFetchResult, error) {
	if def == nil || def.Spec == nil {
		return nil, fmt.Errorf("source plugin is nil: %w", domain.ErrInvalidArgument)
	}
	if stagingDir == "" {
		return nil, fmt.Errorf("stagingDir is required: %w", domain.ErrInvalidArgument)
	}
	if err := platform.EnsureDir(stagingDir); err != nil {
		return nil, err
	}
	arg, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	home, _ := platform.UserHome()
	readRoots := buildFetchReadRoots(def.ID, home, input, cb.ReadRoots)
	bridge := jsrt.CapabilityBridge{
		PluginID:     def.ID,
		StagingDir:   stagingDir,
		ReadRoots:    readRoots,
		ProxyURL:     cb.ProxyURL,
		RequireHTTPS: cb.RequireHTTPS,
		AllowIO:      true,
		HostInfo: map[string]any{
			"stagingDir": stagingDir,
			"home":       home,
			"platform":   jsPlatformName(),
			"pluginId":   def.ID,
			"locale":     i18n.LocaleFor(i18n.CurrentLanguage()),
		},
		ScanUnmanaged: wrapScanUnmanaged(cb.ScanUnmanaged),
	}
	raw, err := e.engine.RunModuleAction(ctx, def.Source.Name, def.Source.Code, "fetch", [][]byte{arg}, bridge)
	if err != nil {
		return nil, err
	}
	return decodeFetchResult(def, raw)
}

// CheckUpdate invokes a Source plugin's checkUpdate(ctx, skill) hook.
func (e *Executor) CheckUpdate(
	ctx context.Context,
	def *PluginDef,
	origin domain.SkillOrigin,
	cb Callbacks,
) (*domain.SourceCheckResult, error) {
	if def == nil || def.Spec == nil {
		return nil, fmt.Errorf("source plugin is nil: %w", domain.ErrInvalidArgument)
	}
	if !def.Spec.SupportsUpdate || !def.Spec.HasCheckUpdate {
		return &domain.SourceCheckResult{Status: domain.SourceUpdateUnsupported}, nil
	}
	tmpDir, err := os.MkdirTemp("", "kitter-src-check-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	arg, err := json.Marshal(origin)
	if err != nil {
		return nil, err
	}
	home, _ := platform.UserHome()
	readRoots := buildUpdateReadRoots(def.ID, home, origin, cb.ReadRoots)
	bridge := jsrt.CapabilityBridge{
		PluginID:     def.ID,
		StagingDir:   tmpDir,
		ReadRoots:    readRoots,
		ProxyURL:     cb.ProxyURL,
		RequireHTTPS: cb.RequireHTTPS,
		AllowIO:      true,
		HostInfo: map[string]any{
			"stagingDir": tmpDir,
			"home":       home,
			"platform":   jsPlatformName(),
			"pluginId":   def.ID,
			"locale":     i18n.LocaleFor(i18n.CurrentLanguage()),
		},
	}
	raw, err := e.engine.RunModuleAction(ctx, def.Source.Name, def.Source.Code, "checkUpdate", [][]byte{arg}, bridge)
	if err != nil {
		return &domain.SourceCheckResult{
			Status: domain.SourceUpdateError,
			Error:  err.Error(),
		}, nil
	}
	return decodeCheckResult(raw)
}

func decodeFetchResult(def *PluginDef, raw []byte) (*domain.SourceFetchResult, error) {
	var wire struct {
		SourceID         string `json:"source_id"`
		SourceIDCamel    string `json:"sourceId"`
		SourceLabel      string `json:"source_label"`
		SourceLabelCamel string `json:"sourceLabel"`
		DefaultGroup     string `json:"default_group_name"`
		DefaultGroupCml  string `json:"defaultGroupName"`
		Locator          string `json:"locator"`
		Scope            string `json:"scope"`
		DisplayInput     string `json:"display_input"`
		DisplayInputCml  string `json:"displayInput"`
		RescanInput      string `json:"rescan_input"`
		RescanInputCml   string `json:"rescanInput"`
		Revision         string `json:"revision"`
		WebURL           string `json:"web_url"`
		WebURLCamel      string `json:"webUrl"`
		Candidates       []struct {
			Name        string            `json:"name"`
			Description string            `json:"description"`
			Subpath     string            `json:"subpath"`
			Dir         string            `json:"dir"`
			Locator     string            `json:"locator"`
			Revision    string            `json:"revision"`
			RelinkPaths []string          `json:"relink_paths"`
			RelinkCamel []string          `json:"relinkPaths"`
			Meta        map[string]string `json:"meta"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("decode fetch result from %q: %w", def.ID, err)
	}
	res := &domain.SourceFetchResult{
		SourceID:         firstNonEmpty(wire.SourceID, wire.SourceIDCamel, def.ID),
		SourceLabel:      firstNonEmpty(wire.SourceLabel, wire.SourceLabelCamel, def.Spec.Name),
		DefaultGroupName: firstNonEmpty(wire.DefaultGroup, wire.DefaultGroupCml),
		Locator:          wire.Locator,
		Scope:            strings.TrimSpace(wire.Scope),
		DisplayInput:     firstNonEmpty(wire.DisplayInput, wire.DisplayInputCml),
		RescanInput:      firstNonEmpty(wire.RescanInput, wire.RescanInputCml),
		Revision:         wire.Revision,
		WebURL:           firstNonEmpty(wire.WebURL, wire.WebURLCamel),
		Candidates:       make([]domain.SourceCandidate, 0, len(wire.Candidates)),
	}
	for _, c := range wire.Candidates {
		relink := c.RelinkPaths
		if len(relink) == 0 {
			relink = c.RelinkCamel
		}
		res.Candidates = append(res.Candidates, domain.SourceCandidate{
			Name:        c.Name,
			Description: c.Description,
			Subpath:     c.Subpath,
			Dir:         c.Dir,
			Locator:     firstNonEmpty(c.Locator, res.Locator),
			Revision:    firstNonEmpty(c.Revision, res.Revision),
			RelinkPaths: relink,
			Meta:        c.Meta,
		})
	}
	return res, nil
}

func decodeCheckResult(raw []byte) (*domain.SourceCheckResult, error) {
	var wire struct {
		Status          domain.SourceUpdateStatus `json:"status"`
		Latest          string                    `json:"latest_revision"`
		LatestCamel     string                    `json:"latestRevision"`
		SourceRev       string                    `json:"source_revision"`
		SourceRevCamel  string                    `json:"sourceRevision"`
		Error           string                    `json:"error"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return &domain.SourceCheckResult{Status: domain.SourceUpdateError, Error: err.Error()}, nil
	}
	status := wire.Status
	if status == "" {
		status = domain.SourceUpdateUnsupported
	}
	return &domain.SourceCheckResult{
		Status:         status,
		LatestRevision: firstNonEmpty(wire.Latest, wire.LatestCamel),
		SourceRevision: firstNonEmpty(wire.SourceRev, wire.SourceRevCamel),
		Error:          wire.Error,
	}, nil
}

func wrapScanUnmanaged(fn func(context.Context) ([]domain.SourceCandidate, error)) func(context.Context) ([]byte, error) {
	if fn == nil {
		return nil
	}
	return func(ctx context.Context) ([]byte, error) {
		items, err := fn(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(items)
	}
}

func buildFetchReadRoots(pluginID, home, input string, extra []string) []string {
	roots := append([]string(nil), extra...)
	if expanded := expandLocalCandidate(input, home); expanded != "" {
		roots = append(roots, expanded)
	} else if trimmed := strings.TrimSpace(input); strings.HasPrefix(trimmed, "{") {
		var payload struct {
			RepoURL string `json:"repoUrl"`
		}
		if json.Unmarshal([]byte(trimmed), &payload) == nil {
			if expanded := expandLocalCandidate(payload.RepoURL, home); expanded != "" {
				roots = append(roots, expanded)
			}
		}
	}
	if pluginID == "claude-plugin" && home != "" {
		roots = append(roots, collectClaudePluginReadRoots(home)...)
	}
	return roots
}

func buildUpdateReadRoots(pluginID, home string, origin domain.SkillOrigin, extra []string) []string {
	roots := append([]string(nil), extra...)
	for _, p := range []string{origin.Locator, origin.Path, origin.SourceRoot, origin.Meta["source_dir"], origin.Meta["install_path"]} {
		if expanded := expandLocalCandidate(p, home); expanded != "" {
			roots = append(roots, expanded)
		}
	}
	if pluginID == "claude-plugin" && home != "" {
		roots = append(roots, collectClaudePluginReadRoots(home)...)
	}
	return roots
}

func expandLocalCandidate(raw, home string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.Contains(s, "://") {
		return ""
	}
	if s == "~" && home != "" {
		s = home
	} else if strings.HasPrefix(s, "~/") && home != "" {
		s = filepath.Join(home, filepath.FromSlash(s[2:]))
	}
	if _, err := os.Stat(s); err == nil {
		return s
	}
	return ""
}

func collectClaudePluginReadRoots(home string) []string {
	pluginsDir := filepath.Join(home, ".claude", "plugins")
	roots := []string{pluginsDir}
	raw, err := os.ReadFile(filepath.Join(pluginsDir, "installed_plugins.json"))
	if err != nil {
		return roots
	}
	var doc struct {
		Plugins map[string][]struct {
			InstallPath string `json:"installPath"`
		} `json:"plugins"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return roots
	}
	for _, list := range doc.Plugins {
		for _, item := range list {
			if p := strings.TrimSpace(item.InstallPath); p != "" {
				roots = append(roots, p)
			}
		}
	}
	return roots
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func jsPlatformName() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		return "windows"
	default:
		return "linux"
	}
}
