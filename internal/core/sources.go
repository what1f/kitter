package core

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/what1f/kitter/internal/core/adoption"
	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/domain"
	extsource "github.com/what1f/kitter/internal/ext/source"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// ListSources returns descriptors for all loaded Source plugins in priority order.
func (s *Service) ListSources() []domain.SourcePluginDescriptor {
	if reg := s.SourceRegistry(); reg != nil {
		return reg.List()
	}
	return []domain.SourcePluginDescriptor{}
}

// SourceDiagnostics returns load-time diagnostics for Source plugins.
func (s *Service) SourceDiagnostics() []domain.PluginDiagnostic {
	if reg := s.SourceRegistry(); reg != nil {
		return reg.Diagnostics()
	}
	return nil
}

// SourcesDir returns the user Source plugin directory under the active data directory.
func (s *Service) SourcesDir() string { return extsource.PluginDir(s.DataDir()) }

// ToggleSource enables or disables a Source plugin by ID and reloads the registry.
func (s *Service) ToggleSource(ctx context.Context, id string, enabled bool) error {
	return s.withSourceReg(ctx, func(c context.Context, r *extsource.Registry) error { return r.Toggle(c, id, enabled) })
}

// ReorderSources updates the priority order of Source plugins and reloads the registry.
func (s *Service) ReorderSources(ctx context.Context, order []string) error {
	return s.withSourceReg(ctx, func(c context.Context, r *extsource.Registry) error { return r.Reorder(c, order) })
}

// RemoveSource removes a user-installed Source plugin by ID and reloads the registry.
func (s *Service) RemoveSource(ctx context.Context, id string) error {
	return s.withSourceReg(ctx, func(c context.Context, r *extsource.Registry) error { return r.Remove(c, id) })
}

// ReloadSources reloads all built-in and user Source plugins from disk.
func (s *Service) ReloadSources(ctx context.Context) error {
	return s.withSourceReg(ctx, func(c context.Context, r *extsource.Registry) error { return r.Reload(c) })
}

// AddSourceFromLocal validates and installs a local .js Source plugin.
func (s *Service) AddSourceFromLocal(ctx context.Context, path string) (domain.SourcePluginDescriptor, error) {
	reg, ctx, err := s.requireSourceReg(ctx)
	if err != nil {
		return domain.SourcePluginDescriptor{}, err
	}
	return reg.AddFromLocal(ctx, path)
}

// AddSourceFromGit clones a Git repository, validates discovered .js Source plugin(s), and installs them.
func (s *Service) AddSourceFromGit(ctx context.Context, repoURL, subPath string) ([]domain.SourcePluginDescriptor, error) {
	reg, ctx, err := s.requireSourceReg(ctx)
	if err != nil {
		return nil, err
	}
	return reg.AddFromGit(ctx, repoURL, subPath)
}

func (s *Service) withSourceReg(ctx context.Context, fn func(context.Context, *extsource.Registry) error) error {
	reg, ctx, err := s.requireSourceReg(ctx)
	if err != nil {
		return err
	}
	return fn(ctx, reg)
}

func (s *Service) requireSourceReg(ctx context.Context) (*extsource.Registry, context.Context, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	reg := s.SourceRegistry()
	if reg == nil {
		return nil, ctx, fmt.Errorf("source plugin registry is not initialized: %w", domain.ErrInvalidArgument)
	}
	return reg, ctx, nil
}

// SourceScanSession holds staged files and candidates returned by a Source plugin fetch.
// Call Close when finished to clean up the temporary staging directory.
type SourceScanSession struct {
	svc        *Service
	stagingDir string
	Result     *domain.SourceFetchResult
	relinkRefs map[string]domain.SkillReference
}

// Close removes the temporary staging directory owned by this scan session.
func (sess *SourceScanSession) Close() error {
	if sess == nil || sess.stagingDir == "" {
		return nil
	}
	dir := sess.stagingDir
	sess.stagingDir = ""
	return os.RemoveAll(dir)
}

// Import copies selected candidates (or all candidates when selectedNames is empty) into
// the central library with OriginPlugin metadata, and safely re-points any RelinkPaths.
func (sess *SourceScanSession) Import(selectedNames []string, groupName string) (source.ImportSummary, error) {
	if sess == nil || sess.svc == nil || sess.Result == nil {
		return source.ImportSummary{}, fmt.Errorf("source scan session is empty: %w", domain.ErrInvalidArgument)
	}
	selSet := make(map[string]bool, len(selectedNames))
	for _, n := range selectedNames {
		if trimmed := strings.TrimSpace(n); trimmed != "" {
			selSet[trimmed] = true
		}
	}

	sess.svc.mu.Lock()
	defer sess.svc.mu.Unlock()

	lib, res, trimmedGroup := sess.svc.lib, sess.Result, strings.TrimSpace(groupName)
	var groupID *string
	var summary source.ImportSummary
	discovered := make([]string, 0, len(res.Candidates))
	var addedNames []string

	for _, cand := range res.Candidates {
		if cand.Name != "" {
			discovered = append(discovered, cand.Name)
		}
		if len(selSet) > 0 && !selSet[cand.Name] {
			continue
		}
		origin := domain.SkillOrigin{
			Type:     domain.OriginPlugin,
			SourceID: res.SourceID,
			Locator:  firstNonEmptyStr(cand.Locator, res.Locator),
			Revision: firstNonEmptyStr(cand.Revision, res.Revision),
			WebURL:   res.WebURL,
			Meta:     maps.Clone(cand.Meta),
		}
		if lib.ContainsIdentity(origin.IdentityKey(cand.Name)) {
			summary.Skipped++
			continue
		}
		candDir := resolveCandidateDir(sess.stagingDir, cand.Dir)
		if candDir == "" {
			return summary, fmt.Errorf("candidate %q missing staged directory: %w", cand.Name, domain.ErrInvalidArgument)
		}
		if groupID == nil && trimmedGroup != "" {
			gid, err := lib.EnsureGroup(trimmedGroup)
			if err != nil {
				return summary, err
			}
			groupID = &gid
		}
		imported, err := lib.Import(candDir, domain.SkillRecord{
			Name: cand.Name, Description: cand.Description, Origin: origin, GroupID: groupID,
		})
		if err != nil {
			return summary, err
		}
		if len(cand.RelinkPaths) > 0 {
			if libPath, err := lib.SkillPathByStorage(imported.EffectiveStorageName()); err == nil && libPath != "" {
				relinkCandidatePaths(cand.RelinkPaths, sess.relinkRefs, libPath)
			}
		}
		addedNames = append(addedNames, cand.Name)
		summary.Added++
	}

	src := domain.SkillSource{
		Type: domain.OriginPlugin, SourceID: res.SourceID, Locator: res.Locator, WebURLValue: res.WebURL,
	}
	return summary, lib.RecordSource(src, discovered, addedNames)
}

// ScanSource fetches candidate skills from sourceID (or auto-matches an enabled Source plugin when sourceID is empty).
func (s *Service) ScanSource(ctx context.Context, sourceID, input string) (*SourceScanSession, error) {
	reg, ctx, err := s.requireSourceReg(ctx)
	if err != nil {
		return nil, err
	}
	resolvedID := strings.TrimSpace(sourceID)
	if resolvedID == "" {
		matched, ok, err := reg.Match(ctx, input)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("no source plugin matched input %q: %w", input, domain.ErrNotFound)
		}
		resolvedID = matched.ID
	}

	stagingDir, err := os.MkdirTemp("", "kitter-source-scan-*")
	if err != nil {
		return nil, err
	}
	relinkRefs := make(map[string]domain.SkillReference)
	cb := extsource.Callbacks{
		ReadRoots: buildSourceReadRoots(resolvedID, s.HomeDir(), input),
		ScanUnmanaged: func(scanCtx context.Context) ([]domain.SourceCandidate, error) {
			return s.scanUnmanagedForSource(scanCtx, relinkRefs)
		},
	}

	res, err := reg.Fetch(ctx, resolvedID, input, stagingDir, cb)
	if err != nil {
		_ = os.RemoveAll(stagingDir)
		return nil, err
	}
	return &SourceScanSession{svc: s, stagingDir: stagingDir, Result: res, relinkRefs: relinkRefs}, nil
}

// CheckPluginSourceUpdate checks whether a skill imported by a Source plugin has a newer upstream revision.
func (s *Service) CheckPluginSourceUpdate(ctx context.Context, rec domain.SkillRecord) (*domain.SourceCheckResult, error) {
	reg, ctx, err := s.requireSourceReg(ctx)
	if err != nil {
		return nil, err
	}
	if rec.Origin.Type != domain.OriginPlugin || strings.TrimSpace(rec.Origin.SourceID) == "" {
		return &domain.SourceCheckResult{Status: domain.SourceUpdateUnsupported}, nil
	}
	cb := extsource.Callbacks{ReadRoots: buildSourceReadRoots(rec.Origin.SourceID, s.HomeDir(), rec.Origin.Locator)}
	return reg.CheckUpdate(ctx, rec.Origin.SourceID, rec.Origin, cb)
}

// UpdatePluginSkill re-fetches a plugin-sourced skill, atomically replaces its library directory,
// and refreshes copy-mode deployments (returning *domain.LocalModConflictError when modified and !forceCopyRefresh).
func (s *Service) UpdatePluginSkill(ctx context.Context, storageName string, forceCopyRefresh bool) error {
	reg, ctx, err := s.requireSourceReg(ctx)
	if err != nil {
		return err
	}
	s.mu.RLock()
	rec, err := s.lib.RecordByStorage(storageName)
	homeDir := s.homeDir
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	fetchInput := pluginRefetchInput(rec.Origin)
	if rec.Origin.Type != domain.OriginPlugin || strings.TrimSpace(rec.Origin.SourceID) == "" || fetchInput == "" {
		return fmt.Errorf("%s: %w", i18n.T("errors.update_source_missing"), domain.ErrInvalidArgument)
	}

	stagingDir, err := os.MkdirTemp("", "kitter-plugin-update-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stagingDir) }()

	readRootInput := fetchInput
	if rec.Origin.SourceID == "git" {
		readRootInput = firstNonEmptyStr(rec.Origin.Meta["repo_url"], rec.Origin.Locator)
	}
	cb := extsource.Callbacks{ReadRoots: buildSourceReadRoots(rec.Origin.SourceID, homeDir, readRootInput)}
	res, err := reg.Fetch(ctx, rec.Origin.SourceID, fetchInput, stagingDir, cb)
	if err != nil {
		return err
	}
	matched, ok := matchRefetchedCandidate(res.Candidates, rec)
	if !ok {
		if isGitRepoOrigin(rec.Origin) {
			if wantSub := strings.Trim(rec.Origin.Meta["subpath"], "/"); wantSub != "" {
				return fmt.Errorf("%s: %w", i18n.T("errors.git_skill_missing_at_path", "path", wantSub), domain.ErrNotFound)
			}
			return fmt.Errorf("%s: %w", i18n.T("errors.git_skill_missing_at_root"), domain.ErrNotFound)
		}
		return fmt.Errorf("skill %q not found in source %q: %w", rec.Name, rec.Origin.SourceID, domain.ErrNotFound)
	}
	candDir := resolveCandidateDir(stagingDir, matched.Dir)
	if candDir == "" {
		return fmt.Errorf("refetched candidate %q missing staged directory: %w", rec.Name, domain.ErrInvalidArgument)
	}

	if err := s.replacePluginSkillLocked(ctx, storageName, rec, candDir, res, matched); err != nil {
		return err
	}
	_, err = s.RefreshCopyDeployments(ctx, storageName, forceCopyRefresh)
	return err
}

func (s *Service) replacePluginSkillLocked(ctx context.Context, storageName string, prev domain.SkillRecord, candDir string, res *domain.SourceFetchResult, matched domain.SourceCandidate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	latestRec, err := s.lib.RecordByStorage(storageName)
	if err != nil {
		return err
	}
	if latestRec.IdentityKey() != prev.IdentityKey() || latestRec.LastOperatedAt != prev.LastOperatedAt {
		return fmt.Errorf("%s: %w", i18n.T("errors.skill_changed_notice"), domain.ErrInvalidArgument)
	}
	latestRec.Origin.Revision = firstNonEmptyStr(matched.Revision, res.Revision, latestRec.Origin.Revision)
	latestRec.Origin.WebURL = firstNonEmptyStr(res.WebURL, latestRec.Origin.WebURL)
	if len(matched.Meta) > 0 {
		latestRec.Origin.Meta = maps.Clone(matched.Meta)
	}
	latestRec.Description = firstNonEmptyStr(matched.Description, latestRec.Description)
	latestRec.UpdateAvailable = false
	return s.lib.ReplaceByStorage(ctx, candDir, storageName, latestRec)
}

func (s *Service) scanUnmanagedForSource(ctx context.Context, relinkRefs map[string]domain.SkillReference) ([]domain.SourceCandidate, error) {
	view, err := s.ScanAdoption(ctx)
	if err != nil || view == nil || view.Raw == nil {
		return []domain.SourceCandidate{}, err
	}
	out := make([]domain.SourceCandidate, 0, len(view.Raw.Candidates))
	for _, cand := range view.Raw.Candidates {
		var relinkPaths []string
		for _, ref := range cand.References {
			if ref.Kind == domain.ReferenceLink {
				relinkPaths = append(relinkPaths, ref.Path)
				if relinkRefs != nil {
					relinkRefs[filepath.Clean(ref.Path)] = ref
				}
			}
		}
		meta := map[string]string{"source_dir": cand.Source}
		if cand.InLibrary {
			meta["in_library"] = "true"
		}
		out = append(out, domain.SourceCandidate{
			Name: cand.Name, Description: cand.Description, Dir: cand.Source,
			Locator: cand.Source, RelinkPaths: relinkPaths, Meta: meta,
		})
	}
	return out, nil
}

func relinkCandidatePaths(paths []string, refs map[string]domain.SkillReference, libPath string) {
	for _, rp := range paths {
		clean := filepath.Clean(strings.TrimSpace(rp))
		if clean == "" {
			continue
		}
		if ref, ok := refs[clean]; ok {
			if adoption.ValidateReference(ref) != nil {
				continue
			}
		} else if isLink, err := platform.IsDirLink(clean); err != nil || !isLink {
			continue
		}
		_ = adoption.ReplaceLink(clean, libPath)
	}
}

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
