package effective

import (
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/platform"
)

const skillManifestName = "SKILL.md"

// ScanRoot traverses a single RootSpec using purely orthogonal ScanOptions
// (zero agent-specific branches) and returns sorted, deduplicated skill file paths.
func ScanRoot(root domain.RootSpec, opts domain.ScanOptions) []string {
	if root.ExactFile != "" {
		if isRegularFile(root.ExactFile) {
			return []string{filepath.Clean(root.ExactFile)}
		}
		return nil
	}
	if root.Path == "" || !isDirectory(root.Path) {
		return nil
	}

	rootPath := filepath.Clean(root.Path)
	followSymlinks := root.FollowSymlinks == nil || *root.FollowSymlinks

	var files []string
	switch {
	case root.Layout == "flatMarkdown":
		files = scanFlatMarkdown(rootPath)
	case root.Layout == "directChildren" || opts.Mode == domain.ScanModeDirectChildren:
		files = scanDirectChildren(rootPath, root.Layout == "rootMarkdown", followSymlinks, opts)
	default:
		files = scanRecursive(rootPath, root.Layout == "rootMarkdown", followSymlinks, opts)
	}

	return sortAndDedup(files)
}

func scanFlatMarkdown(rootPath string) []string {
	entries, err := os.ReadDir(rootPath)
	if err != nil {
		return nil
	}
	var files []string
	for _, entry := range entries {
		child := filepath.Join(rootPath, entry.Name())
		if isRegularFile(child) && hasMarkdownExt(child) {
			files = append(files, child)
		}
	}
	return files
}

func scanDirectChildren(rootPath string, rootMarkdown, followSymlinks bool, opts domain.ScanOptions) []string {
	var files []string
	if opts.IncludeRootManifest {
		rootManifest := filepath.Join(rootPath, skillManifestName)
		if isRegularFile(rootManifest) {
			files = append(files, rootManifest)
		}
	}

	entries, err := os.ReadDir(rootPath)
	if err != nil {
		return files
	}

	var matcher *ignoreMatcher
	if opts.RespectIgnoreFiles {
		matcher = newIgnoreMatcher(rootPath).cloneWithDir(rootPath)
	}

	for _, entry := range entries {
		name := entry.Name()
		if shouldSkipName(name, opts) {
			continue
		}
		child := filepath.Join(rootPath, name)
		isSym := entry.Type()&os.ModeSymlink != 0
		if isDirectory(child) {
			if !followSymlinks && isSym {
				continue
			}
			if matcher != nil && matcher.isIgnored(child, true) {
				continue
			}
			manifest := filepath.Join(child, skillManifestName)
			if isRegularFile(manifest) {
				if matcher != nil && matcher.isIgnored(manifest, false) {
					continue
				}
				files = append(files, manifest)
			}
		} else if rootMarkdown && isRegularFile(child) && hasMarkdownExt(child) {
			if matcher != nil && matcher.isIgnored(child, false) {
				continue
			}
			files = append(files, child)
		}
	}
	return files
}

type stackFrame struct {
	dir     string
	depth   int
	matcher *ignoreMatcher
}

func scanRecursive(rootPath string, rootMarkdown, followSymlinks bool, opts domain.ScanOptions) []string {
	maxDepth := limitOrMax(opts.MaxDepth)
	maxDirs := limitOrMax(opts.MaxDirectories)
	maxEntries := limitOrMax(opts.MaxEntries)

	var baseMatcher *ignoreMatcher
	if opts.RespectIgnoreFiles {
		baseMatcher = newIgnoreMatcher(rootPath)
	}

	var result []string
	stack := []stackFrame{{dir: rootPath, depth: 0, matcher: baseMatcher}}
	visited := make(map[string]bool)
	dirsVisited := 0
	entriesSeen := 0

	for len(stack) > 0 {
		frame := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if dirsVisited >= maxDirs || entriesSeen >= maxEntries {
			break
		}

		canonical := canonicalOrClean(frame.dir)
		if visited[canonical] {
			continue
		}
		visited[canonical] = true
		dirsVisited++

		matcher := frame.matcher
		if opts.RespectIgnoreFiles && matcher != nil {
			matcher = matcher.cloneWithDir(frame.dir)
		}

		manifest := filepath.Join(frame.dir, skillManifestName)
		if (frame.depth > 0 || opts.IncludeRootManifest) && isRegularFile(manifest) {
			if matcher == nil || !matcher.isIgnored(manifest, false) {
				result = append(result, manifest)
			}
			continue
		}

		if frame.depth >= maxDepth {
			continue
		}

		entries, err := os.ReadDir(frame.dir)
		if err != nil {
			continue
		}
		sort.Slice(entries, func(i, j int) bool {
			return entries[i].Name() < entries[j].Name()
		})

		// Push in reverse so lexicographically smallest directory is popped first.
		for i := len(entries) - 1; i >= 0; i-- {
			entriesSeen++
			if entriesSeen > maxEntries {
				break
			}
			entry := entries[i]
			name := entry.Name()
			if shouldSkipName(name, opts) {
				continue
			}
			child := filepath.Join(frame.dir, name)
			isSym := entry.Type()&os.ModeSymlink != 0

			if frame.depth == 0 && rootMarkdown && isRegularFile(child) && hasMarkdownExt(child) {
				if matcher == nil || !matcher.isIgnored(child, false) {
					result = append(result, child)
				}
				continue
			}

			if isDirectory(child) {
				if !followSymlinks {
					if isSym {
						continue
					}
					if isLink, _ := platform.IsDirLink(child); isLink {
						continue
					}
				}
				if matcher != nil && matcher.isIgnored(child, true) {
					continue
				}
				stack = append(stack, stackFrame{
					dir:     child,
					depth:   frame.depth + 1,
					matcher: matcher,
				})
			}
		}
	}

	return result
}

func shouldSkipName(name string, opts domain.ScanOptions) bool {
	if !opts.IncludeHidden && strings.HasPrefix(name, ".") {
		return true
	}
	if opts.SkipNodeModules && name == "node_modules" {
		return true
	}
	return false
}

func limitOrMax(v int) int {
	if v <= 0 {
		return math.MaxInt
	}
	return v
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func hasMarkdownExt(path string) bool {
	return filepath.Ext(path) == ".md"
}

func canonicalOrClean(path string) string {
	if realPath, err := platform.ResolvePath(path); err == nil {
		return filepath.Clean(realPath)
	}
	if abs, err := filepath.Abs(path); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(path)
}

func sortAndDedup(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	sort.Strings(paths)
	out := paths[:0]
	for _, p := range paths {
		if len(out) == 0 || out[len(out)-1] != p {
			out = append(out, p)
		}
	}
	return out
}
