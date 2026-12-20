package platform

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

const (
	// DefaultArchiveMaxBytes caps total decompressed bytes when maxBytes <= 0.
	DefaultArchiveMaxBytes int64 = 100 << 20 // 100 MiB
	maxArchiveEntries            = 10000
)

// ExtractZipSafe extracts a ZIP (or .skill) archive into destDir with strict
// Zip Slip traversal checks, symlink rejection, and total decompressed byte limit.
func ExtractZipSafe(archivePath, destDir string, maxBytes int64) error {
	if strings.TrimSpace(archivePath) == "" || strings.TrimSpace(destDir) == "" {
		return fmt.Errorf("archivePath and destDir are required: %w", domain.ErrInvalidArgument)
	}
	if maxBytes <= 0 {
		maxBytes = DefaultArchiveMaxBytes
	}

	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return fmt.Errorf("resolve destination dir: %w", err)
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return fmt.Errorf("create destination dir: %w", err)
	}
	realDest, err := ResolvePath(absDest)
	if err != nil {
		return fmt.Errorf("canonicalize destination dir: %w", err)
	}

	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open archive %s: %w", archivePath, err)
	}
	defer zr.Close()

	if len(zr.File) > maxArchiveEntries {
		return fmt.Errorf("archive exceeds max entry count (%d): %w", maxArchiveEntries, domain.ErrInvalidArgument)
	}

	var totalBytes int64
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("archive contains forbidden symlink %q: %w", f.Name, domain.ErrInvalidArgument)
		}
		target, err := safeArchiveTarget(realDest, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("create archive directory %s: %w", f.Name, err)
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("create parent directory for %s: %w", f.Name, err)
		}
		written, err := extractArchiveFile(f, target, maxBytes-totalBytes)
		if err != nil {
			return err
		}
		totalBytes += written
		if totalBytes > maxBytes {
			return fmt.Errorf("archive decompressed size exceeds limit (%d bytes): %w", maxBytes, domain.ErrInvalidArgument)
		}
	}
	return nil
}

func safeArchiveTarget(destRoot, entryName string) (string, error) {
	if entryName == "" || strings.ContainsRune(entryName, 0) {
		return "", fmt.Errorf("invalid archive entry name %q: %w", entryName, domain.ErrInvalidArgument)
	}
	normalized := strings.ReplaceAll(entryName, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return "", fmt.Errorf("archive entry %q uses absolute path: %w", entryName, domain.ErrInvalidArgument)
	}
	// Reject Windows drive-prefixed paths such as C:/foo.
	if len(normalized) >= 2 && normalized[1] == ':' && ((normalized[0] >= 'a' && normalized[0] <= 'z') || (normalized[0] >= 'A' && normalized[0] <= 'Z')) {
		return "", fmt.Errorf("archive entry %q uses drive prefix: %w", entryName, domain.ErrInvalidArgument)
	}

	cleaned := filepath.Clean(filepath.FromSlash(normalized))
	if cleaned == "." || cleaned == "" {
		return destRoot, nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) || filepath.IsAbs(cleaned) {
		return "", fmt.Errorf("archive entry %q escapes destination: %w", entryName, domain.ErrInvalidArgument)
	}

	target := filepath.Join(destRoot, cleaned)
	rel, err := filepath.Rel(destRoot, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("archive entry %q escapes destination: %w", entryName, domain.ErrInvalidArgument)
	}
	return target, nil
}

func extractArchiveFile(f *zip.File, target string, remaining int64) (int64, error) {
	if remaining < 0 {
		return 0, fmt.Errorf("archive decompressed size exceeds limit: %w", domain.ErrInvalidArgument)
	}
	rc, err := f.Open()
	if err != nil {
		return 0, fmt.Errorf("open archive entry %s: %w", f.Name, err)
	}
	defer rc.Close()

	perm := f.Mode().Perm() & 0o755
	if perm == 0 {
		perm = 0o644
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return 0, fmt.Errorf("create extracted file %s: %w", f.Name, err)
	}

	limited := io.LimitReader(rc, remaining+1)
	n, copyErr := io.Copy(out, limited)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(target)
		return 0, fmt.Errorf("extract %s: %w", f.Name, copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(target)
		return 0, fmt.Errorf("close extracted file %s: %w", f.Name, closeErr)
	}
	if n > remaining {
		_ = os.Remove(target)
		return 0, fmt.Errorf("archive decompressed size exceeds limit at %s: %w", f.Name, domain.ErrInvalidArgument)
	}
	return n, nil
}

// CreateZipSafe packages srcDir into a ZIP archive at archivePath using forward-slash
// entry names for cross-platform compatibility, rejecting symlinks and enforcing entry
// count and total uncompressed byte limits.
func CreateZipSafe(srcDir, archivePath string, maxBytes int64) error {
	if strings.TrimSpace(srcDir) == "" || strings.TrimSpace(archivePath) == "" {
		return fmt.Errorf("srcDir and archivePath are required: %w", domain.ErrInvalidArgument)
	}
	if maxBytes <= 0 {
		maxBytes = DefaultArchiveMaxBytes
	}

	absSrc, err := filepath.Abs(srcDir)
	if err != nil {
		return fmt.Errorf("resolve source dir: %w", err)
	}
	realSrc, err := ResolvePath(absSrc)
	if err != nil {
		return fmt.Errorf("canonicalize source dir: %w", err)
	}
	info, err := os.Stat(realSrc)
	if err != nil {
		return fmt.Errorf("stat source dir %s: %w", srcDir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("source path %s is not a directory: %w", srcDir, domain.ErrInvalidArgument)
	}

	absArchive, err := filepath.Abs(archivePath)
	if err != nil {
		return fmt.Errorf("resolve archive path: %w", err)
	}
	parentDir := filepath.Dir(absArchive)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return fmt.Errorf("create archive parent dir: %w", err)
	}
	realParent, err := ResolvePath(parentDir)
	if err != nil {
		realParent = parentDir
	}
	realArchive := filepath.Join(realParent, filepath.Base(absArchive))

	tmp, err := os.CreateTemp(parentDir, ".kitter-zip-*")
	if err != nil {
		return fmt.Errorf("create temp archive: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	zw := zip.NewWriter(tmp)
	var entries int
	var totalBytes int64

	walkErr := filepath.WalkDir(realSrc, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == realSrc {
			return nil
		}
		if p == realArchive || p == tmpPath {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		rel, err := filepath.Rel(realSrc, p)
		if err != nil {
			return err
		}
		zipName := filepath.ToSlash(rel)
		if zipName == "." || zipName == "" || strings.HasPrefix(zipName, "../") {
			return fmt.Errorf("invalid relative path %q: %w", rel, domain.ErrInvalidArgument)
		}

		entries++
		if entries > maxArchiveEntries {
			return fmt.Errorf("archive exceeds max entry count (%d): %w", maxArchiveEntries, domain.ErrInvalidArgument)
		}

		fi, err := d.Info()
		if err != nil {
			return err
		}
		hdr, err := zip.FileInfoHeader(fi)
		if err != nil {
			return err
		}
		hdr.Modified = fi.ModTime().UTC()
		if d.IsDir() {
			hdr.Name = strings.TrimSuffix(zipName, "/") + "/"
			hdr.Method = zip.Store
			_, err = zw.CreateHeader(hdr)
			return err
		}
		if !fi.Mode().IsRegular() {
			return nil
		}

		hdr.Name = zipName
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}

		f, err := os.Open(p)
		if err != nil {
			return err
		}
		remaining := maxBytes - totalBytes
		n, copyErr := io.Copy(w, io.LimitReader(f, remaining+1))
		closeErr := f.Close()
		if copyErr != nil {
			return fmt.Errorf("pack %s: %w", zipName, copyErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close %s: %w", zipName, closeErr)
		}
		totalBytes += n
		if totalBytes > maxBytes {
			return fmt.Errorf("archive uncompressed size exceeds limit (%d bytes): %w", maxBytes, domain.ErrInvalidArgument)
		}
		return nil
	})
	closeZipErr := zw.Close()
	syncErr := tmp.Sync()
	closeFileErr := tmp.Close()

	if walkErr != nil {
		return walkErr
	}
	if closeZipErr != nil {
		return fmt.Errorf("finalize archive: %w", closeZipErr)
	}
	if syncErr != nil {
		return fmt.Errorf("sync archive: %w", syncErr)
	}
	if closeFileErr != nil {
		return fmt.Errorf("close archive: %w", closeFileErr)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(tmpPath, 0o644)
	}
	if err := os.Rename(tmpPath, absArchive); err != nil {
		return fmt.Errorf("replace archive %s: %w", absArchive, err)
	}
	cleanup = false
	return nil
}
