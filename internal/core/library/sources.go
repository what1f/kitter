package library

import (
	"fmt"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

// SourceRecord returns the persisted record for sourceKey, if present.
func (l *Library) SourceRecord(sourceKey string) (domain.SkillSourceRecord, bool) {
	rec, ok := l.registry.Sources[sourceKey]
	if !ok {
		return domain.SkillSourceRecord{}, false
	}
	rec.DiscoveredSkills = append([]string(nil), rec.DiscoveredSkills...)
	rec.AddedSkills = append([]string(nil), rec.AddedSkills...)
	rec.PendingNewSkills = append([]string(nil), rec.PendingNewSkills...)
	return rec, true
}

// AllSkillRecords returns copies of all persisted skill records in deterministic order.
func (l *Library) AllSkillRecords() []domain.SkillRecord {
	keys := make([]string, 0, len(l.registry.Skills))
	for k := range l.registry.Skills {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]domain.SkillRecord, 0, len(keys))
	for _, k := range keys {
		out = append(out, l.registry.Skills[k])
	}
	return out
}

// RecordSourceScan records metadata and discovered/added skills from a Source plugin scan.
// Reloads the latest registry from disk when reloadDisk is true (e.g. empty rescan) so concurrent
// updates from another process are preserved. Non-rescannable single-skill scans never overwrite
// collection-level rescan metadata.
func (l *Library) RecordSourceScan(
	src domain.SkillSource,
	res *domain.SourceFetchResult,
	discovered, added []string,
) error {
	return l.recordSourceScan(src, res, discovered, added, false)
}

// RecordEmptyRescan reloads the latest registry from disk and records an empty rescan result
// without clobbering concurrent skill/group edits from another process.
func (l *Library) RecordEmptyRescan(
	src domain.SkillSource,
	res *domain.SourceFetchResult,
	discovered []string,
) error {
	return l.recordSourceScan(src, res, discovered, nil, true)
}

func (l *Library) recordSourceScan(
	src domain.SkillSource,
	res *domain.SourceFetchResult,
	discovered, added []string,
	reloadDisk bool,
) error {
	target := l
	if reloadDisk {
		latest, err := OpenWithAgents(l.dataDir, l.agentReg)
		if err != nil {
			return err
		}
		target = latest
	}
	key := src.Key()
	rec, ok := target.registry.Sources[key]
	if !ok {
		rec = domain.SkillSourceRecord{Source: src}
	}
	rec.Source = src
	if res != nil {
		if strings.TrimSpace(res.RescanInput) != "" {
			rec.RescanInput = strings.TrimSpace(res.RescanInput)
			rec.NonRescannable = false
			if strings.TrimSpace(res.SourceLabel) != "" {
				rec.Label = strings.TrimSpace(res.SourceLabel)
			}
			if strings.TrimSpace(res.DisplayInput) != "" {
				rec.DisplayInput = strings.TrimSpace(res.DisplayInput)
			}
			if strings.TrimSpace(res.Revision) != "" {
				rec.LastRevision = strings.TrimSpace(res.Revision)
				rec.CheckedRevision = strings.TrimSpace(res.Revision)
			}
			rec.DiscoveredSkills = dedupSorted(append(append([]string(nil), discovered...), added...))
			rec.PendingNewSkills = nil
		} else if rec.RescanInput == "" {
			rec.NonRescannable = true
			if rec.Label == "" && strings.TrimSpace(res.SourceLabel) != "" {
				rec.Label = strings.TrimSpace(res.SourceLabel)
			}
			if rec.DisplayInput == "" && strings.TrimSpace(res.DisplayInput) != "" {
				rec.DisplayInput = strings.TrimSpace(res.DisplayInput)
			}
			rec.DiscoveredSkills = dedupSorted(append(rec.DiscoveredSkills, discovered...))
		}
	} else {
		rec.DiscoveredSkills = dedupSorted(append(rec.DiscoveredSkills, discovered...))
	}
	rec.AddedSkills = dedupSorted(append(rec.AddedSkills, added...))
	if len(rec.PendingNewSkills) > 0 && len(discovered) > 0 {
		seen := make(map[string]bool, len(discovered)+len(added))
		for _, n := range discovered {
			seen[n] = true
		}
		for _, n := range added {
			seen[n] = true
		}
		var remaining []string
		for _, p := range rec.PendingNewSkills {
			if !seen[p] {
				remaining = append(remaining, p)
			}
		}
		rec.PendingNewSkills = dedupSorted(remaining)
	}
	target.registry.Sources[key] = rec
	if err := target.Save(); err != nil {
		return err
	}
	if reloadDisk {
		l.Config = target.Config
		l.registry = target.registry
	}
	return nil
}

// SetSourceCheckState persists the latest checked upstream revision and discovered pending new skills.
// It reconciles against the latest registry on disk so concurrent imports, dismissals, or deletions
// cannot be overwritten by an older background scan snapshot.
func (l *Library) SetSourceCheckState(key, checkedRev string, pendingNew []string, meta *domain.TrackedSource) error {
	latest, err := OpenWithAgents(l.dataDir, l.agentReg)
	if err != nil {
		return err
	}
	rec, ok := latest.registry.Sources[key]
	if !ok {
		if meta == nil {
			return nil
		}
		rec = domain.SkillSourceRecord{Source: meta.Source}
	}
	if rec.NonRescannable {
		return nil
	}

	// Collect active on-disk skills currently belonging to this source.
	activeInstalled := make(map[string]bool)
	for _, sk := range latest.registry.Skills {
		if sk.Origin.IsBuiltin() || sk.Origin.Source().Key() != key {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(sk.Origin.Meta["non_rescannable"]), "true") {
			continue
		}
		if latest.ContainsIdentity(sk.IdentityKey()) {
			activeInstalled[sk.Name] = true
		}
	}
	if len(activeInstalled) == 0 {
		if len(rec.PendingNewSkills) > 0 {
			rec.PendingNewSkills = nil
			latest.registry.Sources[key] = rec
			if err := latest.Save(); err != nil {
				return err
			}
			l.Config = latest.Config
			l.registry = latest.registry
		}
		return nil
	}

	if meta != nil {
		if rec.Label == "" && meta.Label != "" {
			rec.Label = meta.Label
		}
		if rec.DisplayInput == "" && meta.DisplayInput != "" {
			rec.DisplayInput = meta.DisplayInput
		}
		if rec.RescanInput == "" && meta.RescanInput != "" {
			rec.RescanInput = meta.RescanInput
		}
	}

	rev := strings.TrimSpace(checkedRev)
	if rev != "" {
		rec.CheckedRevision = rev
	}
	if rev != "" && strings.TrimSpace(rec.LastRevision) == rev {
		rec.PendingNewSkills = nil
	} else {
		seen := make(map[string]bool, len(rec.DiscoveredSkills)+len(rec.AddedSkills)+len(activeInstalled))
		for _, n := range rec.DiscoveredSkills {
			seen[n] = true
		}
		for _, n := range rec.AddedSkills {
			seen[n] = true
		}
		for n := range activeInstalled {
			seen[n] = true
		}
		var filtered []string
		for _, n := range pendingNew {
			if n != "" && !seen[n] {
				filtered = append(filtered, n)
			}
		}
		rec.PendingNewSkills = dedupSorted(filtered)
	}

	latest.registry.Sources[key] = rec
	if err := latest.Save(); err != nil {
		return err
	}
	l.Config = latest.Config
	l.registry = latest.registry
	return nil
}

// DismissSourcePendingNew acknowledges currently pending new skills for a source so they
// are treated as seen on future checks.
func (l *Library) DismissSourcePendingNew(key string) error {
	latest, err := OpenWithAgents(l.dataDir, l.agentReg)
	if err != nil {
		return err
	}
	rec, ok := latest.registry.Sources[key]
	if !ok {
		return fmt.Errorf("source %q not found: %w", key, domain.ErrNotFound)
	}
	if len(rec.PendingNewSkills) > 0 {
		rec.DiscoveredSkills = dedupSorted(append(rec.DiscoveredSkills, rec.PendingNewSkills...))
		rec.PendingNewSkills = nil
	}
	if strings.TrimSpace(rec.CheckedRevision) != "" {
		rec.LastRevision = strings.TrimSpace(rec.CheckedRevision)
	}
	latest.registry.Sources[key] = rec
	if err := latest.Save(); err != nil {
		return err
	}
	l.Config = latest.Config
	l.registry = latest.registry
	return nil
}
