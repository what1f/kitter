package core

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/domain"
	extsource "github.com/what1f/kitter/internal/ext/source"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

const bindRepoLockTimeout = 5 * time.Second

// CanBindGitRepo reports whether rec is eligible to be bound to an upstream Git repository.
func CanBindGitRepo(rec domain.SkillRecord) bool {
	return domain.CanBindGitRepo(rec)
}

// BindGitRequest describes the upstream Git repository to bind to a locally installed skill.
type BindGitRequest struct {
	RepoURL   string
	Ref       string
	Subpath   string
	SkillName string
}

// GitBindResult reports the outcome of binding a skill to a Git repository.
type GitBindResult struct {
	Record           domain.SkillRecord
	MatchedSubpath   string
	MatchedSkillName string
	UpdateAvailable  bool
}

// BindGitCandidatesError is returned when a repository contains multiple skills and none
// uniquely matches the local skill.
type BindGitCandidatesError struct {
	SkillName  string
	Candidates []domain.SourceCandidate
}

func (e *BindGitCandidatesError) Error() string {
	names := make([]string, 0, len(e.Candidates))
	for _, c := range e.Candidates {
		if sub := strings.Trim(c.Subpath, "/"); sub != "" {
			names = append(names, fmt.Sprintf("%s (%s)", c.Name, sub))
		} else {
			names = append(names, c.Name)
		}
	}
	return i18n.T("errors.bind_git_candidates", "candidates", strings.Join(names, ", "))
}

func (e *BindGitCandidatesError) Unwrap() error { return domain.ErrInvalidArgument }

// GitBindSession holds a live source scan used to bind one local skill to a Git repository.
// Call Close when finished to clean up the temporary staging directory.
type GitBindSession struct {
	mu              sync.Mutex
	svc             *Service
	storageName     string
	skillName       string
	scannedIdentity string
	scannedStamp    uint64
	stagingDir      string
	effectiveRef    string
	effectiveSub    string
	Result          *domain.SourceFetchResult
}

// Close removes the temporary staging directory owned by this bind session.
func (sess *GitBindSession) Close() error {
	if sess == nil {
		return nil
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	return sess.closeLocked()
}

func (sess *GitBindSession) closeLocked() error {
	if sess.stagingDir == "" {
		return nil
	}
	dir := sess.stagingDir
	sess.stagingDir = ""
	return os.RemoveAll(dir)
}

// Candidates returns a copy of the skills discovered in the repository.
func (sess *GitBindSession) Candidates() []domain.SourceCandidate {
	if sess == nil || sess.Result == nil {
		return nil
	}
	return append([]domain.SourceCandidate(nil), sess.Result.Candidates...)
}

// AutoMatch returns the unique candidate to bind automatically: the only candidate, or a
// unique case-insensitive match against the local skill name / candidate directory basename.
func (sess *GitBindSession) AutoMatch() (domain.SourceCandidate, bool) {
	if sess == nil || sess.Result == nil {
		return domain.SourceCandidate{}, false
	}
	candidates := sess.Result.Candidates
	if len(candidates) == 0 {
		return domain.SourceCandidate{}, false
	}
	if len(candidates) == 1 {
		return candidates[0], true
	}
	want := strings.TrimSpace(sess.skillName)
	if want == "" {
		return domain.SourceCandidate{}, false
	}
	var matches []domain.SourceCandidate
	for _, cand := range candidates {
		if candidateMatchesName(cand, want) {
			matches = append(matches, cand)
		}
	}
	if len(matches) == 1 {
		return matches[0], true
	}
	return domain.SourceCandidate{}, false
}

func candidateMatchesName(cand domain.SourceCandidate, want string) bool {
	if strings.EqualFold(strings.TrimSpace(cand.Name), want) {
		return true
	}
	if base := filepath.Base(filepath.Clean(strings.TrimSpace(cand.Dir))); base != "" && base != "." && strings.EqualFold(base, want) {
		return true
	}
	if sub := strings.Trim(strings.TrimSpace(cand.Subpath), "/"); sub != "" {
		if base := filepath.Base(filepath.FromSlash(sub)); base != "" && base != "." && strings.EqualFold(base, want) {
			return true
		}
	}
	return false
}

// ScanBindGitRepo validates selector and scans the requested Git repository for candidate skills.
func (s *Service) ScanBindGitRepo(ctx context.Context, selector string, req BindGitRequest) (*GitBindSession, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.skill_not_found", "name", selector), domain.ErrInvalidArgument)
	}
	if strings.TrimSpace(req.RepoURL) == "" {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.source_address_required"), domain.ErrInvalidArgument)
	}

	s.mu.RLock()
	lib := s.lib
	homeDir := s.homeDir
	s.mu.RUnlock()

	sk, err := lib.Resolve(ctx, selector)
	if err != nil {
		return nil, err
	}
	rec := sk.Record
	if !domain.CanBindGitRepo(rec) {
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.bind_git_unsupported", "name", rec.Name), domain.ErrInvalidArgument)
	}

	reg, fetchCtx, err := s.requireSourceReg(ctx)
	if err != nil {
		return nil, err
	}
	repo := normalizeBindRepoInput(req.RepoURL, homeDir)
	effRef, effSub := effectiveGitOptions(repo, req.Ref, req.Subpath)
	if err := validateBindGitArgs(repo, req.Ref, req.Subpath); err != nil {
		return nil, err
	}
	if err := validateBindGitArgs(repo, effRef, effSub); err != nil {
		return nil, err
	}
	input := encodeGitFragmentInput(repo, req.Ref, req.Subpath, req.SkillName)

	stagingDir, err := os.MkdirTemp("", "kitter-bind-git-*")
	if err != nil {
		return nil, err
	}
	cb := extsource.Callbacks{ReadRoots: buildSourceReadRoots("git", homeDir, input)}
	res, err := reg.Fetch(fetchCtx, "git", input, stagingDir, cb)
	if err != nil {
		_ = os.RemoveAll(stagingDir)
		return nil, err
	}
	if len(res.Candidates) == 0 {
		_ = os.RemoveAll(stagingDir)
		return nil, fmt.Errorf("%s: %w", i18n.T("errors.source_address_empty"), domain.ErrNotFound)
	}
	return &GitBindSession{
		svc:             s,
		storageName:     rec.EffectiveStorageName(),
		skillName:       rec.Name,
		scannedIdentity: rec.IdentityKey(),
		scannedStamp:    rec.LastOperatedAt,
		stagingDir:      stagingDir,
		effectiveRef:    effRef,
		effectiveSub:    effSub,
		Result:          res,
	}, nil
}

// BindGitRepo scans req.RepoURL, auto-selects a candidate, and binds the selected skill.
// It returns *BindGitCandidatesError when the selection is ambiguous.
func (s *Service) BindGitRepo(ctx context.Context, selector string, req BindGitRequest) (GitBindResult, error) {
	sess, err := s.ScanBindGitRepo(ctx, selector, req)
	if err != nil {
		return GitBindResult{}, err
	}
	defer func() { _ = sess.Close() }()

	cand, ok := sess.AutoMatch()
	if !ok {
		return GitBindResult{}, &BindGitCandidatesError{SkillName: sess.skillName, Candidates: sess.Candidates()}
	}
	return sess.Bind(ctx, cand)
}

// Bind confirms the selected candidate as the skill's upstream Git source without
// overwriting local skill files.
func (sess *GitBindSession) Bind(ctx context.Context, candidate domain.SourceCandidate) (GitBindResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if sess == nil || sess.svc == nil || sess.Result == nil {
		return GitBindResult{}, fmt.Errorf("bind session is empty: %w", domain.ErrInvalidArgument)
	}
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.stagingDir == "" {
		return GitBindResult{}, fmt.Errorf("bind session is closed: %w", domain.ErrCanceled)
	}

	cand, ok := findSessionCandidate(sess.Result.Candidates, candidate)
	if !ok {
		return GitBindResult{}, fmt.Errorf("candidate %q not found in scan result: %w", candidate.Name, domain.ErrInvalidArgument)
	}
	candDir := resolveCandidateDir(sess.stagingDir, cand.Dir)
	if candDir == "" {
		return GitBindResult{}, fmt.Errorf("candidate %q missing staged directory: %w", cand.Name, domain.ErrInvalidArgument)
	}
	if info, err := os.Stat(candDir); err != nil || !info.IsDir() {
		return GitBindResult{}, fmt.Errorf("candidate %q missing staged directory: %w", cand.Name, domain.ErrNotFound)
	}

	svc := sess.svc
	svc.mu.Lock()
	defer svc.mu.Unlock()

	lock, err := platform.AcquireRepoLock(svc.lib.DataDir(), bindRepoLockTimeout)
	if err != nil {
		return GitBindResult{}, err
	}
	defer func() { _ = lock.Release() }()

	lib, err := library.OpenWithAgents(svc.lib.DataDir(), svc.lib.AgentRegistry())
	if err != nil {
		return GitBindResult{}, err
	}

	rec, err := lib.RecordByStorage(sess.storageName)
	if err != nil {
		return GitBindResult{}, err
	}
	if rec.IdentityKey() != sess.scannedIdentity || rec.LastOperatedAt != sess.scannedStamp {
		return GitBindResult{}, fmt.Errorf("%s: %w", i18n.T("errors.skill_changed_notice"), domain.ErrInvalidArgument)
	}
	if !domain.CanBindGitRepo(rec) {
		return GitBindResult{}, fmt.Errorf("%s: %w", i18n.T("errors.bind_git_unsupported", "name", rec.Name), domain.ErrInvalidArgument)
	}

	origin, err := sess.buildBindOrigin(rec, cand)
	if err != nil {
		return GitBindResult{}, err
	}
	if err := checkBindConflict(ctx, lib, rec, origin, cand); err != nil {
		return GitBindResult{}, err
	}

	localHash, err := source.HashLocalSkillWithTriggerOriginal(lib, sess.storageName)
	if err != nil {
		return GitBindResult{}, err
	}
	remoteHash, err := source.HashDirExcludingGit(candDir)
	if err != nil {
		return GitBindResult{}, err
	}
	sameContent := localHash == remoteHash
	if sameContent {
		origin.Revision = firstNonEmptyStr(cand.Revision, sess.Result.Revision)
		commit := firstNonEmptyStr(cand.Meta["commit"], sess.Result.Revision)
		if commit != "" {
			origin.Meta["commit"] = commit
		} else {
			delete(origin.Meta, "commit")
		}
	} else {
		origin.Revision = ""
		delete(origin.Meta, "commit")
	}

	newRec, err := lib.BindOrigin(sess.storageName, origin, !sameContent)
	if err != nil {
		return GitBindResult{}, err
	}
	*svc.lib = *lib
	return GitBindResult{
		Record:           newRec,
		MatchedSubpath:   strings.Trim(cand.Subpath, "/"),
		MatchedSkillName: cand.Name,
		UpdateAvailable:  !sameContent,
	}, nil
}

func (sess *GitBindSession) buildBindOrigin(rec domain.SkillRecord, cand domain.SourceCandidate) (domain.SkillOrigin, error) {
	meta := maps.Clone(cand.Meta)
	if meta == nil {
		meta = map[string]string{}
	}
	if strings.TrimSpace(meta["well_known_url"]) != "" {
		return domain.SkillOrigin{}, fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
	}
	repoURL := firstNonEmptyStr(meta["repo_url"], cand.Locator, sess.Result.Locator)
	if repoURL == "" {
		return domain.SkillOrigin{}, fmt.Errorf("%s: %w", i18n.T("errors.source_address_invalid"), domain.ErrInvalidArgument)
	}
	meta["repo_url"] = repoURL

	ref := firstNonEmptyStr(meta["ref"], sess.effectiveRef)
	if ref != "" {
		meta["ref"] = ref
	} else {
		delete(meta, "ref")
	}
	sub := strings.Trim(firstNonEmptyStr(cand.Subpath, meta["subpath"], sess.effectiveSub), "/")
	if sub != "" {
		meta["subpath"] = sub
	} else {
		delete(meta, "subpath")
	}
	if cand.Name != "" && rec.Name != cand.Name {
		meta["remote_skill_name"] = cand.Name
	} else {
		delete(meta, "remote_skill_name")
	}

	return domain.SkillOrigin{
		Type:     domain.OriginPlugin,
		SourceID: firstNonEmptyStr(sess.Result.SourceID, "git"),
		Locator:  repoURL,
		WebURL:   sess.Result.WebURL,
		Meta:     meta,
	}, nil
}

func findSessionCandidate(list []domain.SourceCandidate, target domain.SourceCandidate) (domain.SourceCandidate, bool) {
	for _, c := range list {
		if c.Name != target.Name {
			continue
		}
		if strings.Trim(c.Subpath, "/") != strings.Trim(target.Subpath, "/") {
			continue
		}
		if target.Dir != "" && c.Dir != target.Dir {
			continue
		}
		return c, true
	}
	return domain.SourceCandidate{}, false
}

func checkBindConflict(ctx context.Context, lib *library.Library, rec domain.SkillRecord, origin domain.SkillOrigin, cand domain.SourceCandidate) error {
	summaries, err := lib.ListSummaries(ctx)
	if err != nil {
		return err
	}
	newIdentity := origin.IdentityKey(rec.Name)
	newRepo := firstNonEmptyStr(origin.Meta["repo_url"], origin.Locator)
	newSub := normalizedOriginSubpath(origin)
	newRef := strings.TrimSpace(origin.Meta["ref"])
	newRemote := firstNonEmptyStr(cand.Name, origin.Meta["remote_skill_name"], rec.Name)

	for _, sk := range summaries {
		other := sk.Record
		if other.EffectiveStorageName() == rec.EffectiveStorageName() {
			continue
		}
		if other.IdentityKey() == newIdentity {
			return bindConflictError(newRepo, newRemote)
		}
		otherRepo, otherRef, otherSub, otherRemote, isGit := extractGitOriginInfo(lib, other)
		if !isGit || !sameGitRepo(newRepo, otherRepo) {
			continue
		}
		if otherRef != newRef {
			continue
		}
		if otherSub != newSub {
			continue
		}
		if newSub != "" {
			return bindConflictError(newRepo, newRemote)
		}
		if otherRemote != "" && newRemote != "" && strings.EqualFold(otherRemote, newRemote) {
			return bindConflictError(newRepo, newRemote)
		}
	}
	return nil
}

func extractGitOriginInfo(lib *library.Library, rec domain.SkillRecord) (repo, ref, subpath, remoteName string, ok bool) {
	switch rec.Origin.Type {
	case domain.OriginPlugin:
		if rec.Origin.SourceID != "git" {
			return "", "", "", "", false
		}
		repo = firstNonEmptyStr(rec.Origin.Meta["repo_url"], rec.Origin.Locator)
		ref = strings.TrimSpace(rec.Origin.Meta["ref"])
		subpath = normalizedOriginSubpath(rec.Origin)
		remoteName = firstNonEmptyStr(rec.Origin.Meta["remote_skill_name"], rec.Name)
		return repo, ref, subpath, remoteName, repo != ""
	case domain.OriginGit, domain.OriginNpx:
		repo = rec.Origin.Repository
		subpath = normalizedOriginSubpath(rec.Origin)
		remoteName = firstNonEmptyStr(rec.Origin.Skill, rec.Name)
		if rem, has := lib.RemoteSkillSource(rec); has {
			repo = firstNonEmptyStr(rem.Repo, repo)
			ref = strings.TrimSpace(rem.Ref)
			if remSub := strings.Trim(strings.TrimSpace(rem.Subdir), "/"); remSub != "" && remSub != "." {
				subpath = remSub
			}
		}
		return repo, ref, subpath, remoteName, repo != ""
	default:
		return "", "", "", "", false
	}
}
