package effective

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"gopkg.in/yaml.v3"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
)

// SkillMetadata captures parsed SKILL.md frontmatter and derived fields.
type SkillMetadata struct {
	Name                   string
	Description            string
	WhenToUse              *string
	HasExplicitDescription bool
	Frontmatter            map[string]any
	Visibility             domain.SkillVisibility
	SourcePath             string
}

type rawFrontmatter struct {
	Name                   *string `yaml:"name"`
	Description            *string `yaml:"description"`
	WhenToUse              *string `yaml:"when_to_use"`
	DisableModelInvocation bool    `yaml:"disable-model-invocation"`
	Paths                  any     `yaml:"paths"`
}

// ExtractYAMLFrontmatter returns the raw YAML block delimited by leading `---` lines.
func ExtractYAMLFrontmatter(content string) (string, bool) {
	var rest string
	switch {
	case strings.HasPrefix(content, "---\r\n"):
		rest = content[len("---\r\n"):]
	case strings.HasPrefix(content, "---\n"):
		rest = content[len("---\n"):]
	default:
		return "", false
	}

	best := -1
	consider := func(idx int) {
		if idx >= 0 && (best < 0 || idx < best) {
			best = idx
		}
	}
	consider(strings.Index(rest, "\n---\n"))
	consider(strings.Index(rest, "\r\n---\r\n"))
	if strings.HasSuffix(rest, "\n---") {
		consider(len(rest) - len("\n---"))
	}
	if strings.HasSuffix(rest, "\r\n---") {
		consider(len(rest) - len("\r\n---"))
	}
	if best < 0 {
		return "", false
	}
	return rest[:best], true
}

// ReadMetadata parses a skill manifest file according to the plugin's MetadataMode.
func ReadMetadata(path string, mode agent.MetadataMode) (*SkillMetadata, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return ParseMetadata(path, string(data), mode)
}

// ParseMetadata parses skill content according to MetadataMode.
func ParseMetadata(path, content string, mode agent.MetadataMode) (*SkillMetadata, bool) {
	fallbackName := fallbackSkillName(path)
	if fallbackName == "" {
		return nil, false
	}

	var parsed rawFrontmatter
	var fmMap map[string]any
	hasValidFM := false

	if fmText, ok := ExtractYAMLFrontmatter(content); ok {
		var tmp rawFrontmatter
		if err := yaml.Unmarshal([]byte(fmText), &tmp); err == nil {
			parsed = tmp
			hasValidFM = true
		}
		var rawAny any
		if err := yaml.Unmarshal([]byte(fmText), &rawAny); err == nil {
			if m, ok := normalizeYAMLValue(rawAny).(map[string]any); ok {
				fmMap = m
			}
		}
	}

	if mode == agent.MetadataStrict && !hasValidFM {
		return nil, false
	}
	if fmMap == nil {
		fmMap = map[string]any{}
	}

	name := fallbackName
	if parsed.Name != nil && strings.TrimSpace(*parsed.Name) != "" {
		name = *parsed.Name
	}

	hasExplicitDesc := parsed.Description != nil
	var desc string
	if parsed.Description != nil {
		desc = *parsed.Description
	} else if mode != agent.MetadataProvider {
		desc = firstBodyParagraph(content)
	}

	vis := deriveFrontmatterVisibility(&parsed, hasValidFM)

	return &SkillMetadata{
		Name:                   name,
		Description:            desc,
		WhenToUse:              parsed.WhenToUse,
		HasExplicitDescription: hasExplicitDesc,
		Frontmatter:            fmMap,
		Visibility:             vis,
		SourcePath:             path,
	}, true
}

func fallbackSkillName(path string) string {
	base := filepath.Base(path)
	if base == skillManifestName {
		parent := filepath.Base(filepath.Dir(path))
		if parent == "." || parent == string(filepath.Separator) || parent == "" {
			return ""
		}
		return parent
	}
	ext := filepath.Ext(base)
	return strings.TrimSuffix(base, ext)
}

func deriveFrontmatterVisibility(fm *rawFrontmatter, hasValidFM bool) domain.SkillVisibility {
	if !hasValidFM {
		return domain.VisibilityAutomatic
	}
	if fm.DisableModelInvocation {
		return domain.VisibilityManualOnly
	}
	if yamlPathsConfigured(fm.Paths) {
		return domain.VisibilityConditional
	}
	return domain.VisibilityAutomatic
}

func yamlPathsConfigured(v any) bool {
	switch val := v.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(val) != ""
	case []any:
		return len(val) > 0
	default:
		return true
	}
}

func firstBodyParagraph(content string) string {
	_, hasFM := ExtractYAMLFrontmatter(content)
	delimiters := 2
	if hasFM {
		delimiters = 0
	}
	var lines []string
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if hasFM && trimmed == "---" && delimiters < 2 {
			delimiters++
			continue
		}
		if delimiters < 2 {
			continue
		}
		if trimmed == "" {
			if len(lines) > 0 {
				break
			}
			continue
		}
		lines = append(lines, trimmed)
	}
	return strings.Join(lines, " ")
}

// ValidateAgentSkill enforces the agentskills specification on name and description.
func ValidateAgentSkill(meta *SkillMetadata) bool {
	if meta == nil {
		return false
	}
	if !meta.HasExplicitDescription || strings.TrimSpace(meta.Description) == "" {
		return false
	}
	if utf16Len(meta.Description) > 1024 {
		return false
	}
	return ValidAgentSkillName(meta.Name)
}

// ValidAgentSkillName checks lowercase ASCII [a-z0-9-] with 1..64 bytes, no leading/trailing '-', no '--'.
func ValidAgentSkillName(name string) bool {
	if len(name) == 0 || len(name) > 64 {
		return false
	}
	if name[0] == '-' || name[len(name)-1] == '-' || strings.Contains(name, "--") {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

// PathDerivedSkillID computes a skill's ID from its directory relative to the root.
func PathDerivedSkillID(rootPath, skillDir, skillFile string) string {
	if rel, err := filepath.Rel(rootPath, skillDir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		base := filepath.Base(rel)
		if base != "" && base != "." && base != string(filepath.Separator) {
			return base
		}
	}
	base := filepath.Base(skillFile)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if stem != "" {
		return stem
	}
	return "SKILL"
}

// ApproxTokenCount estimates prompt tokens using the provider-independent ceil(bytes/4) heuristic.
func ApproxTokenCount(rendered string) int {
	if len(rendered) == 0 {
		return 0
	}
	return (len(rendered) + 3) / 4
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func normalizeYAMLValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[k] = normalizeYAMLValue(item)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			out[fmt.Sprint(k)] = normalizeYAMLValue(item)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = normalizeYAMLValue(item)
		}
		return out
	default:
		return val
	}
}
