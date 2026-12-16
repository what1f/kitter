package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

type rawHookMarker struct {
	Hook string `json:"$hook"`
}

type rawThemeIcon struct {
	Light *string `json:"light"`
	Dark  *string `json:"dark"`
}

type rawInstall struct {
	Project json.RawMessage `json:"project"`
	Global  json.RawMessage `json:"global"`
}

type rawInstructions struct {
	Global json.RawMessage `json:"global"`
}

type rawAdoption struct {
	IgnoreDirs [][]string `json:"ignoreDirs"`
}

type rawTrigger struct {
	MetadataKey       string `json:"metadataKey"`
	RemoveNestedKey   string `json:"removeNestedKey"`
	InvertBool        bool   `json:"invertBool"`
	CompanionFile     string `json:"companionFile"`
	CompanionYAMLPath string `json:"companionYamlPath"`
}

type rawScanOptions struct {
	Mode                string `json:"mode"`
	IncludeHidden       bool   `json:"includeHidden"`
	SkipNodeModules     bool   `json:"skipNodeModules"`
	RespectIgnoreFiles  bool   `json:"respectIgnoreFiles"`
	IncludeRootManifest bool   `json:"includeRootManifest"`
	MaxDepth            *int   `json:"maxDepth"`
	MaxDirectories      *int   `json:"maxDirectories"`
	MaxEntries          *int   `json:"maxEntries"`
}

type rawSkills struct {
	Roots      json.RawMessage `json:"roots"`
	Scan       json.RawMessage `json:"scan"`
	Metadata   *string         `json:"metadata"`
	Validate   *string         `json:"validate"`
	ID         *string         `json:"id"`
	Visibility *string         `json:"visibility"`
	PromptPath *string         `json:"promptPath"`
	Collision  *string         `json:"collision"`
	Builtins   json.RawMessage `json:"builtins"`
	Filter     json.RawMessage `json:"filter"`
	Resolve    json.RawMessage `json:"resolve"`
	Catalog    json.RawMessage `json:"catalog"`
}

type rawAgentSpec struct {
	APIVersion   *int            `json:"apiVersion"`
	ID           *string         `json:"id"`
	Name         *string         `json:"name"`
	Aliases      []string        `json:"aliases"`
	Icon         json.RawMessage `json:"icon"`
	GlobalOnly   bool            `json:"globalOnly"`
	Reads        json.RawMessage `json:"reads"` // obsolete v1 field, accepted and ignored
	Install      json.RawMessage `json:"install"`
	Instructions json.RawMessage `json:"instructions"`
	Adoption     json.RawMessage `json:"adoption"`
	Trigger      json.RawMessage `json:"trigger"`
	Skills       json.RawMessage `json:"skills"`
}

// ParseSpec strictly decodes and validates a described plugin JSON payload.
func ParseSpec(data []byte) (*AgentSpec, error) {
	var raw rawAgentSpec
	if err := decodeStrict(data, &raw); err != nil {
		return nil, err
	}
	if raw.APIVersion == nil || *raw.APIVersion != 1 {
		return nil, errors.New("apiVersion must be 1")
	}
	if raw.ID == nil || !ValidAgentID(*raw.ID) {
		return nil, errors.New("invalid or reserved agent id")
	}
	if raw.Name == nil || strings.TrimSpace(*raw.Name) == "" {
		return nil, errors.New("name is required")
	}

	spec := &AgentSpec{
		APIVersion: *raw.APIVersion,
		ID:         domain.AgentID(*raw.ID),
		Name:       *raw.Name,
		GlobalOnly: raw.GlobalOnly,
	}

	if len(raw.Aliases) > 0 {
		seen := map[string]bool{string(spec.ID): true}
		for _, alias := range raw.Aliases {
			if !validAlias(alias) {
				return nil, fmt.Errorf("invalid alias %q", alias)
			}
			if seen[alias] {
				return nil, fmt.Errorf("duplicate alias %q", alias)
			}
			seen[alias] = true
		}
		spec.Aliases = append([]string(nil), raw.Aliases...)
	}

	var err error
	if isPresent(raw.Icon) {
		if spec.Icon, err = parseIcon(raw.Icon); err != nil {
			return nil, err
		}
	}
	if isPresent(raw.Install) {
		if spec.Install, err = parseInstall(raw.Install); err != nil {
			return nil, err
		}
	}
	if isPresent(raw.Instructions) {
		if spec.Instructions, err = parseInstructions(raw.Instructions); err != nil {
			return nil, err
		}
	}
	if isPresent(raw.Adoption) {
		if spec.Adoption, err = parseAdoption(raw.Adoption); err != nil {
			return nil, err
		}
	}
	if isPresent(raw.Trigger) {
		if spec.Trigger, err = parseTrigger(raw.Trigger); err != nil {
			return nil, err
		}
	}
	if isPresent(raw.Skills) {
		if spec.Skills, err = parseSkills(raw.Skills); err != nil {
			return nil, err
		}
	}
	return spec, nil
}

func parseIcon(raw json.RawMessage) (domain.AgentIcon, error) {
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		if strings.HasPrefix(single, "builtin:") {
			name := strings.TrimPrefix(single, "builtin:")
			if _, ok := builtinIcons[name]; !ok {
				return domain.AgentIcon{}, fmt.Errorf("unknown builtin icon: %s", name)
			}
			return domain.AgentIcon{BuiltinName: name}, nil
		}
		if err := validateInlineSVG(single); err != nil {
			return domain.AgentIcon{}, err
		}
		return domain.AgentIcon{LightSVG: single}, nil
	}

	var themed rawThemeIcon
	if err := decodeStrict(raw, &themed); err != nil {
		return domain.AgentIcon{}, fmt.Errorf("invalid icon: %w", err)
	}
	if themed.Light == nil || themed.Dark == nil {
		return domain.AgentIcon{}, errors.New("themed icon requires light and dark SVGs")
	}
	if err := validateInlineSVG(*themed.Light); err != nil {
		return domain.AgentIcon{}, err
	}
	if err := validateInlineSVG(*themed.Dark); err != nil {
		return domain.AgentIcon{}, err
	}
	return domain.AgentIcon{LightSVG: *themed.Light, DarkSVG: *themed.Dark}, nil
}

func validateInlineSVG(s string) error {
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "<svg") && len(trimmed) <= maxInlineIconBytes {
		return nil
	}
	return errors.New("inline icon must start with <svg and be at most 64 KiB")
}

func parseInstall(raw json.RawMessage) (*InstallSpec, error) {
	var ri rawInstall
	if err := decodeStrict(raw, &ri); err != nil {
		return nil, fmt.Errorf("invalid install: %w", err)
	}
	if !isPresent(ri.Project) || !isPresent(ri.Global) {
		return nil, errors.New("install requires project and global fields")
	}
	proj, err := parsePathValue(ri.Project)
	if err != nil {
		return nil, fmt.Errorf("invalid install.project: %w", err)
	}
	if !proj.IsHook() && isAbsoluteOrRooted(proj.Template) {
		return nil, errors.New("install.project must be a relative path")
	}
	glob, err := parsePathValue(ri.Global)
	if err != nil {
		return nil, fmt.Errorf("invalid install.global: %w", err)
	}
	return &InstallSpec{Project: proj, Global: glob}, nil
}

func parseInstructions(raw json.RawMessage) (*InstructionsSpec, error) {
	var ri rawInstructions
	if err := decodeStrict(raw, &ri); err != nil {
		return nil, fmt.Errorf("invalid instructions: %w", err)
	}
	if !isPresent(ri.Global) {
		return &InstructionsSpec{}, nil
	}
	glob, err := parsePathValue(ri.Global)
	if err != nil {
		return nil, fmt.Errorf("invalid instructions.global: %w", err)
	}
	return &InstructionsSpec{Global: &glob}, nil
}

func parseAdoption(raw json.RawMessage) (*domain.AgentAdoptionDecl, error) {
	var ra rawAdoption
	if err := decodeStrict(raw, &ra); err != nil {
		return nil, fmt.Errorf("invalid adoption: %w", err)
	}
	for _, seq := range ra.IgnoreDirs {
		if len(seq) == 0 {
			return nil, errors.New("adoption.ignoreDirs entries must be non-empty")
		}
		for _, seg := range seq {
			if seg == "" || strings.ContainsAny(seg, `/\`) {
				return nil, fmt.Errorf("invalid adoption.ignoreDirs segment %q", seg)
			}
		}
	}
	return &domain.AgentAdoptionDecl{IgnoreDirs: ra.IgnoreDirs}, nil
}

func parseTrigger(raw json.RawMessage) (*domain.AgentTriggerRule, error) {
	var rt rawTrigger
	if err := decodeStrict(raw, &rt); err != nil {
		return nil, fmt.Errorf("invalid trigger: %w", err)
	}
	if rt.CompanionFile != "" {
		if isAbsoluteOrRooted(rt.CompanionFile) || strings.Contains(filepath.ToSlash(rt.CompanionFile), "..") {
			return nil, errors.New("trigger.companionFile must be a safe relative path")
		}
		if rt.CompanionYAMLPath == "" {
			return nil, errors.New("trigger.companionFile requires companionYamlPath")
		}
	}
	if rt.MetadataKey == "" && rt.CompanionFile == "" {
		return nil, errors.New("trigger must declare metadataKey or companionFile")
	}
	return &domain.AgentTriggerRule{
		MetadataKey:       rt.MetadataKey,
		RemoveNestedKey:   rt.RemoveNestedKey,
		InvertBool:        rt.InvertBool,
		CompanionFile:     rt.CompanionFile,
		CompanionYAMLPath: rt.CompanionYAMLPath,
	}, nil
}

func parsePathValue(raw json.RawMessage) (PathValue, error) {
	var tmpl string
	if err := json.Unmarshal(raw, &tmpl); err == nil {
		return PathValue{Template: tmpl}, nil
	}
	h, err := parseHookMarker(raw)
	if err != nil {
		return PathValue{}, err
	}
	return PathValue{Hook: h}, nil
}

func parseHookMarker(raw json.RawMessage) (HookPath, error) {
	var m rawHookMarker
	if err := decodeStrict(raw, &m); err != nil {
		return "", err
	}
	if m.Hook == "" {
		return "", errors.New("expected hook function")
	}
	return HookPath(m.Hook), nil
}

func decodeStrict(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("unexpected trailing data in JSON")
	}
	return nil
}

func isPresent(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func isAbsoluteOrRooted(p string) bool {
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		return true
	}
	return len(p) >= 2 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':'
}
