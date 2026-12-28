package domain

// SourceInputKind declares how the UI renders the input step for a Source plugin.
type SourceInputKind string

const (
	SourceInputAddress SourceInputKind = "address"
	SourceInputFile    SourceInputKind = "file"
	SourceInputDir     SourceInputKind = "dir"
	SourceInputScan    SourceInputKind = "scan"
)

// SourcePluginDescriptor describes a loaded Source plugin for UI and CLI presentation.
type SourcePluginDescriptor struct {
	ID                   string            `json:"id"`
	Name                 string            `json:"name"`
	Description          string            `json:"description,omitempty"`
	DescriptionI18n      map[string]string `json:"description_i18n,omitempty"`
	Icon                 string            `json:"icon,omitempty"`
	InputKind            SourceInputKind   `json:"input_kind"`
	InputLabel           string            `json:"input_label,omitempty"`
	InputLabelI18n       map[string]string `json:"input_label_i18n,omitempty"`
	InputPlaceholder     string            `json:"input_placeholder,omitempty"`
	InputPlaceholderI18n map[string]string `json:"input_placeholder_i18n,omitempty"`
	FileExtensions       []string          `json:"file_extensions,omitempty"`
	SupportsUpdate       bool              `json:"supports_update"`
	Builtin              bool              `json:"builtin"`
	Enabled              bool              `json:"enabled"`
	Order                int               `json:"order"`
	Path                 string            `json:"path,omitempty"`
	Origin               *PluginOrigin     `json:"origin,omitempty"`
}

// SourceCandidate is one discoverable skill returned by a Source plugin scan/fetch.
type SourceCandidate struct {
	Name        string            `json:"name"`
	Description string            `json:"description,omitempty"`
	Subpath     string            `json:"subpath,omitempty"`
	Dir         string            `json:"dir"`
	Locator     string            `json:"locator"`
	Revision    string            `json:"revision,omitempty"`
	RelinkPaths []string          `json:"relink_paths,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
}

// SourceFetchResult is returned by a Source plugin fetch/scan operation.
type SourceFetchResult struct {
	SourceID         string            `json:"source_id"`
	SourceLabel      string            `json:"source_label"`
	DefaultGroupName string            `json:"default_group_name,omitempty"`
	Locator          string            `json:"locator"`
	Revision         string            `json:"revision,omitempty"`
	WebURL           string            `json:"web_url,omitempty"`
	Candidates       []SourceCandidate `json:"candidates"`
}

// SourceUpdateStatus describes the update state of a skill fetched from a Source plugin.
type SourceUpdateStatus string

const (
	SourceUpdateUpToDate    SourceUpdateStatus = "up_to_date"
	SourceUpdateAvailable   SourceUpdateStatus = "update_available"
	SourceUpdateUnsupported SourceUpdateStatus = "unsupported"
	SourceUpdateError       SourceUpdateStatus = "error"
)

// SourceCheckResult reports whether a newer version exists at a skill's Source plugin.
type SourceCheckResult struct {
	Status         SourceUpdateStatus `json:"status"`
	LatestRevision string             `json:"latest_revision,omitempty"`
	Error          string             `json:"error,omitempty"`
}

// SourcePluginSettings persists user enable/disable, ordering, and installed plugin origins.
type SourcePluginSettings struct {
	Disabled []string                `json:"disabled,omitempty"`
	Order    []string                `json:"order,omitempty"`
	Origins  map[string]PluginOrigin `json:"origins,omitempty"`
}

// PluginOrigin records where a user-installed Source or Sync plugin came from.
type PluginOrigin struct {
	Kind   string `json:"kind"`
	Repo   string `json:"repo,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Commit string `json:"commit,omitempty"`
	Path   string `json:"path,omitempty"`
}
