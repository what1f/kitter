package platform

import (
	"errors"
	"path/filepath"
)

// ErrNotDirLink is returned when a link operation targets a path that is not a directory link.
var ErrNotDirLink = errors.New("path is not a directory link")

func resolveLinkTarget(link, target string) string {
	if filepath.IsAbs(target) {
		return filepath.Clean(target)
	}
	return filepath.Clean(filepath.Join(filepath.Dir(link), target))
}
