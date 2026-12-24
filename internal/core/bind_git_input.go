package core

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

func bindConflictError(repo, skill string) error {
	return fmt.Errorf("%s: %w", i18n.T("errors.bind_git_conflict", "repo", repo, "skill", skill), domain.ErrAlreadyExists)
}

func normalizedOriginSubpath(o domain.SkillOrigin) string {
	sub := strings.Trim(strings.TrimSpace(o.Meta["subpath"]), "/")
	if sub == "" && o.Subdir != nil {
		sub = strings.Trim(strings.TrimSpace(*o.Subdir), "/")
	}
	if sub == "." {
		return ""
	}
	return sub
}

func sameGitRepo(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if webA, webB := domain.RepositoryWebURL(a), domain.RepositoryWebURL(b); webA != "" && webB != "" {
		return strings.EqualFold(webA, webB)
	}
	isURL := func(v string) bool { return strings.Contains(v, "://") || strings.HasPrefix(v, "git@") }
	if !isURL(a) && !isURL(b) {
		return platform.SamePath(a, b)
	}
	norm := func(v string) string {
		v = strings.TrimRight(strings.TrimSpace(v), "/")
		v = strings.TrimSuffix(v, ".git")
		return v
	}
	return norm(a) == norm(b)
}

func validateBindGitArgs(repo, ref, subpath string) error {
	base, frag, _ := strings.Cut(strings.TrimSpace(repo), "#")
	base = strings.TrimSpace(base)
	if base == "" {
		return fmt.Errorf("%s: %w", i18n.T("errors.source_address_required"), domain.ErrInvalidArgument)
	}
	if strings.HasPrefix(base, "-") {
		return fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
	}
	if fragParams := parseGitFragmentParams(frag); fragParams["subpath"] != "" && !isSafeBindSubpath(fragParams["subpath"]) {
		return fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
	}
	if r := strings.TrimSpace(ref); strings.HasPrefix(r, "-") {
		return fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
	}
	if sub := strings.TrimSpace(subpath); sub != "" {
		if !isSafeBindSubpath(sub) {
			return fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
		}
	}
	return nil
}

func isSafeBindSubpath(p string) bool {
	if strings.ContainsRune(p, '\x00') || strings.Contains(p, `\`) {
		return false
	}
	if strings.HasPrefix(p, "/") || filepath.IsAbs(p) {
		return false
	}
	trimmed := strings.Trim(p, "/")
	if trimmed == "" {
		return true
	}
	for _, part := range strings.Split(trimmed, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func normalizeBindRepoInput(repo, homeDir string) string {
	raw := strings.TrimSpace(repo)
	if raw == "" {
		return raw
	}
	base, frag, hasFrag := strings.Cut(raw, "#")
	b := strings.TrimSpace(base)
	if b == "~" && homeDir != "" {
		b = homeDir
	} else if strings.HasPrefix(b, "~/") && homeDir != "" {
		b = filepath.Join(homeDir, filepath.FromSlash(b[2:]))
	}
	isURL := strings.Contains(b, "://") || strings.HasPrefix(b, "git@")
	if !isURL {
		if _, err := os.Stat(b); err == nil || filepath.IsAbs(b) || strings.HasPrefix(b, ".") {
			if abs, err := filepath.Abs(b); err == nil {
				b = filepath.Clean(abs)
			}
		}
	}
	if hasFrag {
		return b + "#" + frag
	}
	return b
}

func effectiveGitOptions(repo, ref, subpath string) (string, string) {
	_, frag, _ := strings.Cut(strings.TrimSpace(repo), "#")
	params := parseGitFragmentParams(frag)
	if v := strings.TrimSpace(ref); v != "" {
		params["ref"] = v
	}
	if v := strings.Trim(strings.TrimSpace(subpath), "/"); v != "" {
		params["subpath"] = v
	}
	return strings.TrimSpace(params["ref"]), strings.Trim(strings.TrimSpace(params["subpath"]), "/")
}

func parseGitFragmentParams(frag string) map[string]string {
	params := map[string]string{}
	if frag == "" {
		return params
	}
	if strings.Contains(frag, "=") {
		for _, pair := range strings.Split(frag, "&") {
			if pair == "" {
				continue
			}
			k, v, ok := strings.Cut(pair, "=")
			if !ok {
				continue
			}
			if dk, err := url.PathUnescape(k); err == nil {
				k = dk
			}
			if dv, err := url.PathUnescape(v); err == nil {
				v = dv
			}
			key := strings.ToLower(strings.TrimSpace(k))
			switch key {
			case "ref", "branch":
				params["ref"] = v
			case "subpath", "subdir", "path":
				params["subpath"] = v
			case "skill", "skill_name", "remote_skill_name":
				params["skill"] = v
			}
		}
		return params
	}
	if idx := strings.Index(frag, "@"); idx >= 0 {
		params["ref"] = frag[:idx]
		params["skill"] = frag[idx+1:]
		return params
	}
	params["ref"] = frag
	return params
}

func encodeGitFragmentInput(repo, ref, subpath, skill string) string {
	raw := strings.TrimSpace(repo)
	base, frag, _ := strings.Cut(raw, "#")
	params := parseGitFragmentParams(frag)
	if v := strings.TrimSpace(ref); v != "" {
		params["ref"] = v
	}
	if v := strings.Trim(strings.TrimSpace(subpath), "/"); v != "" {
		params["subpath"] = v
	}
	if v := strings.TrimSpace(skill); v != "" {
		params["skill"] = v
	}
	var parts []string
	for _, k := range []string{"ref", "subpath", "skill"} {
		v := strings.TrimSpace(params[k])
		if v == "" {
			continue
		}
		parts = append(parts, k+"="+url.PathEscape(v))
	}
	base = strings.TrimSpace(base)
	if len(parts) == 0 {
		return base
	}
	return base + "#" + strings.Join(parts, "&")
}

func isGitHubHTTPRepo(repo string) bool {
	v := strings.TrimSpace(repo)
	return strings.HasPrefix(v, "https://github.com/") || strings.HasPrefix(v, "http://github.com/")
}
