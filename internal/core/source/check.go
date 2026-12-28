package source

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

const updateCheckIntervalSeconds = 6 * 60 * 60

// UpdateCheckProgress reports incremental progress while checking remote/local updates.
type UpdateCheckProgress struct {
	Scanned int
	Total   int
	Current string
}

type remoteJob struct {
	record domain.SkillRecord
	remote domain.RemoteSkill
}

// CanUpdate reports whether record supports automated updates (excludes builtin,
// unknown origin, and live-linked local skills).
func CanUpdate(lib *library.Library, rec domain.SkillRecord) bool {
	if rec.Origin.Type == domain.OriginBuiltin || rec.Origin.Type == domain.OriginUnknown {
		return false
	}
	return !lib.IsLinkedSource(rec.EffectiveStorageName())
}

// CheckUpdatesIfDue checks updates at most once per 6-hour interval per data directory.
func CheckUpdatesIfDue(ctx context.Context, lib *library.Library) (bool, error) {
	tsPath := filepath.Join(lib.DataDir(), "update-check.json")
	now := uint64(time.Now().Unix())
	var last uint64
	if err := platform.LoadJSON(tsPath, &last); err == nil {
		if now >= last && now-last < updateCheckIntervalSeconds {
			return false, nil
		}
	}
	_ = platform.SaveJSON(tsPath, now)
	if _, err := CheckUpdates(ctx, lib, nil); err != nil {
		return false, err
	}
	return true, nil
}

// CheckUpdates checks all updatable skills in lib for available updates,
// persists update_available flags, and returns the count of skills with updates.
func CheckUpdates(ctx context.Context, lib *library.Library, onProgress func(UpdateCheckProgress)) (int, error) {
	summaries, err := lib.ListSummaries(ctx)
	if err != nil {
		return 0, err
	}
	var records []domain.SkillRecord
	for _, s := range summaries {
		if CanUpdate(lib, s.Record) {
			records = append(records, s.Record)
		}
	}

	total := len(records)
	scanned := 0
	reportProgress := func(current string) {
		if onProgress != nil {
			onProgress(UpdateCheckProgress{Scanned: scanned, Total: total, Current: current})
		}
	}
	reportProgress("")

	type remoteGroupKey struct {
		repo string
		ref  string
	}
	groups := make(map[remoteGroupKey][]remoteJob)
	var localRecords []domain.SkillRecord
	var outcomes []library.UpdateCheckOutcome
	var failures []string

	for _, rec := range records {
		switch rec.Origin.Type {
		case domain.OriginGit, domain.OriginNpx:
			rem, err := resolveRemoteForRecord(lib, rec)
			if err != nil {
				failures = append(failures, fmt.Sprintf("%s: %s", rec.Name, err.Error()))
				outcomes = append(outcomes, library.UpdateCheckOutcome{Record: rec, Available: false})
				scanned++
				reportProgress(rec.Name)
				continue
			}
			key := remoteGroupKey{repo: rem.Repo, ref: rem.Ref}
			groups[key] = append(groups[key], remoteJob{record: rec, remote: rem})
		default:
			localRecords = append(localRecords, rec)
		}
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)

	for key, jobs := range groups {
		wg.Add(1)
		sem <- struct{}{}
		go func(k remoteGroupKey, list []remoteJob) {
			defer wg.Done()
			defer func() { <-sem }()
			checked, groupFailures := checkRemoteGroup(ctx, lib, k.repo, k.ref, list)
			mu.Lock()
			outcomes = append(outcomes, checked...)
			failures = append(failures, groupFailures...)
			scanned += len(list)
			if len(list) > 0 {
				reportProgress(list[len(list)-1].record.Name)
			}
			mu.Unlock()
		}(key, jobs)
	}
	wg.Wait()

	for _, rec := range localRecords {
		avail := checkNonRemoteSkill(lib, rec)
		outcomes = append(outcomes, library.UpdateCheckOutcome{Record: rec, Available: avail})
		scanned++
		reportProgress(rec.Name)
	}

	avail, applyErr := lib.ApplyUpdateResults(outcomes)
	if len(failures) > 0 {
		sort.Strings(failures)
		detail := i18n.T("errors.update_check_detail", "failures", strings.Join(failures, "; "))
		if applyErr != nil {
			return avail, fmt.Errorf("%s; %w", detail, applyErr)
		}
		return avail, fmt.Errorf("%s", detail)
	}
	return avail, applyErr
}

func checkRemoteGroup(
	ctx context.Context,
	lib *library.Library,
	repo, ref string,
	jobs []remoteJob,
) ([]library.UpdateCheckOutcome, []string) {
	failAll := func(err error) ([]library.UpdateCheckOutcome, []string) {
		out := make([]library.UpdateCheckOutcome, 0, len(jobs))
		errs := make([]string, 0, len(jobs))
		for _, j := range jobs {
			out = append(out, library.UpdateCheckOutcome{Record: j.record, Available: false})
			errs = append(errs, fmt.Sprintf("%s: %s", j.record.Name, err.Error()))
		}
		return out, errs
	}

	remoteOID, err := resolveRemoteOID(ctx, repo, ref)
	if err != nil {
		return failAll(err)
	}

	allMatch := true
	for _, j := range jobs {
		if j.remote.Commit == "" || j.remote.Commit != remoteOID {
			allMatch = false
			break
		}
	}
	if allMatch {
		out := make([]library.UpdateCheckOutcome, len(jobs))
		for i, j := range jobs {
			out[i] = library.UpdateCheckOutcome{Record: j.record, Available: false}
		}
		return out, nil
	}

	tempDir, err := os.MkdirTemp("", "kitter-check-*")
	if err != nil {
		return failAll(err)
	}
	defer os.RemoveAll(tempDir)

	checkout := filepath.Join(tempDir, "repo")
	if _, err := CheckoutGit(ctx, domain.RemoteSkill{Repo: repo, Ref: ref}, checkout); err != nil {
		return failAll(err)
	}

	out := make([]library.UpdateCheckOutcome, 0, len(jobs))
	var errs []string
	for _, j := range jobs {
		if j.remote.Commit != "" && j.remote.Commit == remoteOID {
			out = append(out, library.UpdateCheckOutcome{Record: j.record, Available: false})
			continue
		}
		located, err := locateSkillInCheckout(lib, checkout, j.remote, j.record, lib.AgentRegistry())
		if err != nil {
			out = append(out, library.UpdateCheckOutcome{Record: j.record, Available: false})
			errs = append(errs, fmt.Sprintf("%s: %s", j.record.Name, err.Error()))
			continue
		}
		remoteHash, err := hashDirExcludingGit(located)
		if err != nil {
			out = append(out, library.UpdateCheckOutcome{Record: j.record, Available: false})
			errs = append(errs, fmt.Sprintf("%s: %s", j.record.Name, err.Error()))
			continue
		}
		localHash, err := hashLocalSkillWithTriggerOriginal(lib, j.record.EffectiveStorageName())
		if err != nil {
			out = append(out, library.UpdateCheckOutcome{Record: j.record, Available: false})
			errs = append(errs, fmt.Sprintf("%s: %s", j.record.Name, err.Error()))
			continue
		}
		out = append(out, library.UpdateCheckOutcome{
			Record:    j.record,
			Available: remoteHash != localHash,
		})
	}
	return out, errs
}

func resolveRemoteOID(ctx context.Context, repo, ref string) (string, error) {
	query := ref
	if query == "" {
		query = "HEAD"
	}
	res, err := platform.RunGit(ctx, "", "ls-remote", "--", repo, query)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(res.StdoutString(), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 1 && fields[0] != "" {
			return fields[0], nil
		}
	}
	return "", fmt.Errorf("no matching ref %q in %s", query, repo)
}

func checkNonRemoteSkill(lib *library.Library, rec domain.SkillRecord) bool {
	if rec.Origin.Type != domain.OriginLocal || rec.Origin.InstallMode != domain.LocalInstallCopy || rec.Origin.Path == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(rec.Origin.Path, "SKILL.md")); err != nil {
		return false
	}
	currentHash, err := platform.HashDirSHA256(rec.Origin.Path)
	if err != nil {
		return false
	}
	if rec.Origin.SourceHash != "" {
		return currentHash != rec.Origin.SourceHash
	}
	localHash, err := hashLocalSkillWithTriggerOriginal(lib, rec.EffectiveStorageName())
	if err != nil {
		return false
	}
	return currentHash != localHash
}

func hashLocalSkillWithTriggerOriginal(lib *library.Library, storageName string) (string, error) {
	root, err := lib.SkillPathByStorage(storageName)
	if err != nil {
		return "", err
	}
	orig, hasOrig := lib.TriggerSource(storageName)
	if !hasOrig {
		return hashDirExcludingGit(root)
	}
	return hashDirWithOverrides(root, orig, lib.TriggerRules())
}

func hashDirExcludingGit(root string) (string, error) {
	return hashDirWithOverrides(root, nil, nil)
}

func hashDirWithOverrides(root string, orig *domain.TriggerSource, rules []domain.AgentTriggerRule) (string, error) {
	type fileItem struct {
		rel  string
		data []byte
	}
	companionSet := make(map[string]bool)
	for _, r := range rules {
		if r.CompanionFile != "" {
			companionSet[r.CompanionFile] = true
		}
	}
	var items []fileItem

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)

		if orig != nil {
			if relSlash == "SKILL.md" {
				items = append(items, fileItem{rel: relSlash, data: []byte(orig.SkillMD)})
				return nil
			}
			if orig.ExtraFiles != nil {
				if content, ok := orig.ExtraFiles[relSlash]; ok {
					items = append(items, fileItem{rel: relSlash, data: []byte(content)})
					return nil
				}
			}
			if companionSet[relSlash] {
				if relSlash == "agents/openai.yaml" && orig.OpenAIYAML != nil {
					items = append(items, fileItem{rel: relSlash, data: []byte(*orig.OpenAIYAML)})
				}
				return nil
			}
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		items = append(items, fileItem{rel: relSlash, data: data})
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].rel < items[j].rel })

	h := sha256.New()
	var lenBuf [8]byte
	for _, it := range items {
		binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(it.rel)))
		h.Write(lenBuf[:])
		h.Write([]byte(it.rel))
		binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(it.data)))
		h.Write(lenBuf[:])
		h.Write(it.data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
