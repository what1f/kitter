package effective

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/platform"
)

type ignoreRule struct {
	baseDir  string
	pattern  string
	negated  bool
	dirOnly  bool
	anchored bool
}

type ignoreMatcher struct {
	rules []ignoreRule
}

func newIgnoreMatcher(rootPath string) *ignoreMatcher {
	m := &ignoreMatcher{}
	absRoot, err := filepath.Abs(rootPath)
	if err != nil {
		absRoot = filepath.Clean(rootPath)
	}

	repoRoot, hasRepo := platform.FindRepoRoot(absRoot)

	// Collect ancestor directories from highest (repoRoot or fs root) down to absRoot's parent.
	var ancestors []string
	cur := filepath.Dir(absRoot)
	for cur != "" {
		ancestors = append(ancestors, cur)
		if hasRepo && platform.SamePath(cur, repoRoot) {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}

	// Load .git/info/exclude first (lowest precedence).
	if hasRepo {
		m.loadFile(repoRoot, filepath.Join(repoRoot, ".git", "info", "exclude"))
	}

	// Load ancestor ignore files from outermost to innermost.
	for i := len(ancestors) - 1; i >= 0; i-- {
		dir := ancestors[i]
		m.loadDir(dir)
	}
	return m
}

func (m *ignoreMatcher) cloneWithDir(dir string) *ignoreMatcher {
	next := &ignoreMatcher{
		rules: make([]ignoreRule, len(m.rules)),
	}
	copy(next.rules, m.rules)
	next.loadDir(dir)
	return next
}

func (m *ignoreMatcher) loadDir(dir string) {
	m.loadFile(dir, filepath.Join(dir, ".gitignore"))
	m.loadFile(dir, filepath.Join(dir, ".ignore"))
}

func (m *ignoreMatcher) loadFile(baseDir, filePath string) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return
	}
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if rule, ok := parseIgnoreRule(baseDir, line); ok {
			m.rules = append(m.rules, rule)
		}
	}
}

func parseIgnoreRule(baseDir, line string) (ignoreRule, bool) {
	trimmed := trimUnescapedTrailingSpaces(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return ignoreRule{}, false
	}

	negated := false
	if strings.HasPrefix(trimmed, "!") {
		negated = true
		trimmed = trimmed[1:]
	} else if strings.HasPrefix(trimmed, `\#`) || strings.HasPrefix(trimmed, `\!`) {
		trimmed = trimmed[1:]
	}
	if trimmed == "" {
		return ignoreRule{}, false
	}

	dirOnly := false
	if strings.HasSuffix(trimmed, "/") {
		dirOnly = true
		trimmed = strings.TrimRight(trimmed, "/")
	}
	if trimmed == "" {
		return ignoreRule{}, false
	}

	anchored := false
	if strings.HasPrefix(trimmed, "/") {
		anchored = true
		trimmed = strings.TrimLeft(trimmed, "/")
	} else if strings.Contains(trimmed, "/") {
		anchored = true
	}
	if trimmed == "" {
		return ignoreRule{}, false
	}

	return ignoreRule{
		baseDir:  filepath.Clean(baseDir),
		pattern:  trimmed,
		negated:  negated,
		dirOnly:  dirOnly,
		anchored: anchored,
	}, true
}

func trimUnescapedTrailingSpaces(s string) string {
	end := len(s)
	for end > 0 && s[end-1] == ' ' {
		if end >= 2 && s[end-2] == '\\' {
			return s[:end-2] + " "
		}
		end--
	}
	return s[:end]
}

func (m *ignoreMatcher) isIgnored(fullPath string, isDir bool) bool {
	if m == nil || len(m.rules) == 0 {
		return false
	}
	cleanPath := filepath.Clean(fullPath)
	ignored := false
	for _, r := range m.rules {
		if r.dirOnly && !isDir {
			continue
		}
		rel, err := filepath.Rel(r.baseDir, cleanPath)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		relSlash := filepath.ToSlash(rel)
		if matchIgnoreRule(r, relSlash) {
			ignored = !r.negated
		}
	}
	return ignored
}

func matchIgnoreRule(r ignoreRule, relSlash string) bool {
	if !r.anchored {
		base := relSlash
		if idx := strings.LastIndexByte(relSlash, '/'); idx >= 0 {
			base = relSlash[idx+1:]
		}
		if globMatch(r.pattern, base) {
			return true
		}
		return globMatch(r.pattern, relSlash)
	}
	return globMatch(r.pattern, relSlash)
}

// globMatch matches slash-separated paths against gitignore globs including **, *, ?, and [...].
func globMatch(pattern, target string) bool {
	return globMatchParts(strings.Split(pattern, "/"), strings.Split(target, "/"))
}

func globMatchParts(patParts, tgtParts []string) bool {
	if len(patParts) == 0 {
		return len(tgtParts) == 0
	}
	if patParts[0] == "**" {
		// ** matches zero or more path segments.
		if globMatchParts(patParts[1:], tgtParts) {
			return true
		}
		if len(tgtParts) > 0 {
			return globMatchParts(patParts, tgtParts[1:])
		}
		return false
	}
	if len(tgtParts) == 0 {
		return false
	}
	ok, err := filepath.Match(patParts[0], tgtParts[0])
	if err != nil || !ok {
		return false
	}
	return globMatchParts(patParts[1:], tgtParts[1:])
}
