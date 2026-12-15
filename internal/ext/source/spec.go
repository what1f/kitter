package source

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

// InputSpec describes the input control declared by a Source plugin.
type InputSpec struct {
	Kind        domain.SourceInputKind `json:"kind"`
	Label       string                 `json:"label,omitempty"`
	Placeholder string                 `json:"placeholder,omitempty"`
	Extensions  []string               `json:"extensions,omitempty"`
}

// Spec is the validated static specification of a Source plugin.
type Spec struct {
	APIVersion     int
	ID             string
	Name           string
	Description    string
	Icon           string
	Input          InputSpec
	SupportsUpdate bool
	HasMatch       bool
	HasFetch       bool
	HasCheckUpdate bool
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
		ID:               d.ID,
		Name:             d.Spec.Name,
		Description:      d.Spec.Description,
		Icon:             d.Spec.Icon,
		InputKind:        d.Spec.Input.Kind,
		InputLabel:       d.Spec.Input.Label,
		InputPlaceholder: d.Spec.Input.Placeholder,
		FileExtensions:   append([]string(nil), d.Spec.Input.Extensions...),
		SupportsUpdate:   d.Spec.SupportsUpdate,
		Builtin:          d.Builtin,
		Enabled:          d.Enabled,
		Order:            d.Order,
		Path:             d.Path,
		Origin:           originCopy,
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

type rawSpec struct {
	APIVersion     int            `json:"apiVersion"`
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Description    string         `json:"description"`
	Icon           string         `json:"icon"`
	Input          *InputSpec     `json:"input"`
	SupportsUpdate bool           `json:"supportsUpdate"`
	Match          *rawHookMarker `json:"match"`
	Fetch          *rawHookMarker `json:"fetch"`
	CheckUpdate    *rawHookMarker `json:"checkUpdate"`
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

	return &Spec{
		APIVersion:     rs.APIVersion,
		ID:             rs.ID,
		Name:           rs.Name,
		Description:    strings.TrimSpace(rs.Description),
		Icon:           strings.TrimSpace(rs.Icon),
		Input:          *rs.Input,
		SupportsUpdate: rs.SupportsUpdate,
		HasMatch:       rs.Match != nil && rs.Match.Hook != "",
		HasFetch:       true,
		HasCheckUpdate: rs.CheckUpdate != nil && rs.CheckUpdate.Hook != "",
	}, nil
}
