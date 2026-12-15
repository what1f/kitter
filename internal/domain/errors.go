package domain

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound          = errors.New("not found")
	ErrAlreadyExists     = errors.New("already exists")
	ErrInvalidArgument   = errors.New("invalid argument")
	ErrInvalidPlugin     = errors.New("invalid agent plugin")
	ErrInvalidTheme      = errors.New("invalid theme")
	ErrPresetConflict    = errors.New("preset file conflict")
	ErrTargetConflict    = errors.New("target conflict")
	ErrLocalModification = errors.New("local modification detected")
	ErrSyncConflict      = errors.New("sync conflict")
	ErrCanceled          = errors.New("operation canceled")
)

// FileConflictError reports unresolved modified preset files during sync.
type FileConflictError struct {
	Paths []string
}

func (e *FileConflictError) Error() string {
	return fmt.Sprintf("preset file conflict on %d path(s)", len(e.Paths))
}

func (e *FileConflictError) Unwrap() error { return ErrPresetConflict }
