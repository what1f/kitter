package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

const (
	manifestFileName = "deployments.json"
	manifestVersion  = 1
)

// ResolveManifestPath returns the deployments.json path inside dataDir.
func ResolveManifestPath(dataDir string) string {
	trimmed := strings.TrimSpace(dataDir)
	if trimmed == "" {
		return ""
	}
	return filepath.Join(platform.NormalizePath(trimmed), manifestFileName)
}

// LoadManifest reads deployments.json from manifestPath. Missing files return an empty manifest.
func LoadManifest(manifestPath string) (domain.DeploymentManifest, error) {
	empty := domain.DeploymentManifest{
		Version: manifestVersion,
		Records: []domain.DeploymentRecord{},
	}
	if strings.TrimSpace(manifestPath) == "" {
		return empty, nil
	}
	var m domain.DeploymentManifest
	if err := platform.LoadJSON(manifestPath, &m); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return empty, nil
		}
		return domain.DeploymentManifest{}, fmt.Errorf("load deployment manifest %s: %w", manifestPath, err)
	}
	if m.Version == 0 {
		m.Version = manifestVersion
	}
	if m.Records == nil {
		m.Records = []domain.DeploymentRecord{}
	}
	for i := range m.Records {
		m.Records[i].Mode = domain.NormalizeInstallMode(m.Records[i].Mode)
	}
	return m, nil
}

// SaveManifest atomically persists deployments.json to manifestPath.
func SaveManifest(manifestPath string, m domain.DeploymentManifest) error {
	if strings.TrimSpace(manifestPath) == "" {
		return nil
	}
	if m.Version == 0 {
		m.Version = manifestVersion
	}
	if m.Records == nil {
		m.Records = []domain.DeploymentRecord{}
	}
	records := make([]domain.DeploymentRecord, len(m.Records))
	copy(records, m.Records)
	for i := range records {
		records[i].Mode = domain.NormalizeInstallMode(records[i].Mode)
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].Path < records[j].Path
	})
	m.Records = records
	return platform.SaveJSON(manifestPath, m)
}

// LookupDeployment finds the deployment record matching destPath.
func LookupDeployment(m domain.DeploymentManifest, destPath string) (domain.DeploymentRecord, bool) {
	if destPath == "" {
		return domain.DeploymentRecord{}, false
	}
	for _, rec := range m.Records {
		if sameDeploymentPath(rec.Path, destPath) {
			rec.Mode = domain.NormalizeInstallMode(rec.Mode)
			return rec, true
		}
	}
	return domain.DeploymentRecord{}, false
}

// UpsertDeployment inserts or replaces the deployment record keyed by destination path.
func UpsertDeployment(m *domain.DeploymentManifest, rec domain.DeploymentRecord) {
	if m == nil || rec.Path == "" {
		return
	}
	if m.Version == 0 {
		m.Version = manifestVersion
	}
	rec.Path = normalizeDeploymentPath(rec.Path)
	if rec.ProjectDir != "" {
		rec.ProjectDir = platform.NormalizePath(rec.ProjectDir)
	}
	rec.Mode = domain.NormalizeInstallMode(rec.Mode)
	if rec.UpdatedAt == 0 {
		rec.UpdatedAt = uint64(time.Now().Unix())
	}
	for i := range m.Records {
		if sameDeploymentPath(m.Records[i].Path, rec.Path) {
			m.Records[i] = rec
			return
		}
	}
	m.Records = append(m.Records, rec)
}

// RemoveDeployment deletes any deployment record matching destPath.
func RemoveDeployment(m *domain.DeploymentManifest, destPath string) bool {
	if m == nil || destPath == "" {
		return false
	}
	out := m.Records[:0]
	removed := false
	for _, rec := range m.Records {
		if sameDeploymentPath(rec.Path, destPath) {
			removed = true
			continue
		}
		out = append(out, rec)
	}
	m.Records = out
	return removed
}

// FindDeploymentsByStorage returns all records belonging to skillStorage.
func FindDeploymentsByStorage(m domain.DeploymentManifest, skillStorage string) []domain.DeploymentRecord {
	if skillStorage == "" {
		return nil
	}
	var out []domain.DeploymentRecord
	for _, rec := range m.Records {
		if rec.SkillStorage == skillStorage {
			rec.Mode = domain.NormalizeInstallMode(rec.Mode)
			out = append(out, rec)
		}
	}
	return out
}

// FindCopyDeploymentsByStorage returns all copy-mode records belonging to skillStorage.
func FindCopyDeploymentsByStorage(m domain.DeploymentManifest, skillStorage string) []domain.DeploymentRecord {
	if skillStorage == "" {
		return nil
	}
	var out []domain.DeploymentRecord
	for _, rec := range m.Records {
		if rec.SkillStorage == skillStorage && domain.NormalizeInstallMode(rec.Mode) == domain.InstallModeCopy {
			rec.Mode = domain.InstallModeCopy
			out = append(out, rec)
		}
	}
	return out
}

// FindDeploymentsByProject returns all records deployed under projectDir.
func FindDeploymentsByProject(m domain.DeploymentManifest, projectDir string) []domain.DeploymentRecord {
	if projectDir == "" {
		return nil
	}
	var out []domain.DeploymentRecord
	for _, rec := range m.Records {
		if platform.SamePath(rec.ProjectDir, projectDir) {
			rec.Mode = domain.NormalizeInstallMode(rec.Mode)
			out = append(out, rec)
		}
	}
	return out
}

func inferManifestPath(libraryDir, manifestPath string) string {
	if strings.TrimSpace(manifestPath) != "" {
		return manifestPath
	}
	if strings.TrimSpace(libraryDir) == "" {
		return ""
	}
	candidate := filepath.Join(filepath.Dir(platform.NormalizePath(libraryDir)), manifestFileName)
	if _, err := os.Stat(candidate); err == nil {
		return candidate
	}
	return ""
}

func normalizeDeploymentPath(p string) string {
	if p == "" {
		return ""
	}
	return InstallationKey(p)
}

// sameDeploymentPath compares two destination paths without coalescing distinct
// symlinks that happen to point at the same library skill directory.
func sameDeploymentPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ka := normalizeDeploymentPath(a)
	kb := normalizeDeploymentPath(b)
	if ka == kb {
		return true
	}
	if filepath.Base(ka) == filepath.Base(kb) && platform.SamePath(filepath.Dir(ka), filepath.Dir(kb)) {
		return true
	}
	linkA, _ := platform.IsDirLink(a)
	linkB, _ := platform.IsDirLink(b)
	if !linkA && !linkB {
		return platform.SamePath(ka, kb)
	}
	return false
}

func sameSkillRecord(rec domain.DeploymentRecord, skillStorage, skillName string) bool {
	if skillStorage != "" && rec.SkillStorage != "" {
		return rec.SkillStorage == skillStorage
	}
	if skillName != "" && rec.SkillName != "" {
		return rec.SkillName == skillName
	}
	return false
}

// SkillInstallation describes a discovered project/global skill installation including its mode.
type SkillInstallation struct {
	Target       domain.InstallTarget `json:"target"`
	Path         string               `json:"path"`
	Managed      bool                 `json:"managed"`
	InstallMode  domain.InstallMode   `json:"install_mode,omitempty"`
	SkillStorage string               `json:"skill_storage,omitempty"`
	DeployedHash string               `json:"deployed_hash,omitempty"`
}

// InstalledSkill groups discovered installations of a single skill with deployment mode metadata.
type InstalledSkill struct {
	Name          string              `json:"name"`
	Installations []SkillInstallation `json:"installations"`
}

// InstalledSkills discovers all skills installed in projectDir (or user home for global),
// recognizing both symlink-managed and manifest-tracked copy-mode installations.
func InstalledSkills(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, libraryDir, manifestPath string,
) ([]InstalledSkill, error) {
	normLib := platform.NormalizePath(libraryDir)
	linkedSources := collectLibraryLinkedSources(libraryDir)
	manifest, _ := LoadManifest(inferManifestPath(libraryDir, manifestPath))
	homeDir, _ := platform.UserHome()

	grouped := make(map[string][]SkillInstallation)
	listedRoots := make(map[string]bool)

	for _, target := range allInstallTargets(reg) {
		parent, ok, err := ResolveTargetRoot(ctx, reg, projectDir, homeDir, target)
		if err != nil || !ok || parent == "" {
			continue
		}
		normParent := platform.NormalizePath(parent)
		if listedRoots[normParent] {
			continue
		}
		listedRoots[normParent] = true

		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			p := filepath.Join(parent, entry.Name())
			skillMD := filepath.Join(p, "SKILL.md")
			if fi, err := os.Stat(skillMD); err != nil || !fi.Mode().IsRegular() {
				continue
			}

			isLink, _ := platform.IsDirLink(p)
			rec, hasRec := LookupDeployment(manifest, p)
			managed := false
			var mode domain.InstallMode
			var storage, deployedHash string

			if resolved, err := filepath.EvalSymlinks(p); err == nil {
				normResolved := platform.NormalizePath(resolved)
				if isBelowDir(normLib, normResolved) {
					managed = true
					mode = domain.InstallModeSymlink
					if rel, relErr := filepath.Rel(normLib, normResolved); relErr == nil {
						storage = strings.Split(filepath.ToSlash(rel), "/")[0]
					}
				} else if linkedSources[normResolved] && isLink {
					managed = true
					mode = domain.InstallModeSymlink
				}
			}
			if !managed && hasRec {
				if rec.Mode == domain.InstallModeCopy && !isLink {
					managed, mode, storage, deployedHash = true, domain.InstallModeCopy, rec.SkillStorage, rec.DeployedHash
				} else if rec.Mode == domain.InstallModeSymlink && isLink {
					managed, mode, storage = true, domain.InstallModeSymlink, rec.SkillStorage
				}
			} else if managed && hasRec {
				if rec.SkillStorage != "" {
					storage = rec.SkillStorage
				}
				if rec.DeployedHash != "" && mode == domain.InstallModeCopy {
					deployedHash = rec.DeployedHash
				}
			}

			name, _, _ := library.ReadFrontmatter(skillMD)
			if name == "" {
				name = entry.Name()
			}
			grouped[name] = append(grouped[name], SkillInstallation{
				Target: target, Path: p, Managed: managed,
				InstallMode: mode, SkillStorage: storage, DeployedHash: deployedHash,
			})
		}
	}

	names := make([]string, 0, len(grouped))
	for name := range grouped {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]InstalledSkill, 0, len(names))
	for _, name := range names {
		out = append(out, InstalledSkill{Name: name, Installations: grouped[name]})
	}
	return out, nil
}

// FindSkillInstallations returns all managed symlink and copy-mode installations of one skill in projectDir.
func FindSkillInstallations(
	ctx context.Context,
	reg *agent.Registry,
	projectDir, sourceDir, skillName, manifestPath, skillStorage string,
) ([]SkillInstallation, error) {
	resolvedSrc, _ := filepath.EvalSymlinks(sourceDir)
	storage := skillStorage
	if storage == "" && sourceDir != "" {
		storage = filepath.Base(sourceDir)
	}
	manifest, err := LoadManifest(inferManifestPath(filepath.Dir(sourceDir), manifestPath))
	if err != nil {
		return nil, err
	}
	homeDir, _ := platform.UserHome()
	seen := make(map[string]bool)
	var out []SkillInstallation

	for _, target := range allInstallTargets(reg) {
		parent, ok, err := ResolveTargetRoot(ctx, reg, projectDir, homeDir, target)
		if err != nil || !ok || parent == "" {
			continue
		}
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			p := filepath.Join(parent, entry.Name())
			key := InstallationKey(p)
			if seen[key] {
				continue
			}
			if fi, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil || !fi.Mode().IsRegular() {
				continue
			}
			isLink, _ := platform.IsDirLink(p)
			rec, hasRec := LookupDeployment(manifest, p)

			if isLink && linkPointsTo(p, resolvedSrc) {
				seen[key] = true
				out = append(out, SkillInstallation{
					Target: target, Path: p, Managed: true,
					InstallMode: domain.InstallModeSymlink, SkillStorage: storage,
				})
				continue
			}
			if hasRec && rec.Mode == domain.InstallModeCopy && !isLink && sameSkillRecord(rec, storage, skillName) {
				seen[key] = true
				out = append(out, SkillInstallation{
					Target: target, Path: p, Managed: true,
					InstallMode: domain.InstallModeCopy, SkillStorage: rec.SkillStorage, DeployedHash: rec.DeployedHash,
				})
			}
		}
	}
	return out, nil
}
