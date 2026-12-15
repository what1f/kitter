package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

// UpdateCLI downloads and atomically replaces the currently running CLI executable.
func (c *Client) UpdateCLI(
	ctx context.Context,
	rel *Release,
	onProgress func(Progress),
) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve current executable: %w", err)
	}
	if realExe, err := platform.ResolvePath(exe); err == nil {
		exe = realExe
	}
	if err := c.UpdateCLIAt(ctx, rel, exe, runtime.GOOS, runtime.GOARCH, onProgress); err != nil {
		return "", err
	}
	return exe, nil
}

// UpdateCLIAt downloads the CLI asset for goos/goarch, extracts the kitter binary,
// and atomically swaps it into targetPath.
func (c *Client) UpdateCLIAt(
	ctx context.Context,
	rel *Release,
	targetPath, goos, goarch string,
	onProgress func(Progress),
) error {
	asset, err := MatchCLIAsset(rel, goos, goarch)
	if err != nil {
		return err
	}
	workDir, err := os.MkdirTemp("", "kitter-update-*")
	if err != nil {
		return fmt.Errorf("create update temp dir: %w", err)
	}
	defer os.RemoveAll(workDir)

	archivePath, err := c.DownloadAsset(ctx, asset, workDir, onProgress)
	if err != nil {
		return err
	}
	if onProgress != nil {
		onProgress(Progress{Stage: "installing", Done: asset.Size, Total: asset.Size})
	}

	binaryName := "kitter"
	if goos == "windows" {
		binaryName = "kitter.exe"
	}
	extractedPath, err := ExtractBinary(archivePath, binaryName, filepath.Join(workDir, "unpacked"))
	if err != nil {
		return err
	}
	return ReplaceFileAtomic(extractedPath, targetPath)
}

// ExtractBinary extracts binaryName from a .tar.gz or .zip archive into destDir.
func ExtractBinary(archivePath, binaryName, destDir string) (string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	lower := strings.ToLower(archivePath)
	switch {
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		return extractFromTarGz(archivePath, binaryName, destDir)
	case strings.HasSuffix(lower, ".zip"):
		return extractFromZip(archivePath, binaryName, destDir)
	default:
		return "", fmt.Errorf("unsupported archive format %q: %w", filepath.Base(archivePath), domain.ErrInvalidArgument)
	}
}

func extractFromTarGz(archivePath, binaryName, destDir string) (string, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", fmt.Errorf("open gzip %s: %w", archivePath, err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("read tar %s: %w", archivePath, err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if filepath.Base(hdr.Name) != binaryName {
			continue
		}
		dest := filepath.Join(destDir, binaryName)
		if err := writeReaderToFile(dest, tr, 0o755); err != nil {
			return "", err
		}
		return dest, nil
	}
	return "", fmt.Errorf("binary %q not found in %s: %w", binaryName, filepath.Base(archivePath), domain.ErrNotFound)
}

func extractFromZip(archivePath, binaryName, destDir string) (string, error) {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return "", fmt.Errorf("open zip %s: %w", archivePath, err)
	}
	defer zr.Close()

	for _, file := range zr.File {
		if file.FileInfo().IsDir() {
			continue
		}
		if filepath.Base(file.Name) != binaryName {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return "", err
		}
		dest := filepath.Join(destDir, binaryName)
		writeErr := writeReaderToFile(dest, rc, 0o755)
		closeErr := rc.Close()
		if writeErr != nil {
			return "", writeErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		return dest, nil
	}
	return "", fmt.Errorf("binary %q not found in %s: %w", binaryName, filepath.Base(archivePath), domain.ErrNotFound)
}

func writeReaderToFile(dest string, r io.Reader, perm os.FileMode) error {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// ReplaceFileAtomic stages srcPath beside targetPath and swaps it into place.
// Moving targetPath to a sibling ".old" first ensures in-place replacement works
// on Windows (where a running executable can be renamed but not overwritten) and
// rolls back if the final rename fails.
func ReplaceFileAtomic(srcPath, targetPath string) error {
	if srcPath == "" || targetPath == "" {
		return fmt.Errorf("srcPath and targetPath are required: %w", domain.ErrInvalidArgument)
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return err
	}

	staged := siblingPath(targetPath, "new")
	_ = os.Remove(staged)

	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	copyErr := writeReaderToFile(staged, in, 0o755)
	_ = in.Close()
	if copyErr != nil {
		_ = os.Remove(staged)
		return copyErr
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(staged, 0o755); err != nil {
			_ = os.Remove(staged)
			return err
		}
	}

	if _, statErr := os.Stat(targetPath); os.IsNotExist(statErr) {
		if err := os.Rename(staged, targetPath); err != nil {
			_ = os.Remove(staged)
			return err
		}
		return nil
	}

	oldPath := siblingPath(targetPath, "old")
	_ = os.Remove(oldPath)
	if err := os.Rename(targetPath, oldPath); err != nil {
		_ = os.Remove(staged)
		return fmt.Errorf("move current binary aside: %w", err)
	}
	if err := os.Rename(staged, targetPath); err != nil {
		_ = os.Rename(oldPath, targetPath)
		_ = os.Remove(staged)
		return fmt.Errorf("install staged binary: %w", err)
	}
	// Best-effort cleanup; a running Windows executable will be removed by CleanupPrevious.
	_ = os.Remove(oldPath)
	return nil
}

// CleanupPrevious removes any leftover ".old" binary from an earlier self-update.
func CleanupPrevious(targetPath string) {
	if targetPath == "" {
		return
	}
	_ = os.Remove(siblingPath(targetPath, "old"))
}

func siblingPath(targetPath, suffix string) string {
	dir := filepath.Dir(targetPath)
	base := filepath.Base(targetPath)
	return filepath.Join(dir, fmt.Sprintf(".%s.%s", base, suffix))
}
