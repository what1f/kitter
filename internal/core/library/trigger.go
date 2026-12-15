package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// legacyCompanionFile maps the legacy TriggerSource.OpenAIYAML JSON field so
// existing Rust registry.json trigger overrides round-trip losslessly.
const legacyCompanionFile = "agents/openai.yaml"

// IsManualOnly determines whether a skill directory is configured for manual-only
// invocation by inspecting standard SKILL.md frontmatter plus all plugin-declared
// trigger rules. Zero agent IDs are hardcoded.
func IsManualOnly(skillDir string, rules []domain.AgentTriggerRule) bool {
	info, err := ReadFrontmatterDetails(filepath.Join(skillDir, "SKILL.md"))
	if err != nil {
		return false
	}
	if b, ok := asBool(info.Fields["disable-model-invocation"]); ok && b {
		return true
	}

	meta, _ := info.Fields["metadata"].(map[string]any)
	for _, rule := range rules {
		if rule.MetadataKey != "" && meta != nil {
			if b, ok := asBool(meta[rule.MetadataKey]); ok && boolMeansManual(b, rule.InvertBool) {
				return true
			}
			if rule.RemoveNestedKey != "" {
				if v, ok := lookupNestedMap(meta, strings.Split(rule.RemoveNestedKey, ".")); ok {
					if b, ok := asBool(v); ok && boolMeansManual(b, rule.InvertBool) {
						return true
					}
				}
			}
		}
		if rule.CompanionFile != "" && rule.CompanionYAMLPath != "" {
			raw, err := os.ReadFile(filepath.Join(skillDir, filepath.FromSlash(rule.CompanionFile)))
			if err != nil {
				continue
			}
			var doc map[string]any
			if err := yaml.Unmarshal(raw, &doc); err != nil || doc == nil {
				continue
			}
			if v, ok := lookupNestedMap(doc, strings.Split(rule.CompanionYAMLPath, ".")); ok {
				if b, ok := asBool(v); ok && boolMeansManual(b, rule.InvertBool) {
					return true
				}
			}
		}
	}
	return false
}

// ReadTriggerSource snapshots SKILL.md and any plugin-declared companion YAML files.
func ReadTriggerSource(skillDir string, rules []domain.AgentTriggerRule) (domain.TriggerSource, error) {
	skillMD, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md"))
	if err != nil {
		return domain.TriggerSource{}, err
	}
	src := domain.TriggerSource{
		SkillMD:    string(skillMD),
		ExtraFiles: map[string]string{},
	}
	companions := collectCompanionFiles(rules, nil)
	for rel := range companions {
		data, err := os.ReadFile(filepath.Join(skillDir, filepath.FromSlash(rel)))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return domain.TriggerSource{}, err
		}
		content := string(data)
		src.ExtraFiles[rel] = content
		if rel == legacyCompanionFile {
			v := content
			src.OpenAIYAML = &v
		}
	}
	if len(src.ExtraFiles) == 0 {
		src.ExtraFiles = nil
	}
	return src, nil
}

// RenderTriggerSource applies mode to src using standard SKILL.md
// disable-model-invocation and every plugin-declared trigger rule.
func RenderTriggerSource(src domain.TriggerSource, mode domain.TriggerMode, rules []domain.AgentTriggerRule) (domain.TriggerSource, error) {
	if mode == "" || mode == domain.TriggerFollowSkill {
		return cloneTriggerSource(src), nil
	}
	if mode != domain.TriggerManual && mode != domain.TriggerAutomatic {
		return domain.TriggerSource{}, fmt.Errorf("invalid trigger mode %q: %w", mode, domain.ErrInvalidArgument)
	}
	manual := mode == domain.TriggerManual

	fm, body, hasFM := SplitFrontmatter(src.SkillMD)
	fields := map[string]any{}
	if hasFM {
		if err := yaml.Unmarshal([]byte(fm), &fields); err != nil {
			return domain.TriggerSource{}, fmt.Errorf("%s: %w", i18n.T("errors.skill_yaml_readonly"), err)
		}
		if fields == nil {
			fields = map[string]any{}
		}
	}
	fields["disable-model-invocation"] = manual

	var metadata map[string]any
	for _, rule := range rules {
		if rule.MetadataKey == "" {
			continue
		}
		if metadata == nil {
			var err error
			metadata, err = ensureSubMap(fields, "metadata")
			if err != nil {
				return domain.TriggerSource{}, err
			}
		}
		val := manual
		if rule.InvertBool {
			val = !manual
		}
		metadata[rule.MetadataKey] = val
		if rule.RemoveNestedKey != "" {
			deleteNestedMapKey(metadata, strings.Split(rule.RemoveNestedKey, "."))
		}
	}

	fmBytes, err := yaml.Marshal(fields)
	if err != nil {
		return domain.TriggerSource{}, err
	}
	rendered := domain.TriggerSource{
		SkillMD:    fmt.Sprintf("---\n%s---\n%s", string(fmBytes), body),
		ExtraFiles: map[string]string{},
	}
	// Preserve any original extra files not rewritten by rules.
	for k, v := range src.ExtraFiles {
		rendered.ExtraFiles[k] = v
	}
	if src.OpenAIYAML != nil {
		v := *src.OpenAIYAML
		rendered.OpenAIYAML = &v
		if _, exists := rendered.ExtraFiles[legacyCompanionFile]; !exists {
			rendered.ExtraFiles[legacyCompanionFile] = v
		}
	}

	// Group companion file rules so multiple rules targeting the same file compose cleanly.
	companionDocs := make(map[string]map[string]any)
	companionOrder := make([]string, 0)
	for _, rule := range rules {
		if rule.CompanionFile == "" || rule.CompanionYAMLPath == "" {
			continue
		}
		doc, loaded := companionDocs[rule.CompanionFile]
		if !loaded {
			doc = map[string]any{}
			if orig, ok := getCompanionContent(src, rule.CompanionFile); ok {
				if err := yaml.Unmarshal([]byte(orig), &doc); err != nil {
					return domain.TriggerSource{}, fmt.Errorf("%s: %w", i18n.T("errors.skill_yaml_readonly"), err)
				}
				if doc == nil {
					doc = map[string]any{}
				}
			}
			companionDocs[rule.CompanionFile] = doc
			companionOrder = append(companionOrder, rule.CompanionFile)
		}
		val := manual
		if rule.InvertBool {
			val = !manual
		}
		if err := setNestedMapKey(doc, strings.Split(rule.CompanionYAMLPath, "."), val); err != nil {
			return domain.TriggerSource{}, err
		}
	}

	for _, rel := range companionOrder {
		raw, err := yaml.Marshal(companionDocs[rel])
		if err != nil {
			return domain.TriggerSource{}, err
		}
		str := string(raw)
		rendered.ExtraFiles[rel] = str
		if rel == legacyCompanionFile {
			v := str
			rendered.OpenAIYAML = &v
		}
	}

	if len(rendered.ExtraFiles) == 0 {
		rendered.ExtraFiles = nil
	}
	return rendered, nil
}

// WriteTriggerSource atomically writes SKILL.md and synchronizes companion files
// (removing companion files that were not present in src).
func WriteTriggerSource(skillDir string, src domain.TriggerSource, rules []domain.AgentTriggerRule) error {
	if err := platform.AtomicWriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(src.SkillMD), 0o644); err != nil {
		return err
	}
	companions := collectCompanionFiles(rules, &src)
	for rel := range companions {
		full := filepath.Join(skillDir, filepath.FromSlash(rel))
		if content, ok := getCompanionContent(src, rel); ok {
			if err := platform.AtomicWriteFile(full, []byte(content), 0o644); err != nil {
				return err
			}
		} else {
			if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// TriggerMode returns the active trigger override mode for storageName (defaults to FollowSkill).
func (l *Library) TriggerMode(storageName string) domain.TriggerMode {
	if entry, ok := l.registry.TriggerOverrides[storageName]; ok && entry.Mode != "" {
		return entry.Mode
	}
	return domain.TriggerFollowSkill
}

// TriggerSource returns the original un-overridden files for storageName when an override is active.
func (l *Library) TriggerSource(storageName string) (*domain.TriggerSource, bool) {
	entry, ok := l.registry.TriggerOverrides[storageName]
	if !ok {
		return nil, false
	}
	cp := cloneTriggerSource(entry.Source)
	return &cp, true
}

// SetTriggerMode switches the trigger mode for a skill selected by display name or id:<storage>.
func (l *Library) SetTriggerMode(selector string, mode domain.TriggerMode) error {
	skill, err := l.Get(selector)
	if err != nil {
		return err
	}
	return l.SetTriggerModeByStorage(skill.Record.EffectiveStorageName(), mode)
}

// SetTriggerModeByStorage switches the trigger mode for storageName using the
// attached agent registry's trigger rules.
func (l *Library) SetTriggerModeByStorage(storageName string, mode domain.TriggerMode) error {
	return l.SetTriggerModeWithRules(storageName, mode, l.TriggerRules())
}

// SetTriggerModeWithRules switches the trigger mode for storageName using explicit
// plugin trigger rules, rolling back on-disk files if saving registry.json fails.
func (l *Library) SetTriggerModeWithRules(storageName string, mode domain.TriggerMode, rules []domain.AgentTriggerRule) error {
	skillDir, err := l.SkillPathByStorage(storageName)
	if err != nil {
		return err
	}
	if l.IsLinkedSource(storageName) {
		return fmt.Errorf("%s: %w", i18n.T("errors.trigger_unsupported"), domain.ErrInvalidArgument)
	}
	before, err := ReadTriggerSource(skillDir, rules)
	if err != nil {
		return err
	}
	baseline := before
	if existing, ok := l.registry.TriggerOverrides[storageName]; ok {
		baseline = cloneTriggerSource(existing.Source)
	}
	rendered, err := RenderTriggerSource(baseline, mode, rules)
	if err != nil {
		return err
	}

	prevOverride, hadPrev := l.registry.TriggerOverrides[storageName]
	applyErr := func() error {
		if err := WriteTriggerSource(skillDir, rendered, rules); err != nil {
			return err
		}
		if mode == "" || mode == domain.TriggerFollowSkill {
			delete(l.registry.TriggerOverrides, storageName)
		} else {
			l.registry.TriggerOverrides[storageName] = domain.TriggerOverride{
				Mode:   mode,
				Source: baseline,
			}
		}
		return l.Save()
	}()
	if applyErr != nil {
		_ = WriteTriggerSource(skillDir, before, rules)
		if hadPrev {
			l.registry.TriggerOverrides[storageName] = prevOverride
		} else {
			delete(l.registry.TriggerOverrides, storageName)
		}
		return applyErr
	}
	return nil
}

func collectCompanionFiles(rules []domain.AgentTriggerRule, src *domain.TriggerSource) map[string]bool {
	out := make(map[string]bool)
	for _, r := range rules {
		if r.CompanionFile != "" {
			out[r.CompanionFile] = true
		}
	}
	if src != nil {
		for rel := range src.ExtraFiles {
			if rel != "" {
				out[rel] = true
			}
		}
		if src.OpenAIYAML != nil {
			out[legacyCompanionFile] = true
		}
	}
	return out
}

func getCompanionContent(src domain.TriggerSource, rel string) (string, bool) {
	if src.ExtraFiles != nil {
		if content, ok := src.ExtraFiles[rel]; ok {
			return content, true
		}
	}
	if rel == legacyCompanionFile && src.OpenAIYAML != nil {
		return *src.OpenAIYAML, true
	}
	return "", false
}

func cloneTriggerSource(src domain.TriggerSource) domain.TriggerSource {
	cp := domain.TriggerSource{SkillMD: src.SkillMD}
	if src.OpenAIYAML != nil {
		v := *src.OpenAIYAML
		cp.OpenAIYAML = &v
	}
	if len(src.ExtraFiles) > 0 {
		cp.ExtraFiles = make(map[string]string, len(src.ExtraFiles))
		for k, v := range src.ExtraFiles {
			cp.ExtraFiles[k] = v
		}
	}
	return cp
}

func triggerSourceEqual(a, b domain.TriggerSource) bool {
	if a.SkillMD != b.SkillMD {
		return false
	}
	if (a.OpenAIYAML == nil) != (b.OpenAIYAML == nil) {
		return false
	}
	if a.OpenAIYAML != nil && *a.OpenAIYAML != *b.OpenAIYAML {
		return false
	}
	if len(a.ExtraFiles) != len(b.ExtraFiles) {
		return false
	}
	for k, v := range a.ExtraFiles {
		if bv, ok := b.ExtraFiles[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

func asBool(v any) (bool, bool) {
	switch x := v.(type) {
	case bool:
		return x, true
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

func boolMeansManual(val, invert bool) bool {
	if invert {
		return !val
	}
	return val
}

func ensureSubMap(parent map[string]any, key string) (map[string]any, error) {
	existing, ok := parent[key]
	if !ok || existing == nil {
		sub := map[string]any{}
		parent[key] = sub
		return sub, nil
	}
	sub, ok := existing.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.skill_yaml_readonly"), domain.ErrInvalidArgument)
	}
	return sub, nil
}

func setNestedMapKey(root map[string]any, parts []string, val any) error {
	if len(parts) == 0 {
		return nil
	}
	cur := root
	for _, key := range parts[:len(parts)-1] {
		var err error
		cur, err = ensureSubMap(cur, key)
		if err != nil {
			return err
		}
	}
	cur[parts[len(parts)-1]] = val
	return nil
}

func lookupNestedMap(root map[string]any, parts []string) (any, bool) {
	if len(parts) == 0 || root == nil {
		return nil, false
	}
	var cur any = root
	for _, key := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[key]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func deleteNestedMapKey(root map[string]any, parts []string) {
	if len(parts) == 0 || root == nil {
		return
	}
	cur := root
	for _, key := range parts[:len(parts)-1] {
		next, ok := cur[key].(map[string]any)
		if !ok {
			return
		}
		cur = next
	}
	delete(cur, parts[len(parts)-1])
}
