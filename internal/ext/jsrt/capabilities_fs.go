package jsrt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/MoeForge/moejs"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

const maxJSReadTextBytes = 16 << 20

func (h *capHandler) extractZip(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	src, dst, err := twoStringArgs(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	if _, err := checkPathWithinRoots(src, h.readRoots); err != nil {
		return moejs.Undefined(), fmt.Errorf("archive path denied: %w", err)
	}
	if _, err := checkPathWithinRoots(dst, h.writeRoots); err != nil {
		return moejs.Undefined(), fmt.Errorf("extract dest denied: %w", err)
	}
	if err := platform.ExtractZipSafe(src, dst, h.bridge.MaxArchiveBytes); err != nil {
		return moejs.Undefined(), err
	}
	return moejs.Bool(true), nil
}

func (h *capHandler) createZip(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	src, dst, err := twoStringArgs(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	if _, err := checkPathWithinRoots(src, h.readRoots); err != nil {
		return moejs.Undefined(), fmt.Errorf("archive source denied: %w", err)
	}
	if _, err := checkPathWithinRoots(dst, h.writeRoots); err != nil {
		return moejs.Undefined(), fmt.Errorf("archive dest denied: %w", err)
	}
	if err := platform.CreateZipSafe(src, dst, h.bridge.MaxArchiveBytes); err != nil {
		return moejs.Undefined(), err
	}
	return moejs.Bool(true), nil
}

func (h *capHandler) fsReadText(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	p, err := oneStringArg(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	if _, err := checkPathWithinRoots(p, h.readRoots); err != nil {
		return moejs.Undefined(), err
	}
	info, err := os.Stat(p)
	if err != nil {
		return moejs.Undefined(), err
	}
	if info.Size() > maxJSReadTextBytes {
		return moejs.Undefined(), fmt.Errorf("file %s exceeds max read size", p)
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return moejs.Undefined(), err
	}
	return moejs.String(string(data)), nil
}

func (h *capHandler) fsWriteText(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	p, content, err := twoStringArgs(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	if _, err := checkPathWithinRoots(p, h.writeRoots); err != nil {
		return moejs.Undefined(), err
	}
	if err := platform.AtomicWriteFile(p, []byte(content), 0o644); err != nil {
		return moejs.Undefined(), err
	}
	return moejs.Bool(true), nil
}

func (h *capHandler) fsListDir(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	p, err := oneStringArg(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	if _, err := checkPathWithinRoots(p, h.readRoots); err != nil {
		return moejs.Undefined(), err
	}
	entries, err := os.ReadDir(p)
	if err != nil {
		return moejs.Undefined(), err
	}
	out := make([]map[string]any, 0, len(entries))
	for _, ent := range entries {
		info, _ := ent.Info()
		var size int64
		isSymlink := ent.Type()&os.ModeSymlink != 0
		isDir := ent.IsDir()
		if isSymlink {
			if target, statErr := os.Stat(filepath.Join(p, ent.Name())); statErr == nil {
				isDir = target.IsDir()
				size = target.Size()
			}
		} else if info != nil {
			size = info.Size()
		}
		out = append(out, map[string]any{
			"name": ent.Name(), "isDir": isDir, "isSymlink": isSymlink, "size": size,
		})
	}
	return toJSJSON(r, out)
}

func (h *capHandler) fsExists(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	p, err := oneStringArg(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	if _, err := checkPathWithinRoots(p, h.readRoots); err != nil {
		return moejs.Undefined(), err
	}
	_, err = os.Stat(p)
	return moejs.Bool(err == nil), nil
}

func (h *capHandler) fsCopyDir(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	src, dst, err := twoStringArgs(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	if _, err := checkPathWithinRoots(src, h.readRoots); err != nil {
		return moejs.Undefined(), err
	}
	if _, err := checkPathWithinRoots(dst, h.writeRoots); err != nil {
		return moejs.Undefined(), err
	}
	if err := platform.CopyDirRecursive(src, dst); err != nil {
		return moejs.Undefined(), err
	}
	return moejs.Bool(true), nil
}

func (h *capHandler) fsHashDir(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	dir, err := oneStringArg(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	if _, err := checkPathWithinRoots(dir, h.readRoots); err != nil {
		return moejs.Undefined(), err
	}
	sum, err := platform.HashDirSHA256(dir)
	if err != nil {
		return moejs.Undefined(), err
	}
	return moejs.String(sum), nil
}

func (h *capHandler) fsStat(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	p, err := oneStringArg(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	if _, err := checkPathWithinRoots(p, h.readRoots); err != nil {
		return moejs.Undefined(), err
	}
	linfo, lerr := os.Lstat(p)
	if lerr != nil {
		if errors.Is(lerr, os.ErrNotExist) {
			return toJSJSON(r, map[string]any{"exists": false})
		}
		return moejs.Undefined(), lerr
	}
	info, err := os.Stat(p)
	if err != nil {
		info = linfo
	}
	return toJSJSON(r, map[string]any{
		"exists": true, "isDir": info.IsDir(), "isFile": info.Mode().IsRegular(),
		"isSymlink": linfo.Mode()&os.ModeSymlink != 0, "size": info.Size(),
		"modTimeMs": info.ModTime().UnixMilli(),
	})
}

func (h *capHandler) fsMkdir(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	p, err := oneStringArg(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	if _, err := checkPathWithinRoots(p, h.writeRoots); err != nil {
		return moejs.Undefined(), err
	}
	if err := os.MkdirAll(p, 0o755); err != nil {
		return moejs.Undefined(), err
	}
	return moejs.Bool(true), nil
}

func (h *capHandler) fsRemove(r *moejs.Realm, args []moejs.Value) (moejs.Value, error) {
	p, err := oneStringArg(r, args)
	if err != nil {
		return moejs.Undefined(), err
	}
	rel, err := checkPathWithinRoots(p, h.writeRoots)
	if err != nil {
		return moejs.Undefined(), err
	}
	if rel == "." {
		return moejs.Undefined(), errors.New("refusing to remove staging root directory")
	}
	if err := os.RemoveAll(p); err != nil {
		return moejs.Undefined(), err
	}
	return moejs.Bool(true), nil
}

func collectRoots(primary string, extra []string) []string {
	out := make([]string, 0, len(extra)+1)
	seen := make(map[string]bool)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return
		}
		real := evalExistingPrefix(abs)
		if !seen[real] {
			seen[real] = true
			out = append(out, real)
		}
	}
	add(primary)
	for _, p := range extra {
		add(p)
	}
	return out
}

func checkPathWithinRoots(path string, roots []string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("path is empty: %w", domain.ErrInvalidArgument)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	real := evalExistingPrefix(abs)
	for _, root := range roots {
		rel, err := filepath.Rel(root, real)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel) {
			return rel, nil
		}
	}
	return "", fmt.Errorf("path %q is outside allowed plugin directories", path)
}

func evalExistingPrefix(absPath string) string {
	cur := filepath.Clean(absPath)
	var suffix []string
	for {
		if resolved, err := platform.ResolvePath(cur); err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return filepath.Clean(resolved)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(absPath)
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}
