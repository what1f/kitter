package effective

import (
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

func scanEntries(roots []domain.RootSpec, spec *agent.SkillsSpec, startKey int) []agent.SkillEntry {
	entries := make([]agent.SkillEntry, 0)
	canonicalSeen := make(map[string]bool)

	for _, root := range roots {
		files := ScanRoot(root, spec.Scan)
		for _, skillFile := range files {
			skillDir := filepath.Dir(skillFile)
			dedupTarget := skillDir
			if root.ExactFile != "" ||
				root.Layout == "flatMarkdown" ||
				(root.Layout == "rootMarkdown" && platform.SamePath(skillDir, root.Path)) {
				dedupTarget = skillFile
			}
			canon := canonicalOrClean(dedupTarget)
			if canonicalSeen[canon] {
				continue
			}
			canonicalSeen[canon] = true

			meta, ok := ReadMetadata(skillFile, spec.Metadata)
			if !ok {
				continue
			}
			if spec.Validate != agent.ValidationNone && !ValidateAgentSkill(meta) {
				continue
			}

			id := meta.Name
			if spec.ID == agent.SkillIDPath {
				id = PathDerivedSkillID(root.Path, skillDir, skillFile)
			}

			vis := meta.Visibility
			if spec.Visibility == agent.VisibilityRuleAutomatic {
				vis = domain.VisibilityAutomatic
			}

			var promptPath *string
			if spec.PromptPath == agent.PromptPathFile {
				p := skillFile
				promptPath = &p
			}

			source := domain.EntrySourceFilesystem
			if root.Plugin != nil {
				source = domain.EntrySourcePlugin
			}

			var badge *domain.PluginBadge
			if root.Plugin != nil {
				cp := *root.Plugin
				badge = &cp
			}

			entries = append(entries, agent.SkillEntry{
				Key:                    startKey + len(entries),
				ID:                     id,
				Name:                   meta.Name,
				Description:            meta.Description,
				WhenToUse:              meta.WhenToUse,
				HasExplicitDescription: meta.HasExplicitDescription,
				File:                   skillFile,
				Dir:                    skillDir,
				Root: &agent.SkillEntryRoot{
					Path:   root.Path,
					Scope:  root.Scope,
					Plugin: badge,
				},
				Scope:       root.Scope,
				Frontmatter: meta.Frontmatter,
				Visibility:  vis,
				PromptPath:  promptPath,
				Source:      source,
			})
		}
	}
	return entries
}

func applyUpdates(entries []agent.SkillEntry, updates []agent.SkillEntryUpdate) []agent.SkillEntry {
	byKey := make(map[int]agent.SkillEntry, len(entries))
	for _, entry := range entries {
		byKey[entry.Key] = entry
	}
	out := make([]agent.SkillEntry, 0, len(updates))
	for _, u := range updates {
		entry, ok := byKey[u.Key]
		if !ok {
			continue
		}
		entry.ID = u.ID
		entry.Name = u.Name
		entry.Visibility = u.Visibility
		entry.PromptPath = u.PromptPath
		out = append(out, entry)
	}
	return out
}

func applyCollision(base, incoming []agent.SkillEntry, mode agent.CollisionMode) []agent.SkillEntry {
	if mode == "" {
		mode = agent.CollisionFirstWins
	}
	result := append([]agent.SkillEntry(nil), base...)
	seen := make(map[string]bool, len(result)+len(incoming))
	for _, entry := range result {
		seen[entry.ID] = true
	}

	for _, entry := range incoming {
		switch mode {
		case agent.CollisionKeepAll:
			result = append(result, entry)
		case agent.CollisionLastWins:
			if seen[entry.ID] {
				for i := range result {
					if result[i].ID == entry.ID {
						result = append(result[:i], result[i+1:]...)
						break
					}
				}
			}
			seen[entry.ID] = true
			result = append(result, entry)
		default: // CollisionFirstWins
			if seen[entry.ID] {
				continue
			}
			seen[entry.ID] = true
			result = append(result, entry)
		}
	}
	return result
}

func filterEntries(entries []agent.SkillEntry, view ScopeView, source SourceFilter) []agent.SkillEntry {
	out := make([]agent.SkillEntry, 0, len(entries))
	for _, entry := range entries {
		if view == ViewProject && entry.Scope != domain.ScopeLocal && entry.Scope != domain.ScopeRepository {
			continue
		}
		switch source {
		case SourceSkills:
			if entry.Source == domain.EntrySourcePlugin {
				continue
			}
		case SourcePlugins:
			if entry.Source != domain.EntrySourcePlugin {
				continue
			}
		}
		out = append(out, entry)
	}
	return out
}

func loadCopyDeployments(manifestPath string) map[string]string {
	if strings.TrimSpace(manifestPath) == "" {
		return nil
	}
	var m domain.DeploymentManifest
	if err := platform.LoadJSON(manifestPath, &m); err != nil || len(m.Records) == 0 {
		return nil
	}
	out := make(map[string]string, len(m.Records))
	for _, rec := range m.Records {
		if domain.NormalizeInstallMode(rec.Mode) != domain.InstallModeCopy || rec.Path == "" {
			continue
		}
		storage := strings.TrimSpace(rec.SkillStorage)
		if storage == "" {
			storage = strings.TrimSpace(rec.SkillName)
		}
		if storage == "" {
			continue
		}
		out[canonicalOrClean(rec.Path)] = storage
	}
	return out
}

func libraryStorageName(canonicalTarget, canonicalLib string) string {
	if canonicalLib == "" || canonicalTarget == "" || !isWithinDir(canonicalTarget, canonicalLib) {
		return ""
	}
	rel, err := filepath.Rel(canonicalLib, canonicalTarget)
	if err != nil || rel == "." || rel == "" || strings.HasPrefix(rel, "..") {
		return ""
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) == 0 || parts[0] == "" || parts[0] == "." || parts[0] == ".." {
		return ""
	}
	return parts[0]
}

func toEffectiveSkill(entry agent.SkillEntry, canonicalLib string, copyStorageByPath map[string]string) domain.EffectiveSkill {
	var whenToUse string
	if entry.WhenToUse != nil {
		whenToUse = *entry.WhenToUse
	}
	var promptPath string
	if entry.PromptPath != nil {
		promptPath = *entry.PromptPath
	}
	var plugin *domain.PluginBadge
	if entry.Root != nil && entry.Root.Plugin != nil {
		cp := *entry.Root.Plugin
		plugin = &cp
	}

	managed := false
	skillStorage := ""
	if entry.Source == domain.EntrySourceFilesystem {
		target := entry.Dir
		if target == "" {
			target = entry.File
		}
		if target != "" {
			canonTarget := canonicalOrClean(target)
			if canonicalLib != "" && isWithinDir(canonTarget, canonicalLib) {
				managed = true
				skillStorage = libraryStorageName(canonTarget, canonicalLib)
			} else if len(copyStorageByPath) > 0 {
				if st, ok := copyStorageByPath[canonTarget]; ok && st != "" {
					managed = true
					skillStorage = st
				}
			}
		}
	}

	var rootPath string
	if entry.Root != nil {
		rootPath = entry.Root.Path
	}

	return domain.EffectiveSkill{
		ID:           entry.ID,
		Name:         entry.Name,
		Description:  entry.Description,
		WhenToUse:    whenToUse,
		File:         entry.File,
		Dir:          entry.Dir,
		RootPath:     rootPath,
		Scope:        entry.Scope,
		Visibility:   entry.Visibility,
		Source:       entry.Source,
		Plugin:       plugin,
		Managed:      managed,
		SkillStorage: skillStorage,
		PromptPath:   promptPath,
	}
}

func isWithinDir(path, root string) bool {
	return platform.IsPathWithin(root, path)
}
