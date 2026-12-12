package agent

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/what1f/kitter/internal/domain"
)

// ExpandPath expands ${env:NAME}, ${env:NAME:-default}, leading ~ / ~/, and
// resolves relative results against base.
func ExpandPath(template, home, base string) string {
	return ExpandPathWith(template, home, base, func(name string) (string, bool) {
		val, ok := os.LookupEnv(name)
		if !ok || val == "" {
			return "", false
		}
		return val, true
	})
}

// ExpandPathWith expands a path template using a custom environment lookup.
func ExpandPathWith(template, home, base string, env func(string) (string, bool)) string {
	var b strings.Builder
	rest := template
	for {
		start := strings.Index(rest, "${env:")
		if start < 0 {
			break
		}
		end := strings.IndexByte(rest[start:], '}')
		if end < 0 {
			break
		}
		b.WriteString(rest[:start])
		body := rest[start+len("${env:") : start+end]
		name, def, hasDef := strings.Cut(body, ":-")
		if val, ok := env(name); ok && val != "" {
			b.WriteString(val)
		} else if hasDef {
			b.WriteString(def)
		}
		rest = rest[start+end+1:]
	}
	b.WriteString(rest)
	expanded := b.String()

	var p string
	switch {
	case expanded == "~":
		p = home
	case strings.HasPrefix(expanded, "~/"):
		p = filepath.Join(home, expanded[2:])
	default:
		p = expanded
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(base, p))
}

// WalkUp returns directories from cwd up to repoRoot (or filesystem root),
// inclusive. Returns an empty slice when isGlobal is true.
func WalkUp(cwd, repoRoot string, isGlobal bool) []string {
	if isGlobal || cwd == "" {
		return []string{}
	}
	var out []string
	cur := filepath.Clean(cwd)
	bound := ""
	if repoRoot != "" {
		bound = filepath.Clean(repoRoot)
	}
	for {
		out = append(out, cur)
		if bound != "" && cur == bound {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return out
}

// FindRepoRoot walks ancestors of dir looking for a .git directory or file.
func FindRepoRoot(dir string) string {
	if dir == "" {
		return ""
	}
	cur := filepath.Clean(dir)
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

// ExpandRoots expands declarative RootsDecl into concrete RootSpecs.
func ExpandRoots(decl *RootsDecl, ctx HostContext) []domain.RootSpec {
	if decl == nil {
		return []domain.RootSpec{}
	}
	roots := make([]domain.RootSpec, 0)
	for _, dir := range WalkUp(ctx.Cwd, ctx.RepoRoot, ctx.IsGlobal) {
		for _, rel := range decl.Project {
			roots = append(roots, domain.RootSpec{
				Path:  filepath.Join(dir, rel),
				Scope: domain.ScopeRepository,
			})
		}
	}
	for _, tmpl := range decl.User {
		roots = append(roots, domain.RootSpec{
			Path:  ExpandPathWith(tmpl, ctx.Home, ctx.Home, ctx.lookupEnv),
			Scope: domain.ScopeUser,
		})
	}
	if decl.EnvPaths != "" {
		for _, p := range ctx.EnvPaths(decl.EnvPaths) {
			roots = append(roots, domain.RootSpec{
				Path:   p,
				Scope:  domain.ScopeUser,
				Layout: "rootMarkdown",
			})
		}
	}
	return roots
}

// XMLEscape escapes XML special characters in text.
func XMLEscape(s string) string {
	return strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	).Replace(s)
}

// TruncateChars truncates s to at most limit Unicode code points with a trailing "…".
func TruncateChars(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	if limit <= 1 {
		return "…"
	}
	runes := []rune(s)
	return string(runes[:limit-1]) + "…"
}

// WildcardMatch performs case-sensitive '*' wildcard matching.
func WildcardMatch(pattern, value string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == value
	}
	rest := value
	for i, part := range parts {
		if part == "" {
			continue
		}
		pos := strings.Index(rest, part)
		if pos < 0 {
			return false
		}
		if i == 0 && !strings.HasPrefix(pattern, "*") && pos != 0 {
			return false
		}
		rest = rest[pos+len(part):]
	}
	return strings.HasSuffix(pattern, "*") || rest == ""
}

// NormalizeJSONC strips // and /* */ comments and trailing commas from JSONC text.
func NormalizeJSONC(content string) string {
	runes := []rune(content)
	var stripped strings.Builder
	stripped.Grow(len(content))
	inString, escaped, lineComment, blockComment := false, false, false, false
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		if lineComment {
			if ch == '\n' {
				lineComment = false
				stripped.WriteRune(ch)
			}
			continue
		}
		if blockComment {
			if ch == '*' && i+1 < len(runes) && runes[i+1] == '/' {
				i++
				blockComment = false
			}
			continue
		}
		if inString {
			stripped.WriteRune(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			stripped.WriteRune(ch)
		} else if ch == '/' && i+1 < len(runes) && runes[i+1] == '/' {
			i++
			lineComment = true
		} else if ch == '/' && i+1 < len(runes) && runes[i+1] == '*' {
			i++
			blockComment = true
		} else {
			stripped.WriteRune(ch)
		}
	}

	sRunes := []rune(stripped.String())
	var out strings.Builder
	out.Grow(len(sRunes))
	inString, escaped = false, false
	for i := 0; i < len(sRunes); i++ {
		ch := sRunes[i]
		if inString {
			out.WriteRune(ch)
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inString = false
			}
			continue
		}
		if ch == '"' {
			inString = true
			out.WriteRune(ch)
			continue
		}
		if ch == ',' {
			next := i + 1
			for next < len(sRunes) && unicode.IsSpace(sRunes[next]) {
				next++
			}
			if next < len(sRunes) && (sRunes[next] == '}' || sRunes[next] == ']') {
				continue
			}
		}
		out.WriteRune(ch)
	}
	return out.String()
}
