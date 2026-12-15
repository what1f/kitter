package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// ResolveExternalSkillsRoot maps an external --skills-root directory to an isolated Kitter
// state directory under <defaultDataDir>/external/<basename>-<shortHash>/ and writes a scoped
// config.json pointing LibraryDir at the normalized skillsRoot. The external skills directory
// itself remains completely clean of Kitter metadata files.
func ResolveExternalSkillsRoot(defaultDataDir, skillsRoot string) (dataDir string, libraryDir string, err error) {
	if strings.TrimSpace(defaultDataDir) == "" {
		return "", "", fmt.Errorf("defaultDataDir is empty: %w", domain.ErrInvalidArgument)
	}
	rawRoot := strings.TrimSpace(skillsRoot)
	if rawRoot == "" {
		return "", "", fmt.Errorf("skills-root path is empty: %w", domain.ErrInvalidArgument)
	}

	expanded, err := expandTilde(rawRoot)
	if err != nil {
		return "", "", err
	}
	absRoot, err := filepath.Abs(expanded)
	if err != nil {
		return "", "", fmt.Errorf("resolve skills-root %q: %w", skillsRoot, err)
	}
	absRoot = filepath.Clean(absRoot)

	if info, statErr := os.Stat(absRoot); statErr == nil {
		if !info.IsDir() {
			return "", "", fmt.Errorf("skills-root %q is not a directory: %w", absRoot, domain.ErrInvalidArgument)
		}
		if resolved, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil && resolved != "" {
			absRoot = filepath.Clean(resolved)
		}
	} else if errors.Is(statErr, os.ErrNotExist) {
		if mkErr := platform.EnsureDir(absRoot); mkErr != nil {
			return "", "", fmt.Errorf("create skills-root %q: %w", absRoot, mkErr)
		}
		if resolved, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil && resolved != "" {
			absRoot = filepath.Clean(resolved)
		}
	} else {
		return "", "", fmt.Errorf("stat skills-root %q: %w", absRoot, statErr)
	}

	sum := sha256.Sum256([]byte(absRoot))
	shortHash := hex.EncodeToString(sum[:4])
	slug := sanitizeRootSlug(filepath.Base(absRoot))
	dataDir = filepath.Join(filepath.Clean(defaultDataDir), "external", fmt.Sprintf("%s-%s", slug, shortHash))

	if err := platform.EnsureDir(dataDir); err != nil {
		return "", "", fmt.Errorf("create external state dir %q: %w", dataDir, err)
	}

	cfgPath := filepath.Join(dataDir, config.FileName)
	_, cfgStatErr := os.Stat(cfgPath)
	cfgExists := cfgStatErr == nil

	var cfg domain.AppConfig
	if cfgExists {
		cfg, err = config.LoadFrom(dataDir)
		if err != nil {
			return "", "", err
		}
	} else {
		cfg = domain.DefaultAppConfig(absRoot)
	}

	if !cfgExists || !platform.SamePath(cfg.LibraryDir, absRoot) {
		cfg.LibraryDir = absRoot
		cfg.LibraryFallbackActive = ""
		cfg.LibraryFallbackStored = ""
		if err := config.SaveTo(dataDir, cfg); err != nil {
			return "", "", err
		}
	}

	return dataDir, absRoot, nil
}

func expandTilde(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") && !strings.HasPrefix(path, `~\`) {
		return path, nil
	}
	home, err := platform.UserHome()
	if err != nil {
		return "", err
	}
	if path == "~" {
		return home, nil
	}
	return filepath.Join(home, path[2:]), nil
}

func sanitizeRootSlug(base string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(base) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "skills"
	}
	if len(out) > 32 {
		out = strings.TrimRight(out[:32], "-")
	}
	return out
}
