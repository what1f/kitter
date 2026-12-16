package sync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

const (
	ConflictsFileName = "sync-conflicts.json"
	ConflictsDirName  = "sync-conflicts"
	SnapshotsDirName  = "sync-snapshots"
)

// MergeAction describes the resolved 3-way merge operation for a single skill.
type MergeAction string

const (
	ActionKeepLocal           MergeAction = "keep_local"
	ActionTakeRemote          MergeAction = "take_remote"
	ActionDeleteLocal         MergeAction = "delete_local"
	ActionMergeMetaAndContent MergeAction = "merge_meta_and_content"
	ActionConflict            MergeAction = "conflict"
)

// SkillMergeDecision records the 3-way merge outcome for one skill storage key.
type SkillMergeDecision struct {
	StorageName string
	Action      MergeAction
	Base        *BundleSkillEntry
	Local       *BundleSkillEntry
	Remote      *BundleSkillEntry
	ContentFrom string
	MetaFrom    string
	Conflict    *domain.SyncConflict
}

// MergePlan summarizes all per-skill merge decisions between base, local, and remote manifests.
type MergePlan struct {
	Decisions     []SkillMergeDecision
	Conflicts     []domain.SyncConflict
	LocalChanged  bool
	RemoteChanged bool
}

// PlanMerge computes a non-blocking per-skill 3-way merge plan without text-line merging.
func PlanMerge(base, local, remote *BundleManifest) MergePlan {
	keySet := map[string]struct{}{}
	for _, m := range []*BundleManifest{base, local, remote} {
		if m != nil {
			for k := range m.Skills {
				if k != "" && k != domain.BuiltinSkillStorage {
					keySet[k] = struct{}{}
				}
			}
		}
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var localDev, remoteDev string
	if local != nil {
		localDev = local.DeviceName
	}
	if remote != nil {
		remoteDev = remote.DeviceName
	}
	plan := MergePlan{Decisions: make([]SkillMergeDecision, 0, len(keys)), Conflicts: []domain.SyncConflict{}}
	for _, k := range keys {
		b, l, r := lookupEntry(base, k), lookupEntry(local, k), lookupEntry(remote, k)
		if (l != nil && l.SkippedTooLarge) || (r != nil && r.SkippedTooLarge) {
			plan.Decisions = append(plan.Decisions, SkillMergeDecision{StorageName: k, Action: ActionKeepLocal, Base: b, Local: l, Remote: r})
			continue
		}
		if dec, lChg, rChg := decideSkill(k, b, l, r, localDev, remoteDev); dec != nil {
			plan.Decisions = append(plan.Decisions, *dec)
			if dec.Conflict != nil {
				plan.Conflicts = append(plan.Conflicts, *dec.Conflict)
			}
			plan.LocalChanged = plan.LocalChanged || lChg
			plan.RemoteChanged = plan.RemoteChanged || rChg
		}
	}
	return plan
}

func decideSkill(storage string, b, l, r *BundleSkillEntry, localDev, remoteDev string) (*SkillMergeDecision, bool, bool) {
	if l == nil && r == nil {
		return nil, false, false
	}
	ret := func(act MergeAction, lChg, rChg bool) (*SkillMergeDecision, bool, bool) {
		return &SkillMergeDecision{StorageName: storage, Action: act, Base: b, Local: l, Remote: r}, lChg, rChg
	}
	retMerge := func(contentFrom, metaFrom string, lChg, rChg bool) (*SkillMergeDecision, bool, bool) {
		return &SkillMergeDecision{
			StorageName: storage, Action: ActionMergeMetaAndContent, Base: b, Local: l, Remote: r,
			ContentFrom: contentFrom, MetaFrom: metaFrom,
		}, lChg, rChg
	}
	retConflict := func(summary string) (*SkillMergeDecision, bool, bool) {
		return &SkillMergeDecision{
			StorageName: storage, Action: ActionConflict, Base: b, Local: l, Remote: r,
			Conflict: buildConflict(storage, l, r, localDev, remoteDev, summary),
		}, false, false
	}
	metaTieBreak := func() (*SkillMergeDecision, bool, bool) {
		if r.ModifiedAt > l.ModifiedAt {
			return retMerge("local", "remote", true, false)
		}
		return ret(ActionKeepLocal, false, true)
	}

	if b == nil {
		switch {
		case l != nil && r == nil:
			return ret(ActionKeepLocal, false, true)
		case l == nil && r != nil:
			return ret(ActionTakeRemote, true, false)
		case l.ContentHash == r.ContentHash && l.MetaHash == r.MetaHash:
			return ret(ActionKeepLocal, false, false)
		case l.ContentHash == r.ContentHash:
			return metaTieBreak()
		default:
			return retConflict("skill added with different content on both devices")
		}
	}
	if l == nil {
		if r.ContentHash == b.ContentHash && r.MetaHash == b.MetaHash {
			return ret(ActionKeepLocal, false, true)
		}
		return ret(ActionTakeRemote, true, false)
	}
	if r == nil {
		if l.ContentHash == b.ContentHash && l.MetaHash == b.MetaHash {
			return ret(ActionDeleteLocal, true, false)
		}
		return ret(ActionKeepLocal, false, true)
	}

	lContentChg, rContentChg := l.ContentHash != b.ContentHash, r.ContentHash != b.ContentHash
	lMetaChg, rMetaChg := l.MetaHash != b.MetaHash, r.MetaHash != b.MetaHash

	switch {
	case !lContentChg && !lMetaChg && !rContentChg && !rMetaChg:
		return ret(ActionKeepLocal, false, false)
	case !lContentChg && !lMetaChg:
		return ret(ActionTakeRemote, true, false)
	case !rContentChg && !rMetaChg:
		return ret(ActionKeepLocal, false, true)
	case l.ContentHash == r.ContentHash && l.MetaHash == r.MetaHash:
		return ret(ActionKeepLocal, false, false)
	case lContentChg && !rContentChg && rMetaChg:
		return retMerge("local", "remote", true, true)
	case !lContentChg && rContentChg && lMetaChg:
		return retMerge("remote", "local", true, true)
	case l.ContentHash == r.ContentHash && !lMetaChg && rMetaChg:
		return retMerge("local", "remote", true, false)
	case l.ContentHash == r.ContentHash && lMetaChg && !rMetaChg:
		return ret(ActionKeepLocal, false, true)
	case l.ContentHash == r.ContentHash:
		return metaTieBreak()
	default:
		return retConflict("skill content modified on both devices")
	}
}

func buildConflict(storage string, l, r *BundleSkillEntry, localDev, remoteDev, summary string) *domain.SyncConflict {
	c := &domain.SyncConflict{SkillName: storage, StorageName: storage, LocalDevice: localDev, RemoteDevice: remoteDev, Summary: summary}
	if l != nil {
		if l.Name != "" {
			c.SkillName = l.Name
		}
		c.LocalModifiedAt = l.ModifiedAt
	}
	if r != nil {
		if c.SkillName == storage && r.Name != "" {
			c.SkillName = r.Name
		}
		c.RemoteModifiedAt = r.ModifiedAt
	}
	return c
}

func lookupEntry(m *BundleManifest, key string) *BundleSkillEntry {
	if m == nil || m.Skills == nil {
		return nil
	}
	if entry, ok := m.Skills[key]; ok {
		return &entry
	}
	return nil
}

// ListPendingConflicts reads unresolved sync conflicts from <dataDir>/sync-conflicts.json.
func ListPendingConflicts(dataDir string) ([]domain.SyncConflict, error) {
	if dataDir == "" {
		return nil, fmt.Errorf("dataDir is empty: %w", domain.ErrInvalidArgument)
	}
	var list []domain.SyncConflict
	if _, err := loadOptionalJSON(filepath.Join(dataDir, ConflictsFileName), &list); err != nil {
		return nil, fmt.Errorf("load %s: %w", ConflictsFileName, err)
	}
	if list == nil {
		list = []domain.SyncConflict{}
	}
	return list, nil
}

// SavePendingConflicts atomically writes unresolved sync conflicts to <dataDir>/sync-conflicts.json.
func SavePendingConflicts(dataDir string, conflicts []domain.SyncConflict) error {
	if dataDir == "" {
		return fmt.Errorf("dataDir is empty: %w", domain.ErrInvalidArgument)
	}
	if conflicts == nil {
		conflicts = []domain.SyncConflict{}
	}
	sort.Slice(conflicts, func(i, j int) bool { return conflicts[i].StorageName < conflicts[j].StorageName })
	return platform.SaveJSON(filepath.Join(dataDir, ConflictsFileName), conflicts)
}

// PersistConflictRemoteCopy saves the remote skill files and metadata under <dataDir>/sync-conflicts/<storage>.
func PersistConflictRemoteCopy(dataDir, remoteBundleDir, storageName string, entry BundleSkillEntry) error {
	if err := validateStorageName(storageName); err != nil {
		return err
	}
	if err := replaceDirAtomically(filepath.Join(remoteBundleDir, "skills", storageName), filepath.Join(dataDir, ConflictsDirName, storageName)); err != nil {
		return fmt.Errorf("persist remote conflict copy %s: %w", storageName, err)
	}
	return platform.SaveJSON(filepath.Join(dataDir, ConflictsDirName, storageName+".meta.json"), &entry)
}

// SaveSafetySnapshot creates a local backup bundle under <dataDir>/sync-snapshots/.
func SaveSafetySnapshot(dataDir, libraryDir, label string) (string, error) {
	if dataDir == "" || libraryDir == "" {
		return "", fmt.Errorf("dataDir and libraryDir are required: %w", domain.ErrInvalidArgument)
	}
	stamp := time.Now().UTC().Format("20060102-150405.000")
	snapDir := filepath.Join(dataDir, SnapshotsDirName, stamp+"-"+sanitizeSnapshotLabel(label))
	host, _ := os.Hostname()
	if _, err := PackBundle(dataDir, libraryDir, snapDir, host); err != nil {
		return "", fmt.Errorf("save safety snapshot: %w", err)
	}
	return snapDir, nil
}

// ResolveConflict applies a user's resolution choice for one pending conflicted skill.
// A local safety snapshot is saved under <dataDir>/sync-snapshots/ before mutating state.
func ResolveConflict(dataDir, libraryDir, storageName string, choice domain.SyncConflictChoice) error {
	if dataDir == "" || libraryDir == "" || validateStorageName(storageName) != nil {
		return fmt.Errorf("invalid conflict resolution arguments: %w", domain.ErrInvalidArgument)
	}
	if choice != domain.SyncChoiceLocal && choice != domain.SyncChoiceRemote && choice != domain.SyncChoiceBoth {
		return fmt.Errorf("invalid conflict choice %q: %w", choice, domain.ErrInvalidArgument)
	}
	pending, err := ListPendingConflicts(dataDir)
	if err != nil {
		return err
	}
	idx := -1
	for i, c := range pending {
		if c.StorageName == storageName {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("no pending sync conflict for %q: %w", storageName, domain.ErrNotFound)
	}
	if _, err := SaveSafetySnapshot(dataDir, libraryDir, "resolve-"+storageName); err != nil {
		return err
	}

	remoteDir := filepath.Join(dataDir, ConflictsDirName, storageName)
	metaPath := filepath.Join(dataDir, ConflictsDirName, storageName+".meta.json")
	var remoteEntry BundleSkillEntry
	hasMeta, _ := loadOptionalJSON(metaPath, &remoteEntry)
	if choice != domain.SyncChoiceLocal {
		if _, err := os.Stat(remoteDir); err != nil {
			return fmt.Errorf("missing remote conflict copy for %s: %w", storageName, err)
		}
	}
	switch choice {
	case domain.SyncChoiceRemote:
		if err := replaceDirAtomically(remoteDir, filepath.Join(libraryDir, storageName)); err != nil {
			return err
		}
		if hasMeta {
			if err := upsertSkillMetadata(dataDir, storageName, remoteEntry); err != nil {
				return err
			}
		}
	case domain.SyncChoiceBoth:
		reg, err := loadRegistry(dataDir)
		if err != nil {
			return err
		}
		baseName := storageName
		if hasMeta && remoteEntry.Name != "" {
			baseName = remoteEntry.Name
		}
		newStorage := uniqueRemoteStorageName(libraryDir, reg.Skills, baseName)
		if err := replaceDirAtomically(remoteDir, filepath.Join(libraryDir, newStorage)); err != nil {
			return err
		}
		entry := remoteEntry
		if !hasMeta {
			entry = BundleSkillEntry{Origin: domain.SkillOrigin{Type: domain.OriginUnknown}}
		}
		entry.Name, entry.StorageName = newStorage, newStorage
		if err := upsertSkillMetadata(dataDir, newStorage, entry); err != nil {
			return err
		}
	}
	_ = os.RemoveAll(remoteDir)
	_ = os.Remove(metaPath)
	return SavePendingConflicts(dataDir, append(pending[:idx], pending[idx+1:]...))
}

func upsertSkillMetadata(dataDir, storageName string, entry BundleSkillEntry) error {
	return withRegAndTags(dataDir, func(reg *portableRegistry, tagStore *tags.Store) (bool, error) {
		applySkillEntryMetadata(reg, tagStore, storageName, entry)
		return true, nil
	})
}

func applySkillEntryMetadata(reg *portableRegistry, tagStore *tags.Store, storageName string, entry BundleSkillEntry) {
	rec := reg.Skills[storageName]
	if entry.Name != "" {
		rec.Name = entry.Name
	} else if rec.Name == "" {
		rec.Name = storageName
	}
	rec.StorageName = storageName
	rec.CustomDescription = cloneStrPtr(entry.CustomDescription)
	if entry.Origin.Type != "" {
		rec.Origin = entry.Origin
	}
	rec.GroupID = nil
	if entry.GroupName != "" {
		gid := ensureGroupByName(reg, entry.GroupName)
		rec.GroupID = &gid
	}
	rec.LastOperatedAt = uint64(time.Now().UnixMilli())
	reg.Skills[storageName] = rec

	if entry.TriggerMode != "" && entry.TriggerMode != domain.TriggerFollowSkill {
		ov := reg.TriggerOverrides[storageName]
		ov.Mode = entry.TriggerMode
		reg.TriggerOverrides[storageName] = ov
	} else {
		delete(reg.TriggerOverrides, storageName)
	}
	if tagStore != nil && tagStore.Skills != nil {
		tagStore.Skills.RemoveItem(storageName)
		for _, p := range entry.Tags {
			if id, ok := ensureTagPath(tagStore.Skills, p); ok {
				tagStore.Skills.Assign(storageName, id)
			}
		}
	}
}

func ensureGroupByName(reg *portableRegistry, name string) string {
	for _, g := range reg.Groups {
		if strings.EqualFold(g.Name, name) {
			return g.ID
		}
	}
	id := fmt.Sprintf("grp-%d", time.Now().UnixNano())
	reg.Groups = append(reg.Groups, domain.SkillGroup{ID: id, Name: name, CreatedAt: uint64(time.Now().UnixMilli())})
	return id
}

func ensureTagPath(ts *tags.TagSet, fullPath string) (domain.TagID, bool) {
	trimmed := strings.TrimSpace(fullPath)
	if trimmed == "" {
		return 0, false
	}
	if id, ok := ts.FindPath(trimmed); ok {
		return id, true
	}
	var parent *domain.TagID
	var curPath string
	var lastID domain.TagID
	for _, part := range strings.Split(trimmed, "/") {
		seg := strings.TrimSpace(part)
		if seg == "" {
			continue
		}
		curPath = strings.TrimPrefix(curPath+"/"+seg, "/")
		id, ok := ts.FindPath(curPath)
		if !ok {
			var err error
			if id, err = ts.Add(seg, parent); err != nil {
				return 0, false
			}
		}
		cp := id
		parent, lastID = &cp, id
	}
	return lastID, lastID != 0
}

func uniqueRemoteStorageName(libraryDir string, skills map[string]domain.SkillRecord, baseName string) string {
	slug := sanitizeSnapshotLabel(baseName)
	candidate := slug + "-remote"
	for i := 2; ; i++ {
		_, inReg := skills[candidate]
		_, onDisk := os.Lstat(filepath.Join(libraryDir, candidate))
		if !inReg && errors.Is(onDisk, os.ErrNotExist) {
			return candidate
		}
		candidate = fmt.Sprintf("%s-remote-%d", slug, i)
	}
}

func sanitizeSnapshotLabel(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	if out := strings.Trim(b.String(), "-"); out != "" {
		return out
	}
	return "snapshot"
}
