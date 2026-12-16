package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/MoeForge/moejs"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

func (c HostContext) nativeHelpers() map[string]any {
	wrap := func(fn func(HostContext, map[string]any) any) moejs.NativeFunc {
		return func(r *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			var input map[string]any
			if arg0 := moejs.Arg(args, 0); !arg0.IsNullish() {
				raw, _, err := r.AppendJSON(nil, arg0)
				if err != nil {
					return moejs.Undefined(), err
				}
				_ = json.Unmarshal(raw, &input)
			}
			out := fn(c, input)
			encoded, err := json.Marshal(out)
			if err != nil {
				return moejs.Undefined(), err
			}
			return r.FromGo(json.RawMessage(encoded))
		}
	}

	return map[string]any{
		"grokPluginId":        wrap(nativeGrokPluginID),
		"openclawPluginRoots": wrap(nativeOpenClawPluginRoots),
		"piPackageRoots":      wrap(nativePiPackageRoots),
		"codexPluginRoots":    wrap(nativeCodexPluginRoots),
		"claudePluginRoots":   wrap(nativeClaudePluginRoots),
		"opencodeConfig":      wrap(nativeOpenCodeConfig),
		"ompAgentDir":         wrap(nativeOMPAgentDir),
	}
}

func nativeGrokPluginID(_ HostContext, input map[string]any) any {
	p, _ := input["path"].(string)
	scope, _ := input["scope"].(string)
	if scope == "" {
		scope = "user"
	}
	name, _ := input["name"].(string)
	sum := sha256.Sum256([]byte(p))
	return fmt.Sprintf("%s/%s/%s", scope, hex.EncodeToString(sum[:4]), name)
}

func nativeOMPAgentDir(ctx HostContext, _ map[string]any) any {
	profile, ok := ctx.lookupEnv("OMP_PROFILE")
	if !ok {
		profile, _ = ctx.lookupEnv("PI_PROFILE")
	}
	profile = strings.TrimSpace(profile)
	if isValidOMPProfile(profile) {
		return filepath.Join(ctx.Home, ".omp", "profiles", profile, "agent")
	}
	if dir, ok := ctx.lookupEnv("PI_CODING_AGENT_DIR"); ok {
		if strings.HasPrefix(dir, "~/") {
			return filepath.Join(ctx.Home, dir[2:])
		}
		return dir
	}
	return filepath.Join(ctx.Home, ".omp", "agent")
}

func isValidOMPProfile(p string) bool {
	if p == "" || p == "default" || len(p) > 64 {
		return false
	}
	c0 := p[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= '0' && c0 <= '9')) {
		return false
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

func nativePiPackageRoots(_ HostContext, input map[string]any) any {
	settingsPath, _ := input["settings"].(string)
	installRoot, _ := input["installRoot"].(string)
	scope := domain.ScopeUser
	if s, _ := input["scope"].(string); s == "repository" {
		scope = domain.ScopeRepository
	}
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		return []domain.RootSpec{}
	}
	var settings map[string]any
	if json.Unmarshal([]byte(NormalizeJSONC(string(raw))), &settings) != nil {
		return []domain.RootSpec{}
	}
	pkgs, _ := settings["packages"].([]any)
	roots := make([]domain.RootSpec, 0)
	for _, pkg := range pkgs {
		var source string
		switch v := pkg.(type) {
		case string:
			source = v
		case map[string]any:
			source, _ = v["source"].(string)
		}
		pkgName, ok := piNpmPackageName(source)
		if !ok {
			continue
		}
		pkgRoot := filepath.Join(installRoot, pkgName)
		var manifest map[string]any
		if mBytes, err := os.ReadFile(filepath.Join(pkgRoot, "package.json")); err == nil {
			_ = json.Unmarshal(mBytes, &manifest)
		}
		if entries, ok := nestedSlice(manifest, "pi", "skills"); ok {
			for _, item := range entries {
				entry, ok := item.(string)
				if !ok || strings.HasPrefix(entry, "!") || strings.Contains(entry, "*") {
					continue
				}
				full := filepath.Join(pkgRoot, entry)
				if isRegularFile(full) {
					roots = append(roots, domain.RootSpec{Path: full, Scope: scope, ExactFile: full})
				} else {
					roots = append(roots, domain.RootSpec{Path: full, Scope: scope, Layout: "rootMarkdown"})
				}
			}
		} else {
			roots = append(roots, domain.RootSpec{
				Path:   filepath.Join(pkgRoot, "skills"),
				Scope:  scope,
				Layout: "rootMarkdown",
			})
		}
	}
	return roots
}

func piNpmPackageName(source string) (string, bool) {
	source = strings.TrimPrefix(source, "npm:")
	if source == "" || strings.HasPrefix(source, "git:") || strings.Contains(source, "://") || strings.HasPrefix(source, "github:") {
		return "", false
	}
	if strings.HasPrefix(source, "@") {
		slash := strings.IndexByte(source, '/')
		if slash < 0 {
			return "", false
		}
		if at := strings.IndexByte(source[slash+1:], '@'); at >= 0 {
			return source[:slash+1+at], true
		}
		return source, true
	}
	name, _, _ := strings.Cut(source, "@")
	return name, name != ""
}

func nativeOpenClawPluginRoots(ctx HostContext, input map[string]any) any {
	cfg, _ := input["config"].(map[string]any)
	stateDir, _ := input["stateDir"].(string)
	if enabled, ok := nestedBool(cfg, "plugins", "enabled"); ok && !enabled {
		return []domain.RootSpec{}
	}
	var allow map[string]bool
	if list, ok := nestedSlice(cfg, "plugins", "allow"); ok {
		allow = make(map[string]bool, len(list))
		for _, v := range list {
			if s, ok := v.(string); ok {
				allow[s] = true
			}
		}
	}
	deny := map[string]bool{}
	if list, ok := nestedSlice(cfg, "plugins", "deny"); ok {
		for _, v := range list {
			if s, ok := v.(string); ok {
				deny[s] = true
			}
		}
	}

	var candidates []string
	if entries, err := os.ReadDir(filepath.Join(stateDir, "extensions")); err == nil {
		for _, e := range entries {
			candidates = append(candidates, filepath.Join(stateDir, "extensions", e.Name()))
		}
	}
	if paths, ok := nestedSlice(cfg, "plugins", "load", "paths"); ok {
		for _, v := range paths {
			if s, ok := v.(string); ok {
				candidates = append(candidates, resolveRelative(s, ctx.Home, stateDir))
			}
		}
	}

	seen := map[string]bool{}
	roots := make([]domain.RootSpec, 0)
	for _, cand := range candidates {
		pluginRoot := cand
		if isRegularFile(cand) {
			pluginRoot = filepath.Dir(cand)
		}
		canon := canonicalize(pluginRoot)
		if seen[canon] {
			continue
		}
		seen[canon] = true

		mBytes, err := os.ReadFile(filepath.Join(pluginRoot, "openclaw.plugin.json"))
		if err != nil {
			continue
		}
		var manifest map[string]any
		if json.Unmarshal(mBytes, &manifest) != nil {
			continue
		}
		id, _ := manifest["id"].(string)
		if id == "" || deny[id] || (allow != nil && !allow[id]) {
			continue
		}
		if en, ok := nestedBool(cfg, "plugins", "entries", id, "enabled"); ok && !en {
			continue
		}
		displayName, _ := manifest["name"].(string)
		if displayName == "" {
			displayName = id
		}
		if skills, ok := manifest["skills"].([]any); ok {
			for _, item := range skills {
				rel, ok := item.(string)
				if !ok || isAbsoluteOrRooted(rel) || hasParentSegment(rel) {
					continue
				}
				roots = append(roots, domain.RootSpec{
					Path:   filepath.Join(pluginRoot, rel),
					Scope:  domain.ScopeUser,
					Plugin: &domain.PluginBadge{ID: id, DisplayName: displayName},
				})
			}
		}
	}
	return roots
}

func pluginDisplayFallback(id string) string {
	name, _, _ := strings.Cut(id, "@")
	return name
}

func resolveRelative(p, home, base string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(base, p))
}

func canonicalize(p string) string {
	if resolved, err := platform.ResolvePath(p); err == nil {
		if abs, err := filepath.Abs(resolved); err == nil {
			return abs
		}
		return resolved
	}
	return p
}

func isRegularFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func hasParentSegment(rel string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func nestedMap(m map[string]any, keys ...string) (map[string]any, bool) {
	cur := m
	for _, k := range keys {
		if cur == nil {
			return nil, false
		}
		next, ok := cur[k].(map[string]any)
		if !ok {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func nestedSlice(m map[string]any, keys ...string) ([]any, bool) {
	if len(keys) == 0 || m == nil {
		return nil, false
	}
	parent, ok := nestedMap(m, keys[:len(keys)-1]...)
	if !ok {
		return nil, false
	}
	arr, ok := parent[keys[len(keys)-1]].([]any)
	return arr, ok
}

func nestedBool(m map[string]any, keys ...string) (bool, bool) {
	if len(keys) == 0 || m == nil {
		return false, false
	}
	parent, ok := nestedMap(m, keys[:len(keys)-1]...)
	if !ok {
		return false, false
	}
	b, ok := parent[keys[len(keys)-1]].(bool)
	return b, ok
}

func nestedString(m map[string]any, keys ...string) string {
	if len(keys) == 0 || m == nil {
		return ""
	}
	parent, ok := nestedMap(m, keys[:len(keys)-1]...)
	if !ok {
		return ""
	}
	s, _ := parent[keys[len(keys)-1]].(string)
	return s
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}
