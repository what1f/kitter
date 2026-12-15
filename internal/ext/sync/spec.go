package sync

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

// Spec is the validated static specification of a Sync plugin.
type Spec struct {
	APIVersion         int
	ID                 string
	Name               string
	Description        string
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
	copy(schema, d.Spec.ConfigSchema)
	return domain.SyncPluginDescriptor{
		ID:               d.ID,
		Name:             d.Spec.Name,
		Description:      d.Spec.Description,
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

type rawSpec struct {
	APIVersion       int                      `json:"apiVersion"`
	ID               string                   `json:"id"`
	Name             string                   `json:"name"`
	Description      string                   `json:"description"`
	Icon             string                   `json:"icon"`
	AuthMode         domain.SyncAuthMode      `json:"authMode"`
	SupportsVersions bool                     `json:"supportsVersions"`
	ConfigSchema     []domain.SyncConfigField `json:"configSchema"`
	Status           *rawHookMarker           `json:"status"`
	Connect          *rawHookMarker           `json:"connect"`
	Disconnect       *rawHookMarker           `json:"disconnect"`
	Pull             *rawHookMarker           `json:"pull"`
	Push             *rawHookMarker           `json:"push"`
	ListVersions     *rawHookMarker           `json:"listVersions"`
	RestoreVersion   *rawHookMarker           `json:"restoreVersion"`
	DeviceFlowStart  *rawHookMarker           `json:"deviceFlowStart"`
	DeviceFlowPoll   *rawHookMarker           `json:"deviceFlowPoll"`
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

	return &Spec{
		APIVersion:         rs.APIVersion,
		ID:                 rs.ID,
		Name:               rs.Name,
		Description:        strings.TrimSpace(rs.Description),
		Icon:               strings.TrimSpace(rs.Icon),
		AuthMode:           rs.AuthMode,
		SupportsVersions:   rs.SupportsVersions,
		ConfigSchema:       rs.ConfigSchema,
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
