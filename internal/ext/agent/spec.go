package agent

import (
	"github.com/what1f/kitter/internal/domain"
)

const maxInlineIconBytes = 64 * 1024

var builtinIcons = map[string]string{
	"amp":         "icons/provider-amp.svg",
	"antigravity": "icons/provider-antigravity.svg",
	"claude":      "icons/provider-claude.svg",
	"codex":       "icons/provider-codex.svg",
	"copilot":     "icons/provider-copilot.svg",
	"cursor":      "icons/provider-cursor.svg",
	"dimagent":    "icons/provider-dimagent.svg",
	"droid":       "icons/provider-droid.svg",
	"gemini":      "icons/provider-gemini.svg",
	"grok":        "icons/provider-grok.svg",
	"hermes":      "icons/provider-hermes.svg",
	"jimu":        "icons/provider-jimu.svg",
	"omp":         "icons/provider-omp.svg",
	"openclaw":    "icons/provider-openclaw.svg",
	"opencode":    "icons/provider-opencode.svg",
	"pi":          "icons/provider-pi.svg",
	"trae":        "icons/provider-trae.svg",
}

// BuiltinIconAsset returns the relative icon asset path for a built-in icon name.
func BuiltinIconAsset(name string) (string, bool) {
	p, ok := builtinIcons[name]
	return p, ok
}

// ValidAgentID reports whether id conforms to Kitter plugin id rules.
func ValidAgentID(value string) bool {
	if len(value) < 1 || len(value) > 32 || value == "universal" {
		return false
	}
	if value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

func validAlias(value string) bool {
	if len(value) < 1 || len(value) > 32 || value == "universal" {
		return false
	}
	if value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// HookPath identifies a JS function inside the plugin's default export.
type HookPath string

// PathValue represents either a declarative path template or a hook path.
type PathValue struct {
	Template string
	Hook     HookPath
}

// IsHook reports whether this path value is resolved via a JS hook.
func (p PathValue) IsHook() bool { return p.Hook != "" }

// InstallSpec describes declarative or hooked project/global install paths.
type InstallSpec struct {
	Project PathValue
	Global  PathValue
}

// InstructionsSpec describes an optional global instructions file target.
type InstructionsSpec struct {
	Global *PathValue
}

// RootsDecl holds declarative project/user/envPaths skill discovery roots.
type RootsDecl struct {
	Project  []string `json:"project,omitempty"`
	User     []string `json:"user,omitempty"`
	EnvPaths string   `json:"envPaths,omitempty"`
}

// RootsSpec holds either declarative roots or a roots(ctx) hook path.
type RootsSpec struct {
	Decl *RootsDecl
	Hook HookPath
}

// MetadataMode controls how SKILL.md frontmatter/body metadata is parsed.
type MetadataMode string

const (
	MetadataStrict       MetadataMode = "strict"
	MetadataBodyFallback MetadataMode = "bodyFallback"
	MetadataProvider     MetadataMode = "provider"
)

// ValidationMode controls skill name/description validation.
type ValidationMode string

const (
	ValidationAgentSkills ValidationMode = "agentskills"
	ValidationNone        ValidationMode = "none"
)

// SkillIDMode controls how a scanned skill's id is derived.
type SkillIDMode string

const (
	SkillIDName SkillIDMode = "name"
	SkillIDPath SkillIDMode = "path"
)

// VisibilityRule controls default visibility derivation.
type VisibilityRule string

const (
	VisibilityRuleFrontmatter VisibilityRule = "frontmatter"
	VisibilityRuleAutomatic   VisibilityRule = "automatic"
)

// PromptPathMode controls whether promptPath is populated automatically.
type PromptPathMode string

const (
	PromptPathNone PromptPathMode = "none"
	PromptPathFile PromptPathMode = "file"
)

// CollisionMode controls duplicate skill id resolution.
type CollisionMode string

const (
	CollisionFirstWins CollisionMode = "firstWins"
	CollisionLastWins  CollisionMode = "lastWins"
	CollisionKeepAll   CollisionMode = "keepAll"
)

// CatalogSpec describes either built-in XML catalog rendering or a custom hook.
type CatalogSpec struct {
	Format string   // "xml"
	Render HookPath // custom render hook
}

// SkillsSpec holds the validated skill discovery, filtering, and catalog config.
type SkillsSpec struct {
	Roots      RootsSpec
	Scan       domain.ScanOptions
	Metadata   MetadataMode
	Validate   ValidationMode
	ID         SkillIDMode
	Visibility VisibilityRule
	PromptPath PromptPathMode
	Collision  CollisionMode
	Builtins   HookPath
	Filter     HookPath
	Resolve    HookPath
	Catalog    CatalogSpec
}

// AgentSpec is the validated, normalized representation of defineAgent(...).
type AgentSpec struct {
	APIVersion   int
	ID           domain.AgentID
	Name         string
	Aliases      []string
	Icon         domain.AgentIcon
	GlobalOnly   bool
	Install      *InstallSpec
	Instructions *InstructionsSpec
	Adoption     *domain.AgentAdoptionDecl
	Trigger      *domain.AgentTriggerRule
	Skills       *SkillsSpec
}

// InstallDecl converts InstallSpec into its serializable domain form.
func (s *AgentSpec) InstallDecl() *domain.AgentInstallDecl {
	if s.Install == nil {
		return nil
	}
	return &domain.AgentInstallDecl{
		Project:     s.Install.Project.Template,
		ProjectHook: string(s.Install.Project.Hook),
		Global:      s.Install.Global.Template,
		GlobalHook:  string(s.Install.Global.Hook),
	}
}

// InstructionsDecl converts InstructionsSpec into its serializable domain form.
func (s *AgentSpec) InstructionsDecl() *domain.AgentInstructionsDecl {
	if s.Instructions == nil || s.Instructions.Global == nil {
		return nil
	}
	return &domain.AgentInstructionsDecl{
		Global:     s.Instructions.Global.Template,
		GlobalHook: string(s.Instructions.Global.Hook),
	}
}

// DefaultScanOptions returns the default orthogonal scan options ("recursive").
func DefaultScanOptions() domain.ScanOptions {
	return domain.ScanOptions{
		Mode:                domain.ScanModeRecursive,
		IncludeHidden:       false,
		SkipNodeModules:     true,
		RespectIgnoreFiles:  false,
		IncludeRootManifest: true,
	}
}
