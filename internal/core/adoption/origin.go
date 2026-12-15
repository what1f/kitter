package adoption

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

func classifyReferenceKind(entryPath string, isLink, isPlugin bool) domain.ReferenceKind {
	switch {
	case isPlugin:
		return domain.ReferencePlugin
	case isLink:
		return domain.ReferenceLink
	case installationKey(entryPath) != filepath.Clean(entryPath):
		return domain.ReferenceAlias
	default:
		return domain.ReferenceDirect
	}
}

func installationKey(entryPath string) string {
	clean := filepath.Clean(entryPath)
	parent := filepath.Dir(clean)
	if realParent, err := filepath.EvalSymlinks(parent); err == nil {
		return filepath.Clean(filepath.Join(realParent, filepath.Base(clean)))
	}
	return clean
}

func (st *scanState) detectOrigin(entryPath, source, name string) domain.SkillOrigin {
	if orig, ok := st.npxOrigin(entryPath, name); ok {
		return orig
	}
	if orig, ok := st.npxOrigin(source, name); ok {
		return orig
	}
	return domain.SkillOrigin{
		Type:        domain.OriginLocal,
		Path:        source,
		InstallMode: domain.LocalInstallLink,
	}
}

func (st *scanState) npxOrigin(p, name string) (domain.SkillOrigin, bool) {
	if filepath.Base(filepath.Dir(p)) != "skills" {
		return domain.SkillOrigin{}, false
	}
	installName := filepath.Base(p)
	cur := filepath.Dir(p)
	for {
		for _, lockPath := range []string{
			filepath.Join(cur, "skills-lock.json"),
			filepath.Join(cur, ".agents", ".skill-lock.json"),
		} {
			lock := st.readLockJSON(lockPath)
			skillsObj, _ := lock["skills"].(map[string]any)
			if skillsObj == nil {
				continue
			}
			rawEntry, ok := skillsObj[installName].(map[string]any)
			if !ok {
				rawEntry, ok = skillsObj[name].(map[string]any)
			}
			if !ok {
				continue
			}
			srcType, _ := rawEntry["sourceType"].(string)
			if srcType == "local" || srcType == "node_modules" {
				continue
			}
			repo, _ := rawEntry["source"].(string)
			if repo == "" {
				repo, _ = rawEntry["sourceUrl"].(string)
			}
			if repo == "" {
				continue
			}
			hash, _ := rawEntry["skillFolderHash"].(string)
			if hash == "" {
				hash, _ = rawEntry["computedHash"].(string)
			}
			return domain.SkillOrigin{
				Type:       domain.OriginNpx,
				Repository: repo,
				Skill:      name,
				SourceHash: hash,
			}, true
		}
		if platform.SamePath(cur, st.home) {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return domain.SkillOrigin{}, false
}

func (st *scanState) readLockJSON(path string) map[string]any {
	if cached, ok := st.locks[path]; ok {
		return cached
	}
	data, err := os.ReadFile(path)
	if err != nil {
		st.locks[path] = nil
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		st.locks[path] = nil
		return nil
	}
	st.locks[path] = m
	return m
}

func detectGitOrigin(ctx context.Context, source string, rules *Rules) (domain.SkillOrigin, bool) {
	repoRoot, ok := platform.FindRepoRoot(source)
	if !ok {
		return domain.SkillOrigin{}, false
	}
	rel, err := filepath.Rel(repoRoot, source)
	if err != nil {
		return domain.SkillOrigin{}, false
	}
	// The consuming project's git remote is not the upstream of installed skills under an agent dir.
	for _, comp := range pathComponents(rel) {
		if rules.IsAgentTopDir(comp) {
			return domain.SkillOrigin{}, false
		}
	}
	res, err := platform.RunCommandWithEnv(ctx, repoRoot, 0, []string{"GIT_OPTIONAL_LOCKS=0"}, "git", "config", "--get", "remote.origin.url")
	if err != nil {
		return domain.SkillOrigin{}, false
	}
	repo := res.StdoutString()
	if repo == "" {
		return domain.SkillOrigin{}, false
	}
	var subdir *string
	if rel != "" && rel != "." {
		s := filepath.ToSlash(rel)
		subdir = &s
	}
	return domain.SkillOrigin{
		Type:       domain.OriginGit,
		Repository: repo,
		Subdir:     subdir,
	}, true
}

func readSkillMarker(path string) (string, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", "", errors.New("missing frontmatter")
	}
	var header []string
	closed := false
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			closed = true
			break
		}
		header = append(header, line)
	}
	if !closed {
		return "", "", errors.New("unclosed frontmatter")
	}
	var meta struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if err := yaml.Unmarshal([]byte(strings.Join(header, "\n")), &meta); err != nil {
		return "", "", err
	}
	name := strings.TrimSpace(meta.Name)
	if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return "", "", fmt.Errorf("invalid skill name %q", meta.Name)
	}
	return name, meta.Description, nil
}

func markerHash(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum), nil
}

func canonicalDir(p string) (string, error) {
	realPath, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(realPath)
	if err != nil || !info.IsDir() {
		return "", errors.New("not a directory")
	}
	return filepath.Clean(realPath), nil
}

func hasRefPath(refs []domain.SkillReference, p string) bool {
	for _, r := range refs {
		if r.Path == p {
			return true
		}
	}
	return false
}

func dedupSortedStrings(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	sort.Strings(items)
	out := items[:0]
	for _, s := range items {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}
