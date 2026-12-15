package adoption

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

// ScanOptions configures an adoption discovery scan.
type ScanOptions struct {
	HomeDir     string
	Projects    []string
	Roots       []string // Optional explicit scan roots; if empty, scans HomeDir + Projects.
	LibraryDir  string
	Managed     []domain.SkillSummary
	PluginRoots []string // Optional plugin-contributed skill roots recorded as ReferencePlugin.
}

// CandidateDetail holds extended metadata for an AdoptionCandidate keyed by Candidate.ID.
type CandidateDetail struct {
	Origin          domain.SkillOrigin
	ExistingStorage string
	MarkerHash      string
	Issue           string
}

// EvaluatedCandidate pairs a discovered candidate with its canonical conflict,
// managed, and selectability status computed by the single core adoption rule.
type EvaluatedCandidate struct {
	Candidate       domain.AdoptionCandidate
	Origin          domain.SkillOrigin
	ExistingStorage string
	Issue           string
	Conflict        bool
	AlreadyManaged  bool
	Selectable      bool
}

// ScanResult holds discovered unmanaged skill candidates and scan diagnostics.
type ScanResult struct {
	Candidates []domain.AdoptionCandidate
	Details    map[string]CandidateDetail
	Skipped    []string
}

// EvaluateCandidates computes conflict, already-managed, and selectability state
// for every candidate in scan order.
func (r *ScanResult) EvaluateCandidates() []EvaluatedCandidate {
	if r == nil || len(r.Candidates) == 0 {
		return []EvaluatedCandidate{}
	}
	identityCounts := make(map[string]int, len(r.Candidates))
	identities := make([]string, len(r.Candidates))
	for i, c := range r.Candidates {
		detail := r.Details[c.ID]
		idKey := detail.Origin.IdentityKey(c.Name)
		identities[i] = idKey
		identityCounts[idKey]++
	}
	out := make([]EvaluatedCandidate, 0, len(r.Candidates))
	for i, c := range r.Candidates {
		detail := r.Details[c.ID]
		conflict := identityCounts[identities[i]] > 1
		alreadyManaged := c.InLibrary || detail.ExistingStorage != ""
		selectable := detail.Issue == "" && !conflict
		out = append(out, EvaluatedCandidate{
			Candidate:       c,
			Origin:          detail.Origin,
			ExistingStorage: detail.ExistingStorage,
			Issue:           detail.Issue,
			Conflict:        conflict,
			AlreadyManaged:  alreadyManaged,
			Selectable:      selectable,
		})
	}
	return out
}

// DefaultSelectedIDs returns the set of candidate IDs that are unambiguously selectable.
func (r *ScanResult) DefaultSelectedIDs() map[string]bool {
	evaluated := r.EvaluateCandidates()
	sel := make(map[string]bool, len(evaluated))
	for _, item := range evaluated {
		if item.Selectable {
			sel[item.Candidate.ID] = true
		}
	}
	return sel
}

// VerifyCandidate verifies that a candidate's SKILL.md has not changed since scan time.
func (r *ScanResult) VerifyCandidate(id string) error {
	if r == nil {
		return nil
	}
	detail, ok := r.Details[id]
	if !ok || detail.MarkerHash == "" {
		return nil
	}
	for _, c := range r.Candidates {
		if c.ID != id {
			continue
		}
		cur, err := markerHash(c.Source)
		if err != nil {
			return fmt.Errorf("verify candidate %q: %w", c.Name, err)
		}
		if cur != detail.MarkerHash {
			return fmt.Errorf("skill %q at %s changed since scan: %w", c.Name, c.Source, domain.ErrPresetConflict)
		}
		return nil
	}
	return fmt.Errorf("candidate %q: %w", id, domain.ErrNotFound)
}

// Scanner discovers scattered skills using agent-plugin rules.
type Scanner struct {
	registry *agent.Registry
}

// NewScanner constructs an adoption Scanner backed by an agent.Registry.
func NewScanner(registry *agent.Registry) *Scanner {
	return &Scanner{registry: registry}
}

// Scan walks configured roots to find unmanaged skills, grouping references by canonical source.
func (s *Scanner) Scan(ctx context.Context, opts ScanOptions) (*ScanResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrCanceled, err)
	}

	home := opts.HomeDir
	if home == "" {
		var err error
		home, err = platform.UserHome()
		if err != nil {
			return nil, err
		}
	}
	canonHome, err := canonicalDir(home)
	if err != nil {
		return nil, fmt.Errorf("home directory %q: %w", home, domain.ErrNotFound)
	}

	canonLib := ""
	if opts.LibraryDir != "" {
		canonLib = platform.NormalizePath(opts.LibraryDir)
	}

	rules := BuildRules(ctx, s.registry, canonHome, canonLib)

	roots := opts.Roots
	if len(roots) == 0 {
		roots = append([]string{canonHome}, opts.Projects...)
	}

	st := &scanState{
		ctx:        ctx,
		home:       canonHome,
		library:    canonLib,
		rules:      rules,
		candidates: make(map[string]*candidateEntry),
		locks:      make(map[string]map[string]any),
		visited:    make(map[string]bool),
	}

	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("%w: %v", domain.ErrCanceled, err)
		}
		if root == "" {
			continue
		}
		canonRoot, err := canonicalDir(root)
		if err != nil {
			continue
		}
		st.walk(canonRoot)
	}

	for _, pluginRoot := range opts.PluginRoots {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("%w: %v", domain.ErrCanceled, err)
		}
		if pluginRoot != "" {
			st.scanPluginRoot(pluginRoot)
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrCanceled, err)
	}

	for _, entry := range st.candidates {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("%w: %v", domain.ErrCanceled, err)
		}
		if entry.origin.Type == domain.OriginLocal {
			if gitOrig, ok := detectGitOrigin(ctx, entry.cand.Source, rules); ok {
				entry.origin = gitOrig
			}
		}
	}

	reconcileManaged(st, opts.Managed)
	return buildScanResult(st), nil
}

func reconcileManaged(st *scanState, managed []domain.SkillSummary) {
	managedByPath := make(map[string]domain.SkillSummary, len(managed))
	managedByIdentity := make(map[string]domain.SkillSummary, len(managed))
	for _, sk := range managed {
		if sk.Path != "" {
			managedByPath[platform.NormalizePath(sk.Path)] = sk
		}
		managedByIdentity[sk.Record.IdentityKey()] = sk
	}

	for src, entry := range st.candidates {
		if sk, ok := managedByPath[src]; ok {
			entry.origin = sk.Record.Origin
			entry.existingStorage = sk.Record.EffectiveStorageName()
			entry.cand.InLibrary = true
			continue
		}
		idKey := entry.origin.IdentityKey(entry.cand.Name)
		if sk, ok := managedByIdentity[idKey]; ok {
			entry.existingStorage = sk.Record.EffectiveStorageName()
			entry.cand.InLibrary = true
		}
	}

	for _, ref := range st.deferredLinks {
		if entry, ok := st.candidates[ref.Source]; ok {
			if !hasRefPath(entry.cand.References, ref.Path) {
				entry.cand.References = append(entry.cand.References, ref)
			}
		}
	}
}

func buildScanResult(st *scanState) *ScanResult {
	entries := make([]*candidateEntry, 0, len(st.candidates))
	for _, entry := range st.candidates {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		ki := entries[i].origin.Source().Key()
		kj := entries[j].origin.Source().Key()
		if ki != kj {
			return ki < kj
		}
		if entries[i].cand.Name != entries[j].cand.Name {
			return entries[i].cand.Name < entries[j].cand.Name
		}
		return entries[i].cand.Source < entries[j].cand.Source
	})

	result := &ScanResult{
		Candidates: make([]domain.AdoptionCandidate, 0, len(entries)),
		Details:    make(map[string]CandidateDetail, len(entries)),
		Skipped:    dedupSortedStrings(st.skipped),
	}
	for _, entry := range entries {
		result.Candidates = append(result.Candidates, entry.cand)
		result.Details[entry.cand.ID] = CandidateDetail{
			Origin:          entry.origin,
			ExistingStorage: entry.existingStorage,
			MarkerHash:      entry.markerHash,
			Issue:           entry.issue,
		}
	}
	return result
}

type candidateEntry struct {
	cand            domain.AdoptionCandidate
	origin          domain.SkillOrigin
	existingStorage string
	markerHash      string
	issue           string
}

type scanState struct {
	ctx           context.Context
	home          string
	library       string
	rules         *Rules
	candidates    map[string]*candidateEntry
	deferredLinks []domain.SkillReference
	locks         map[string]map[string]any
	skipped       []string
	visited       map[string]bool
}

func (st *scanState) walk(root string) {
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if st.ctx.Err() != nil {
			return fs.SkipAll
		}
		if walkErr != nil {
			st.skipped = append(st.skipped, p)
			return nil
		}
		if st.rules.IsExcluded(p) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if st.rules.IsSkillRoot(p) {
			st.directRoot(p)
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if subpaths, ok := st.rules.AgentDirSkillSubpaths(p); ok {
			for _, sub := range subpaths {
				st.directRoot(filepath.Join(append([]string{p}, sub...)...))
			}
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		return nil
	})
}

func (st *scanState) directRoot(root string) {
	if st.ctx.Err() != nil {
		return
	}
	target, err := canonicalDir(root)
	if err != nil {
		return
	}
	if st.rules.IsExcluded(target) {
		return
	}
	logicalKey := filepath.Clean(root)
	if st.visited[logicalKey] {
		return
	}
	st.visited[logicalKey] = true

	entries, err := os.ReadDir(root)
	if err != nil {
		st.skipped = append(st.skipped, root)
		return
	}
	for _, entry := range entries {
		if st.ctx.Err() != nil {
			return
		}
		st.observeEntry(filepath.Join(root, entry.Name()), false)
	}
}

func (st *scanState) scanPluginRoot(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if st.ctx.Err() != nil {
			return
		}
		st.observeEntry(filepath.Join(root, entry.Name()), true)
	}
}

func (st *scanState) observeEntry(entryPath string, isPlugin bool) {
	if st.ctx.Err() != nil {
		return
	}
	source, err := canonicalDir(entryPath)
	if err != nil {
		return
	}
	if !isPlugin && st.rules.MatchesIgnoreDir(source) {
		return
	}

	isLink, _ := platform.IsDirLink(entryPath)
	var origTarget *string
	if isLink {
		if t, err := platform.ReadDirLink(entryPath); err == nil {
			origTarget = &t
		}
	}

	if st.library != "" && isPathPrefix(source, st.library) {
		if isLink {
			st.deferredLinks = append(st.deferredLinks, domain.SkillReference{
				Path:           filepath.Clean(entryPath),
				Source:         source,
				Kind:           domain.ReferenceLink,
				OriginalTarget: origTarget,
			})
		}
		return
	}

	if !isPlugin && st.rules.IsExcluded(source) {
		return
	}

	name, desc, err := readSkillMarker(filepath.Join(source, "SKILL.md"))
	if err != nil {
		return
	}
	hash, err := markerHash(source)
	if err != nil {
		return
	}

	origin := st.detectOrigin(entryPath, source, name)
	ref := domain.SkillReference{
		Path:           filepath.Clean(entryPath),
		Source:         source,
		Kind:           classifyReferenceKind(entryPath, isLink, isPlugin),
		OriginalTarget: origTarget,
	}

	existing, ok := st.candidates[source]
	if !ok {
		existing = &candidateEntry{
			cand: domain.AdoptionCandidate{
				ID:          source,
				Name:        name,
				Description: desc,
				Source:      source,
				References:  []domain.SkillReference{},
			},
			origin:     origin,
			markerHash: hash,
		}
		st.candidates[source] = existing
	} else if origin.Type != domain.OriginLocal {
		if existing.origin.Type == domain.OriginLocal {
			existing.origin = origin
		} else if existing.origin.IdentityKey(name) != origin.IdentityKey(name) {
			existing.issue = "conflicting origins observed for skill"
		}
	}

	if !hasRefPath(existing.cand.References, ref.Path) {
		existing.cand.References = append(existing.cand.References, ref)
	}
}
