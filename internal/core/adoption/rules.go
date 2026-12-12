package adoption

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

// Rules encapsulates dynamically derived adoption scan boundaries and exclusions.
// All agent-specific paths and ignore directories come strictly from agent.Registry.
type Rules struct {
	home              string
	library           string
	ignoreSeqs        [][]string
	skillRootSuffixes [][]string
	agentDirChildren  map[string][][]string // joined agentDir suffix -> relative skill subpaths
	agentTopDirs      map[string]bool
}

var (
	privacyHomeDirs = []string{
		"Pictures", "Music", "Movies", "Library", ".Trash", "Applications",
	}
	privacyBundleExts = []string{
		".photoslibrary", ".photolibrary", ".musiclibrary", ".imovielibrary", ".app",
	}
	genericHomeCaches = [][]string{
		{".npm"},
		{".cache"},
		{".rustup"},
		{".cargo", "registry"},
		{".cargo", "git"},
		{".pnpm-store"},
		{".bun", "install", "cache"},
	}
	genericSkippedComponents = map[string]bool{
		".git":         true,
		".venv":        true,
		"venv":         true,
		"__pycache__":  true,
		".next":        true,
		".nuxt":        true,
		"node_modules": true,
		"target":       true,
		"build":        true,
		"dist":         true,
		"DerivedData":  true,
		"Caches":       true,
		".Trash":       true,
	}
)

// BuildRules constructs adoption scan rules dynamically from an agent.Registry.
func BuildRules(ctx context.Context, reg *agent.Registry, home, libraryDir string) *Rules {
	if ctx == nil {
		ctx = context.Background()
	}
	r := &Rules{
		home:             platform.NormalizePath(home),
		library:          platform.NormalizePath(libraryDir),
		agentDirChildren: make(map[string][][]string),
		agentTopDirs:     make(map[string]bool),
	}

	// Universal cross-agent skill root (.agents/skills).
	r.addSkillRoot([]string{".agents", "skills"})

	if reg == nil {
		return r
	}

	// 100% of agent plugin/cache ignore rules come from plugins via AllAdoptionIgnoreDirs().
	r.ignoreSeqs = reg.AllAdoptionIgnoreDirs()

	exec := reg.Executor()
	for _, def := range reg.AllAgents() {
		if def.Spec.Install != nil {
			if !def.Spec.Install.Project.IsHook() && def.Spec.Install.Project.Template != "" {
				parts := splitRelSlash(def.Spec.Install.Project.Template)
				if len(parts) >= 2 {
					r.addSkillRoot(parts)
				}
			}
			if globalPath, ok, diag := exec.InstallGlobal(ctx, def, r.home); diag == nil && ok && globalPath != "" {
				if rel, ok := relComponentsUnder(r.home, globalPath); ok && len(rel) >= 2 {
					r.addSkillRoot(rel)
				}
			}
		}
		if def.Spec.Skills != nil && def.Spec.Skills.Roots.Decl != nil {
			for _, tmpl := range def.Spec.Skills.Roots.Decl.Project {
				parts := splitRelSlash(tmpl)
				if len(parts) >= 2 {
					r.addSkillRoot(parts)
				}
			}
		}
	}

	// Wire nested skill roots (e.g. .x/agent/skills) under their top-level agent dir (.x)
	// so skipping .x still visits all declared nested skill roots under it.
	for _, rootSeq := range r.skillRootSuffixes {
		if len(rootSeq) >= 3 {
			topKey := strings.Join(rootSeq[:1], "/")
			if _, isAgentTop := r.agentDirChildren[topKey]; isAgentTop {
				r.appendAgentChild(topKey, rootSeq[1:])
			}
		}
	}

	return r
}

func (r *Rules) addSkillRoot(parts []string) {
	if len(parts) < 2 {
		return
	}
	if !containsSeq(r.skillRootSuffixes, parts) {
		r.skillRootSuffixes = append(r.skillRootSuffixes, append([]string(nil), parts...))
	}
	r.agentTopDirs[parts[0]] = true

	parent := parts[:len(parts)-1]
	if len(parent) == 1 && parent[0] == ".config" {
		// Never treat ~/.config itself as a leaf agent directory to skip.
		return
	}
	parentKey := strings.Join(parent, "/")
	r.appendAgentChild(parentKey, parts[len(parts)-1:])
}

func (r *Rules) appendAgentChild(parentKey string, child []string) {
	existing := r.agentDirChildren[parentKey]
	if !containsSeq(existing, child) {
		r.agentDirChildren[parentKey] = append(existing, append([]string(nil), child...))
	}
}

// IsExcluded reports whether path should be skipped before reading (privacy, library,
// generic caches, or any plugin-declared adoption.ignoreDirs sequence).
func (r *Rules) IsExcluded(path string) bool {
	if r == nil || path == "" {
		return false
	}
	if r.library != "" && isPathPrefix(path, r.library) {
		return true
	}
	if r.MatchesIgnoreDir(path) {
		return true
	}
	if r.isPrivacyExcluded(path) {
		return true
	}
	for _, seq := range genericHomeCaches {
		if isPathPrefix(path, filepath.Join(append([]string{r.home}, seq...)...)) {
			return true
		}
	}
	for _, comp := range pathComponents(path) {
		if genericSkippedComponents[comp] {
			return true
		}
	}
	return false
}

// MatchesIgnoreDir reports whether path matches any plugin-declared adoption.ignoreDirs sequence.
func (r *Rules) MatchesIgnoreDir(path string) bool {
	if r == nil || len(r.ignoreSeqs) == 0 {
		return false
	}
	comps := pathComponents(path)
	for _, seq := range r.ignoreSeqs {
		if hasContiguousSubslice(comps, seq) {
			return true
		}
	}
	return false
}

// IsSkillRoot reports whether path ends with any registered skill root suffix.
func (r *Rules) IsSkillRoot(path string) bool {
	if r == nil {
		return false
	}
	comps := pathComponents(path)
	for _, suffix := range r.skillRootSuffixes {
		if hasSuffixSlice(comps, suffix) {
			return true
		}
	}
	return false
}

// AgentDirSkillSubpaths checks whether path is a known agent container directory
// and returns the relative skill subdirectories to inspect before skipping it.
func (r *Rules) AgentDirSkillSubpaths(path string) ([][]string, bool) {
	if r == nil {
		return nil, false
	}
	comps := pathComponents(path)
	var matched [][]string
	for key, children := range r.agentDirChildren {
		suffix := strings.Split(key, "/")
		if hasSuffixSlice(comps, suffix) {
			for _, child := range children {
				if !containsSeq(matched, child) {
					matched = append(matched, child)
				}
			}
		}
	}
	return matched, len(matched) > 0
}

// IsAgentTopDir reports whether a path component is a known top-level agent dir.
func (r *Rules) IsAgentTopDir(component string) bool {
	if r == nil {
		return false
	}
	return r.agentTopDirs[component]
}

func (r *Rules) isPrivacyExcluded(path string) bool {
	for _, name := range privacyHomeDirs {
		if isPathPrefix(path, filepath.Join(r.home, name)) {
			return true
		}
	}
	for _, comp := range pathComponents(path) {
		lower := strings.ToLower(comp)
		for _, ext := range privacyBundleExts {
			if strings.HasSuffix(lower, ext) {
				return true
			}
		}
	}
	return false
}

func splitRelSlash(tmpl string) []string {
	cleaned := strings.TrimSpace(strings.ReplaceAll(tmpl, `\`, "/"))
	cleaned = strings.TrimPrefix(cleaned, "./")
	if cleaned == "" || strings.HasPrefix(cleaned, "/") || strings.HasPrefix(cleaned, "~") || strings.Contains(cleaned, "${") {
		return nil
	}
	raw := strings.Split(cleaned, "/")
	out := make([]string, 0, len(raw))
	for _, part := range raw {
		if part == "" || part == "." || part == ".." {
			return nil
		}
		out = append(out, part)
	}
	return out
}

func relComponentsUnder(base, target string) ([]string, bool) {
	if base == "" || target == "" {
		return nil, false
	}
	rel, err := filepath.Rel(base, filepath.Clean(target))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return nil, false
		}
	}
	return parts, true
}

func pathComponents(p string) []string {
	cleaned := filepath.ToSlash(filepath.Clean(p))
	raw := strings.Split(cleaned, "/")
	out := make([]string, 0, len(raw))
	for _, part := range raw {
		if part != "" && part != "." {
			out = append(out, part)
		}
	}
	return out
}

func isPathPrefix(path, prefix string) bool {
	if path == "" || prefix == "" {
		return false
	}
	cleanPath := filepath.Clean(path)
	cleanPrefix := filepath.Clean(prefix)
	if runtime.GOOS == "windows" {
		cleanPath = strings.ToLower(cleanPath)
		cleanPrefix = strings.ToLower(cleanPrefix)
	}
	rel, err := filepath.Rel(cleanPrefix, cleanPath)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func hasContiguousSubslice(haystack, needle []string) bool {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return false
	}
	for i := 0; i <= len(haystack)-len(needle); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func hasSuffixSlice(haystack, suffix []string) bool {
	if len(suffix) == 0 || len(suffix) > len(haystack) {
		return false
	}
	offset := len(haystack) - len(suffix)
	for i := range suffix {
		if haystack[offset+i] != suffix[i] {
			return false
		}
	}
	return true
}

func containsSeq(list [][]string, target []string) bool {
	for _, item := range list {
		if len(item) != len(target) {
			continue
		}
		same := true
		for i := range item {
			if item[i] != target[i] {
				same = false
				break
			}
		}
		if same {
			return true
		}
	}
	return false
}
