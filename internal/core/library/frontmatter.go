package library

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

// FrontmatterInfo captures parsed SKILL.md YAML frontmatter metadata.
type FrontmatterInfo struct {
	Name        string
	Description string
	Version     *string
	Fields      map[string]any
}

// ValidateName rejects empty or path-traversal skill/storage names.
func ValidateName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("%s: %w", i18n.T("errors.skill_name_invalid"), domain.ErrInvalidArgument)
	}
	return nil
}

// ReadFrontmatter reads the name and description fields from a SKILL.md file.
func ReadFrontmatter(path string) (string, string, error) {
	info, err := ReadFrontmatterDetails(path)
	if err != nil {
		return "", "", err
	}
	return info.Name, info.Description, nil
}

// ReadFrontmatterDetails parses name, description, metadata.version, and raw
// YAML fields from a SKILL.md file, falling back to line parsing when YAML is malformed.
func ReadFrontmatterDetails(path string) (FrontmatterInfo, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return FrontmatterInfo{}, err
	}
	return ParseFrontmatter(string(raw)), nil
}

// ParseFrontmatter extracts structured frontmatter details from SKILL.md content.
func ParseFrontmatter(content string) FrontmatterInfo {
	fm, _, ok := SplitFrontmatter(content)
	if !ok {
		return FrontmatterInfo{}
	}

	var fields map[string]any
	if err := yaml.Unmarshal([]byte(fm), &fields); err == nil && fields != nil {
		info := FrontmatterInfo{Fields: fields}
		if s, ok := fields["name"].(string); ok {
			info.Name = strings.TrimSpace(s)
		}
		if s, ok := fields["description"].(string); ok {
			info.Description = strings.TrimRight(s, " \t\r\n")
		}
		if meta, ok := fields["metadata"].(map[string]any); ok {
			if v, ok := meta["version"]; ok && v != nil {
				vs := strings.TrimSpace(fmt.Sprint(v))
				if vs != "" {
					info.Version = &vs
				}
			}
		}
		return info
	}

	// Best-effort line fallback when frontmatter YAML has unquoted colons, etc.
	var info FrontmatterInfo
	for _, line := range strings.Split(fm, "\n") {
		trimmed := strings.TrimRight(line, "\r")
		if val, ok := strings.CutPrefix(trimmed, "name:"); ok {
			info.Name = unquoteScalar(val)
		} else if val, ok := strings.CutPrefix(trimmed, "description:"); ok {
			info.Description = unquoteScalar(val)
		}
	}
	return info
}

// SplitFrontmatter splits a leading YAML frontmatter block (`---\n...\n---\n`)
// from the markdown body, matching the exact delimiter rules of SKILL.md.
func SplitFrontmatter(content string) (frontmatter string, body string, ok bool) {
	var rest string
	switch {
	case strings.HasPrefix(content, "---\n"):
		rest = content[len("---\n"):]
	case strings.HasPrefix(content, "---\r\n"):
		rest = content[len("---\r\n"):]
	default:
		return "", content, false
	}

	offset := 0
	for offset < len(rest) {
		nl := strings.IndexByte(rest[offset:], '\n')
		var line string
		var nextOffset int
		if nl < 0 {
			line = rest[offset:]
			nextOffset = len(rest)
		} else {
			line = rest[offset : offset+nl+1]
			nextOffset = offset + nl + 1
		}
		if strings.TrimRight(line, "\r\n") == "---" {
			return rest[:offset], rest[nextOffset:], true
		}
		offset = nextOffset
	}
	if strings.HasSuffix(rest, "---") {
		return strings.TrimSuffix(rest, "---"), "", true
	}
	return "", content, false
}

func unquoteScalar(v string) string {
	return strings.Trim(strings.TrimSpace(v), `"'`)
}

// CopySkillTree copies a skill directory tree into dst without following
// symlinks and skips any top-level or nested .git directory.
func CopySkillTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		firstPart := strings.Split(filepath.ToSlash(rel), "/")[0]
		if firstPart == ".git" || d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			// Follow file symlinks if they point to a regular file, else skip broken/dir symlinks.
			resolved, statErr := os.Stat(path)
			if statErr != nil || !resolved.Mode().IsRegular() {
				return nil
			}
			return copyRegularFile(path, target, resolved.Mode().Perm())
		}
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if info.Mode().IsRegular() {
			return copyRegularFile(path, target, info.Mode().Perm())
		}
		return nil
	})
}

func copyRegularFile(src, dst string, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if perm == 0 {
		perm = 0o644
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
