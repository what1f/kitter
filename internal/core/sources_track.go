package core

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/source"
	"github.com/what1f/kitter/internal/domain"
)

// annotateScanResult classifies candidates into New / Available / Installed against the local
// library and prior source scan history, sorts them by status, and inherits a shared group.
func annotateScanResult(lib *library.Library, res *domain.SourceFetchResult) {
	if lib == nil || res == nil {
		return
	}
	src := domain.SkillSource{
		Type:        domain.OriginPlugin,
		SourceID:    res.SourceID,
		Locator:     res.Locator,
		Scope:       res.Scope,
		WebURLValue: res.WebURL,
	}
	srcKey := src.Key()
	existingRec, hasSource := lib.SourceRecord(srcKey)

	discoveredSet := make(map[string]bool, len(existingRec.DiscoveredSkills))
	for _, n := range existingRec.DiscoveredSkills {
		discoveredSet[n] = true
	}

	activeSkills := activeSkillsForSource(lib, srcKey)
	for _, sk := range activeSkills {
		discoveredSet[sk.Name] = true
	}
	res.IsKnownSource = (hasSource && (len(existingRec.DiscoveredSkills) > 0 || len(existingRec.AddedSkills) > 0)) || len(activeSkills) > 0

	for i := range res.Candidates {
		cand := &res.Candidates[i]
		origin := domain.SkillOrigin{
			Type:     domain.OriginPlugin,
			SourceID: res.SourceID,
			Locator:  firstNonEmptyStr(cand.Locator, res.Locator),
			WebURL:   res.WebURL,
			Meta:     cand.Meta,
		}
		if lib.ContainsIdentity(origin.IdentityKey(cand.Name)) || matchesInstalledByLocation(lib, srcKey, *cand) {
			cand.Status = domain.CandidateStatusInstalled
		} else if res.IsKnownSource && discoveredSet[cand.Name] {
			cand.Status = domain.CandidateStatusAvailable
		} else {
			cand.Status = domain.CandidateStatusNew
		}
	}

	if _, gName := commonGroupForSkills(activeSkills, lib.Groups()); gName != "" {
		res.DefaultGroupName = gName
	}
}

// ImportNew imports only candidates classified as CandidateStatusNew into the central library.
func (sess *SourceScanSession) ImportNew(groupName string) (source.ImportSummary, error) {
	if sess == nil || sess.Result == nil {
		return source.ImportSummary{}, fmt.Errorf("source scan session is empty: %w", domain.ErrInvalidArgument)
	}
	var newNames []string
	for _, c := range sess.Result.Candidates {
		if c.Status == domain.CandidateStatusNew {
			newNames = append(newNames, c.Name)
		}
	}
	if len(newNames) == 0 {
		// Record the scan so checked/discovered state stays current, without importing skipped skills.
		return sess.recordEmptyRescan()
	}
	return sess.Import(newNames, groupName)
}

func (sess *SourceScanSession) recordEmptyRescan() (source.ImportSummary, error) {
	sess.svc.mu.Lock()
	defer sess.svc.mu.Unlock()
	res := sess.Result
	discovered := make([]string, 0, len(res.Candidates))
	var summary source.ImportSummary
	for _, cand := range res.Candidates {
		if cand.Name != "" {
			discovered = append(discovered, cand.Name)
		}
		if cand.Status == domain.CandidateStatusInstalled {
			summary.Skipped++
		}
	}
	src := domain.SkillSource{
		Type:        domain.OriginPlugin,
		SourceID:    res.SourceID,
		Locator:     res.Locator,
		Scope:       res.Scope,
		WebURLValue: res.WebURL,
	}
	return summary, sess.svc.lib.RecordEmptyRescan(src, res, discovered)
}

// ListTrackedSources returns all active, rescannable sources that currently own at least one
// skill in the library, sorted with sources having pending new skills first.
func (s *Service) ListTrackedSources() []domain.TrackedSource {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return listTrackedSourcesLocked(s.lib, s.homeDir)
}

// PendingNewSkillCount returns the total count of pending new upstream skills across active tracked sources.
func (s *Service) PendingNewSkillCount() int {
	total := 0
	for _, ts := range s.ListTrackedSources() {
		total += len(ts.PendingNewSkills)
	}
	return total
}

// TrackedSourceByKey looks up an active tracked source by exact source key.
func (s *Service) TrackedSourceByKey(key string) (domain.TrackedSource, bool) {
	for _, ts := range s.ListTrackedSources() {
		if ts.Key == key {
			return ts, true
		}
	}
	return domain.TrackedSource{}, false
}

// ResolveTrackedSource resolves a tracked source by exact key, or unambiguously by label, locator,
// display input, web URL, or group name.
func (s *Service) ResolveTrackedSource(selector string) (domain.TrackedSource, error) {
	q := strings.TrimSpace(selector)
	if q == "" {
		return domain.TrackedSource{}, fmt.Errorf("source selector cannot be empty: %w", domain.ErrInvalidArgument)
	}
	all := s.ListTrackedSources()
	qLower := strings.ToLower(q)
	qTrim := strings.TrimSuffix(strings.TrimSuffix(qLower, "/"), ".git")

	var directMatches, groupMatches []domain.TrackedSource
	for _, ts := range all {
		if ts.Key == q {
			return ts, nil
		}
		locTrim := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(ts.Source.Locator), "/"), ".git")
		webTrim := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(ts.WebURL), "/"), ".git")
		if strings.EqualFold(ts.Label, q) || strings.EqualFold(ts.DisplayInput, q) ||
			strings.EqualFold(ts.Source.Locator, q) || (ts.WebURL != "" && strings.EqualFold(ts.WebURL, q)) ||
			(qTrim != "" && (locTrim == qTrim || (webTrim != "" && webTrim == qTrim))) {
			directMatches = append(directMatches, ts)
			continue
		}
		if ts.GroupName != "" && strings.EqualFold(ts.GroupName, q) {
			groupMatches = append(groupMatches, ts)
		}
	}
	if len(directMatches) == 1 {
		return directMatches[0], nil
	}
	if len(directMatches) > 1 {
		return domain.TrackedSource{}, fmt.Errorf("multiple tracked sources match %q; specify the scoped label or source key: %w", q, domain.ErrInvalidArgument)
	}
	if len(groupMatches) == 1 {
		return groupMatches[0], nil
	}
	if len(groupMatches) > 1 {
		return domain.TrackedSource{}, fmt.Errorf("multiple tracked sources match %q; specify the repository label or URL: %w", q, domain.ErrInvalidArgument)
	}
	return domain.TrackedSource{}, fmt.Errorf("tracked source %q not found: %w", q, domain.ErrNotFound)
}

// RescanSource re-fetches an active tracked source using its persisted scope and returns a classified scan session.
func (s *Service) RescanSource(ctx context.Context, sourceKey string) (*SourceScanSession, domain.TrackedSource, error) {
	ts, ok := s.TrackedSourceByKey(sourceKey)
	if !ok {
		return nil, domain.TrackedSource{}, fmt.Errorf("tracked source %q not found: %w", sourceKey, domain.ErrNotFound)
	}
	sess, err := s.ScanSource(ctx, ts.SourceID, ts.RescanInput)
	if err != nil {
		return nil, ts, err
	}
	if ts.GroupName != "" {
		sess.Result.DefaultGroupName = ts.GroupName
	}
	return sess, ts, nil
}

// DismissSourceNewSkills acknowledges pending new skills for sourceKey so future checks stop alerting on them.
func (s *Service) DismissSourceNewSkills(sourceKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lib.DismissSourcePendingNew(sourceKey)
}

// checkTrackedSourcesForNewSkills inspects active rescannable sources after skill update checks.
// For Git sources it reuses observed remote commit OIDs to skip cloning unchanged repositories.
func (s *Service) checkTrackedSourcesForNewSkills(ctx context.Context, observedRevs map[string]string) {
	tracked := s.ListTrackedSources()
	for _, ts := range tracked {
		if ctx.Err() != nil {
			return
		}
		baseline := firstNonEmptyStr(ts.CheckedRevision, ts.LastRevision)
		remoteRev := strings.TrimSpace(observedRevs[ts.Key])
		if ts.SourceID == "git" {
			if remoteRev == "" {
				continue
			}
			if baseline != "" && remoteRev == baseline {
				continue
			}
		}

		sess, err := s.ScanSource(ctx, ts.SourceID, ts.RescanInput)
		if err != nil || sess == nil || sess.Result == nil {
			continue
		}
		var pendingNew []string
		for _, cand := range sess.Result.Candidates {
			if cand.Status == domain.CandidateStatusNew && cand.Name != "" {
				pendingNew = append(pendingNew, cand.Name)
			}
		}
		checkedRev := firstNonEmptyStr(sess.Result.Revision, remoteRev)
		_ = sess.Close()

		s.mu.Lock()
		_ = s.lib.SetSourceCheckState(ts.Key, checkedRev, pendingNew, &ts)
		s.mu.Unlock()
	}
}

func listTrackedSourcesLocked(lib *library.Library, homeDir string) []domain.TrackedSource {
	if lib == nil {
		return nil
	}
	skills := lib.AllSkillRecords()
	bySource := make(map[string][]domain.SkillRecord)
	for _, sk := range skills {
		if sk.Origin.IsBuiltin() || sk.Origin.Type != domain.OriginPlugin || isNonRescannableOrigin(sk.Origin) {
			continue
		}
		if !lib.ContainsIdentity(sk.IdentityKey()) {
			continue
		}
		key := sk.Origin.Source().Key()
		bySource[key] = append(bySource[key], sk)
	}
	if len(bySource) == 0 {
		return []domain.TrackedSource{}
	}

	groups := lib.Groups()
	sourceRecs := make(map[string]domain.SkillSourceRecord)
	for _, sr := range lib.SourceRecords() {
		sourceRecs[sr.Source.Key()] = sr
	}

	out := make([]domain.TrackedSource, 0, len(bySource))
	for key, members := range bySource {
		sr, hasRec := sourceRecs[key]
		src := members[0].Origin.Source()
		if hasRec {
			src = sr.Source
		}
		rescanInput := strings.TrimSpace(sr.RescanInput)
		displayInput := strings.TrimSpace(sr.DisplayInput)
		label := strings.TrimSpace(sr.Label)
		lastRev := strings.TrimSpace(sr.LastRevision)

		if rescanInput == "" && !sr.NonRescannable {
			rescanInput, displayInput, label, lastRev = synthesizeTrackedFallback(src, members, homeDir, displayInput, label, lastRev)
		}
		if rescanInput == "" {
			continue
		}
		if label == "" {
			label = deriveTrackedLabel(src, displayInput)
		}
		label = decorateScopedLabel(label, src.Scope)
		if displayInput == "" {
			displayInput = firstNonEmptyStr(src.WebURL(), src.Locator, label)
		}

		// Filter out any pending names that are now present in the library.
		installedNames := make(map[string]bool, len(members))
		for _, m := range members {
			installedNames[m.Name] = true
		}
		var pending []string
		for _, p := range sr.PendingNewSkills {
			if p != "" && !installedNames[p] {
				pending = append(pending, p)
			}
		}

		gid, gname := commonGroupForSkills(members, groups)
		out = append(out, domain.TrackedSource{
			Key:              key,
			Source:           src,
			SourceID:         src.SourceID,
			Label:            label,
			DisplayInput:     displayInput,
			RescanInput:      rescanInput,
			WebURL:           src.WebURL(),
			GroupID:          gid,
			GroupName:        gname,
			AddedCount:       len(members),
			PendingNewSkills: pending,
			LastRevision:     lastRev,
			CheckedRevision:  strings.TrimSpace(sr.CheckedRevision),
		})
	}

	sort.Slice(out, func(i, j int) bool {
		hi := len(out[i].PendingNewSkills) > 0
		hj := len(out[j].PendingNewSkills) > 0
		if hi != hj {
			return hi
		}
		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}
		return out[i].Key < out[j].Key
	})
	return out
}
