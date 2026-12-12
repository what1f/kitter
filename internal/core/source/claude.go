package source

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

const claudeCommandTimeout = 2 * time.Minute

// NormalizeClaudePlugin parses either a bare plugin identifier or a
// `claude plugin install <plugin>` command string.
func NormalizeClaudePlugin(input string) (string, error) {
	val := strings.TrimSpace(input)
	if val == "" {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.plugin_name_required"), domain.ErrInvalidArgument)
	}
	parts := strings.Fields(val)
	if len(parts) == 1 {
		return parts[0], nil
	}
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "install" {
			return parts[i+1], nil
		}
	}
	return "", fmt.Errorf("%s: %w", i18n.T("errors.plugin_name_invalid"), domain.ErrInvalidArgument)
}

// ScanClaude installs (if the CLI is available) and scans a Claude marketplace plugin.
func ScanClaude(ctx context.Context, input string) (*SkillScan, error) {
	plugin, err := NormalizeClaudePlugin(input)
	if err != nil {
		return nil, err
	}
	if _, ok := platform.FindTool("claude"); ok {
		if _, err := platform.RunCommand(ctx, "", claudeCommandTimeout, "claude", "plugin", "install", plugin); err != nil {
			return nil, err
		}
	}
	dirs, err := findClaudePluginSkillDirs(plugin)
	if err != nil {
		return nil, err
	}
	return buildClaudeScan(plugin, dirs)
}

// ScanClaudeDir scans a local plugin root directory as a Claude marketplace plugin.
func ScanClaudeDir(plugin, rootDir string) (*SkillScan, error) {
	pluginName, err := NormalizeClaudePlugin(plugin)
	if err != nil {
		return nil, err
	}
	dirs := collectPluginSkillsUnder(rootDir)
	return buildClaudeScan(pluginName, dirs)
}

func buildClaudeScan(plugin string, dirs []string) (*SkillScan, error) {
	var skills []ScannedSkill
	seen := make(map[string]bool)
	for _, dir := range dirs {
		name, desc, err := library.ReadFrontmatter(filepath.Join(dir, "SKILL.md"))
		if err != nil {
			return nil, err
		}
		if name == "" {
			name = filepath.Base(dir)
		}
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		skills = append(skills, ScannedSkill{
			Name:        name,
			Description: desc,
			Path:        dir,
		})
	}
	if len(skills) == 0 {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.plugin_empty"), domain.ErrNotFound)
	}
	sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })
	return &SkillScan{
		origin: scanOrigin{
			kind:   ScanOriginClaude,
			plugin: plugin,
		},
		skills: skills,
	}, nil
}

func findClaudePluginSkillDirs(plugin string) ([]string, error) {
	configDir := claudeConfigDir()
	if configDir == "" {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.plugin_empty"), domain.ErrNotFound)
	}

	var roots []string
	installedPath := filepath.Join(configDir, "plugins", "installed_plugins.json")
	if data, err := os.ReadFile(installedPath); err == nil {
		roots = append(roots, extractInstalledPluginPaths(data, plugin)...)
	}

	// Fallback: check plugins/cache/<marketplace>/<plugin> or plugins/marketplaces.
	namePart, marketPart, hasAt := strings.Cut(plugin, "@")
	if hasAt && marketPart != "" && namePart != "" {
		roots = append(roots,
			filepath.Join(configDir, "plugins", "cache", marketPart, namePart),
			filepath.Join(configDir, "plugins", "marketplaces", marketPart, "plugins", namePart),
		)
	}

	var dirs []string
	seen := make(map[string]bool)
	for _, r := range roots {
		for _, d := range collectPluginSkillsUnder(r) {
			norm := platform.NormalizePath(d)
			if !seen[norm] {
				seen[norm] = true
				dirs = append(dirs, d)
			}
		}
	}
	if len(dirs) == 0 {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.plugin_empty"), domain.ErrNotFound)
	}
	return dirs, nil
}

func extractInstalledPluginPaths(data []byte, plugin string) []string {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	pluginsObj, _ := raw["plugins"].(map[string]any)
	if pluginsObj == nil {
		pluginsObj = raw
	}
	var out []string
	for key, val := range pluginsObj {
		if !strings.EqualFold(key, plugin) && !strings.HasPrefix(strings.ToLower(key), strings.ToLower(plugin)+"@") {
			continue
		}
		switch entries := val.(type) {
		case []any:
			for _, item := range entries {
				if m, ok := item.(map[string]any); ok {
					if p, ok := m["installPath"].(string); ok && p != "" {
						out = append(out, p)
					}
				}
			}
		case map[string]any:
			if p, ok := entries["installPath"].(string); ok && p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func collectPluginSkillsUnder(root string) []string {
	if root == "" {
		return nil
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil
	}
	var dirs []string
	checkSkillDir := func(dir string) {
		if fi, err := os.Stat(filepath.Join(dir, "SKILL.md")); err == nil && fi.Mode().IsRegular() {
			dirs = append(dirs, dir)
		}
	}
	checkSkillDir(root)
	for _, child := range sortedChildDirs(filepath.Join(root, "skills")) {
		checkSkillDir(child)
	}
	for _, manifestDir := range pluginManifestSkillDirs(root) {
		for _, child := range sortedChildDirs(manifestDir) {
			checkSkillDir(child)
		}
	}
	// Versioned cache directories (e.g. cache/<market>/<plugin>/<version>/skills/*)
	if len(dirs) == 0 {
		for _, ver := range sortedChildDirs(root) {
			for _, child := range sortedChildDirs(filepath.Join(ver, "skills")) {
				checkSkillDir(child)
			}
		}
	}
	return dirs
}

func claudeConfigDir() string {
	if env := os.Getenv("CLAUDE_CONFIG_DIR"); env != "" {
		return filepath.Clean(env)
	}
	home, err := platform.UserHome()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".claude")
}
