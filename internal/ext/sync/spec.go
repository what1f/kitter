package sync

import (
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

// Spec is the validated static specification of a Sync plugin.
type Spec struct {
	APIVersion         int
	ID                 string
	Name               string
	Description        string
	DescriptionI18n    map[string]string
	Icon               string
	AuthMode           domain.SyncAuthMode
	SupportsVersions   bool
	ConfigSchema       []domain.SyncConfigField
	HasStatus          bool
	HasConnect         bool
	HasDisconnect      bool
	HasPull            bool
	HasPush            bool
	HasListVersions    bool
	HasRestoreVersion  bool
	HasDeviceFlowStart bool
	HasDeviceFlowPoll  bool
}

// SecretKeys returns the set of config keys marked as secret or password.
func (s *Spec) SecretKeys() map[string]bool {
	out := make(map[string]bool)
	if s == nil {
		return out
	}
	for _, f := range s.ConfigSchema {
		if f.Secret || f.Kind == domain.SyncFieldPassword {
			out[f.Key] = true
		}
	}
	return out
}

// PluginSource holds the diagnostic name and ES module code of one Sync plugin.
type PluginSource struct {
	ID   string
	Name string
	Code string
}

// PluginDef is a loaded, validated Sync plugin definition.
type PluginDef struct {
	ID      string
	Spec    *Spec
	Builtin bool
	Path    string
	Origin  *domain.PluginOrigin
	Source  PluginSource
}

// Descriptor converts a PluginDef to its domain descriptor.
func (d *PluginDef) Descriptor() domain.SyncPluginDescriptor {
	var originCopy *domain.PluginOrigin
	if d.Origin != nil {
		cp := *d.Origin
		originCopy = &cp
	}
	schema := make([]domain.SyncConfigField, len(d.Spec.ConfigSchema))
	for i, f := range d.Spec.ConfigSchema {
		f.LabelI18n = maps.Clone(f.LabelI18n)
		f.PlaceholderI18n = maps.Clone(f.PlaceholderI18n)
		schema[i] = f
	}
	return domain.SyncPluginDescriptor{
		ID:               d.ID,
		Name:             d.Spec.Name,
		Description:      d.Spec.Description,
		DescriptionI18n:  maps.Clone(d.Spec.DescriptionI18n),
		Icon:             d.Spec.Icon,
		AuthMode:         d.Spec.AuthMode,
		SupportsVersions: d.Spec.SupportsVersions,
		ConfigSchema:     schema,
		Builtin:          d.Builtin,
		Path:             d.Path,
		Origin:           originCopy,
	}
}

// ValidPluginID validates a canonical Sync plugin ID.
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

type rawConfigField struct {
	Key             string                     `json:"key"`
	Label           json.RawMessage            `json:"label"`
	LabelI18n       map[string]string          `json:"label_i18n"`
	Placeholder     json.RawMessage            `json:"placeholder"`
	PlaceholderI18n map[string]string          `json:"placeholder_i18n"`
	Kind            domain.SyncConfigFieldKind `json:"kind"`
	Required        bool                       `json:"required"`
	Secret          bool                       `json:"secret"`
	Default         string                     `json:"default"`
	Options         []string                   `json:"options"`
}

type rawSpec struct {
	APIVersion       int                 `json:"apiVersion"`
	ID               string              `json:"id"`
	Name             string              `json:"name"`
	Description      json.RawMessage     `json:"description"`
	DescriptionI18n  map[string]string   `json:"description_i18n"`
	Icon             string              `json:"icon"`
	AuthMode         domain.SyncAuthMode `json:"authMode"`
	SupportsVersions bool                `json:"supportsVersions"`
	ConfigSchema     []rawConfigField    `json:"configSchema"`
	Status           *rawHookMarker      `json:"status"`
	Connect          *rawHookMarker      `json:"connect"`
	Disconnect       *rawHookMarker      `json:"disconnect"`
	Pull             *rawHookMarker      `json:"pull"`
	Push             *rawHookMarker      `json:"push"`
	ListVersions     *rawHookMarker      `json:"listVersions"`
	RestoreVersion   *rawHookMarker      `json:"restoreVersion"`
	DeviceFlowStart  *rawHookMarker      `json:"deviceFlowStart"`
	DeviceFlowPoll   *rawHookMarker      `json:"deviceFlowPoll"`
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
		return nil, fmt.Errorf("invalid sync plugin spec: %w", err)
	}
	if rs.APIVersion != 1 {
		return nil, fmt.Errorf("unsupported sync plugin apiVersion %d (expected 1): %w", rs.APIVersion, domain.ErrInvalidPlugin)
	}
	rs.ID = strings.TrimSpace(rs.ID)
	if !ValidPluginID(rs.ID) {
		return nil, fmt.Errorf("invalid sync plugin id %q: %w", rs.ID, domain.ErrInvalidPlugin)
	}
	rs.Name = strings.TrimSpace(rs.Name)
	if rs.Name == "" {
		return nil, fmt.Errorf("sync plugin %q missing name: %w", rs.ID, domain.ErrInvalidPlugin)
	}
	if rs.AuthMode == "" {
		rs.AuthMode = domain.SyncAuthConfig
	}
	switch rs.AuthMode {
	case domain.SyncAuthConfig, domain.SyncAuthOAuthDevice, domain.SyncAuthHybrid:
	default:
		return nil, fmt.Errorf("sync plugin %q has invalid authMode %q: %w", rs.ID, rs.AuthMode, domain.ErrInvalidPlugin)
	}
	if rs.Pull == nil || rs.Pull.Hook == "" {
		return nil, fmt.Errorf("sync plugin %q missing required pull(ctx, stagingDir) hook: %w", rs.ID, domain.ErrInvalidPlugin)
	}
	if rs.Push == nil || rs.Push.Hook == "" {
		return nil, fmt.Errorf("sync plugin %q missing required push(ctx, bundleDir, meta) hook: %w", rs.ID, domain.ErrInvalidPlugin)
	}

	desc, descI18n, err := parseLocalizedRaw(rs.Description, rs.DescriptionI18n)
	if err != nil {
		return nil, fmt.Errorf("sync plugin %q invalid description: %w", rs.ID, domain.ErrInvalidPlugin)
	}

	schema := make([]domain.SyncConfigField, 0, len(rs.ConfigSchema))
	for _, rf := range rs.ConfigSchema {
		label, labelI18n, lErr := parseLocalizedRaw(rf.Label, rf.LabelI18n)
		if lErr != nil {
			return nil, fmt.Errorf("sync plugin %q field %q invalid label: %w", rs.ID, rf.Key, domain.ErrInvalidPlugin)
		}
		ph, phI18n, pErr := parseLocalizedRaw(rf.Placeholder, rf.PlaceholderI18n)
		if pErr != nil {
			return nil, fmt.Errorf("sync plugin %q field %q invalid placeholder: %w", rs.ID, rf.Key, domain.ErrInvalidPlugin)
		}
		schema = append(schema, domain.SyncConfigField{
			Key:             strings.TrimSpace(rf.Key),
			Label:           label,
			LabelI18n:       labelI18n,
			Placeholder:     ph,
			PlaceholderI18n: phI18n,
			Kind:            rf.Kind,
			Required:        rf.Required,
			Secret:          rf.Secret,
			Default:         rf.Default,
			Options:         rf.Options,
		})
	}

	return &Spec{
		APIVersion:         rs.APIVersion,
		ID:                 rs.ID,
		Name:               rs.Name,
		Description:        desc,
		DescriptionI18n:    descI18n,
		Icon:               strings.TrimSpace(rs.Icon),
		AuthMode:           rs.AuthMode,
		SupportsVersions:   rs.SupportsVersions,
		ConfigSchema:       schema,
		HasStatus:          rs.Status != nil && rs.Status.Hook != "",
		HasConnect:         rs.Connect != nil && rs.Connect.Hook != "",
		HasDisconnect:      rs.Disconnect != nil && rs.Disconnect.Hook != "",
		HasPull:            true,
		HasPush:            true,
		HasListVersions:    rs.ListVersions != nil && rs.ListVersions.Hook != "",
		HasRestoreVersion:  rs.RestoreVersion != nil && rs.RestoreVersion.Hook != "",
		HasDeviceFlowStart: rs.DeviceFlowStart != nil && rs.DeviceFlowStart.Hook != "",
		HasDeviceFlowPoll:  rs.DeviceFlowPoll != nil && rs.DeviceFlowPoll.Hook != "",
	}, nil
}
