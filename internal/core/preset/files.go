package preset

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// ListFiles returns sorted forward-slash relative paths in <dataDir>/presets/<id>/files/.
func (s *Store) ListFiles(id string) ([]string, error) {
	if _, err := s.findPreset(id); err != nil {
		return nil, err
	}
	root, err := checkedPath(s.presetDir(id), "files")
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(root); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []string{}, nil
		}
		return nil, err
	}

	var paths []string
	err = filepath.WalkDir(root, func(full string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		relOS, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relOS)
		if _, err := validateRelPath(rel); err != nil {
			return err
		}
		if _, err := checkedPath(root, rel); err != nil {
			return err
		}
		if _, err := s.ReadFile(id, rel); err != nil {
			return err
		}
		paths = append(paths, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	return paths, nil
}

// ReadFile reads one UTF-8 instruction file from <dataDir>/presets/<id>/files/<relPath>.
func (s *Store) ReadFile(id, relPath string) (string, error) {
	full, err := s.presetFilePath(id, relPath)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", fmt.Errorf("read preset file %s: %w", relPath, err)
	}
	return validateTextBytes(data, relPath)
}

// SetFile writes UTF-8 text bytes into <dataDir>/presets/<id>/files/<relPath>.
func (s *Store) SetFile(id, relPath string, content []byte) error {
	text, err := validateTextBytes(content, relPath)
	if err != nil {
		return err
	}
	full, err := s.presetFilePath(id, relPath)
	if err != nil {
		return err
	}
	return platform.AtomicWriteFile(full, []byte(text), 0o644)
}

// RemoveFile deletes one file from <dataDir>/presets/<id>/files/<relPath>.
func (s *Store) RemoveFile(id, relPath string) error {
	full, err := s.presetFilePath(id, relPath)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("preset file %s: %w", relPath, domain.ErrNotFound)
		}
		return fmt.Errorf("remove preset file %s: %w", relPath, err)
	}
	return nil
}

// MoveFile renames a file inside <dataDir>/presets/<id>/files/.
func (s *Store) MoveFile(id, fromRel, toRel string) error {
	fromFull, err := s.presetFilePath(id, fromRel)
	if err != nil {
		return err
	}
	toFull, err := s.presetFilePath(id, toRel)
	if err != nil {
		return err
	}
	if fromFull == toFull {
		return nil
	}
	if _, err := os.Stat(toFull); err == nil {
		return fmt.Errorf("preset file %s: %w", toRel, domain.ErrAlreadyExists)
	}
	if err := os.MkdirAll(filepath.Dir(toFull), 0o755); err != nil {
		return err
	}
	return os.Rename(fromFull, toFull)
}

// FileConflicts returns relative paths that currently conflict in project
// (unmanaged pre-existing files with differing content, or locally modified owned files).
func (s *Store) FileConflicts(id, project string) ([]string, error) {
	statuses, err := s.fileStatus(id, project)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, st := range statuses {
		if st.State == domain.FileStateConflict || (st.State == domain.FileStateModified && !st.Removed) {
			out = append(out, st.Path)
		}
	}
	return out, nil
}

func (s *Store) presetFilePath(id, relPath string) (string, error) {
	if _, err := s.findPreset(id); err != nil {
		return "", err
	}
	cleanRel, err := validateRelPath(relPath)
	if err != nil {
		return "", err
	}
	root, err := checkedPath(s.presetDir(id), "files")
	if err != nil {
		return "", err
	}
	return checkedPath(root, cleanRel)
}

func (s *Store) projectFiles(id, project string) ([]string, error) {
	// Like AGENTS.md, extra instruction files only deploy into project folders, not home.
	if s.isHome(project) {
		return []string{}, nil
	}
	return s.ListFiles(id)
}

func validateRelPath(rel string) (string, error) {
	if rel == "" || strings.Contains(rel, `\`) || strings.Contains(rel, ":") {
		return "", fmt.Errorf("invalid preset file path %q: %w", rel, domain.ErrInvalidArgument)
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("invalid preset file path %q: %w", rel, domain.ErrInvalidArgument)
		}
	}
	if strings.EqualFold(parts[len(parts)-1], agentsMDName) {
		return "", fmt.Errorf("preset file path %q cannot be %s: %w", rel, agentsMDName, domain.ErrInvalidArgument)
	}
	return rel, nil
}

func checkedPath(root, rel string) (string, error) {
	cur := filepath.Clean(root)
	for _, part := range strings.Split(rel, "/") {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return "", fmt.Errorf("stat %s: %w", rel, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("symlink not allowed at %q: %w", rel, domain.ErrInvalidArgument)
		}
	}
	return cur, nil
}

func validateTextBytes(data []byte, path string) (string, error) {
	if !utf8.Valid(data) {
		return "", fmt.Errorf("preset file %s must be valid UTF-8: %w", path, domain.ErrInvalidArgument)
	}
	s := string(data)
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return "", fmt.Errorf("preset file %s contains binary control characters: %w", path, domain.ErrInvalidArgument)
		}
	}
	return s, nil
}

func fileHash(data []byte) string {
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum)
}

func readOptionalBytes(path string) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	return data, true, nil
}
