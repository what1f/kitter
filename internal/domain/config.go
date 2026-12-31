package domain

import (
	"maps"
	"slices"
)

// Language is the persisted UI/CLI locale preference.
type Language string

const (
	LanguageSystem Language = "system"
	LanguageZhCN   Language = "zh_cn"
	LanguageEn     Language = "en"
)

// ThemeMode is the persisted light/dark appearance mode.
type ThemeMode string

const (
	ThemeModeSystem ThemeMode = "system"
	ThemeModeLight  ThemeMode = "light"
	ThemeModeDark   ThemeMode = "dark"
)

// DefaultThemeStyle is the fallback desktop theme id.
const DefaultThemeStyle = "standard"

// AppConfig mirrors config.json for 100% compatibility with existing Kitter data dirs.
type AppConfig struct {
	NetworkProxy             string            `json:"network_proxy,omitempty"`
	Language                 Language          `json:"language"`
	Theme                    ThemeMode         `json:"theme"`
	ThemeStyle               string            `json:"theme_style"`
	DefaultInstallMode       InstallMode       `json:"default_install_mode,omitempty"`
	LibraryDir               string            `json:"library_dir"`
	RecentProjects           []string          `json:"recent_projects"`
	ProjectActivity          map[string]uint64 `json:"project_activity"`
	CollapsedSkillGroups     []string          `json:"collapsed_skill_groups"`
	CollapsedSkillGroupsInit bool              `json:"collapsed_skill_groups_initialized"`
	LibraryFallbackActive    string            `json:"-"`
	LibraryFallbackStored    string            `json:"-"`
}

// Clone returns a deep copy of AppConfig so callers cannot race on shared slices or maps.
func (c AppConfig) Clone() AppConfig {
	c.RecentProjects = slices.Clone(c.RecentProjects)
	c.ProjectActivity = maps.Clone(c.ProjectActivity)
	c.CollapsedSkillGroups = slices.Clone(c.CollapsedSkillGroups)
	return c
}

// DefaultAppConfig returns a clean default configuration rooted at dataDir.
func DefaultAppConfig(libraryDir string) AppConfig {
	return AppConfig{
		Language:             LanguageSystem,
		Theme:                ThemeModeSystem,
		ThemeStyle:           DefaultThemeStyle,
		DefaultInstallMode:   InstallModeSymlink,
		LibraryDir:           libraryDir,
		RecentProjects:       []string{},
		ProjectActivity:      map[string]uint64{},
		CollapsedSkillGroups: []string{},
	}
}

// TagID uniquely identifies a hierarchical tag.
type TagID uint64

// Tag represents a user-defined tag for skills or projects.
type Tag struct {
	ID     TagID  `json:"id"`
	Name   string `json:"name"`
	Parent *TagID `json:"parent"`
}

// TagState persists tags and item assignments for one scope (skills or projects).
type TagState struct {
	NextID      TagID              `json:"next_id"`
	Tags        []Tag              `json:"tags"`
	Assignments map[string][]TagID `json:"assignments"`
}

// TagDocument mirrors tags.json.
type TagDocument struct {
	Skills   TagState `json:"skills"`
	Projects TagState `json:"projects"`
}

// Preset bundles skills, AGENTS.md instructions, and managed instruction files.
type Preset struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Skills    []string `json:"skills"`
	CreatedAt uint64   `json:"created_at"`
}

// OwnedLink records a skill link created by a preset installation.
type OwnedLink struct {
	Skill  string        `json:"skill"`
	Target InstallTarget `json:"target"`
}

// OwnedAgentsMd records a managed global AGENTS.md block hash.
type OwnedAgentsMd struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
}

// OwnedFile records a preset-managed file and its last written content hash.
type OwnedFile struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
}

// PresetInstallation tracks one preset installed into a project (or global scope).
type PresetInstallation struct {
	Preset         string          `json:"preset"`
	Project        string          `json:"project"`
	Targets        []InstallTarget `json:"targets"`
	Owned          []OwnedLink     `json:"owned"`
	AgentsMdHash   *string         `json:"agents_md_hash,omitempty"`
	GlobalAgentsMd []OwnedAgentsMd `json:"global_agents_md,omitempty"`
	Files          []OwnedFile     `json:"files"`
	CreatedDirs    []string        `json:"created_dirs"`
}

// PresetDocument mirrors presets.json.
type PresetDocument struct {
	Presets       []Preset             `json:"presets"`
	Installations []PresetInstallation `json:"installations"`
}

// FileState describes sync drift of a preset-managed file.
type FileState string

const (
	FileStateCurrent  FileState = "current"
	FileStateOutdated FileState = "outdated"
	FileStateModified FileState = "modified"
	FileStateRemoved  FileState = "removed"
	FileStateConflict FileState = "conflict"
)

// FileStatus reports one preset file's sync state.
type FileStatus struct {
	Path    string    `json:"path"`
	State   FileState `json:"state"`
	Removed bool      `json:"removed"`
}

// FileConflictDecision is the user's resolution for a modified preset file.
type FileConflictDecision string

const (
	FileDecisionOverwrite FileConflictDecision = "overwrite"
	FileDecisionSkip      FileConflictDecision = "skip"
)

// PresetStatus summarizes sync drift between a preset definition and its installation.
type PresetStatus struct {
	MissingSkills     []string     `json:"missing_skills"`
	ExtraSkills       []string     `json:"extra_skills"`
	AgentsMdOutdated  bool         `json:"agents_md_outdated"`
	AgentsMdModified  bool         `json:"agents_md_modified"`
	GlobalMdOutdated  bool         `json:"global_md_outdated"`
	Files             []FileStatus `json:"files"`
	HasPendingChanges bool         `json:"has_pending_changes"`
}
