//go:build !windows

package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/what1f/kitter/internal/domain"
)

// CreateDirLink creates a symbolic link at link pointing to target.
func CreateDirLink(target, link string) error {
	if target == "" || link == "" {
		return fmt.Errorf("target and link are required: %w", domain.ErrInvalidArgument)
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return fmt.Errorf("create link parent dir: %w", err)
	}
	return os.Symlink(target, link)
}

// IsDirLink reports whether link exists and is a symbolic link.
func IsDirLink(link string) (bool, error) {
	info, err := os.Lstat(link)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return info.Mode()&os.ModeSymlink != 0, nil
}

// ReadDirLink returns the resolved target path of a directory symbolic link.
// Relative symlink targets are resolved against filepath.Dir(link).
func ReadDirLink(link string) (string, error) {
	isLink, err := IsDirLink(link)
	if err != nil {
		return "", err
	}
	if !isLink {
		return "", fmt.Errorf("%s: %w", link, ErrNotDirLink)
	}
	raw, err := os.Readlink(link)
	if err != nil {
		return "", err
	}
	return resolveLinkTarget(link, raw), nil
}

// RemoveDirLink removes a symbolic link without touching its target directory.
// It refuses to remove ordinary directories or regular files.
func RemoveDirLink(link string) error {
	isLink, err := IsDirLink(link)
	if err != nil {
		return err
	}
	if !isLink {
		return fmt.Errorf("%s: %w", link, ErrNotDirLink)
	}
	return os.Remove(link)
}
