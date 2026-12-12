package platform

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"

	"github.com/what1f/kitter/internal/domain"
)

// EnsureDir creates dir and all missing parent directories.
func EnsureDir(dir string) error {
	if dir == "" {
		return fmt.Errorf("directory path is empty: %w", domain.ErrInvalidArgument)
	}
	return os.MkdirAll(dir, 0o755)
}

// AtomicWriteFile writes data to a unique temporary file in path's parent
// directory, syncs it, and atomically renames it into place.
func AtomicWriteFile(path string, data []byte, perm os.FileMode) error {
	if path == "" {
		return fmt.Errorf("file path is empty: %w", domain.ErrInvalidArgument)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create parent dir %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".kitter-tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file %s: %w", tmpPath, err)
	}
	if perm != 0 {
		if err := tmp.Chmod(perm); err != nil && runtime.GOOS != "windows" {
			_ = tmp.Close()
			return fmt.Errorf("chmod temp file %s: %w", tmpPath, err)
		}
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("rename %s to %s: %w", tmpPath, path, err)
	}
	cleanup = false
	return nil
}

// LoadJSON reads a JSON file and unmarshals it into dst.
func LoadJSON(path string, dst any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("decode JSON %s: %w", path, err)
	}
	return nil
}

// SaveJSON marshals src as indented JSON and writes it atomically to path.
func SaveJSON(path string, src any) error {
	data, err := json.MarshalIndent(src, "", "  ")
	if err != nil {
		return fmt.Errorf("encode JSON for %s: %w", path, err)
	}
	data = append(data, '\n')
	return AtomicWriteFile(path, data, 0o644)
}

// EnsureValidTempDir verifies that the process temp directory exists and is
// writable. If it is broken (e.g. stale TMPDIR in a desktop session), it falls
// back to a writable directory and updates TMPDIR / TEMP / TMP accordingly.
func EnsureValidTempDir() (string, error) {
	if current := os.TempDir(); isWritableDir(current) {
		return current, nil
	}

	candidates := []string{os.TempDir()}
	if runtime.GOOS != "windows" {
		candidates = append(candidates, "/tmp")
	}
	candidates = append(candidates, filepath.Join(ResolveDataDir(), "tmp"))
	if home, err := UserHome(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".kitter-tmp"))
	}

	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if err := os.MkdirAll(candidate, 0o700); err != nil {
			continue
		}
		if !isWritableDir(candidate) {
			continue
		}
		if runtime.GOOS == "windows" {
			_ = os.Setenv("TEMP", candidate)
			_ = os.Setenv("TMP", candidate)
		} else {
			_ = os.Setenv("TMPDIR", candidate)
		}
		return candidate, nil
	}

	return "", errors.New("no writable temporary directory available")
}

func isWritableDir(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	f, err := os.CreateTemp(dir, ".kitter-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// CopyDirRecursive copies src into dst, materializing symlinks while detecting
// directory symlink cycles so copied trees remain self-contained.
func CopyDirRecursive(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("source is not a directory: %s: %w", src, domain.ErrInvalidArgument)
	}
	ancestors := make(map[string]bool)
	return copyDirWalk(src, dst, ancestors)
}

func copyDirWalk(src, dst string, ancestors map[string]bool) error {
	realSrc, err := filepath.EvalSymlinks(src)
	if err != nil {
		return err
	}
	if ancestors[realSrc] {
		return fmt.Errorf("symlink cycle detected at %s", src)
	}
	ancestors[realSrc] = true
	defer delete(ancestors, realSrc)

	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcChild := filepath.Join(src, entry.Name())
		dstChild := filepath.Join(dst, entry.Name())

		// Follow symlinks so copied trees are self-contained.
		targetInfo, err := os.Stat(srcChild)
		if err != nil {
			return err
		}
		if targetInfo.IsDir() {
			if err := copyDirWalk(srcChild, dstChild, ancestors); err != nil {
				return err
			}
			continue
		}
		if targetInfo.Mode().IsRegular() {
			if err := copyFile(srcChild, dstChild, targetInfo.Mode().Perm()); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if perm == 0 {
		perm = 0o644
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// HashDirSHA256 computes a deterministic SHA-256 hash over a directory tree,
// tracking relative paths, empty directories, and file contents while ignoring
// timestamps. Follows symlinks with cycle detection.
func HashDirSHA256(root string) (string, error) {
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("root is not a directory: %s: %w", root, domain.ErrInvalidArgument)
	}
	h := sha256.New()
	ancestors := make(map[string]bool)
	var lenBuf [8]byte
	var copyBuf [64 * 1024]byte
	if err := hashDirWalk(root, "", h, ancestors, &lenBuf, copyBuf[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func hashDirWalk(
	absDir string,
	relDir string,
	h io.Writer,
	ancestors map[string]bool,
	lenBuf *[8]byte,
	copyBuf []byte,
) error {
	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return err
	}
	if ancestors[realDir] {
		return fmt.Errorf("symlink cycle detected at %s", absDir)
	}
	ancestors[realDir] = true
	defer delete(ancestors, realDir)

	writeHashHeader(h, lenBuf, relDir, 'd')

	entries, err := os.ReadDir(absDir)
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	for _, entry := range entries {
		name := entry.Name()
		absChild := filepath.Join(absDir, name)
		relChild := name
		if relDir != "" {
			relChild = relDir + "/" + name
		}

		info, err := os.Stat(absChild)
		if err != nil {
			return err
		}
		if info.IsDir() {
			if err := hashDirWalk(absChild, relChild, h, ancestors, lenBuf, copyBuf); err != nil {
				return err
			}
			continue
		}
		if info.Mode().IsRegular() {
			writeHashHeader(h, lenBuf, relChild, 'f')
			binary.LittleEndian.PutUint64(lenBuf[:], uint64(info.Size()))
			_, _ = h.Write(lenBuf[:])

			f, err := os.Open(absChild)
			if err != nil {
				return err
			}
			_, copyErr := io.CopyBuffer(h, f, copyBuf)
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
	}
	return nil
}

func writeHashHeader(h io.Writer, lenBuf *[8]byte, rel string, kind byte) {
	binary.LittleEndian.PutUint64(lenBuf[:], uint64(len(rel)))
	_, _ = h.Write(lenBuf[:])
	_, _ = io.WriteString(h, rel)
	_, _ = h.Write([]byte{kind})
}
