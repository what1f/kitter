package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/what1f/kitter/internal/domain"
)

func nativeClaudePluginRoots(ctx HostContext, _ map[string]any) any {
	projectRoot := ctx.RepoRoot
	if projectRoot == "" {
		projectRoot = ctx.Cwd
	}
	files := []string{
		filepath.Join(ctx.Home, ".claude", "settings.json"),
		filepath.Join(projectRoot, ".claude", "settings.json"),
		filepath.Join(projectRoot, ".claude", "settings.local.json"),
	}
	if runtime.GOOS == "darwin" {
		files = append(files, "/Library/Application Support/ClaudeCode/managed-settings.json")
	} else if runtime.GOOS != "windows" {
		files = append(files, "/etc/claude-code/managed-settings.json")
	}

	enabled := map[string]bool{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		if plugins, ok := doc["enabledPlugins"].(map[string]any); ok {
			for id, st := range plugins {
				if b, ok := st.(bool); ok {
					if b {
						enabled[id] = true
					} else {
						delete(enabled, id)
					}
				}
			}
		}
	}

	installedRaw, err := os.ReadFile(filepath.Join(ctx.Home, ".claude", "plugins", "installed_plugins.json"))
	if err != nil {
		return []domain.RootSpec{}
	}
	var installed map[string]any
	if json.Unmarshal(installedRaw, &installed) != nil {
		return []domain.RootSpec{}
	}
	plugins, _ := installed["plugins"].(map[string]any)
	roots := make([]domain.RootSpec, 0)
	for id, rawList := range plugins {
		if !enabled[id] {
			continue
		}
		list, _ := rawList.([]any)
		for _, item := range list {
			inst, _ := item.(map[string]any)
			scopeStr, _ := inst["scope"].(string)
			projPath, _ := inst["projectPath"].(string)
			applies := scopeStr == "user" || (!ctx.IsGlobal && scopeStr == "project" && filepath.Clean(projPath) == filepath.Clean(projectRoot))
			if !applies {
				continue
			}
			installPath, _ := inst["installPath"].(string)
			if installPath == "" {
				continue
			}
			scope := domain.ScopeSystem
			if scopeStr == "project" {
				scope = domain.ScopeRepository
			} else if scopeStr == "user" {
				scope = domain.ScopeUser
			}
			roots = append(roots, legacyPluginSkillRoots(installPath, ".claude-plugin/plugin.json", id, "skills", scope, pluginDisplayFallback(id))...)
		}
	}
	return roots
}

func nativeCodexPluginRoots(ctx HostContext, _ map[string]any) any {
	codexHome := filepath.Join(ctx.Home, ".codex")
	if envHome, ok := ctx.lookupEnv("CODEX_HOME"); ok {
		codexHome = envHome
	}
	raw, err := os.ReadFile(filepath.Join(codexHome, "config.toml"))
	if err != nil {
		return []domain.RootSpec{}
	}
	var doc map[string]any
	if toml.Unmarshal(raw, &doc) != nil {
		return []domain.RootSpec{}
	}
	plugins, _ := doc["plugins"].(map[string]any)
	var ids []string
	for id, val := range plugins {
		tbl, ok := val.(map[string]any)
		if !ok {
			continue
		}
		if en, ok := tbl["enabled"].(bool); ok && !en {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)

	roots := make([]domain.RootSpec, 0)
	for _, id := range ids {
		idx := strings.LastIndexByte(id, '@')
		if idx <= 0 || idx >= len(id)-1 {
			continue
		}
		pluginName, marketplace := id[:idx], id[idx+1:]
		versionsDir := filepath.Join(codexHome, "plugins", "cache", marketplace, pluginName)
		entries, err := os.ReadDir(versionsDir)
		if err != nil {
			continue
		}
		bestName := ""
		for _, e := range entries {
			if e.IsDir() && e.Name() > bestName {
				bestName = e.Name()
			}
		}
		if bestName == "" {
			continue
		}
		pluginRoot := filepath.Join(versionsDir, bestName)
		roots = append(roots, codexPluginSkillRoots(pluginRoot, id, pluginDisplayFallback(pluginName))...)
	}
	return roots
}

func codexPluginSkillRoots(pluginRoot, pluginID, fallbackName string) []domain.RootSpec {
	const agentSchema = "https://agent-plugins.org/schemas/1.0.0/plugin.schema.json"
	const agentSchemaPrefix = "https://agent-plugins.org/schemas/"

	agentManifest := filepath.Join(pluginRoot, "plugin.json")
	if info, err := os.Lstat(agentManifest); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
			return nil
		}
		if raw, err := os.ReadFile(agentManifest); err == nil {
			var doc map[string]any
			if json.Unmarshal(raw, &doc) == nil {
				if schema, _ := doc["$schema"].(string); schema != "" {
					if schema == agentSchema {
						name := codexAgentPluginDisplayName(pluginRoot, doc, fallbackName)
						return []domain.RootSpec{{
							Path:   filepath.Join(pluginRoot, "skills"),
							Scope:  domain.ScopeSystem,
							Layout: "directChildren",
							Plugin: &domain.PluginBadge{ID: pluginID, DisplayName: name},
						}}
					}
					if strings.HasPrefix(schema, agentSchemaPrefix) {
						return nil
					}
				}
			}
		}
	}

	for _, rel := range []string{
		".codex-plugin/plugin.json",
		".claude-plugin/plugin.json",
		".cursor-plugin/plugin.json",
	} {
		full := filepath.Join(pluginRoot, rel)
		parentInfo, err := os.Lstat(filepath.Dir(full))
		if err != nil || !parentInfo.IsDir() {
			continue
		}
		if info, err := os.Lstat(full); err == nil && !info.IsDir() {
			return legacyPluginSkillRoots(pluginRoot, rel, pluginID, "skills", domain.ScopeSystem, fallbackName)
		}
	}
	return nil
}

func codexAgentPluginDisplayName(pluginRoot string, manifest map[string]any, fallback string) string {
	if ext, ok := nestedMap(manifest, "extensions", "com.openai"); ok {
		if name := strings.TrimSpace(nestedString(ext, "interface", "displayName")); name != "" {
			return name
		}
	} else if raw, err := os.ReadFile(filepath.Join(pluginRoot, ".codex-plugin", "plugin.json")); err == nil {
		var overlay map[string]any
		if json.Unmarshal(raw, &overlay) == nil {
			if name := strings.TrimSpace(nestedString(overlay, "interface", "displayName")); name != "" {
				return name
			}
		}
	}
	if name, _ := manifest["name"].(string); strings.TrimSpace(name) != "" {
		return name
	}
	return fallback
}

func legacyPluginSkillRoots(pluginRoot, manifestRel, pluginID, fallbackSkillPath string, scope domain.RootScope, fallbackName string) []domain.RootSpec {
	manifestPath := filepath.Join(pluginRoot, manifestRel)
	displayName := fallbackName
	skillPaths := []string{fallbackSkillPath}

	if isRegularFile(manifestPath) {
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			return nil
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil {
			return nil
		}
		for _, cand := range []string{
			nestedString(doc, "interface", "displayName"),
			stringField(doc, "displayName"),
			stringField(doc, "display_name"),
			stringField(doc, "name"),
		} {
			if strings.TrimSpace(cand) != "" {
				displayName = cand
				break
			}
		}
		var skillsVal any
		if p, ok := doc["paths"].(map[string]any); ok {
			skillsVal = p["skills"]
		}
		if skillsVal == nil {
			skillsVal = doc["skills"]
		}
		switch v := skillsVal.(type) {
		case nil:
		case string:
			skillPaths = []string{v}
		case []any:
			skillPaths = nil
			for _, item := range v {
				if s, ok := item.(string); ok {
					skillPaths = append(skillPaths, s)
				}
			}
		default:
			skillPaths = nil
		}
	}

	badge := &domain.PluginBadge{ID: pluginID, DisplayName: displayName}
	out := make([]domain.RootSpec, 0, len(skillPaths))
	for _, rel := range skillPaths {
		if isAbsoluteOrRooted(rel) {
			continue
		}
		full := filepath.Join(pluginRoot, rel)
		rs := domain.RootSpec{Path: full, Scope: scope, Plugin: badge}
		if isRegularFile(full) {
			rs.ExactFile = full
		}
		out = append(out, rs)
	}
	return out
}

func nativeOpenCodeConfig(ctx HostContext, _ map[string]any) any {
	cfgBase := filepath.Join(ctx.Home, ".config")
	if xdg, ok := ctx.lookupEnv("XDG_CONFIG_HOME"); ok {
		cfgBase = xdg
	}
	cfgHome := filepath.Join(cfgBase, "opencode")

	type scopedFile struct {
		path  string
		scope domain.RootScope
	}
	files := []scopedFile{
		{filepath.Join(cfgHome, "opencode.json"), domain.ScopeUser},
		{filepath.Join(cfgHome, "opencode.jsonc"), domain.ScopeUser},
	}
	if custom, ok := ctx.lookupEnv("OPENCODE_CONFIG"); ok {
		files = append(files, scopedFile{custom, domain.ScopeUser})
	}
	if !ctx.IsGlobal {
		dirs := WalkUp(ctx.Cwd, ctx.RepoRoot, false)
		for i := len(dirs) - 1; i >= 0; i-- {
			for _, name := range []string{"opencode.json", "opencode.jsonc"} {
				p := filepath.Join(dirs[i], name)
				if isRegularFile(p) {
					files = append(files, scopedFile{p, domain.ScopeRepository})
				}
			}
		}
		if pcfg, ok := ctx.lookupEnv("OPENCODE_PROJECT_CONFIG"); ok {
			files = append(files, scopedFile{pcfg, domain.ScopeRepository})
		}
	}
	if runtime.GOOS == "darwin" {
		files = append(files,
			scopedFile{"/Library/Application Support/opencode/opencode.json", domain.ScopeSystem},
			scopedFile{"/Library/Application Support/opencode/opencode.jsonc", domain.ScopeSystem},
		)
	}

	type parsedDoc struct {
		doc   map[string]any
		scope domain.RootScope
	}
	defaultAgent := "build"
	var docs []parsedDoc
	for _, f := range files {
		raw, err := os.ReadFile(f.path)
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal([]byte(NormalizeJSONC(string(raw))), &doc) != nil {
			continue
		}
		if a, ok := doc["default_agent"].(string); ok && a != "" {
			defaultAgent = a
		}
		docs = append(docs, parsedDoc{doc: doc, scope: f.scope})
	}

	skillPaths := make([][2]string, 0)
	permissionRules := make([][2]string, 0)
	for _, d := range docs {
		var paths []any
		if arr, ok := d.doc["skills"].([]any); ok {
			paths = arr
		} else if arr, ok := nestedSlice(d.doc, "skills", "paths"); ok {
			paths = arr
		}
		for _, item := range paths {
			p, ok := item.(string)
			if !ok || strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
				continue
			}
			skillPaths = append(skillPaths, [2]string{resolveRelative(p, ctx.Home, ctx.Cwd), string(d.scope)})
		}
		appendOpenCodePerms(extractOpenCodePermValue(d.doc), &permissionRules)
		if agentsMap, ok := d.doc["agents"].(map[string]any); ok {
			if ag, ok := agentsMap[defaultAgent].(map[string]any); ok {
				appendOpenCodePerms(extractOpenCodePermValue(ag), &permissionRules)
			}
		} else if agentsMap, ok := d.doc["agent"].(map[string]any); ok {
			if ag, ok := agentsMap[defaultAgent].(map[string]any); ok {
				appendOpenCodePerms(extractOpenCodePermValue(ag), &permissionRules)
			}
		}
	}

	return map[string]any{
		"skillPaths":      skillPaths,
		"permissionRules": permissionRules,
	}
}

func extractOpenCodePermValue(doc map[string]any) any {
	if v, ok := doc["permissions"]; ok && v != nil {
		return v
	}
	if p, ok := doc["permission"].(map[string]any); ok {
		return p["skill"]
	}
	return nil
}

func appendOpenCodePerms(val any, rules *[][2]string) {
	switch v := val.(type) {
	case string:
		*rules = append(*rules, [2]string{"*", v})
	case []any:
		for _, item := range v {
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if act, ok := entry["action"].(string); ok && act != "skill" {
				continue
			}
			res := stringField(entry, "resource")
			if res == "" {
				res = stringField(entry, "pattern")
			}
			eff := stringField(entry, "effect")
			if eff == "" {
				eff = stringField(entry, "action")
			}
			if res != "" && eff != "" {
				*rules = append(*rules, [2]string{res, eff})
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if act, ok := v[k].(string); ok {
				*rules = append(*rules, [2]string{k, act})
			}
		}
	}
}
