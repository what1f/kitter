package sync

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

const (
	BundleVersion       = 1
	BundleManifestFile  = "bundle.json"
	MaxBundleSkillBytes = 100 * 1024 * 1024
)

// BundleManifest describes a portable snapshot of a Kitter skill library and settings.
type BundleManifest struct {
	Version    int                         `json:"version"`
	DeviceName string                      `json:"device_name,omitempty"`
	CreatedAt  uint64                      `json:"created_at"`
	Skills     map[string]BundleSkillEntry `json:"skills"`
}

// BundleSkillEntry captures content/metadata fingerprints and portable metadata for one skill.
type BundleSkillEntry struct {
	StorageName       string             `json:"storage_name"`
	Name              string             `json:"name"`
	ContentHash       string             `json:"content_hash"`
	MetaHash          string             `json:"meta_hash"`
	Origin            domain.SkillOrigin `json:"origin"`
	GroupName         string             `json:"group_name,omitempty"`
	Tags              []string           `json:"tags,omitempty"`
	CustomDescription *string            `json:"custom_description,omitempty"`
	TriggerMode       domain.TriggerMode `json:"trigger_mode,omitempty"`
	ModifiedAt        uint64             `json:"modified_at,omitempty"`
	SkippedTooLarge   bool               `json:"skipped_too_large,omitempty"`
}

type portableRegistry struct {
	Skills               map[string]domain.SkillRecord       `json:"skills"`
	Sources              map[string]domain.SkillSourceRecord `json:"sources"`
	Groups               []domain.SkillGroup                 `json:"groups"`
	SourceGroupsMigrated bool                                `json:"source_groups_migrated"`
	AdoptedSources       map[string]domain.AdoptedSource     `json:"adopted_sources"`
	TriggerOverrides     map[string]domain.TriggerOverride   `json:"trigger_overrides"`
	RemoteSkillSources   map[string]json.RawMessage          `json:"remote_skill_sources"`
}

func newPortableRegistry() portableRegistry {
	return portableRegistry{
		Skills: map[string]domain.SkillRecord{}, Sources: map[string]domain.SkillSourceRecord{},
		Groups: []domain.SkillGroup{}, AdoptedSources: map[string]domain.AdoptedSource{},
		TriggerOverrides: map[string]domain.TriggerOverride{}, RemoteSkillSources: map[string]json.RawMessage{},
	}
}

func loadOptionalJSON(path string, dst any) (bool, error) {
	err := platform.LoadJSON(path, dst)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func loadRegistry(dataDir string) (portableRegistry, error) {
	reg := newPortableRegistry()
	_, err := loadOptionalJSON(filepath.Join(dataDir, "registry.json"), &reg)
	return reg, err
}

func withRegAndTags(dataDir string, fn func(*portableRegistry, *tags.Store) (bool, error)) error {
	reg, err := loadRegistry(dataDir)
	if err != nil {
		return err
	}
	tagStore, err := tags.Load(dataDir)
	if err != nil {
		return err
	}
	if dirty, err := fn(&reg, tagStore); err != nil || !dirty {
		return err
	}
	if err := platform.SaveJSON(filepath.Join(dataDir, "registry.json"), &reg); err != nil {
		return err
	}
	return tagStore.Save()
}

// PackBundle exports managed skills and sanitized portable metadata from dataDir/libraryDir into outDir.
// Excludes _kitter-builtin, skills > 100 MB, host-local paths, secrets, recent_projects, and deployments.json.
func PackBundle(dataDir, libraryDir, outDir, deviceName string) (*BundleManifest, error) {
	if dataDir == "" || libraryDir == "" || outDir == "" {
		return nil, fmt.Errorf("dataDir, libraryDir, and outDir are required: %w", domain.ErrInvalidArgument)
	}
	if err := platform.EnsureDir(outDir); err != nil {
		return nil, err
	}
	reg, err := loadRegistry(dataDir)
	if err != nil {
		return nil, err
	}
	tagStore, err := tags.Load(dataDir)
	if err != nil {
		return nil, fmt.Errorf("load tags.json: %w", err)
	}

	groupByID := make(map[string]string, len(reg.Groups))
	for _, g := range reg.Groups {
		groupByID[g.ID] = g.Name
	}
	manifest := &BundleManifest{
		Version: BundleVersion, DeviceName: strings.TrimSpace(deviceName),
		CreatedAt: uint64(time.Now().UnixMilli()), Skills: map[string]BundleSkillEntry{},
	}
	sanReg := newPortableRegistry()
	sanReg.Groups = append([]domain.SkillGroup(nil), reg.Groups...)
	sanReg.SourceGroupsMigrated = reg.SourceGroupsMigrated
	for k, src := range reg.Sources {
		if sanitized, ok := sanitizePortableSourceRecord(src); ok {
			sanReg.Sources[k] = sanitized
		}
	}

	storageNames := make([]string, 0, len(reg.Skills))
	for key, rec := range reg.Skills {
		st := rec.EffectiveStorageName()
		if st == "" {
			st = key
		}
		if st != domain.BuiltinSkillStorage && !rec.Origin.IsBuiltin() {
			storageNames = append(storageNames, st)
		}
	}
	sort.Strings(storageNames)

	for _, st := range storageNames {
		rec, ok := findSkillRecord(reg.Skills, st)
		srcDir := filepath.Join(libraryDir, st)
		info, err := os.Stat(srcDir)
		if !ok || validateStorageName(st) != nil || err != nil || !info.IsDir() {
			continue
		}
		var groupName string
		if rec.GroupID != nil {
			groupName = groupByID[*rec.GroupID]
		}
		modAt := rec.LastOperatedAt
		if modAt == 0 {
			modAt = uint64(info.ModTime().UnixMilli())
		}
		entry := BundleSkillEntry{
			StorageName: st, Name: rec.Name, Origin: sanitizeOrigin(rec.Origin),
			GroupName: groupName, Tags: collectSkillTagPaths(tagStore.Skills, st),
			CustomDescription: cloneStrPtr(rec.CustomDescription),
			TriggerMode:       reg.TriggerOverrides[st].Mode, ModifiedAt: modAt,
		}
		entry.MetaHash = computeMetaHash(entry)
		if size, tooLarge, err := dirSizeUpTo(srcDir, MaxBundleSkillBytes); err != nil {
			return nil, fmt.Errorf("measure skill %s: %w", st, err)
		} else if tooLarge || size > MaxBundleSkillBytes {
			entry.SkippedTooLarge = true
			manifest.Skills[st] = entry
			continue
		}
		dstDir := filepath.Join(outDir, "skills", st)
		if err := os.RemoveAll(dstDir); err != nil {
			return nil, err
		}
		if err := platform.CopyDirRecursive(srcDir, dstDir); err != nil {
			return nil, fmt.Errorf("copy skill %s: %w", st, err)
		}
		if entry.ContentHash, err = platform.HashDirSHA256(dstDir); err != nil {
			return nil, fmt.Errorf("hash skill %s: %w", st, err)
		}
		manifest.Skills[st] = entry
		rec.StorageName, rec.Origin = st, entry.Origin
		sanReg.Skills[st] = rec
		if ov, ok := reg.TriggerOverrides[st]; ok {
			sanReg.TriggerOverrides[st] = ov
		}
		if raw, ok := reg.RemoteSkillSources[st]; ok {
			sanReg.RemoteSkillSources[st] = raw
		}
	}

	if err := platform.SaveJSON(filepath.Join(outDir, "registry.json"), &sanReg); err != nil {
		return nil, err
	}
	if err := exportPortableMetadata(dataDir, outDir, tagStore, manifest.Skills); err != nil {
		return nil, err
	}
	return manifest, platform.SaveJSON(filepath.Join(outDir, BundleManifestFile), manifest)
}

// ReadBundleManifest loads bundle.json from dir.
func ReadBundleManifest(dir string) (*BundleManifest, error) {
	if dir == "" {
		return nil, fmt.Errorf("bundle dir is empty: %w", domain.ErrInvalidArgument)
	}
	var m BundleManifest
	if err := platform.LoadJSON(filepath.Join(dir, BundleManifestFile), &m); err != nil {
		return nil, err
	}
	if m.Skills == nil {
		m.Skills = map[string]BundleSkillEntry{}
	}
	return &m, nil
}

// ApplySkillFromBundle atomically replaces libraryDir/<storageName> with bundleDir/skills/<storageName>.
func ApplySkillFromBundle(bundleDir, libraryDir, storageName string) error {
	if err := validateStorageName(storageName); err != nil {
		return err
	}
	if storageName == domain.BuiltinSkillStorage {
		return fmt.Errorf("cannot overwrite builtin skill: %w", domain.ErrInvalidArgument)
	}
	src := filepath.Join(bundleDir, "skills", storageName)
	if info, err := os.Stat(src); err != nil {
		return fmt.Errorf("bundle skill %s: %w", storageName, err)
	} else if !info.IsDir() {
		return fmt.Errorf("bundle skill %s is not a directory: %w", storageName, domain.ErrInvalidArgument)
	}
	return replaceDirAtomically(src, filepath.Join(libraryDir, storageName))
}

func replaceDirAtomically(srcDir, dstDir string) error {
	if err := platform.EnsureDir(filepath.Dir(dstDir)); err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp(filepath.Dir(dstDir), ".kitter-sync-stage-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	staged := filepath.Join(tmpDir, "payload")
	if err := platform.CopyDirRecursive(srcDir, staged); err != nil {
		return err
	}
	var backup string
	if _, err := os.Lstat(dstDir); err == nil {
		backup = dstDir + fmt.Sprintf(".kitter-bak-%d", time.Now().UnixNano())
		if err := os.Rename(dstDir, backup); err != nil {
			return err
		}
	}
	if err := os.Rename(staged, dstDir); err != nil {
		if backup != "" {
			_ = os.Rename(backup, dstDir)
		}
		return err
	}
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return nil
}

func exportPortableMetadata(dataDir, outDir string, tagStore *tags.Store, skills map[string]BundleSkillEntry) error {
	st := tagStore.Skills.State()
	filtered := make(map[string][]domain.TagID, len(st.Assignments))
	for k, ids := range st.Assignments {
		if e, ok := skills[k]; ok && !e.SkippedTooLarge {
			filtered[k] = ids
		}
	}
	st.Assignments = filtered
	if err := tags.SaveTo(outDir, domain.TagDocument{
		Skills: st, Projects: domain.TagState{Tags: []domain.Tag{}, Assignments: map[string][]domain.TagID{}},
	}); err != nil {
		return err
	}
	if err := exportSanitizedJSON[domain.PresetDocument](dataDir, outDir, "presets.json", func(doc *domain.PresetDocument) error {
		if doc.Presets == nil {
			doc.Presets = []domain.Preset{}
		}
		doc.Installations = []domain.PresetInstallation{}
		for _, p := range doc.Presets {
			src := filepath.Join(dataDir, "presets", p.ID)
			if info, err := os.Stat(src); validateStorageName(p.ID) == nil && err == nil && info.IsDir() {
				if err := platform.CopyDirRecursive(src, filepath.Join(outDir, "presets", p.ID)); err != nil {
					return fmt.Errorf("copy preset %s: %w", p.ID, err)
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := exportSanitizedJSON[domain.AgentSettings](dataDir, outDir, "agents.json", func(a *domain.AgentSettings) error {
		for k, r := range a.Sources {
			if r.Kind == "local" {
				delete(a.Sources, k)
			} else {
				r.Path = ""
				a.Sources[k] = r
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return exportSanitizedJSON[domain.SourcePluginSettings](dataDir, outDir, "sources.json", func(s *domain.SourcePluginSettings) error {
		for k, o := range s.Origins {
			if o.Kind == "local" {
				delete(s.Origins, k)
			} else {
				o.Path = ""
				s.Origins[k] = o
			}
		}
		return nil
	})
}

func exportSanitizedJSON[T any](dataDir, outDir, name string, sanitize func(*T) error) error {
	var v T
	if ok, err := loadOptionalJSON(filepath.Join(dataDir, name), &v); err != nil || !ok {
		return err
	}
	if err := sanitize(&v); err != nil {
		return err
	}
	return platform.SaveJSON(filepath.Join(outDir, name), &v)
}

func sanitizeOrigin(o domain.SkillOrigin) domain.SkillOrigin {
	out := o
	out.Subdir = cloneStrPtr(o.Subdir)
	if o.Type == domain.OriginLocal {
		out.Path, out.SourceRoot = "", ""
	}
	out.Meta = nil
	for k, v := range o.Meta {
		if !isSensitiveKey(strings.ToLower(k)) && !filepath.IsAbs(v) {
			if out.Meta == nil {
				out.Meta = map[string]string{}
			}
			out.Meta[k] = v
		}
	}
	return out
}

func sanitizePortableSourceRecord(rec domain.SkillSourceRecord) (domain.SkillSourceRecord, bool) {
	if rec.Source.Type == domain.OriginLocal || rec.Source.Type == domain.OriginBuiltin {
		return domain.SkillSourceRecord{}, false
	}
	if rec.Source.Type == domain.OriginPlugin {
		switch rec.Source.SourceID {
		case "local", "existing", "archive", "claude-plugin":
			return domain.SkillSourceRecord{}, false
		}
		loc := strings.TrimSpace(rec.Source.Locator)
		if filepath.IsAbs(loc) || strings.HasPrefix(strings.ToLower(loc), "file://") || strings.HasPrefix(loc, "~/") {
			return domain.SkillSourceRecord{}, false
		}
	}
	out := rec
	out.CheckedRevision = ""
	out.PendingNewSkills = nil
	if filepath.IsAbs(strings.TrimSpace(out.DisplayInput)) {
		out.DisplayInput = ""
	}
	if filepath.IsAbs(strings.TrimSpace(out.RescanInput)) {
		out.RescanInput = ""
	}
	return out, true
}

func isSensitiveKey(lk string) bool {
	for _, n := range []string{"token", "secret", "password", "passwd", "apikey", "api_key", "credential", "auth"} {
		if strings.Contains(lk, n) {
			return true
		}
	}
	return false
}

func computeMetaHash(e BundleSkillEntry) string {
	tagsCopy := append([]string(nil), e.Tags...)
	sort.Strings(tagsCopy)
	b, _ := json.Marshal([]any{e.Name, e.GroupName, tagsCopy, e.CustomDescription, e.TriggerMode, e.Origin})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func collectSkillTagPaths(ts *tags.TagSet, storageName string) []string {
	if ts == nil {
		return nil
	}
	var out []string
	for _, t := range ts.AssignedTags(storageName) {
		if p, ok := ts.Path(t.ID); ok {
			out = append(out, p)
		} else {
			out = append(out, t.Name)
		}
	}
	sort.Strings(out)
	return out
}

func dirSizeUpTo(root string, limit int64) (int64, bool, error) {
	var total int64
	exceeded := false
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, statErr := os.Stat(path)
		if statErr != nil || !info.Mode().IsRegular() {
			return statErr
		}
		if total += info.Size(); total > limit {
			exceeded = true
			return fs.SkipAll
		}
		return nil
	})
	if errors.Is(err, fs.SkipAll) {
		err = nil
	}
	return total, exceeded, err
}

func findSkillRecord(skills map[string]domain.SkillRecord, storageName string) (domain.SkillRecord, bool) {
	if rec, ok := skills[storageName]; ok {
		return rec, true
	}
	for _, rec := range skills {
		if rec.EffectiveStorageName() == storageName {
			return rec, true
		}
	}
	return domain.SkillRecord{}, false
}

func validateStorageName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) || filepath.Base(name) != name {
		return fmt.Errorf("invalid storage name %q: %w", name, domain.ErrInvalidArgument)
	}
	return nil
}

func cloneStrPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
