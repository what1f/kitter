package source

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

const (
	containerScanDepth = 3
	fallbackScanDepth  = 5
)

var gitSkipDirs = map[string]bool{
	"node_modules": true,
	".git":         true,
	"dist":         true,
	"build":        true,
	"__pycache__":  true,
}

// DiscoveredGitSkill pairs a discovered skill directory with its remote locator.
type DiscoveredGitSkill struct {
	Skill  ScannedSkill
	Remote domain.RemoteSkill
}

// ScanGit clones a Git repository (local path or remote URL/shorthand) into a
// temporary checkout and scans it for skills. Callers must call scan.Close().
func ScanGit(ctx context.Context, input string, agentReg *agent.Registry) (*SkillScan, error) {
	return scanViaGit(ctx, input, ScanOriginGit, agentReg)
}

// ScanNpx normalizes a skills.sh / GitHub / `npx skills add` source and scans
// its skills via git checkout. Callers must call scan.Close().
func ScanNpx(ctx context.Context, input string, agentReg *agent.Registry) (*SkillScan, error) {
	normalized, err := NormalizeNpxSource(input)
	if err != nil {
		return nil, err
	}
	return scanViaGit(ctx, normalized, ScanOriginNpx, agentReg)
}

func scanViaGit(ctx context.Context, input string, kind ScanOriginKind, agentReg *agent.Registry) (*SkillScan, error) {
	target, err := ParseGitTarget(input)
	if err != nil {
		return nil, err
	}
	tempDir, err := os.MkdirTemp("", "kitter-git-*")
	if err != nil {
		return nil, err
	}
	checkout := filepath.Join(tempDir, "repo")
	commit, err := CheckoutGit(ctx, target.Source, checkout)
	if err != nil {
		_ = os.RemoveAll(tempDir)
		return nil, err
	}
	target.Source.Commit = commit

	if target.blobPath != "" {
		resolvedSubdir, blobErr := resolveBlobSubdir(checkout, target.blobPath)
		if blobErr != nil {
			_ = os.RemoveAll(tempDir)
			return nil, blobErr
		}
		target.Source.Subdir = resolvedSubdir
	}

	discovered, err := DiscoverGitSkills(checkout, target.Source, target.Skill, agentReg)
	if err != nil {
		_ = os.RemoveAll(tempDir)
		return nil, err
	}
	if len(discovered) == 0 {
		_ = os.RemoveAll(tempDir)
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.source_address_empty"), domain.ErrNotFound)
	}

	skills := make([]ScannedSkill, 0, len(discovered))
	gitSources := make(map[string]domain.RemoteSkill, len(discovered))
	for _, item := range discovered {
		skills = append(skills, item.Skill)
		gitSources[item.Skill.Name] = item.Remote
	}
	sort.Slice(skills, func(i, j int) bool { return skills[i].Name < skills[j].Name })

	var subdirPtr *string
	if target.Source.Subdir != "" {
		v := target.Source.Subdir
		subdirPtr = &v
	}
	repoLabel := input
	if kind == ScanOriginGit {
		repoLabel = target.Source.Repo
	}
	return &SkillScan{
		origin: scanOrigin{
			kind:       kind,
			repository: repoLabel,
			subdir:     subdirPtr,
		},
		skills:     skills,
		gitSources: gitSources,
		tempDir:    tempDir,
	}, nil
}

// CheckoutGit performs a shallow checkout of src into dest and returns the checked-out commit OID.
func CheckoutGit(ctx context.Context, src domain.RemoteSkill, dest string) (string, error) {
	baseArgs := []string{"-c", "core.longpaths=true", "-c", "advice.detachedHead=false"}
	if src.Ref != "" && isGitOID(src.Ref) {
		if err := os.MkdirAll(dest, 0o755); err != nil {
			return "", err
		}
		initStep := []string{"init"}
		if len(src.Ref) == 64 {
			initStep = []string{"init", "--object-format=sha256"}
		}
		steps := [][]string{
			initStep,
			{"remote", "add", "origin", src.Repo},
			{"fetch", "--depth=1", "--no-tags", "--", "origin", src.Ref},
			{"checkout", "--detach", "FETCH_HEAD"},
		}
		for _, step := range steps {
			args := append(append([]string(nil), baseArgs...), "-C", dest)
			args = append(args, step...)
			if _, err := platform.RunGit(ctx, "", args...); err != nil {
				return "", err
			}
		}
	} else {
		args := append(append([]string(nil), baseArgs...), "clone", "--depth=1", "--no-tags")
		if src.Ref != "" {
			args = append(args, "--branch", src.Ref)
		}
		args = append(args, "--", src.Repo, dest)
		if _, err := platform.RunGit(ctx, "", args...); err != nil {
			return "", err
		}
	}

	res, err := platform.RunGit(ctx, dest, "rev-parse", "HEAD")
	if err != nil {
		return "", nil
	}
	return res.StdoutString(), nil
}

// DiscoverGitSkills locates skills within a checked-out git repository, scanning
// standard containers, agent plugin project dirs (from agentReg), plugin manifests,
// and a bounded fallback walk.
func DiscoverGitSkills(
	checkout string,
	src domain.RemoteSkill,
	skillFilter string,
	agentReg *agent.Registry,
) ([]DiscoveredGitSkill, error) {
	subpath := strings.Trim(strings.TrimSpace(src.Subdir), "/")
	if subpath != "" && !isSafeRelativePath(subpath) {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
	}
	searchRoot := checkout
	if subpath != "" {
		searchRoot = filepath.Join(checkout, filepath.FromSlash(subpath))
	}

	d := &gitDiscovery{
		names: make(map[string]bool),
		paths: make(map[string]bool),
	}
	addedRoot, err := d.add(searchRoot)
	if err != nil {
		return nil, err
	}
	if !addedRoot {
		if err := d.walk(searchRoot, 1, 1); err != nil {
			return nil, err
		}
		for _, dir := range containerDirs(searchRoot, agentReg) {
			if err := d.walk(dir, containerScanDepth, 1); err != nil {
				return nil, err
			}
		}
		for _, dir := range pluginManifestSkillDirs(searchRoot) {
			if err := d.walk(dir, 1, 1); err != nil {
				return nil, err
			}
		}
		if len(d.skills) == 0 {
			if err := d.walkAll(searchRoot, 0); err != nil {
				return nil, err
			}
		}
	}

	var out []DiscoveredGitSkill
	for _, sk := range d.skills {
		if skillFilter != "" && !strings.EqualFold(sk.Name, skillFilter) {
			continue
		}
		rel, err := filepath.Rel(checkout, sk.Path)
		if err != nil {
			return nil, err
		}
		relSlash := filepath.ToSlash(rel)
		if relSlash == "." {
			relSlash = ""
		}
		out = append(out, DiscoveredGitSkill{
			Skill: sk,
			Remote: domain.RemoteSkill{
				Repo:   src.Repo,
				Ref:    src.Ref,
				Subdir: relSlash,
				Commit: src.Commit,
			},
		})
	}
	return out, nil
}

type gitDiscovery struct {
	skills []ScannedSkill
	names  map[string]bool
	paths  map[string]bool
}

func (d *gitDiscovery) add(dir string) (bool, error) {
	marker := filepath.Join(dir, "SKILL.md")
	info, err := os.Stat(marker)
	if err != nil || !info.Mode().IsRegular() {
		return false, nil
	}
	cleanDir := filepath.Clean(dir)
	if d.paths[cleanDir] {
		return true, nil
	}
	d.paths[cleanDir] = true

	name, desc, err := library.ReadFrontmatter(marker)
	if err != nil {
		return false, err
	}
	if name == "" {
		name = filepath.Base(cleanDir)
	}
	if name == "" || name == "." || name == string(filepath.Separator) {
		return false, fmt.Errorf("%s: %w", i18n.T("errors.skill_name_unreadable"), domain.ErrInvalidArgument)
	}
	if !d.names[name] {
		d.names[name] = true
		d.skills = append(d.skills, ScannedSkill{
			Name:        name,
			Description: desc,
			Path:        cleanDir,
		})
	}
	return true, nil
}

func (d *gitDiscovery) walk(dir string, maxDepth, depth int) error {
	for _, child := range sortedChildDirs(dir) {
		added, err := d.add(child)
		if err != nil {
			return err
		}
		if added || depth >= maxDepth || gitSkipDirs[filepath.Base(child)] {
			continue
		}
		if err := d.walk(child, maxDepth, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (d *gitDiscovery) walkAll(dir string, depth int) error {
	if depth > fallbackScanDepth {
		return nil
	}
	if _, err := d.add(dir); err != nil {
		return err
	}
	for _, child := range sortedChildDirs(dir) {
		if gitSkipDirs[filepath.Base(child)] {
			continue
		}
		if err := d.walkAll(child, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func containerDirs(searchRoot string, reg *agent.Registry) []string {
	rels := []string{
		"skills",
		"skills/.curated",
		"skills/.experimental",
		"skills/.system",
		".agents/skills",
	}
	seen := make(map[string]bool, len(rels))
	for _, r := range rels {
		seen[r] = true
	}
	if reg != nil {
		for _, def := range reg.AllAgents() {
			if def.Spec.Install == nil || def.Spec.Install.Project.IsHook() {
				continue
			}
			rel := strings.Trim(filepath.ToSlash(def.Spec.Install.Project.Template), "/")
			if rel != "" && isSafeRelativePath(rel) && !seen[rel] {
				seen[rel] = true
				rels = append(rels, rel)
			}
		}
	}
	dirs := make([]string, 0, len(rels))
	for _, rel := range rels {
		dirs = append(dirs, filepath.Join(searchRoot, filepath.FromSlash(rel)))
	}
	return dirs
}

func pluginManifestSkillDirs(root string) []string {
	var dirs []string
	addFromManifest := func(base string, skills []string) {
		for _, s := range skills {
			if rel, ok := safeDotSlashPath(s); ok {
				dirs = append(dirs, filepath.Dir(filepath.Join(base, rel)))
			}
		}
		dirs = append(dirs, filepath.Join(base, "skills"))
	}

	if data, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "marketplace.json")); err == nil {
		var manifest struct {
			Metadata struct {
				PluginRoot string `json:"pluginRoot"`
			} `json:"metadata"`
			Plugins []struct {
				Source string   `json:"source"`
				Skills []string `json:"skills"`
			} `json:"plugins"`
		}
		if json.Unmarshal(data, &manifest) == nil {
			pluginRoot := ""
			validRoot := true
			if manifest.Metadata.PluginRoot != "" {
				var ok bool
				pluginRoot, ok = safeDotSlashPath(manifest.Metadata.PluginRoot)
				validRoot = ok
			}
			if validRoot {
				for _, p := range manifest.Plugins {
					srcRel := ""
					if p.Source != "" {
						var ok bool
						srcRel, ok = safeDotSlashPath(p.Source)
						if !ok {
							continue
						}
					}
					addFromManifest(filepath.Join(root, pluginRoot, srcRel), p.Skills)
				}
			}
		}
	}

	if data, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "plugin.json")); err == nil {
		var plugin struct {
			Skills []string `json:"skills"`
		}
		if json.Unmarshal(data, &plugin) == nil {
			addFromManifest(root, plugin.Skills)
		}
	}
	return dirs
}

func sortedChildDirs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

func resolveBlobSubdir(checkout, blobPath string) (string, error) {
	if !isSafeRelativePath(blobPath) {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
	}
	repoRoot := filepath.Clean(checkout)
	target := filepath.Join(repoRoot, filepath.FromSlash(blobPath))
	fi, err := os.Stat(target)
	if err != nil || !fi.Mode().IsRegular() {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
	}
	probe := filepath.Dir(target)
	for i := 0; i < 256; i++ {
		if mdInfo, err := os.Stat(filepath.Join(probe, "SKILL.md")); err == nil && mdInfo.Mode().IsRegular() {
			rel, relErr := filepath.Rel(repoRoot, probe)
			if relErr != nil || rel == "." {
				return "", nil
			}
			return filepath.ToSlash(rel), nil
		}
		if probe == repoRoot {
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		probe = parent
	}
	return "", fmt.Errorf("%s: %w", i18n.T("errors.repository_skill_missing"), domain.ErrNotFound)
}
