package domain

// AgentID is a validated lowercase canonical identifier (e.g. "maki").
type AgentID string

// AgentIcon describes how an agent's brand mark is rendered.
type AgentIcon struct {
	BuiltinName string `json:"builtin_name,omitempty"`
	LightSVG    string `json:"light_svg,omitempty"`
	DarkSVG     string `json:"dark_svg,omitempty"`
}

// AgentInstallDecl holds declarative or hooked install targets for an agent.
type AgentInstallDecl struct {
	Project     string `json:"project,omitempty"`
	ProjectHook string `json:"project_hook,omitempty"`
	Global      string `json:"global,omitempty"`
	GlobalHook  string `json:"global_hook,omitempty"`
}

// AgentInstructionsDecl holds optional standalone global instruction file config.
type AgentInstructionsDecl struct {
	Global     string `json:"global,omitempty"`
	GlobalHook string `json:"global_hook,omitempty"`
}

// AgentAdoptionDecl declares agent-specific directories excluded from skill adoption.
type AgentAdoptionDecl struct {
	IgnoreDirs [][]string `json:"ignore_dirs,omitempty"`
}

// AgentTriggerRule describes how an agent reacts to manual/auto trigger overrides.
type AgentTriggerRule struct {
	MetadataKey       string `json:"metadata_key,omitempty"`
	RemoveNestedKey   string `json:"remove_nested_key,omitempty"`
	InvertBool        bool   `json:"invert_bool,omitempty"`
	CompanionFile     string `json:"companion_file,omitempty"`
	CompanionYAMLPath string `json:"companion_yaml_path,omitempty"`
}

// ScanMode defines orthogonal filesystem traversal behavior (agent-agnostic).
type ScanMode string

const (
	ScanModeRecursive      ScanMode = "recursive"
	ScanModeDirectChildren ScanMode = "direct_children"
)

// ScanOptions configures the generic effective-skill directory scanner.
type ScanOptions struct {
	Mode                ScanMode `json:"mode"`
	IncludeHidden       bool     `json:"include_hidden"`
	SkipNodeModules     bool     `json:"skip_node_modules"`
	RespectIgnoreFiles  bool     `json:"respect_ignore_files"`
	IncludeRootManifest bool     `json:"include_root_manifest"`
	MaxDepth            int      `json:"max_depth,omitempty"`
	MaxDirectories      int      `json:"max_directories,omitempty"`
	MaxEntries          int      `json:"max_entries,omitempty"`
}

// RootScope indicates where an effective skill was discovered.
type RootScope string

const (
	ScopeLocal      RootScope = "local"
	ScopeRepository RootScope = "repository"
	ScopeUser       RootScope = "user"
	ScopeSystem     RootScope = "system"
)

// SkillVisibility controls whether an effective skill consumes prompt context.
type SkillVisibility string

const (
	VisibilityAutomatic   SkillVisibility = "automatic"
	VisibilityNameOnly    SkillVisibility = "nameOnly"
	VisibilityManualOnly  SkillVisibility = "manualOnly"
	VisibilityConditional SkillVisibility = "conditional"
)

// SkillEntrySource distinguishes filesystem, builtin, and native plugin skills.
type SkillEntrySource string

const (
	EntrySourceFilesystem SkillEntrySource = "filesystem"
	EntrySourceBuiltin    SkillEntrySource = "builtin"
	EntrySourcePlugin     SkillEntrySource = "plugin"
)

// PluginBadge identifies an agent-native plugin contributing a root.
type PluginBadge struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

// RootSpec describes a single root directory scanned for effective skills.
type RootSpec struct {
	Path           string       `json:"path"`
	Scope          RootScope    `json:"scope"`
	Layout         string       `json:"layout,omitempty"`
	ExactFile      string       `json:"exactFile,omitempty"`
	FollowSymlinks *bool        `json:"followSymlinks,omitempty"`
	Plugin         *PluginBadge `json:"plugin,omitempty"`
}

// EffectiveSkill is one skill visible to an agent in a project or global scope.
type EffectiveSkill struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	WhenToUse   string           `json:"when_to_use,omitempty"`
	File        string           `json:"file"`
	Dir         string           `json:"dir"`
	RootPath    string           `json:"root_path,omitempty"`
	Scope       RootScope        `json:"scope"`
	Visibility  SkillVisibility  `json:"visibility"`
	Source      SkillEntrySource `json:"source"`
	Plugin       *PluginBadge     `json:"plugin,omitempty"`
	Managed      bool             `json:"managed"`
	SkillStorage string           `json:"skill_storage,omitempty"`
	PromptPath   string           `json:"prompt_path,omitempty"`
}

// AgentContextEstimate summarizes effective skills and estimated prompt tokens for one agent.
type AgentContextEstimate struct {
	AgentID         AgentID          `json:"agent_id"`
	AgentName       string           `json:"agent_name"`
	Skills          []EffectiveSkill `json:"skills"`
	IncludedCount   int              `json:"included_count"`
	CatalogBytes    int              `json:"catalog_bytes"`
	EstimatedTokens int              `json:"estimated_tokens"`
}

// AgentSettings mirrors <data>/agents.json (camelCase).
type AgentSettings struct {
	Order    []string                     `json:"order"`
	Disabled []string                     `json:"disabled"`
	Sources  map[string]AgentSourceRecord `json:"sources"`
}

// AgentSourceRecord tracks where a managed agent plugin was installed from.
type AgentSourceRecord struct {
	Kind   string `json:"kind"` // "github" or "local"
	Repo   string `json:"repo,omitempty"`
	Path   string `json:"path,omitempty"`
	Branch string `json:"branch,omitempty"`
	Commit string `json:"commit,omitempty"`
}

// PluginDiagnostic reports a non-fatal load or hook error for an agent plugin.
type PluginDiagnostic struct {
	AgentID string `json:"agent_id,omitempty"`
	File    string `json:"file,omitempty"`
	Message string `json:"message"`
	Stack   string `json:"stack,omitempty"`
}

// ReferenceKind classifies how an existing on-disk skill is linked.
type ReferenceKind string

const (
	ReferenceLink   ReferenceKind = "Link"
	ReferenceDirect ReferenceKind = "Direct"
	ReferenceAlias  ReferenceKind = "Alias"
	ReferencePlugin ReferenceKind = "Plugin"
)

// SkillReference records one observed on-disk skill occurrence for adoption.
type SkillReference struct {
	Path           string        `json:"path"`
	Source         string        `json:"source"`
	Kind           ReferenceKind `json:"kind"`
	OriginalTarget *string       `json:"original_target,omitempty"`
}

// AdoptedSource persists rollback/origin info for an adopted skill in registry.json.
type AdoptedSource struct {
	Source          string           `json:"source"`
	References      []SkillReference `json:"references"`
	PreviousLibrary *string          `json:"previous_library,omitempty"`
}

// AdoptionCandidate is an unmanaged skill discovered during adoption scan.
type AdoptionCandidate struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Source      string           `json:"source"`
	References  []SkillReference `json:"references"`
	InLibrary   bool             `json:"in_library"`
}
