package preset

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// AgentsMDPath returns the path to a preset's AGENTS.md template file.
func (s *Store) AgentsMDPath(id string) string {
	return filepath.Join(s.presetDir(id), agentsMDName)
}

// AgentsMD reads the preset's AGENTS.md template (empty string if not set).
func (s *Store) AgentsMD(id string) (string, error) {
	if _, err := s.findPreset(id); err != nil {
		return "", err
	}
	path := s.AgentsMDPath(id)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return string(data), nil
}

// SetAgentsMD writes or clears the preset's AGENTS.md template.
func (s *Store) SetAgentsMD(id, content string) error {
	if _, err := s.findPreset(id); err != nil {
		return err
	}
	path := s.AgentsMDPath(id)
	if strings.TrimSpace(content) == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", path, err)
		}
		return nil
	}
	return platform.AtomicWriteFile(path, []byte(content), 0o644)
}

// SetAgentsMDBytes validates raw UTF-8 text bytes and replaces the preset's AGENTS.md template.
func (s *Store) SetAgentsMDBytes(id string, data []byte) error {
	text, err := validateTextBytes(data, agentsMDName)
	if err != nil {
		return err
	}
	return s.SetAgentsMD(id, text)
}

// HasAgentsMD reports whether the preset has non-empty AGENTS.md content.
func (s *Store) HasAgentsMD(id string) bool {
	content, err := s.AgentsMD(id)
	if err != nil {
		return false
	}
	_, ok := normalizedBody(content)
	return ok
}

// StartMarker returns the opening HTML comment marker for a preset's managed block.
func StartMarker(id string) string {
	return fmt.Sprintf("<!-- kitter:preset:%s:start -->", id)
}

// EndMarker returns the closing HTML comment marker for a preset's managed block.
func EndMarker(id string) string {
	return fmt.Sprintf("<!-- kitter:preset:%s:end -->", id)
}

func legacyStartMarker(id string) string {
	return fmt.Sprintf("<!-- kitter:preset:%s -->", id)
}

func legacyEndMarker(id string) string {
	return fmt.Sprintf("<!-- /kitter:preset:%s -->", id)
}

type managedBlock struct {
	start int
	end   int
	body  string
}

func findManagedBlock(text, id string) (managedBlock, bool) {
	if blk, ok := findBlockWithMarkers(text, StartMarker(id), EndMarker(id)); ok {
		return blk, true
	}
	return findBlockWithMarkers(text, legacyStartMarker(id), legacyEndMarker(id))
}

func findBlockWithMarkers(text, startMark, endMark string) (managedBlock, bool) {
	start := strings.Index(text, startMark)
	if start < 0 {
		return managedBlock{}, false
	}
	bodyStart := start + len(startMark)
	endOffset := strings.Index(text[bodyStart:], endMark)
	if endOffset < 0 {
		return managedBlock{}, false
	}
	bodyEnd := bodyStart + endOffset
	end := bodyEnd + len(endMark)
	if strings.HasPrefix(text[end:], "\r\n") {
		end += 2
	} else if strings.HasPrefix(text[end:], "\n") {
		end++
	}
	body, _ := normalizedBody(text[bodyStart:bodyEnd])
	return managedBlock{start: start, end: end, body: body}, true
}

func renderManagedBlock(id, body string) string {
	return fmt.Sprintf("%s\n%s\n%s\n", StartMarker(id), body, EndMarker(id))
}

// WriteAgentsMDBlock non-invasively writes or updates a preset's managed block in path.
// It returns the FNV-1a hex hash of the written normalized body, or nil when content is empty.
func WriteAgentsMDBlock(path, id, content string) (*string, error) {
	body, ok := normalizedBody(content)
	if !ok {
		if err := RemoveAgentsMDBlock(path, id); err != nil {
			return nil, err
		}
		return nil, nil
	}

	existing, exists, err := readOptionalString(path)
	if err != nil {
		return nil, err
	}
	block := renderManagedBlock(id, body)
	var updated string
	if found, hasBlock := findManagedBlock(existing, id); hasBlock {
		updated = existing[:found.start] + block + existing[found.end:]
	} else if !exists || strings.TrimSpace(existing) == "" {
		updated = block
	} else {
		updated = strings.TrimRight(existing, " \t\r\n") + "\n\n" + block
	}

	if !exists || updated != existing {
		if err := platform.AtomicWriteFile(path, []byte(updated), 0o644); err != nil {
			return nil, err
		}
	}
	h := contentHash(body)
	return &h, nil
}

// RemoveAgentsMDBlock removes only the preset's managed block from path, preserving
// any user-written content. The file is deleted only if nothing non-whitespace remains.
func RemoveAgentsMDBlock(path, id string) error {
	existing, exists, err := readOptionalString(path)
	if err != nil || !exists {
		return err
	}
	found, ok := findManagedBlock(existing, id)
	if !ok {
		return nil
	}
	before := strings.TrimRight(existing[:found.start], " \t\r\n")
	after := strings.TrimLeft(existing[found.end:], "\r\n")

	var updated string
	switch {
	case before == "" && after == "":
		updated = ""
	case before == "":
		updated = after
	case after == "":
		updated = before + "\n"
	default:
		updated = before + "\n\n" + after
	}

	if strings.TrimSpace(updated) == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", path, err)
		}
		return nil
	}
	return platform.AtomicWriteFile(path, []byte(updated), 0o644)
}

func (s *Store) globalAgentsMDPaths(ctx context.Context, home string, targets []domain.InstallTarget) ([]string, error) {
	if s.agents == nil {
		return nil, nil
	}
	exec := s.agents.Executor()
	var paths []string
	for _, target := range targets {
		if target.IsUniversal() {
			continue
		}
		def, ok := s.agents.Agent(string(target))
		if !ok {
			def, ok = s.agents.AgentAny(string(target))
		}
		if !ok {
			continue
		}
		p, hasPath, diag := exec.InstructionsGlobal(ctx, def, home)
		if diag != nil {
			return nil, fmt.Errorf("resolve global instructions for %s: %s", target, diag.Message)
		}
		if !hasPath || p == "" {
			continue
		}
		cleaned := cleanStoredPath(p)
		if !containsSamePath(paths, cleaned) {
			paths = append(paths, cleaned)
		}
	}
	return paths, nil
}

func (s *Store) agentsMDStatus(
	ctx context.Context,
	id string,
	inst *persistedInstallation,
) (projectOutdated, projectModified, globalOutdated bool, err error) {
	raw, err := s.AgentsMD(id)
	if err != nil {
		return false, false, false, err
	}
	desired, hasDesired := normalizedBody(raw)

	if s.isHome(inst.Project) {
		targetPaths, err := s.globalAgentsMDPaths(ctx, inst.Project, inst.Targets)
		if err != nil {
			return false, false, false, err
		}
		for _, owned := range inst.GlobalAgentsMd {
			text, exists, err := readOptionalString(owned.Path)
			if err != nil {
				return false, false, false, err
			}
			var current string
			hasCurrent := false
			if exists {
				if blk, ok := findManagedBlock(text, id); ok {
					current = blk.body
					hasCurrent = true
				}
			}
			if hasCurrent && contentHash(current) != owned.Hash {
				projectModified = true
			}
			if !containsSamePath(targetPaths, owned.Path) && hasCurrent {
				globalOutdated = true
			}
		}
		for _, path := range targetPaths {
			text, exists, err := readOptionalString(path)
			if err != nil {
				return false, false, false, err
			}
			var current string
			hasCurrent := false
			if exists {
				if blk, ok := findManagedBlock(text, id); ok {
					current = blk.body
					hasCurrent = true
				}
			}
			upToDate := (!hasDesired && !hasCurrent) || (hasDesired && hasCurrent && desired == current)
			if !upToDate {
				globalOutdated = true
			}
		}
		return false, projectModified, globalOutdated, nil
	}

	projMD := filepath.Join(inst.Project, agentsMDName)
	text, exists, err := readOptionalString(projMD)
	if err != nil {
		return false, false, false, err
	}
	var current string
	hasCurrent := false
	if exists {
		if blk, ok := findManagedBlock(text, id); ok {
			current = blk.body
			hasCurrent = true
		}
	}
	if hasCurrent && inst.AgentsMdHash != nil && contentHash(current) != *inst.AgentsMdHash {
		return false, true, false, nil
	}
	upToDate := (!hasDesired && !hasCurrent) || (hasDesired && hasCurrent && desired == current)
	return !upToDate, false, false, nil
}

// contentHash computes 64-bit FNV-1a hex, matching Kitter's persisted hash format.
func contentHash(content string) string {
	var h uint64 = 0xcbf29ce484222325
	for i := 0; i < len(content); i++ {
		h ^= uint64(content[i])
		h *= 0x100000001b3
	}
	return fmt.Sprintf("%016x", h)
}

func normalizedBody(content string) (string, bool) {
	body := strings.Trim(content, "\r\n")
	body = strings.TrimRight(body, " \t\r\n")
	if body == "" {
		return "", false
	}
	return strings.ReplaceAll(body, "\r\n", "\n"), true
}

func readOptionalString(path string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("read %s: %w", path, err)
	}
	return string(data), true, nil
}

func containsSamePath(paths []string, target string) bool {
	for _, p := range paths {
		if platform.SamePath(p, target) {
			return true
		}
	}
	return false
}
