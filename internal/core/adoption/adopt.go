package adoption

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// ImportRequest passes a validated adoption candidate to the library layer.
type ImportRequest struct {
	Candidate       domain.AdoptionCandidate
	Origin          domain.SkillOrigin
	ExistingStorage string
}

// ImportResult reports where the imported skill now lives inside the library.
type ImportResult struct {
	StorageName string
	LibraryPath string
}

// LibraryImporter decouples adoption execution from core/library storage internals.
type LibraryImporter interface {
	ImportSkill(ctx context.Context, req ImportRequest) (ImportResult, error)
}

// LibraryImporterFunc adapts a plain function into a LibraryImporter.
type LibraryImporterFunc func(ctx context.Context, req ImportRequest) (ImportResult, error)

func (f LibraryImporterFunc) ImportSkill(ctx context.Context, req ImportRequest) (ImportResult, error) {
	return f(ctx, req)
}

// AdoptFailure records a per-candidate or per-reference error during adoption.
type AdoptFailure struct {
	CandidateID string
	Name        string
	Path        string
	Error       string
}

// AdoptReport summarizes the outcome of adopting selected candidates.
type AdoptReport struct {
	Adopted       []ImportResult
	RelinkedCount int
	Failures      []AdoptFailure
}

// Adopt imports the selected candidates via importer and atomically re-points
// any ReferenceLink symlinks/junctions to the new library path. Direct, Alias,
// and Plugin references are observed but never replaced.
func Adopt(
	ctx context.Context,
	scan *ScanResult,
	selected []domain.AdoptionCandidate,
	importer LibraryImporter,
) (AdoptReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if importer == nil {
		return AdoptReport{}, fmt.Errorf("library importer is required: %w", domain.ErrInvalidArgument)
	}

	var report AdoptReport
	for _, cand := range selected {
		if err := ctx.Err(); err != nil {
			return report, fmt.Errorf("%w: %v", domain.ErrCanceled, err)
		}
		if scan != nil {
			if err := scan.VerifyCandidate(cand.ID); err != nil {
				report.Failures = append(report.Failures, AdoptFailure{
					CandidateID: cand.ID,
					Name:        cand.Name,
					Path:        cand.Source,
					Error:       err.Error(),
				})
				continue
			}
		}

		// Snapshot-check all Link references before importing or mutating anything.
		var validRefs []domain.SkillReference
		refFailed := false
		for _, ref := range cand.References {
			if ref.Kind != domain.ReferenceLink {
				continue
			}
			if err := ValidateReference(ref); err != nil {
				report.Failures = append(report.Failures, AdoptFailure{
					CandidateID: cand.ID,
					Name:        cand.Name,
					Path:        ref.Path,
					Error:       err.Error(),
				})
				refFailed = true
				break
			}
			validRefs = append(validRefs, ref)
		}
		if refFailed {
			continue
		}

		req := ImportRequest{
			Candidate: cand,
			Origin: domain.SkillOrigin{
				Type:        domain.OriginLocal,
				Path:        cand.Source,
				InstallMode: domain.LocalInstallLink,
			},
		}
		if scan != nil {
			if detail, ok := scan.Details[cand.ID]; ok {
				req.Origin = detail.Origin
				req.ExistingStorage = detail.ExistingStorage
			}
		}

		imported, err := importer.ImportSkill(ctx, req)
		if err != nil {
			report.Failures = append(report.Failures, AdoptFailure{
				CandidateID: cand.ID,
				Name:        cand.Name,
				Path:        cand.Source,
				Error:       err.Error(),
			})
			continue
		}
		report.Adopted = append(report.Adopted, imported)

		if imported.LibraryPath == "" {
			continue
		}
		for _, ref := range validRefs {
			if err := ReplaceLink(ref.Path, imported.LibraryPath); err != nil {
				report.Failures = append(report.Failures, AdoptFailure{
					CandidateID: cand.ID,
					Name:        cand.Name,
					Path:        ref.Path,
					Error:       err.Error(),
				})
				continue
			}
			report.RelinkedCount++
		}
	}
	return report, nil
}

// ValidateReference verifies that a Link reference still points to the same
// target and canonical source that were observed during scan.
func ValidateReference(ref domain.SkillReference) error {
	if ref.Kind != domain.ReferenceLink {
		return nil
	}
	target, err := platform.ReadDirLink(ref.Path)
	if err != nil {
		return fmt.Errorf("reference %s is no longer a directory link: %w", ref.Path, err)
	}
	if ref.OriginalTarget != nil && !platform.SamePath(target, *ref.OriginalTarget) {
		return fmt.Errorf("reference %s target changed: %w", ref.Path, domain.ErrPresetConflict)
	}
	canon, err := canonicalDir(ref.Path)
	if err != nil || !platform.SamePath(canon, ref.Source) {
		return fmt.Errorf("reference %s source changed: %w", ref.Path, domain.ErrPresetConflict)
	}
	return nil
}

// ReplaceLink replaces an existing directory link at linkPath with a new link
// pointing to targetPath, staging a sibling backup so failure rolls back cleanly.
func ReplaceLink(linkPath, targetPath string) error {
	if linkPath == "" || targetPath == "" {
		return fmt.Errorf("linkPath and targetPath are required: %w", domain.ErrInvalidArgument)
	}
	isLink, err := platform.IsDirLink(linkPath)
	if err != nil {
		return err
	}
	if !isLink {
		return fmt.Errorf("%s: %w", linkPath, platform.ErrNotDirLink)
	}

	parent := filepath.Dir(linkPath)
	base := filepath.Base(linkPath)
	backup := filepath.Join(parent, "."+base+".kitter-bak")
	_ = os.Remove(backup)

	if err := os.Rename(linkPath, backup); err != nil {
		return fmt.Errorf("stage existing link %s: %w", linkPath, err)
	}
	if err := platform.CreateDirLink(targetPath, linkPath); err != nil {
		_ = os.Rename(backup, linkPath)
		return fmt.Errorf("create replacement link %s -> %s: %w", linkPath, targetPath, err)
	}
	_ = platform.RemoveDirLink(backup)
	return nil
}
