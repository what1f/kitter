package domain

import (
	"fmt"
	"path/filepath"
	"strings"
)

const (
	// BuiltinSkillStorage is the storage folder name for the bundled $kitter skill.
	BuiltinSkillStorage = "_kitter-builtin"
	// BuiltinSkillName is the canonical display name for the bundled $kitter skill.
	BuiltinSkillName = "kitter"
	// UniversalTarget is the cross-agent shared target id (".agents/skills").
	UniversalTarget InstallTarget = "universal"
)

// LocalInstallMode defines whether a local skill is linked or tracked-copied.
type LocalInstallMode string

const (
	LocalInstallLink LocalInstallMode = "link"
	LocalInstallCopy LocalInstallMode = "copy"
)

// TriggerMode overrides whether a skill can be invoked automatically by agents.
type TriggerMode string

const (
	TriggerFollowSkill TriggerMode = "follow_skill"
	TriggerManual      TriggerMode = "manual"
	TriggerAutomatic   TriggerMode = "automatic"
)

// InstallTarget is either "universal" or an AgentID string.
type InstallTarget string

func (t InstallTarget) IsUniversal() bool { return t == UniversalTarget }

// SkillOriginType discriminates SkillOrigin JSON ("type" tag).
type SkillOriginType string

const (
	OriginBuiltin           SkillOriginType = "builtin"
	OriginPlugin            SkillOriginType = "plugin"
	OriginNpx               SkillOriginType = "npx"
	OriginClaudeMarketplace SkillOriginType = "claude_marketplace"
	OriginGit               SkillOriginType = "git"
	OriginLocal             SkillOriginType = "local"
	OriginUnknown           SkillOriginType = "unknown"
)

// SkillOrigin matches the tagged enum persisted in registry.json.
type SkillOrigin struct {
	Type        SkillOriginType   `json:"type"`
	SourceID    string            `json:"source_id,omitempty"`
	Locator     string            `json:"locator,omitempty"`
	Revision    string            `json:"revision,omitempty"`
	WebURL      string            `json:"web_url,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
	Repository  string            `json:"repository,omitempty"`
	Skill       string            `json:"skill,omitempty"`
	Plugin      string            `json:"plugin,omitempty"`
	Subdir      *string           `json:"subdir,omitempty"`
	Path        string            `json:"path,omitempty"`
	SourceRoot  string            `json:"source_root,omitempty"`
	InstallMode LocalInstallMode  `json:"install_mode,omitempty"`
	SourceHash  string            `json:"source_hash,omitempty"`
}

func (o SkillOrigin) IsBuiltin() bool { return o.Type == OriginBuiltin }

func (o SkillOrigin) Source() SkillSource {
	switch o.Type {
	case OriginBuiltin:
		return SkillSource{Type: OriginBuiltin}
	case OriginPlugin:
		return SkillSource{
			Type:        OriginPlugin,
			SourceID:    o.SourceID,
			Locator:     o.Locator,
			Scope:       o.Meta["source_scope"],
			WebURLValue: o.WebURL,
		}
	case OriginNpx:
		return SkillSource{Type: OriginNpx, Repository: o.Repository}
	case OriginClaudeMarketplace:
		return SkillSource{Type: OriginClaudeMarketplace, Plugin: o.Plugin}
	case OriginGit:
		return SkillSource{Type: OriginGit, Repository: o.Repository, Subdir: o.Subdir}
	case OriginLocal:
		p := o.SourceRoot
		if p == "" {
			p = o.Path
		}
		return SkillSource{Type: OriginLocal, Path: p}
	default:
		return SkillSource{Type: OriginUnknown}
	}
}

func (o SkillOrigin) IdentityKey(name string) string {
	return fmt.Sprintf("%s::%s", o.Source().Key(), name)
}

// SkillSource matches the tagged enum persisted in registry.json sources.
type SkillSource struct {
	Type        SkillOriginType `json:"type"`
	SourceID    string          `json:"source_id,omitempty"`
	Locator     string          `json:"locator,omitempty"`
	Scope       string          `json:"scope,omitempty"`
	WebURLValue string          `json:"web_url,omitempty"`
	Repository  string          `json:"repository,omitempty"`
	Plugin      string          `json:"plugin,omitempty"`
	Subdir      *string         `json:"subdir,omitempty"`
	Path        string          `json:"path,omitempty"`
}

func (s SkillSource) Key() string {
	switch s.Type {
	case OriginBuiltin:
		return "builtin"
	case OriginPlugin:
		base := "plugin:" + s.SourceID + ":" + s.Locator
		if strings.TrimSpace(s.Scope) != "" {
			return base + "#" + strings.TrimSpace(s.Scope)
		}
		return base
	case OriginNpx:
		return "npx:" + s.Repository
	case OriginClaudeMarketplace:
		return "claude:" + s.Plugin
	case OriginGit:
		sub := ""
		if s.Subdir != nil {
			sub = *s.Subdir
		}
		return fmt.Sprintf("git:%s:%s", s.Repository, sub)
	case OriginLocal:
		return "local:" + s.Path
	default:
		return "unknown"
	}
}

func (s SkillSource) WebURL() string {
	if s.Type == OriginPlugin {
		return s.WebURLValue
	}
	if s.Type != OriginNpx && s.Type != OriginGit {
		return ""
	}
	return RepositoryWebURL(s.Repository)
}

func (s SkillSource) DefaultLabel() string {
	switch s.Type {
	case OriginBuiltin:
		return "Kitter"
	case OriginPlugin:
		if s.Locator != "" {
			return s.Locator
		}
		return s.SourceID
	case OriginNpx:
		if strings.Contains(s.Repository, "vercel-labs/skills") {
			return "Vercel Skills"
		}
		return RepositoryLabel(s.Repository)
	case OriginGit:
		return RepositoryLabel(s.Repository)
	case OriginClaudeMarketplace:
		return s.Plugin
	case OriginLocal:
		if base := filepath.Base(s.Path); base != "" && base != "." && base != string(filepath.Separator) {
			return base
		}
		return ""
	default:
		return ""
	}
}

// RepositoryWebURL normalizes Git URLs, SCP-style remotes, or owner/repo shorthand to HTTPS.
func RepositoryWebURL(repo string) string {
	v := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(repo), "/"), ".git")
	if strings.HasPrefix(v, "https://") || strings.HasPrefix(v, "http://") {
		return v
	}
	if rest, ok := strings.CutPrefix(v, "git@"); ok {
		if host, path, ok := strings.Cut(rest, ":"); ok && host != "" && path != "" {
			return fmt.Sprintf("https://%s/%s", host, path)
		}
	}
	parts := strings.Split(v, "/")
	if len(parts) == 2 && !strings.Contains(v, ":") && parts[0] != "" && parts[1] != "" {
		return "https://github.com/" + v
	}
	return ""
}

// RepositoryLabel returns a compact owner/repo label.
func RepositoryLabel(repo string) string {
	v := strings.TrimSuffix(strings.TrimSpace(repo), ".git")
	v = strings.TrimPrefix(v, "git@github.com:")
	rawParts := strings.Split(strings.TrimRight(v, "/"), "/")
	parts := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) >= 2 {
		return parts[len(parts)-2] + "/" + parts[len(parts)-1]
	}
	return v
}

// SkillSourceRecord tracks a discovered skill source in registry.json.
type SkillSourceRecord struct {
	Source           SkillSource `json:"source"`
	Label            string      `json:"label,omitempty"`
	DisplayInput     string      `json:"display_input,omitempty"`
	RescanInput      string      `json:"rescan_input,omitempty"`
	NonRescannable   bool        `json:"non_rescannable,omitempty"`
	LastRevision     string      `json:"last_revision,omitempty"`
	CheckedRevision  string      `json:"checked_revision,omitempty"`
	PendingNewSkills []string    `json:"pending_new_skills,omitempty"`
	DiscoveredSkills []string    `json:"discovered_skills,omitempty"`
	AddedSkills      []string    `json:"added_skills,omitempty"`
}

// SkillRecord is the persisted metadata for a managed skill in registry.json.
type SkillRecord struct {
	Name              string      `json:"name"`
	StorageName       string      `json:"storage_name,omitempty"`
	Description       string      `json:"-"`
	CustomDescription *string     `json:"custom_description,omitempty"`
	Origin            SkillOrigin `json:"origin"`
	UpdateAvailable   bool        `json:"update_available"`
	GroupID           *string     `json:"group_id,omitempty"`
	LastOperatedAt    uint64      `json:"last_operated_at"`
}

func (r SkillRecord) EffectiveStorageName() string {
	if r.StorageName != "" {
		return r.StorageName
	}
	return r.Name
}

func (r SkillRecord) IdentityKey() string {
	return r.Origin.IdentityKey(r.Name)
}

// SkillGroup represents a user-defined skill group.
type SkillGroup struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt uint64 `json:"created_at"`
}

// SkillSummary is a hydrated view of a skill in the library.
type SkillSummary struct {
	OriginalDescription string      `json:"original_description"`
	Version             *string     `json:"version,omitempty"`
	Record              SkillRecord `json:"record"`
	Path                string      `json:"path"`
	InstalledProjects   int         `json:"installed_projects"`
	ManualOnly          bool        `json:"manual_only"`
}

func (s SkillSummary) DisplayDescription() string {
	if s.Record.CustomDescription != nil && strings.TrimSpace(*s.Record.CustomDescription) != "" {
		return *s.Record.CustomDescription
	}
	if s.Record.Description != "" {
		return s.Record.Description
	}
	return s.OriginalDescription
}

// ProjectSkill summarizes one skill's installations within a project.
type ProjectSkill struct {
	Name          string                     `json:"name"`
	Installations []ProjectSkillInstallation `json:"installations"`
}

// ProjectSkillInstallation describes a single installed skill target link.
type ProjectSkillInstallation struct {
	Target       InstallTarget `json:"target"`
	Path         string        `json:"path"`
	Managed      bool          `json:"managed"`
	SkillStorage string        `json:"skill_storage,omitempty"`
}

// TriggerSource captures original skill files before trigger override rewrites.
type TriggerSource struct {
	SkillMD    string            `json:"skill_md"`
	OpenAIYAML *string           `json:"openai_yaml,omitempty"`
	ExtraFiles map[string]string `json:"extra_files,omitempty"`
}

// TriggerOverride stores an active trigger mode override in registry.json.
type TriggerOverride struct {
	Mode   TriggerMode   `json:"mode"`
	Source TriggerSource `json:"source"`
}

// RemoteSkill stores GitHub / remote metadata for remote update tracking.
type RemoteSkill struct {
	Repo   string `json:"repo"`
	Ref    string `json:"ref,omitempty"`
	Subdir string `json:"subdir,omitempty"`
	Commit string `json:"commit,omitempty"`
	Hash   string `json:"hash,omitempty"`
}
