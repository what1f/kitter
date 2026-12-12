package library

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
	"github.com/what1f/kitter/resources"
)

const builtinResourcePrefix = "skills/kitter"

func normalizeRegistry(reg *Registry) bool {
	changed := false

	builtin, exists := reg.Skills[domain.BuiltinSkillStorage]
	if !exists ||
		builtin.Name != domain.BuiltinSkillName ||
		builtin.StorageName != domain.BuiltinSkillStorage ||
		!builtin.Origin.IsBuiltin() ||
		builtin.UpdateAvailable ||
		builtin.GroupID != nil ||
		builtin.LastOperatedAt != math.MaxUint64 {
		builtin.Name = domain.BuiltinSkillName
		builtin.StorageName = domain.BuiltinSkillStorage
		builtin.Origin = domain.SkillOrigin{Type: domain.OriginBuiltin}
		builtin.UpdateAvailable = false
		builtin.GroupID = nil
		builtin.LastOperatedAt = math.MaxUint64
		reg.Skills[domain.BuiltinSkillStorage] = builtin
		changed = true
	}

	for storage, rec := range reg.Skills {
		if rec.StorageName == "" {
			rec.StorageName = storage
			reg.Skills[storage] = rec
			changed = true
		}
	}

	for _, rec := range reg.Skills {
		src := rec.Origin.Source()
		key := src.Key()
		srec, ok := reg.Sources[key]
		if !ok {
			srec = domain.SkillSourceRecord{Source: src}
			changed = true
		}
		if !containsString(srec.DiscoveredSkills, rec.Name) {
			srec.DiscoveredSkills = append(srec.DiscoveredSkills, rec.Name)
			changed = true
		}
		if !containsString(srec.AddedSkills, rec.Name) {
			srec.AddedSkills = append(srec.AddedSkills, rec.Name)
			changed = true
		}
		reg.Sources[key] = srec
	}

	if !reg.SourceGroupsMigrated {
		if len(reg.Groups) == 0 {
			migrateSourceGroups(reg)
		}
		reg.SourceGroupsMigrated = true
		changed = true
	}

	groupSet := make(map[string]bool, len(reg.Groups))
	for _, g := range reg.Groups {
		groupSet[g.ID] = true
	}
	for storage, rec := range reg.Skills {
		if rec.GroupID != nil && !groupSet[*rec.GroupID] {
			rec.GroupID = nil
			reg.Skills[storage] = rec
			changed = true
		}
	}

	if changed {
		for key, srec := range reg.Sources {
			srec.DiscoveredSkills = dedupSorted(srec.DiscoveredSkills)
			srec.AddedSkills = dedupSorted(srec.AddedSkills)
			reg.Sources[key] = srec
		}
	}
	return changed
}

func migrateSourceGroups(reg *Registry) {
	type bucket struct {
		source   domain.SkillSource
		storages []string
	}
	byKey := make(map[string]*bucket)
	keys := make([]string, 0)
	for storage, rec := range reg.Skills {
		src := rec.Origin.Source()
		key := src.Key()
		b, ok := byKey[key]
		if !ok {
			b = &bucket{source: src}
			byKey[key] = b
			keys = append(keys, key)
		}
		b.storages = append(b.storages, storage)
	}
	sort.Strings(keys)

	usedNames := make(map[string]bool)
	for _, key := range keys {
		b := byKey[key]
		if key == "unknown" || len(b.storages) < 2 {
			continue
		}
		label := b.source.DefaultLabel()
		if label == "" {
			continue
		}
		name := uniqueGroupName(label, usedNames)
		id := migratedGroupID(key, reg.Groups)
		reg.Groups = append(reg.Groups, domain.SkillGroup{
			ID:        id,
			Name:      name,
			CreatedAt: operationStamp(),
		})
		for _, storage := range b.storages {
			rec := reg.Skills[storage]
			gid := id
			rec.GroupID = &gid
			reg.Skills[storage] = rec
		}
	}
}

func ensureBuiltinSkill(libraryDir string) error {
	root := filepath.Join(libraryDir, domain.BuiltinSkillStorage)
	return fs.WalkDir(resources.FS, builtinResourcePrefix, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(path, builtinResourcePrefix)
		rel = strings.TrimPrefix(rel, "/")
		target := root
		if rel != "" {
			target = filepath.Join(root, filepath.FromSlash(rel))
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		content, err := fs.ReadFile(resources.FS, path)
		if err != nil {
			return err
		}
		existing, readErr := os.ReadFile(target)
		if readErr == nil && bytes.Equal(existing, content) {
			return nil
		}
		return platform.AtomicWriteFile(target, content, 0o644)
	})
}

func readBuiltinTriggerSource(rules []domain.AgentTriggerRule) (domain.TriggerSource, error) {
	skillMD, err := fs.ReadFile(resources.FS, builtinResourcePrefix+"/SKILL.md")
	if err != nil {
		return domain.TriggerSource{}, err
	}
	src := domain.TriggerSource{
		SkillMD:    string(skillMD),
		ExtraFiles: map[string]string{},
	}
	companionFiles := collectCompanionFiles(rules, nil)
	companionFiles[legacyCompanionFile] = true
	for rel := range companionFiles {
		if data, err := fs.ReadFile(resources.FS, builtinResourcePrefix+"/"+rel); err == nil {
			str := string(data)
			src.ExtraFiles[rel] = str
			if rel == legacyCompanionFile {
				v := str
				src.OpenAIYAML = &v
			}
		}
	}
	if len(src.ExtraFiles) == 0 {
		src.ExtraFiles = nil
	}
	return src, nil
}

func (l *Library) syncBuiltinTriggerOverride(changed *bool) error {
	entry, ok := l.registry.TriggerOverrides[domain.BuiltinSkillStorage]
	if !ok {
		return nil
	}
	rules := l.TriggerRules()
	builtinSrc, err := readBuiltinTriggerSource(rules)
	if err != nil {
		return err
	}
	if !triggerSourceEqual(entry.Source, builtinSrc) {
		entry.Source = builtinSrc
		l.registry.TriggerOverrides[domain.BuiltinSkillStorage] = entry
		*changed = true
	}
	rendered, err := RenderTriggerSource(entry.Source, entry.Mode, rules)
	if err != nil {
		return err
	}
	return WriteTriggerSource(filepath.Join(l.Config.LibraryDir, domain.BuiltinSkillStorage), rendered, rules)
}

func operationStamp() uint64 {
	return uint64(time.Now().UnixMilli())
}

func shortHash32(s string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return fmt.Sprintf("%08x", h.Sum32())
}

func uniqueGroupName(base string, used map[string]bool) string {
	candidate := base
	suffix := 2
	for {
		lower := strings.ToLower(candidate)
		if !used[lower] {
			used[lower] = true
			return candidate
		}
		candidate = fmt.Sprintf("%s %d", base, suffix)
		suffix++
	}
}

func migratedGroupID(sourceKey string, groups []domain.SkillGroup) string {
	base := "source-" + shortHash32(sourceKey)
	candidate := base
	suffix := 2
	for groupIDExists(groups, candidate) {
		candidate = fmt.Sprintf("%s-%d", base, suffix)
		suffix++
	}
	return candidate
}

func groupIDExists(groups []domain.SkillGroup, id string) bool {
	for _, g := range groups {
		if g.ID == id {
			return true
		}
	}
	return false
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func dedupSorted(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	cp := append([]string(nil), in...)
	sort.Strings(cp)
	out := cp[:1]
	for _, s := range cp[1:] {
		if s != out[len(out)-1] {
			out = append(out, s)
		}
	}
	return out
}
