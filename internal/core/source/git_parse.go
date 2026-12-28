package source

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
)

// GitTarget represents a normalized repository reference plus optional skill filter.
type GitTarget struct {
	Source   domain.RemoteSkill
	Skill    string
	blobPath string
}

// NormalizeNpxSource extracts the target repository/URL from an `npx skills add ...`
// command line or accepts direct URLs / shorthand.
func NormalizeNpxSource(input string) (string, error) {
	val := strings.TrimSpace(input)
	if val == "" {
		return "", fmt.Errorf("%s: %w", i18n.T("errors.source_address_required"), domain.ErrInvalidArgument)
	}
	if strings.HasPrefix(val, "http://") ||
		strings.HasPrefix(val, "https://") ||
		strings.HasPrefix(val, "git@") ||
		strings.HasPrefix(val, "ssh://") ||
		strings.HasPrefix(val, "file://") ||
		filepath.IsAbs(val) {
		return val, nil
	}
	parts := strings.Fields(val)
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "add" {
			return parts[i+1], nil
		}
	}
	for _, p := range parts {
		if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
			return p, nil
		}
	}
	if len(parts) == 1 && (strings.Contains(parts[0], "/") || strings.HasPrefix(parts[0], "github:")) {
		return parts[0], nil
	}
	return "", fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
}

// ParseGitTarget parses Git URLs, local git repo paths, GitHub/GitLab/Bitbucket
// tree URLs, skills.sh pages, github: shorthand, owner/repo[/path|@skill], and #ref[@skill].
func ParseGitTarget(input string) (GitTarget, error) {
	raw := strings.TrimSpace(input)
	if raw == "" || strings.HasPrefix(raw, "-") {
		return GitTarget{}, fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
	}

	base, fragment, hasFrag := strings.Cut(raw, "#")
	var fragRef, fragSkill string
	if hasFrag && fragment != "" {
		if ref, skill, ok := strings.Cut(fragment, "@"); ok {
			fragRef = ref
			fragSkill = skill
		} else {
			fragRef = fragment
		}
	}

	var target GitTarget
	switch {
	case isLocalGitPath(base):
		target = GitTarget{
			Source: domain.RemoteSkill{Repo: base},
		}
	case skillsShPath(base) != "":
		shPath := skillsShPath(base)
		parts := nonEmptyParts(strings.Split(shPath, "/"))
		if len(parts) < 2 {
			return GitTarget{}, fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
		}
		target = GitTarget{
			Source: githubRemote(parts[0], parts[1], ""),
		}
		if len(parts) >= 3 {
			target.Skill = parts[2]
		}
	case isShorthand(base):
		parsed, err := parseShorthand(strings.TrimPrefix(base, "github:"))
		if err != nil {
			return GitTarget{}, err
		}
		target = parsed
	default:
		src, blobPath, err := parseRemoteURLWithBlob(base)
		if err != nil {
			return GitTarget{}, err
		}
		target = GitTarget{Source: src, blobPath: blobPath}
	}

	hadParsedRef := target.Source.Ref != ""
	if !hadParsedRef {
		if fragRef != "" {
			target.Source.Ref = fragRef
		}
		if fragSkill != "" {
			target.Skill = fragSkill
		}
	}
	return target, nil
}

func parseRemoteURL(input string) (domain.RemoteSkill, error) {
	src, _, err := parseRemoteURLWithBlob(input)
	return src, err
}

func parseRemoteURLWithBlob(input string) (domain.RemoteSkill, string, error) {
	src := domain.RemoteSkill{Repo: input}
	u, err := url.Parse(input)
	if err == nil && u.Scheme != "" && u.Host != "" {
		hadQueryOrFragment := u.RawQuery != "" || u.Fragment != ""
		u.RawQuery = ""
		u.Fragment = ""

		rawParts := nonEmptyParts(strings.Split(u.EscapedPath(), "/"))
		parts := make([]string, 0, len(rawParts))
		for _, raw := range rawParts {
			decoded, decErr := url.PathUnescape(raw)
			if decErr != nil {
				return domain.RemoteSkill{}, "", fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
			}
			parts = append(parts, decoded)
		}

		treeIdx := -1
		offset := 1
		isBlob := false
		switch strings.ToLower(u.Hostname()) {
		case "github.com", "bitbucket.org":
			if len(parts) > 2 && (parts[2] == "tree" || parts[2] == "src" || parts[2] == "blob") {
				treeIdx = 2
				offset = 1
				isBlob = parts[2] == "blob"
			}
		default:
			if strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https") {
				for i := 0; i+1 < len(parts); i++ {
					if parts[i] == "-" && (parts[i+1] == "tree" || parts[i+1] == "blob") {
						treeIdx = i
						offset = 2
						isBlob = parts[i+1] == "blob"
						break
					}
				}
			}
		}

		var blobPath string
		if treeIdx >= 1 {
			refIdx := treeIdx + offset
			var subParts []string
			if refIdx < len(parts) {
				src.Ref = parts[refIdx]
				if refIdx+1 < len(parts) {
					subParts = parts[refIdx+1:]
				}
			}
			if isBlob {
				if len(subParts) == 0 {
					return domain.RemoteSkill{}, "", fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
				}
				fullBlob := strings.Join(subParts, "/")
				if !isSafeRelativePath(fullBlob) {
					return domain.RemoteSkill{}, "", fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
				}
				blobPath = fullBlob
				subParts = subParts[:len(subParts)-1]
			}
			if len(subParts) > 0 {
				sub := strings.Join(subParts, "/")
				if !isSafeRelativePath(sub) {
					return domain.RemoteSkill{}, "", fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
				}
				src.Subdir = sub
			}
			u.Path = "/" + strings.Join(parts[:treeIdx], "/")
			u.RawPath = ""
			u.RawQuery = ""
			u.Fragment = ""
			src.Repo = strings.TrimSuffix(strings.TrimSuffix(u.String(), "/"), ".git")
		} else if hadQueryOrFragment {
			src.Repo = strings.TrimSuffix(u.String(), "/")
		}
		return src, blobPath, nil
	}
	if strings.HasPrefix(input, "git@") {
		return src, "", nil
	}
	return domain.RemoteSkill{}, "", fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
}

func isLocalGitPath(input string) bool {
	if strings.HasPrefix(input, "file://") || filepath.IsAbs(input) || strings.HasPrefix(input, ".") {
		return true
	}
	if info, err := os.Stat(input); err == nil && info.IsDir() {
		return true
	}
	return false
}

func skillsShPath(input string) string {
	rest := input
	switch {
	case strings.HasPrefix(rest, "https://"):
		rest = strings.TrimPrefix(rest, "https://")
	case strings.HasPrefix(rest, "http://"):
		rest = strings.TrimPrefix(rest, "http://")
	default:
		return ""
	}
	rest = strings.TrimPrefix(rest, "www.")
	path, ok := strings.CutPrefix(rest, "skills.sh/")
	if !ok {
		return ""
	}
	if idx := strings.IndexAny(path, "?#"); idx >= 0 {
		path = path[:idx]
	}
	return path
}

func isShorthand(input string) bool {
	if strings.HasPrefix(input, "github:") {
		return true
	}
	return !strings.Contains(input, ":") &&
		!strings.HasPrefix(input, ".") &&
		!strings.HasPrefix(input, "/") &&
		!strings.HasPrefix(input, `\`) &&
		strings.Contains(input, "/")
}

func parseShorthand(input string) (GitTarget, error) {
	owner, rest, ok := strings.Cut(input, "/")
	if !ok || owner == "" || rest == "" {
		return GitTarget{}, fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
	}
	if repo, skill, hasAt := strings.Cut(rest, "@"); hasAt && !strings.Contains(repo, "/") {
		if repo == "" {
			return GitTarget{}, fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
		}
		return GitTarget{
			Source: githubRemote(owner, repo, ""),
			Skill:  skill,
		}, nil
	}
	repo, subpath, _ := strings.Cut(rest, "/")
	if repo == "" {
		return GitTarget{}, fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
	}
	return GitTarget{
		Source: githubRemote(owner, repo, strings.Trim(subpath, "/")),
	}, nil
}

func githubRemote(owner, repo, subdir string) domain.RemoteSkill {
	return domain.RemoteSkill{
		Repo:   fmt.Sprintf("https://github.com/%s/%s", owner, strings.TrimSuffix(repo, ".git")),
		Subdir: subdir,
	}
}

func isGitOID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func isSafeRelativePath(p string) bool {
	if p == "" || filepath.IsAbs(p) || strings.HasPrefix(p, "/") {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func safeDotSlashPath(val string) (string, bool) {
	trimmed, ok := strings.CutPrefix(val, "./")
	if !ok {
		return "", false
	}
	cleaned := strings.Trim(trimmed, "/")
	if cleaned == "" {
		return "", true
	}
	if !isSafeRelativePath(cleaned) {
		return "", false
	}
	return filepath.FromSlash(cleaned), true
}

func nonEmptyParts(in []string) []string {
	var out []string
	for _, p := range in {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
