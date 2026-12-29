package core

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/domain"
)

func buildSourceReadRoots(sourceID, homeDir, input string) []string {
	var roots []string
	if s := strings.TrimSpace(input); s != "" && !strings.Contains(s, "://") {
		if s == "~" && homeDir != "" {
			s = homeDir
		} else if strings.HasPrefix(s, "~/") && homeDir != "" {
			s = filepath.Join(homeDir, filepath.FromSlash(s[2:]))
		}
		if abs, err := filepath.Abs(s); err == nil {
			if _, err := os.Stat(abs); err == nil {
				roots = append(roots, abs)
			}
		}
	}
	if sourceID == "claude-plugin" && homeDir != "" {
		roots = append(roots, filepath.Join(homeDir, ".claude"))
	}
	return roots
}

func resolveCandidateDir(stagingDir, dir string) string {
	d := strings.TrimSpace(dir)
	if d == "" {
		return ""
	}
	if filepath.IsAbs(d) {
		return filepath.Clean(d)
	}
	return filepath.Join(stagingDir, filepath.FromSlash(d))
}

func isGitRepoOrigin(origin domain.SkillOrigin) bool {
	if origin.SourceID != "git" {
		return false
	}
	return strings.TrimSpace(origin.Meta["well_known_url"]) == "" &&
		strings.TrimSpace(origin.Meta["well_known_origin"]) == ""
}

func isHexOIDLen(s string, want int) bool {
	if len(s) != want {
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

func pluginRefetchInput(origin domain.SkillOrigin) string {
	if isGitRepoOrigin(origin) {
		repo := firstNonEmptyStr(origin.Meta["repo_url"], origin.Locator)
		if repo != "" {
			ref := strings.TrimSpace(origin.Meta["ref"])
			refType := strings.TrimSpace(origin.Meta["ref_type"])
			subpath := strings.Trim(origin.Meta["subpath"], "/")
			objectFormat := ""
			commit := strings.TrimSpace(origin.Meta["commit"])
			if isHexOIDLen(commit, 64) {
				objectFormat = "sha256"
			} else if isHexOIDLen(commit, 40) {
				objectFormat = "sha1"
			}
			if ref != "" || refType != "" || subpath != "" || objectFormat == "sha256" {
				payload := struct {
					Marker       bool   `json:"__kitter_git_refetch"`
					RepoURL      string `json:"repoUrl"`
					Ref          string `json:"ref"`
					RefType      string `json:"refType"`
					Subpath      string `json:"subpath"`
					ObjectFormat string `json:"objectFormat,omitempty"`
				}{
					Marker:       true,
					RepoURL:      repo,
					Ref:          ref,
					RefType:      refType,
					Subpath:      subpath,
					ObjectFormat: objectFormat,
				}
				if raw, err := json.Marshal(payload); err == nil {
					return string(raw)
				}
			}
			return repo
		}
	}
	return firstNonEmptyStr(origin.Locator, origin.Meta["source_root"], origin.Meta["source_dir"])
}

func matchRefetchedCandidate(candidates []domain.SourceCandidate, rec domain.SkillRecord) (domain.SourceCandidate, bool) {
	wantSub, wantSrc := strings.Trim(rec.Origin.Meta["subpath"], "/"), rec.Origin.Meta["source_dir"]
	if isGitRepoOrigin(rec.Origin) {
		// For Git repositories, strictly require the SKILL.md to remain at its original
		// directory (including "" for the repository root) so deleting it cannot silently
		// replace the local skill with an unrelated or nested skill.
		for _, c := range candidates {
			if strings.Trim(c.Subpath, "/") == wantSub {
				return c, true
			}
		}
		return domain.SourceCandidate{}, false
	}
	for _, c := range candidates {
		if (wantSub != "" && strings.Trim(c.Subpath, "/") == wantSub) || (wantSrc != "" && c.Meta["source_dir"] == wantSrc) {
			return c, true
		}
	}
	for _, c := range candidates {
		if c.Name == rec.Name || strings.EqualFold(c.Name, rec.Name) {
			return c, true
		}
	}
	if len(candidates) == 1 && wantSub == "" && wantSrc == "" {
		return candidates[0], true
	}
	return domain.SourceCandidate{}, false
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func synthesizeTrackedFallback(
	src domain.SkillSource,
	members []domain.SkillRecord,
	homeDir string,
	displayInput, label, lastRev string,
) (string, string, string, string) {
	if src.Type != domain.OriginPlugin || len(members) == 0 {
		return "", displayInput, label, lastRev
	}
	switch src.SourceID {
	case "git":
		first := members[0].Origin
		if !isGitRepoOrigin(first) {
			return "", displayInput, label, lastRev
		}
		repoURL := firstNonEmptyStr(first.Meta["repo_url"], src.Locator)
		if repoURL == "" {
			return "", displayInput, label, lastRev
		}
		// Only synthesize legacy fallback for unscoped default-branch Git imports so
		// pre-upgrade branch/subpath imports never widen scope or duplicate identities.
		for _, m := range members {
			if !isGitRepoOrigin(m.Origin) || isNonRescannableOrigin(m.Origin) {
				return "", displayInput, label, lastRev
			}
			if strings.TrimSpace(m.Origin.Meta["ref"]) != "" ||
				strings.TrimSpace(m.Origin.Meta["ref_type"]) != "" ||
				strings.TrimSpace(m.Origin.Meta["source_scope"]) != "" {
				return "", displayInput, label, lastRev
			}
		}
		if lastRev == "" {
			lastRev = strings.TrimSpace(first.Meta["commit"])
		}
		payload := struct {
			Marker   bool   `json:"__kitter_git_refetch"`
			IsRescan bool   `json:"isRescan"`
			RepoURL  string `json:"repoUrl"`
			WebURL   string `json:"webUrl,omitempty"`
		}{
			Marker:   true,
			IsRescan: true,
			RepoURL:  repoURL,
			WebURL:   src.WebURL(),
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return "", displayInput, label, lastRev
		}
		if label == "" {
			label = domain.RepositoryLabel(repoURL)
		}
		if displayInput == "" {
			displayInput = firstNonEmptyStr(src.WebURL(), repoURL)
		}
		return string(raw), displayInput, label, lastRev

	case "local":
		root := expandFallbackHome(firstNonEmptyStr(members[0].Origin.Meta["source_root"], src.Locator), homeDir)
		dir := expandFallbackHome(strings.TrimSpace(members[0].Origin.Meta["source_dir"]), homeDir)
		if root == "" || (dir != "" && filepath.Clean(root) == filepath.Clean(dir)) {
			return "", displayInput, label, lastRev
		}
		for _, m := range members[1:] {
			mRoot := expandFallbackHome(firstNonEmptyStr(m.Origin.Meta["source_root"], src.Locator), homeDir)
			mDir := expandFallbackHome(strings.TrimSpace(m.Origin.Meta["source_dir"]), homeDir)
			if mRoot == "" || filepath.Clean(mRoot) != filepath.Clean(root) || (mDir != "" && filepath.Clean(mRoot) == filepath.Clean(mDir)) {
				return "", displayInput, label, lastRev
			}
		}
		if label == "" {
			label = filepath.Base(root)
		}
		if displayInput == "" {
			displayInput = root
		}
		return root, displayInput, label, lastRev

	case "claude-plugin":
		if strings.TrimSpace(src.Locator) == "" {
			return "", displayInput, label, lastRev
		}
		return src.Locator, firstNonEmptyStr(displayInput, src.Locator), firstNonEmptyStr(label, strings.TrimPrefix(src.Locator, "claude-plugin:"), "Claude Plugins"), lastRev

	default:
		return "", displayInput, label, lastRev
	}
}

func isPinnedGitRef(ref, refType string) bool {
	return refType == "commit" || refType == "tag" || (ref != "" && (isHexOIDLen(ref, 40) || isHexOIDLen(ref, 64)))
}

func expandFallbackHome(p, homeDir string) string {
	s := strings.TrimSpace(p)
	if s == "" {
		return ""
	}
	if s == "~" && homeDir != "" {
		s = homeDir
	} else if strings.HasPrefix(s, "~/") && homeDir != "" {
		s = filepath.Join(homeDir, filepath.FromSlash(s[2:]))
	}
	if abs, err := filepath.Abs(s); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(s)
}

func deriveTrackedLabel(src domain.SkillSource, displayInput string) string {
	if src.SourceID == "git" {
		if l := domain.RepositoryLabel(firstNonEmptyStr(src.WebURL(), src.Locator)); l != "" {
			return l
		}
	}
	if src.SourceID == "local" && src.Locator != "" {
		if base := filepath.Base(src.Locator); base != "" && base != "." {
			return base
		}
	}
	return firstNonEmptyStr(displayInput, src.DefaultLabel())
}

func decorateScopedLabel(base, scope string) string {
	trimmed := strings.TrimSpace(scope)
	if trimmed == "" || base == "" {
		return base
	}
	vals, err := url.ParseQuery(trimmed)
	if err != nil {
		return base
	}
	subpath := strings.Trim(vals.Get("subpath"), "/")
	ref := strings.TrimSpace(vals.Get("ref"))
	out := base
	if subpath != "" && !strings.Contains(out, "/"+subpath) {
		out = out + "/" + subpath
	}
	if ref != "" && !strings.Contains(out, "#"+ref) {
		out = out + "#" + ref
	}
	return out
}

func isNonRescannableOrigin(o domain.SkillOrigin) bool {
	if o.Type != domain.OriginPlugin {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(o.Meta["non_rescannable"]), "true") {
		return true
	}
	if o.SourceID == "git" {
		if !isGitRepoOrigin(o) {
			return true
		}
		return isPinnedGitRef(strings.TrimSpace(o.Meta["ref"]), strings.TrimSpace(o.Meta["ref_type"]))
	}
	return false
}

func activeSkillsForSource(lib *library.Library, sourceKey string) []domain.SkillRecord {
	var out []domain.SkillRecord
	for _, sk := range lib.AllSkillRecords() {
		if sk.Origin.IsBuiltin() || isNonRescannableOrigin(sk.Origin) {
			continue
		}
		if sk.Origin.Source().Key() == sourceKey && lib.ContainsIdentity(sk.IdentityKey()) {
			out = append(out, sk)
		}
	}
	return out
}

// matchesInstalledByLocation detects already-installed skills from the same source even after local rename.
func matchesInstalledByLocation(lib *library.Library, sourceKey string, cand domain.SourceCandidate) bool {
	wantSub := strings.Trim(strings.TrimSpace(cand.Subpath), "/")
	wantDir := strings.TrimSpace(cand.Meta["source_dir"])
	if wantSub == "" && wantDir == "" {
		return false
	}
	for _, sk := range lib.AllSkillRecords() {
		if sk.Origin.IsBuiltin() || sk.Origin.Source().Key() != sourceKey {
			continue
		}
		if !lib.ContainsIdentity(sk.IdentityKey()) {
			continue
		}
		if wantSub != "" && strings.Trim(strings.TrimSpace(sk.Origin.Meta["subpath"]), "/") == wantSub {
			return true
		}
		if wantDir != "" && strings.TrimSpace(sk.Origin.Meta["source_dir"]) != "" &&
			filepath.Clean(sk.Origin.Meta["source_dir"]) == filepath.Clean(wantDir) {
			return true
		}
	}
	return false
}

func commonGroupForSkills(skills []domain.SkillRecord, groups []domain.SkillGroup) (string, string) {
	if len(skills) == 0 {
		return "", ""
	}
	var commonID string
	for i, sk := range skills {
		if sk.GroupID == nil || strings.TrimSpace(*sk.GroupID) == "" {
			return "", ""
		}
		gid := *sk.GroupID
		if i == 0 {
			commonID = gid
			continue
		}
		if gid != commonID {
			return "", ""
		}
	}
	for _, g := range groups {
		if g.ID == commonID {
			return g.ID, g.Name
		}
	}
	return "", ""
}

func extractReadRootInput(sourceID, input string) string {
	trimmed := strings.TrimSpace(input)
	if sourceID == "git" && strings.HasPrefix(trimmed, "{") {
		var payload struct {
			RepoURL string `json:"repoUrl"`
		}
		if json.Unmarshal([]byte(trimmed), &payload) == nil && strings.TrimSpace(payload.RepoURL) != "" {
			return strings.TrimSpace(payload.RepoURL)
		}
	}
	return trimmed
}
