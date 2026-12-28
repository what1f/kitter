package source

import (
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

// InputSpec describes the input control declared by a Source plugin.
type InputSpec struct {
	Kind            domain.SourceInputKind `json:"kind"`
	Label           string                 `json:"label,omitempty"`
	LabelI18n       map[string]string      `json:"label_i18n,omitempty"`
	Placeholder     string                 `json:"placeholder,omitempty"`
	PlaceholderI18n map[string]string      `json:"placeholder_i18n,omitempty"`
	Extensions      []string               `json:"extensions,omitempty"`
}

// Spec is the validated static specification of a Source plugin.
type Spec struct {
	APIVersion      int
	ID              string
	Name            string
	Description     string
	DescriptionI18n map[string]string
	Icon            string
	Input           InputSpec
	SupportsUpdate  bool
	HasMatch        bool
	HasFetch        bool
	HasCheckUpdate  bool
}

// PluginSource holds the module diagnostic name and JS source of one Source plugin.
type PluginSource struct {
	ID   string
	Name string
	Code string
}

// PluginDef is a loaded, validated Source plugin definition.
type PluginDef struct {
	ID      string
	Spec    *Spec
	Builtin bool
	Enabled bool
	Order   int
	Path    string
	Origin  *domain.PluginOrigin
	Source  PluginSource
}

// Descriptor converts a PluginDef to its domain presentation descriptor.
func (d *PluginDef) Descriptor() domain.SourcePluginDescriptor {
	var originCopy *domain.PluginOrigin
	if d.Origin != nil {
		cp := *d.Origin
		originCopy = &cp
	}
	return domain.SourcePluginDescriptor{
		ID:                   d.ID,
		Name:                 d.Spec.Name,
		Description:          d.Spec.Description,
		DescriptionI18n:      maps.Clone(d.Spec.DescriptionI18n),
		Icon:                 d.Spec.Icon,
		InputKind:            d.Spec.Input.Kind,
		InputLabel:           d.Spec.Input.Label,
		InputLabelI18n:       maps.Clone(d.Spec.Input.LabelI18n),
		InputPlaceholder:     d.Spec.Input.Placeholder,
		InputPlaceholderI18n: maps.Clone(d.Spec.Input.PlaceholderI18n),
		FileExtensions:       append([]string(nil), d.Spec.Input.Extensions...),
		SupportsUpdate:       d.Spec.SupportsUpdate,
		Builtin:              d.Builtin,
		Enabled:              d.Enabled,
		Order:                d.Order,
		Path:                 d.Path,
		Origin:               originCopy,
	}
}

// ValidPluginID validates a canonical plugin ID (lowercase ASCII letters, digits, hyphens, underscores).
func ValidPluginID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if i == 0 && !isAlphaNum {
			return false
		}
		if !isAlphaNum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

type rawHookMarker struct {
	Hook string `json:"$hook"`
}

type rawInputSpec struct {
	Kind            domain.SourceInputKind `json:"kind"`
	Label           json.RawMessage        `json:"label"`
	LabelI18n       map[string]string      `json:"label_i18n"`
	Placeholder     json.RawMessage        `json:"placeholder"`
	PlaceholderI18n map[string]string      `json:"placeholder_i18n"`
	Extensions      []string               `json:"extensions"`
}

type rawSpec struct {
	APIVersion      int               `json:"apiVersion"`
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Description     json.RawMessage   `json:"description"`
	DescriptionI18n map[string]string `json:"description_i18n"`
	Icon            string            `json:"icon"`
	Input           *rawInputSpec     `json:"input"`
	SupportsUpdate  bool              `json:"supportsUpdate"`
	Match           *rawHookMarker    `json:"match"`
	Fetch           *rawHookMarker    `json:"fetch"`
	CheckUpdate     *rawHookMarker    `json:"checkUpdate"`
}

func parseLocalizedRaw(raw json.RawMessage, extra map[string]string) (string, map[string]string, error) {
	var text string
	var i18nMap map[string]string
	if len(extra) > 0 {
		i18nMap = make(map[string]string, len(extra))
		for k, v := range extra {
			if tk, tv := strings.TrimSpace(k), strings.TrimSpace(v); tk != "" && tv != "" {
				i18nMap[tk] = tv
			}
		}
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return pickFallbackText("", i18nMap), i18nMap, nil
	}
	if trimmed[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return "", nil, err
		}
		text = strings.TrimSpace(text)
		return pickFallbackText(text, i18nMap), i18nMap, nil
	}
	if trimmed[0] == '{' {
		var m map[string]string
		if err := json.Unmarshal(raw, &m); err != nil {
			return "", nil, err
		}
		if i18nMap == nil && len(m) > 0 {
			i18nMap = make(map[string]string, len(m))
		}
		for k, v := range m {
			if tk, tv := strings.TrimSpace(k), strings.TrimSpace(v); tk != "" && tv != "" {
				i18nMap[tk] = tv
			}
		}
		return pickFallbackText("", i18nMap), i18nMap, nil
	}
	return "", nil, fmt.Errorf("expected string or locale map, got %s", trimmed)
}

func pickFallbackText(primary string, i18nMap map[string]string) string {
	if primary != "" {
		return primary
	}
	if len(i18nMap) == 0 {
		return ""
	}
	if v := i18nMap["en"]; v != "" {
		return v
	}
	keys := make([]string, 0, len(i18nMap))
	for k := range i18nMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return i18nMap[keys[0]]
}

// ParseSpec decodes and validates the JSON output of __describe(def).
func ParseSpec(raw []byte) (*Spec, error) {
	var rs rawSpec
	if err := json.Unmarshal(raw, &rs); err != nil {
		return nil, fmt.Errorf("invalid source plugin spec: %w", err)
	}
	if rs.APIVersion != 1 {
		return nil, fmt.Errorf("unsupported source plugin apiVersion %d (expected 1): %w", rs.APIVersion, domain.ErrInvalidPlugin)
	}
	rs.ID = strings.TrimSpace(rs.ID)
	if !ValidPluginID(rs.ID) {
		return nil, fmt.Errorf("invalid source plugin id %q: %w", rs.ID, domain.ErrInvalidPlugin)
	}
	rs.Name = strings.TrimSpace(rs.Name)
	if rs.Name == "" {
		return nil, fmt.Errorf("source plugin %q missing name: %w", rs.ID, domain.ErrInvalidPlugin)
	}
	if rs.Input == nil {
		return nil, fmt.Errorf("source plugin %q missing input spec: %w", rs.ID, domain.ErrInvalidPlugin)
	}
	switch rs.Input.Kind {
	case domain.SourceInputAddress, domain.SourceInputFile, domain.SourceInputDir, domain.SourceInputScan:
	default:
		return nil, fmt.Errorf("source plugin %q has invalid input.kind %q: %w", rs.ID, rs.Input.Kind, domain.ErrInvalidPlugin)
	}
	if rs.Fetch == nil || rs.Fetch.Hook == "" {
		return nil, fmt.Errorf("source plugin %q missing required fetch(ctx, input) hook: %w", rs.ID, domain.ErrInvalidPlugin)
	}

	desc, descI18n, err := parseLocalizedRaw(rs.Description, rs.DescriptionI18n)
	if err != nil {
		return nil, fmt.Errorf("source plugin %q invalid description: %w", rs.ID, domain.ErrInvalidPlugin)
	}
	label, labelI18n, err := parseLocalizedRaw(rs.Input.Label, rs.Input.LabelI18n)
	if err != nil {
		return nil, fmt.Errorf("source plugin %q invalid input.label: %w", rs.ID, domain.ErrInvalidPlugin)
	}
	placeholder, placeholderI18n, err := parseLocalizedRaw(rs.Input.Placeholder, rs.Input.PlaceholderI18n)
	if err != nil {
		return nil, fmt.Errorf("source plugin %q invalid input.placeholder: %w", rs.ID, domain.ErrInvalidPlugin)
	}

	return &Spec{
		APIVersion:      rs.APIVersion,
		ID:              rs.ID,
		Name:            rs.Name,
		Description:     desc,
		DescriptionI18n: descI18n,
		Icon:            strings.TrimSpace(rs.Icon),
		Input: InputSpec{
			Kind:            rs.Input.Kind,
			Label:           label,
			LabelI18n:       labelI18n,
			Placeholder:     placeholder,
			PlaceholderI18n: placeholderI18n,
			Extensions:      append([]string(nil), rs.Input.Extensions...),
		},
		SupportsUpdate: rs.SupportsUpdate,
		HasMatch:       rs.Match != nil && rs.Match.Hook != "",
		HasFetch:       true,
		HasCheckUpdate: rs.CheckUpdate != nil && rs.CheckUpdate.Hook != "",
	}, nil
}
