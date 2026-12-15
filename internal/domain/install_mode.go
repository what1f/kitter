package domain

import "fmt"

// InstallMode controls how a library skill is materialized into a project or global target directory.
type InstallMode string

const (
	InstallModeSymlink InstallMode = "symlink"
	InstallModeCopy    InstallMode = "copy"
)

// NormalizeInstallMode returns a valid InstallMode, defaulting to symlink.
func NormalizeInstallMode(m InstallMode) InstallMode {
	if m == InstallModeCopy {
		return InstallModeCopy
	}
	return InstallModeSymlink
}

// DeploymentRecord tracks a single managed skill installation in a project or global root.
type DeploymentRecord struct {
	SkillStorage string        `json:"skill_storage"`
	SkillName    string        `json:"skill_name"`
	ProjectDir   string        `json:"project_dir"`
	Target       InstallTarget `json:"target"`
	Path         string        `json:"path"`
	Mode         InstallMode   `json:"mode"`
	DeployedHash string        `json:"deployed_hash,omitempty"`
	UpdatedAt    uint64        `json:"updated_at"`
}

// DeploymentManifest mirrors deployments.json inside the Kitter data directory.
type DeploymentManifest struct {
	Version int                `json:"version"`
	Records []DeploymentRecord `json:"records"`
}

// TargetConflictDetail identifies a single conflicting filesystem target path.
type TargetConflictDetail struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
	Skill  string `json:"skill,omitempty"`
}

// TargetConflictError is returned when installing or syncing would clobber an unmanaged path.
type TargetConflictError struct {
	Conflicts []TargetConflictDetail
}

func (e *TargetConflictError) Error() string {
	if len(e.Conflicts) == 1 {
		return fmt.Sprintf("target conflict at %s: %s", e.Conflicts[0].Path, e.Conflicts[0].Reason)
	}
	return fmt.Sprintf("target conflict on %d path(s)", len(e.Conflicts))
}

func (e *TargetConflictError) Unwrap() error { return ErrTargetConflict }

// LocalModConflictError is returned when updating or uninstalling a copy-mode skill that has local edits.
type LocalModConflictError struct {
	SkillName string
	Paths     []string
}

func (e *LocalModConflictError) Error() string {
	if len(e.Paths) == 1 {
		return fmt.Sprintf("local modifications detected in copied skill %q at %s", e.SkillName, e.Paths[0])
	}
	return fmt.Sprintf("local modifications detected in copied skill %q (%d path(s))", e.SkillName, len(e.Paths))
}

func (e *LocalModConflictError) Unwrap() error { return ErrLocalModification }

// CLIErrorCode is a stable machine-readable error code emitted by CLI --json failures.
type CLIErrorCode string

const (
	CodeNotFound        CLIErrorCode = "NOT_FOUND"
	CodeAlreadyExists   CLIErrorCode = "ALREADY_EXISTS"
	CodeInvalidArgument CLIErrorCode = "INVALID_ARGUMENT"
	CodeTargetConflict  CLIErrorCode = "TARGET_CONFLICT"
	CodeLocalModified   CLIErrorCode = "LOCAL_MODIFIED"
	CodePresetConflict  CLIErrorCode = "PRESET_CONFLICT"
	CodeSyncConflict    CLIErrorCode = "SYNC_CONFLICT"
	CodePluginError     CLIErrorCode = "PLUGIN_ERROR"
	CodeCanceled        CLIErrorCode = "CANCELED"
	CodeInternal        CLIErrorCode = "INTERNAL"
)
