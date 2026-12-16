package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/what1f/kitter/internal/domain"
)

// LocationFileName is the pointer file inside DefaultDataDir that redirects to a custom data directory.
const LocationFileName = "location.json"

type locationFile struct {
	Path string `json:"path"`
}

var (
	dataDirMu    sync.RWMutex
	dataDirCache string
)

// UserHome returns the user's home directory, prioritizing KITTER_USER_HOME so
// tests and portable setups can override the home folder on all platforms.
func UserHome() (string, error) {
	if override := os.Getenv("KITTER_USER_HOME"); override != "" {
		return filepath.Clean(override), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home: %w", err)
	}
	return filepath.Clean(home), nil
}

// DefaultDataDir returns the platform-standard Kitter data directory:
//   - macOS:   ~/Library/Application Support/Kitter
//   - Linux:   $XDG_DATA_HOME/Kitter (or ~/.local/share/Kitter)
//   - Windows: %LOCALAPPDATA%\Kitter (or ~\AppData\Local\Kitter)
func DefaultDataDir() string {
	switch runtime.GOOS {
	case "darwin":
		if home, err := UserHome(); err == nil && home != "" {
			return filepath.Join(home, "Library", "Application Support", "Kitter")
		}
	case "windows":
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			return filepath.Join(filepath.Clean(localAppData), "Kitter")
		}
		if home, err := UserHome(); err == nil && home != "" {
			return filepath.Join(home, "AppData", "Local", "Kitter")
		}
	default:
		if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" && filepath.IsAbs(xdg) {
			return filepath.Join(filepath.Clean(xdg), "Kitter")
		}
		if home, err := UserHome(); err == nil && home != "" {
			return filepath.Join(home, ".local", "share", "Kitter")
		}
	}
	return filepath.Join(".", "Kitter")
}

// ResolveDataDir returns KITTER_HOME when set, otherwise the custom directory
// stored in <DefaultDataDir>/location.json, otherwise DefaultDataDir().
// Non-env resolution is cached per process so a running app does not switch
// directories mid-flight unless SetDataDir or ResetDataDirCache is called.
func ResolveDataDir() string {
	if envHome := os.Getenv("KITTER_HOME"); envHome != "" {
		return filepath.Clean(envHome)
	}

	dataDirMu.RLock()
	cached := dataDirCache
	dataDirMu.RUnlock()
	if cached != "" {
		return cached
	}

	defaultDir := DefaultDataDir()
	resolved := defaultDir
	if custom, err := ReadLocation(defaultDir); err == nil && custom != "" {
		resolved = custom
	}

	dataDirMu.Lock()
	if dataDirCache == "" {
		dataDirCache = resolved
	} else {
		resolved = dataDirCache
	}
	dataDirMu.Unlock()
	return resolved
}

// SetDataDir updates the cached process data directory (used after moving or switching data folders).
func SetDataDir(path string) {
	dataDirMu.Lock()
	dataDirCache = filepath.Clean(path)
	dataDirMu.Unlock()
}

// ResetDataDirCache clears the cached data directory so the next ResolveDataDir re-reads location.json.
func ResetDataDirCache() {
	dataDirMu.Lock()
	dataDirCache = ""
	dataDirMu.Unlock()
}

// ReadLocation reads the custom data directory pointer from <defaultDir>/location.json.
// If location.json does not exist, it returns ("", nil).
func ReadLocation(defaultDir string) (string, error) {
	pointer := filepath.Join(defaultDir, LocationFileName)
	var loc locationFile
	if err := LoadJSON(pointer, &loc); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	if loc.Path == "" || !filepath.IsAbs(loc.Path) {
		return "", fmt.Errorf("invalid location path %q: %w", loc.Path, domain.ErrInvalidArgument)
	}
	return filepath.Clean(loc.Path), nil
}

// WriteLocation points <defaultDir>/location.json at targetDir, or removes the
// pointer file when targetDir resolves to defaultDir itself.
func WriteLocation(defaultDir, targetDir string) error {
	if defaultDir == "" || targetDir == "" {
		return fmt.Errorf("defaultDir and targetDir are required: %w", domain.ErrInvalidArgument)
	}
	pointer := filepath.Join(defaultDir, LocationFileName)
	if SamePath(defaultDir, targetDir) {
		if err := os.Remove(pointer); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if !filepath.IsAbs(targetDir) {
		return fmt.Errorf("location target must be absolute: %q: %w", targetDir, domain.ErrInvalidArgument)
	}
	return SaveJSON(pointer, locationFile{Path: filepath.Clean(targetDir)})
}

// ExpandPathTemplate expands ${env:NAME}, ${env:NAME:-default}, leading ~ / ~/,
// and relative paths against base using the process environment.
func ExpandPathTemplate(tmpl, home, base string) string {
	return ExpandPathTemplateWithEnv(tmpl, home, base, os.LookupEnv)
}

// ExpandPathTemplateWithEnv expands a path template using a custom environment lookup function.
// Unset or empty environment variables fall back to the default value when specified.
func ExpandPathTemplateWithEnv(tmpl, home, base string, lookup func(string) (string, bool)) string {
	var b strings.Builder
	rest := tmpl
	const prefix = "${env:"
	for {
		start := strings.Index(rest, prefix)
		if start < 0 {
			break
		}
		end := strings.IndexByte(rest[start:], '}')
		if end < 0 {
			break
		}
		b.WriteString(rest[:start])
		body := rest[start+len(prefix) : start+end]
		name, def, hasDefault := strings.Cut(body, ":-")
		if val, ok := lookup(name); ok && val != "" {
			b.WriteString(val)
		} else if hasDefault {
			b.WriteString(def)
		}
		rest = rest[start+end+1:]
	}
	b.WriteString(rest)
	expanded := b.String()

	var resolved string
	switch {
	case expanded == "~":
		resolved = home
	case strings.HasPrefix(expanded, "~/"):
		resolved = filepath.Join(home, filepath.FromSlash(expanded[2:]))
	case runtime.GOOS == "windows" && strings.HasPrefix(expanded, `~\`):
		resolved = filepath.Join(home, expanded[2:])
	default:
		resolved = filepath.FromSlash(expanded)
	}

	if filepath.IsAbs(resolved) || base == "" {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(filepath.Join(base, resolved))
}

// NormalizePath returns a cleaned, absolute path with symlinks resolved for the
// deepest existing ancestor (handling paths that do not exist yet, e.g. macOS /var -> /private/var).
func NormalizePath(p string) string {
	if p == "" {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	if real, err := ResolvePath(abs); err == nil {
		return filepath.Clean(real)
	}

	// Walk up until an existing ancestor is found, resolve symlinks/junctions on it, and re-join.
	cur := abs
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
		if real, err := ResolvePath(cur); err == nil {
			parts := make([]string, 0, len(tail)+1)
			parts = append(parts, real)
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Clean(filepath.Join(parts...))
		}
	}
}

// SamePath reports whether two paths refer to the same filesystem location.
func SamePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	if fiA, errA := os.Stat(a); errA == nil {
		if fiB, errB := os.Stat(b); errB == nil {
			return os.SameFile(fiA, fiB)
		}
	}
	normA := NormalizePath(a)
	normB := NormalizePath(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(normA, normB)
	}
	return normA == normB
}

// IsPathWithin reports whether child equals root or lies beneath root.
// Comparison is case-insensitive on Windows.
func IsPathWithin(root, child string) bool {
	if root == "" || child == "" {
		return false
	}
	cleanRoot := filepath.Clean(root)
	cleanChild := filepath.Clean(child)
	if runtime.GOOS == "windows" {
		cleanRoot = strings.ToLower(cleanRoot)
		cleanChild = strings.ToLower(cleanChild)
	}
	rel, err := filepath.Rel(cleanRoot, cleanChild)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !filepath.IsAbs(rel) && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// IsStrictlyBelow reports whether child lies strictly beneath root (not equal to root).
// Comparison is case-insensitive on Windows.
func IsStrictlyBelow(root, child string) bool {
	if root == "" || child == "" {
		return false
	}
	cleanRoot := filepath.Clean(root)
	cleanChild := filepath.Clean(child)
	if runtime.GOOS == "windows" {
		cleanRoot = strings.ToLower(cleanRoot)
		cleanChild = strings.ToLower(cleanChild)
	}
	rel, err := filepath.Rel(cleanRoot, cleanChild)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !filepath.IsAbs(rel) && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// FindRepoRoot walks upward from start looking for a .git directory or file
// (supporting standard repositories, worktrees, and submodules).
func FindRepoRoot(start string) (string, bool) {
	if start == "" {
		return "", false
	}
	cur := filepath.Clean(start)
	for {
		gitPath := filepath.Join(cur, ".git")
		if info, err := os.Stat(gitPath); err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			return cur, true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		cur = parent
	}
}
