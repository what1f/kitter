package source

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// ScannedSkill describes one candidate skill discovered in a local folder, Git repo, or plugin.
type ScannedSkill struct {
	Name        string
	Description string
	Path        string
}

// ImportSummary reports how many skills were imported vs already present.
type ImportSummary struct {
	Added   int
	Skipped int
}

// ScanOriginKind classifies the source of a SkillScan.
type ScanOriginKind string

const (
	ScanOriginLocal  ScanOriginKind = "local"
	ScanOriginGit    ScanOriginKind = "git"
	ScanOriginNpx    ScanOriginKind = "npx"
	ScanOriginClaude ScanOriginKind = "claude"
)

type scanOrigin struct {
	kind       ScanOriginKind
	repository string
	subdir     *string
	plugin     string
	root       string
	label      string
}

// SkillScan holds discovered skills from a scan and any temporary checkout directory.
// Call Close when finished importing to clean up temporary files.
type SkillScan struct {
	origin     scanOrigin
	skills     []ScannedSkill
	gitSources map[string]domain.RemoteSkill
	tempDir    string
}

// Close removes any temporary checkout directory owned by this scan.
func (s *SkillScan) Close() error {
	if s == nil || s.tempDir == "" {
		return nil
	}
	dir := s.tempDir
	s.tempDir = ""
	return os.RemoveAll(dir)
}

// Skills returns the discovered skills in sorted order.
func (s *SkillScan) Skills() []ScannedSkill {
	out := make([]ScannedSkill, len(s.skills))
	copy(out, s.skills)
	return out
}

// SourceLabel returns a human-readable source identifier.
func (s *SkillScan) SourceLabel() string {
	switch s.origin.kind {
	case ScanOriginGit, ScanOriginNpx:
		return s.origin.repository
	case ScanOriginClaude:
		return s.origin.plugin
	case ScanOriginLocal:
		return s.origin.label
	default:
		return ""
	}
}

// SkillSource returns the canonical domain.SkillSource represented by this scan.
func (s *SkillScan) SkillSource() domain.SkillSource {
	switch s.origin.kind {
	case ScanOriginGit:
		return domain.SkillSource{
			Type:       domain.OriginGit,
			Repository: s.origin.repository,
			Subdir:     s.origin.subdir,
		}
	case ScanOriginNpx:
		return domain.SkillSource{
			Type:       domain.OriginNpx,
			Repository: s.origin.repository,
		}
	case ScanOriginClaude:
		return domain.SkillSource{
			Type:   domain.OriginClaudeMarketplace,
			Plugin: s.origin.plugin,
		}
	case ScanOriginLocal:
		return domain.SkillSource{
			Type: domain.OriginLocal,
			Path: s.origin.root,
		}
	default:
		return domain.SkillSource{Type: domain.OriginUnknown}
	}
}

// SourceKey returns the canonical source key for this scan.
func (s *SkillScan) SourceKey() string {
	return s.SkillSource().Key()
}

// DefaultGroupName suggests a group name derived from the source.
func (s *SkillScan) DefaultGroupName() string {
	return s.SkillSource().DefaultLabel()
}

// ImportAll imports every skill discovered in this scan.
func (s *SkillScan) ImportAll(lib *library.Library, groupName string, mode domain.LocalInstallMode) (ImportSummary, error) {
	selected := make([]string, len(s.skills))
	for i, sk := range s.skills {
		selected[i] = sk.Name
	}
	return s.ImportSelected(lib, selected, groupName, mode)
}

// Import imports the chosen skill names, or every discovered skill when selected is empty.
func (s *SkillScan) Import(lib *library.Library, selected []string, groupName string, mode domain.LocalInstallMode) (ImportSummary, error) {
	if len(selected) == 0 {
		return s.ImportAll(lib, groupName, mode)
	}
	return s.ImportSelected(lib, selected, groupName, mode)
}

// ImportSelected imports the chosen skill names into lib. mode applies only to
// local folder scans (Link vs Tracked Copy). Already-imported identities are skipped.
func (s *SkillScan) ImportSelected(
	lib *library.Library,
	selected []string,
	groupName string,
	mode domain.LocalInstallMode,
) (ImportSummary, error) {
	if len(selected) == 0 {
		return ImportSummary{}, fmt.Errorf("%s: %w", i18n.T("errors.skill_selection_required"), domain.ErrInvalidArgument)
	}
	if mode == "" {
		mode = domain.LocalInstallLink
	}
	selSet := make(map[string]bool, len(selected))
	for _, name := range selected {
		selSet[name] = true
	}

	discovered := make([]string, len(s.skills))
	for i, sk := range s.skills {
		discovered[i] = sk.Name
	}

	trimmedGroup := strings.TrimSpace(groupName)
	var groupID *string
	var addedNames []string
	var summary ImportSummary

	for _, sk := range s.skills {
		if !selSet[sk.Name] {
			continue
		}
		origin := s.buildSkillOrigin(sk, mode)
		identity := origin.IdentityKey(sk.Name)
		if lib.ContainsIdentity(identity) {
			summary.Skipped++
			continue
		}
		if groupID == nil && trimmedGroup != "" {
			gid, err := lib.EnsureGroup(trimmedGroup)
			if err != nil {
				return summary, err
			}
			groupID = &gid
		}

		rec := domain.SkillRecord{
			Name:        sk.Name,
			Description: sk.Description,
			Origin:      origin,
			GroupID:     groupID,
		}
		imported, err := lib.Import(sk.Path, rec)
		if err != nil {
			return summary, err
		}
		if remote, ok := s.gitSources[sk.Name]; ok {
			if remote.Hash == "" {
				if h, err := hashDirExcludingGit(sk.Path); err == nil {
					remote.Hash = h
				}
			}
			if err := lib.SetRemoteSkillSource(imported.IdentityKey(), remote); err != nil {
				return summary, err
			}
		}
		addedNames = append(addedNames, sk.Name)
		summary.Added++
	}

	if err := lib.RecordSource(s.SkillSource(), discovered, addedNames); err != nil {
		return summary, err
	}
	return summary, nil
}

func (s *SkillScan) buildSkillOrigin(sk ScannedSkill, mode domain.LocalInstallMode) domain.SkillOrigin {
	switch s.origin.kind {
	case ScanOriginGit:
		var subdir *string
		if remote, ok := s.gitSources[sk.Name]; ok && remote.Subdir != "" {
			v := remote.Subdir
			subdir = &v
		} else if s.origin.subdir != nil {
			v := *s.origin.subdir
			subdir = &v
		}
		return domain.SkillOrigin{
			Type:       domain.OriginGit,
			Repository: s.origin.repository,
			Subdir:     subdir,
		}
	case ScanOriginNpx:
		return domain.SkillOrigin{
			Type:       domain.OriginNpx,
			Repository: s.origin.repository,
			Skill:      sk.Name,
		}
	case ScanOriginClaude:
		return domain.SkillOrigin{
			Type:   domain.OriginClaudeMarketplace,
			Plugin: s.origin.plugin,
			Skill:  sk.Name,
		}
	case ScanOriginLocal:
		return domain.SkillOrigin{
			Type:        domain.OriginLocal,
			Path:        sk.Path,
			SourceRoot:  s.origin.root,
			InstallMode: mode,
		}
	default:
		return domain.SkillOrigin{Type: domain.OriginUnknown}
	}
}

// ScanLocal walks root (skipping hidden directories at depth > 0) and collects
// every folder containing a SKILL.md manifest.
func ScanLocal(root string) (*SkillScan, error) {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.folder_required"), domain.ErrInvalidArgument)
	}
	canonicalRoot := platform.NormalizePath(root)

	dirSet := make(map[string]bool)
	err = filepath.WalkDir(canonicalRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("%s: %w", i18n.T("errors.folder_read_failed", "path", canonicalRoot), walkErr)
		}
		if path != canonicalRoot && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() && d.Name() == "SKILL.md" {
			dirSet[filepath.Dir(path)] = true
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	dirs := make([]string, 0, len(dirSet))
	for d := range dirSet {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)

	skills := make([]ScannedSkill, 0, len(dirs))
	seenNames := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		name, desc, err := library.ReadFrontmatter(filepath.Join(dir, "SKILL.md"))
		if err != nil {
			return nil, err
		}
		if name == "" {
			name = filepath.Base(dir)
		}
		if name == "" || name == "." || name == string(filepath.Separator) {
			return nil, fmt.Errorf("%s: %w", i18n.T("errors.skill_name_unreadable"), domain.ErrInvalidArgument)
		}
		if seenNames[name] {
			return nil, fmt.Errorf("%s: %w", i18n.T("errors.skill_name_conflict", "name", name), domain.ErrAlreadyExists)
		}
		seenNames[name] = true
		skills = append(skills, ScannedSkill{
			Name:        name,
			Description: desc,
			Path:        dir,
		})
	}
	if len(skills) == 0 {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.folder_empty"), domain.ErrNotFound)
	}
	sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })

	return &SkillScan{
		origin: scanOrigin{
			kind:  ScanOriginLocal,
			root:  canonicalRoot,
			label: canonicalRoot,
		},
		skills: skills,
	}, nil
}

// ImportLocal scans root and imports selected skills (or all skills when selected is empty).
func ImportLocal(
	lib *library.Library,
	root string,
	selected []string,
	groupName string,
	mode domain.LocalInstallMode,
) (ImportSummary, error) {
	scan, err := ScanLocal(root)
	if err != nil {
		return ImportSummary{}, err
	}
	defer scan.Close()
	if len(selected) == 0 {
		return scan.ImportAll(lib, groupName, mode)
	}
	return scan.ImportSelected(lib, selected, groupName, mode)
}
