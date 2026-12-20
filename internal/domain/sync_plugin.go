package domain

import "strings"

// SyncConfigFieldKind controls how a Sync plugin's config field is rendered.
type SyncConfigFieldKind string

const (
	SyncFieldText     SyncConfigFieldKind = "text"
	SyncFieldPassword SyncConfigFieldKind = "password"
	SyncFieldURL      SyncConfigFieldKind = "url"
	SyncFieldSelect   SyncConfigFieldKind = "select"
	SyncFieldToggle   SyncConfigFieldKind = "toggle"
)

// SyncConfigField declares one configuration input rendered by the host UI.
type SyncConfigField struct {
	Key             string              `json:"key"`
	Label           string              `json:"label"`
	LabelI18n       map[string]string   `json:"label_i18n,omitempty"`
	Placeholder     string              `json:"placeholder,omitempty"`
	PlaceholderI18n map[string]string   `json:"placeholder_i18n,omitempty"`
	Kind            SyncConfigFieldKind `json:"kind"`
	Required        bool                `json:"required,omitempty"`
	Secret          bool                `json:"secret,omitempty"`
	Default         string              `json:"default,omitempty"`
	Options         []string            `json:"options,omitempty"`
}

// SyncAuthMode describes how a Sync plugin establishes a connection.
type SyncAuthMode string

const (
	SyncAuthConfig      SyncAuthMode = "config"
	SyncAuthOAuthDevice SyncAuthMode = "oauth_device"
	SyncAuthHybrid      SyncAuthMode = "hybrid"
)

// SyncPluginDescriptor describes a loaded Sync/Backup plugin.
type SyncPluginDescriptor struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Description      string            `json:"description,omitempty"`
	DescriptionI18n  map[string]string `json:"description_i18n,omitempty"`
	Icon             string            `json:"icon,omitempty"`
	AuthMode         SyncAuthMode      `json:"auth_mode"`
	SupportsVersions bool              `json:"supports_versions"`
	ConfigSchema     []SyncConfigField `json:"config_schema,omitempty"`
	Builtin          bool              `json:"builtin"`
	Path             string            `json:"path,omitempty"`
	Origin           *PluginOrigin     `json:"origin,omitempty"`
}

// LocalizedText resolves a locale-specific string from i18nMap, falling back to base/fallback.
func LocalizedText(fallback string, i18nMap map[string]string, locale string) string {
	if len(i18nMap) > 0 {
		loc := strings.TrimSpace(locale)
		if loc != "" {
			for k, v := range i18nMap {
				if strings.EqualFold(k, loc) && strings.TrimSpace(v) != "" {
					return v
				}
			}
			if base, _, ok := strings.Cut(loc, "-"); ok && base != "" {
				for k, v := range i18nMap {
					if strings.EqualFold(k, base) && strings.TrimSpace(v) != "" {
						return v
					}
				}
			}
		}
		if v := strings.TrimSpace(i18nMap["en"]); v != "" && strings.TrimSpace(fallback) == "" {
			return v
		}
	}
	return fallback
}

// SyncState represents the current health of the active Sync provider.
type SyncState string

const (
	SyncStateDisconnected SyncState = "disconnected"
	SyncStateIdle         SyncState = "idle"
	SyncStateSyncing      SyncState = "syncing"
	SyncStateConflict     SyncState = "conflict"
	SyncStateError        SyncState = "error"
)

// SyncStatus summarizes the active Sync connection and recent activity.
type SyncStatus struct {
	PluginID         string    `json:"plugin_id,omitempty"`
	PluginName       string    `json:"plugin_name,omitempty"`
	State            SyncState `json:"state"`
	RemoteLabel      string    `json:"remote_label,omitempty"`
	DeviceName       string    `json:"device_name,omitempty"`
	LastSyncAt       uint64    `json:"last_sync_at,omitempty"`
	LastError        string    `json:"last_error,omitempty"`
	AutoSync         bool      `json:"auto_sync"`
	PendingConflicts int       `json:"pending_conflicts"`
}

// SyncConflict describes a skill modified concurrently on local and remote devices.
type SyncConflict struct {
	SkillName        string `json:"skill_name"`
	StorageName      string `json:"storage_name"`
	LocalDevice      string `json:"local_device,omitempty"`
	RemoteDevice     string `json:"remote_device,omitempty"`
	LocalModifiedAt  uint64 `json:"local_modified_at,omitempty"`
	RemoteModifiedAt uint64 `json:"remote_modified_at,omitempty"`
	Summary          string `json:"summary,omitempty"`
}

// SyncConflictChoice is the user's resolution for a per-skill sync conflict.
type SyncConflictChoice string

const (
	SyncChoiceLocal  SyncConflictChoice = "local"
	SyncChoiceRemote SyncConflictChoice = "remote"
	SyncChoiceBoth   SyncConflictChoice = "both"
)

// SyncSnapshot represents one restorable point-in-time backup version.
type SyncSnapshot struct {
	ID         string `json:"id"`
	Message    string `json:"message"`
	DeviceName string `json:"device_name,omitempty"`
	CreatedAt  uint64 `json:"created_at"`
}

// SyncDeviceFlowStart holds the user verification code for OAuth Device Flow.
type SyncDeviceFlowStart struct {
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	DeviceCode      string `json:"device_code"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// SyncSettings persists sync configuration in sync.json (never stores secrets).
type SyncSettings struct {
	ActivePlugin  string                       `json:"active_plugin,omitempty"`
	AutoSync      bool                         `json:"auto_sync"`
	DeviceName    string                       `json:"device_name,omitempty"`
	RemoteLabel   string                       `json:"remote_label,omitempty"`
	LastSyncAt    uint64                       `json:"last_sync_at,omitempty"`
	PluginConfigs map[string]map[string]string `json:"plugin_configs,omitempty"`
	Origins       map[string]PluginOrigin      `json:"origins,omitempty"`
}
