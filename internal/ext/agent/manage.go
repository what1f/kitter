package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/what1f/kitter/internal/domain"
)

// SourceKind distinguishes GitHub repository sources from local file/dir sources.
type SourceKind string

const (
	SourceGithub SourceKind = "github"
	SourceLocal  SourceKind = "local"
)

// SourceInput is a validated user input for adding Agent plugins.
type SourceInput struct {
	Kind SourceKind
	Repo string // "owner/repo" when Kind == SourceGithub
	Path string // canonical local path when Kind == SourceLocal
}

// CandidateStatus describes whether a discovered plugin candidate can be added.
type CandidateStatus string

const (
	CandidateReady        CandidateStatus = "ready"
	CandidateOverride     CandidateStatus = "override"
	CandidateAlreadyAdded CandidateStatus = "alreadyAdded"
	CandidateInvalid      CandidateStatus = "invalid"
)

// Candidate represents one discovered .js plugin file from a fetched source.
type Candidate struct {
	ID      string
	Name    string
	Icon    domain.AgentIcon
	Path    string // '/'-separated relative path within source root
	Status  CandidateStatus
	Message string // populated when Status == CandidateInvalid
}

// FetchedSource holds scanned candidates and any temporary git checkout.
// Call Close() when finished.
type FetchedSource struct {
	Input      SourceInput
	Branch     string
	Commit     string
	Candidates []Candidate

	root      string
	isFile    bool
	tempDir   string
	closeOnce sync.Once
}

// Close removes any temporary git clone directory associated with this source.
func (f *FetchedSource) Close() error {
	if f == nil || f.tempDir == "" {
		return nil
	}
	var err error
	f.closeOnce.Do(func() {
		err = os.RemoveAll(f.tempDir)
	})
	return err
}

func (f *FetchedSource) candidateFile(c Candidate) string {
	if f.isFile {
		return f.root
	}
	return filepath.Join(f.root, filepath.FromSlash(c.Path))
}

var settingsMu sync.Mutex

// ParseSource parses a GitHub repository URL or a local .js file / directory path.
func ParseSource(input string) (SourceInput, error) {
	trimmed := strings.TrimSpace(input)
	for _, prefix := range []string{"https://github.com/", "http://github.com/", "github.com/"} {
		if rest, ok := strings.CutPrefix(trimmed, prefix); ok {
			rest = strings.TrimSuffix(rest, "/")
			rest = strings.TrimSuffix(rest, ".git")
			parts := strings.Split(rest, "/")
			if len(parts) != 2 || !validGitHubSegment(parts[0]) || !validGitHubSegment(parts[1]) {
				return SourceInput{}, fmt.Errorf("invalid agent plugin source: %s", input)
			}
			return SourceInput{Kind: SourceGithub, Repo: rest}, nil
		}
	}

	info, err := os.Stat(trimmed)
	if err != nil {
		return SourceInput{}, fmt.Errorf("invalid agent plugin source: %s", input)
	}
	if !info.IsDir() && (!info.Mode().IsRegular() || filepath.Ext(trimmed) != ".js") {
		return SourceInput{}, fmt.Errorf("invalid agent plugin source: %s", input)
	}
	return SourceInput{Kind: SourceLocal, Path: canonicalize(trimmed)}, nil
}

func validGitHubSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." {
		return false
	}
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// Fetch clones a GitHub source (or inspects a local file/directory) and validates
// all candidate .js plugin files.
func Fetch(ctx context.Context, exec *Executor, dataDir string, input SourceInput) (*FetchedSource, error) {
	return fetchWithURL(ctx, exec, dataDir, input, "")
}

func fetchWithURL(ctx context.Context, exec *Executor, dataDir string, input SourceInput, gitURLOverride string) (*FetchedSource, error) {
	if exec == nil {
		var err error
		exec, err = NewExecutor()
		if err != nil {
			return nil, err
		}
	}
	builtins, err := BuiltinPlugins()
	if err != nil {
		return nil, err
	}
	builtinIDs := make(map[string]bool, len(builtins))
	for _, b := range builtins {
		builtinIDs[b.ID] = true
	}

	var root, tempDir, branch, commit string
	switch input.Kind {
	case SourceGithub:
		url := gitURLOverride
		if url == "" {
			url = githubCloneURL(input.Repo)
		}
		dir, err := gitShallowClone(ctx, url, "")
		if err != nil {
			return nil, err
		}
		tempDir = dir
		root = dir
		branch, err = gitOutput(ctx, dir, "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			_ = os.RemoveAll(dir)
			return nil, err
		}
		commit, err = gitOutput(ctx, dir, "rev-parse", "HEAD")
		if err != nil {
			_ = os.RemoveAll(dir)
			return nil, err
		}
	case SourceLocal:
		root = canonicalize(input.Path)
	default:
		return nil, fmt.Errorf("unsupported source kind %q", input.Kind)
	}

	info, err := os.Stat(root)
	if err != nil {
		if tempDir != "" {
			_ = os.RemoveAll(tempDir)
		}
		return nil, err
	}
	isFile := !info.IsDir()

	paths, err := collectCandidateFiles(root, isFile)
	if err != nil {
		if tempDir != "" {
			_ = os.RemoveAll(tempDir)
		}
		return nil, err
	}
	if len(paths) == 0 {
		if tempDir != "" {
			_ = os.RemoveAll(tempDir)
		}
		return nil, errors.New("no agent plugin candidates found")
	}

	pDir := PluginDir(dataDir)
	seen := make(map[string]bool)
	candidates := make([]Candidate, 0, len(paths))
	for _, p := range paths {
		rel := filepath.Base(p)
		if !isFile {
			if r, err := filepath.Rel(root, p); err == nil {
				rel = filepath.ToSlash(r)
			}
		}
		candidates = append(candidates, inspectCandidate(ctx, exec, p, rel, pDir, builtinIDs, seen))
	}

	return &FetchedSource{
		Input:      input,
		Branch:     branch,
		Commit:     commit,
		Candidates: candidates,
		root:       root,
		isFile:     isFile,
		tempDir:    tempDir,
	}, nil
}

func collectCandidateFiles(root string, isFile bool) ([]string, error) {
	if isFile {
		return []string{root}, nil
	}
	scanDir := root
	if agentsSub := filepath.Join(root, "agents"); isDirPath(agentsSub) {
		scanDir = agentsSub
	}
	entries, err := os.ReadDir(scanDir)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".js" {
			continue
		}
		full := filepath.Join(scanDir, e.Name())
		if isRegularFile(full) {
			paths = append(paths, full)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

func inspectCandidate(
	ctx context.Context,
	exec *Executor,
	filePath, rel, pDir string,
	builtinIDs, seen map[string]bool,
) Candidate {
	stem := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
	code, err := os.ReadFile(filePath)
	if err != nil {
		return Candidate{ID: stem, Name: stem, Path: rel, Status: CandidateInvalid, Message: err.Error()}
	}
	spec, diag := exec.Describe(ctx, PluginSource{Name: filePath, Code: string(code)})
	if diag != nil {
		return Candidate{ID: stem, Name: stem, Path: rel, Status: CandidateInvalid, Message: diag.Message}
	}

	id := string(spec.ID)
	status := CandidateReady
	msg := ""
	switch {
	case seen[id]:
		status = CandidateInvalid
		msg = fmt.Sprintf("duplicate agent id %q in source", id)
	case fileExists(filepath.Join(pDir, id+".js")):
		status = CandidateAlreadyAdded
	case builtinIDs[id]:
		status = CandidateOverride
	}
	seen[id] = true

	return Candidate{
		ID:      id,
		Name:    spec.Name,
		Icon:    spec.Icon,
		Path:    rel,
		Status:  status,
		Message: msg,
	}
}

// Add copies selected addable candidates into <dataDir>/agents/<id>.js and
// persists their source metadata in <dataDir>/agents.json.
func Add(dataDir string, fetched *FetchedSource, ids []string) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()

	settings, err := ReadSettings(dataDir)
	if err != nil {
		return err
	}

	selected := make([]Candidate, 0, len(ids))
	for _, id := range ids {
		var found *Candidate
		for i := range fetched.Candidates {
			c := &fetched.Candidates[i]
			if c.ID == id && (c.Status == CandidateReady || c.Status == CandidateOverride) {
				found = c
				break
			}
		}
		if found == nil {
			return fmt.Errorf("agent %q is not addable from this source", id)
		}
		selected = append(selected, *found)
	}

	pDir := PluginDir(dataDir)
	if err := os.MkdirAll(pDir, 0o755); err != nil {
		return err
	}
	for _, c := range selected {
		srcFile := fetched.candidateFile(c)
		data, err := os.ReadFile(srcFile)
		if err != nil {
			return err
		}
		if err := atomicWriteFile(filepath.Join(pDir, c.ID+".js"), data, 0o644); err != nil {
			return err
		}
		switch fetched.Input.Kind {
		case SourceGithub:
			settings.Sources[c.ID] = domain.AgentSourceRecord{
				Kind:   string(SourceGithub),
				Repo:   fetched.Input.Repo,
				Path:   c.Path,
				Branch: fetched.Branch,
				Commit: fetched.Commit,
			}
		case SourceLocal:
			settings.Sources[c.ID] = domain.AgentSourceRecord{
				Kind: string(SourceLocal),
				Path: canonicalize(srcFile),
			}
		}
	}
	return WriteSettings(dataDir, settings)
}

// Remove deletes a managed user agent plugin and cleans its settings entries.
func Remove(dataDir, id string) error {
	settingsMu.Lock()
	defer settingsMu.Unlock()

	settings, err := ReadSettings(dataDir)
	if err != nil {
		return err
	}
	if _, ok := settings.Sources[id]; !ok {
		return fmt.Errorf("agent %q is not managed", id)
	}
	delete(settings.Sources, id)

	if err := os.Remove(filepath.Join(PluginDir(dataDir), id+".js")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	settings.Disabled = slices.DeleteFunc(settings.Disabled, func(s string) bool { return s == id })
	settings.Order = slices.DeleteFunc(settings.Order, func(s string) bool { return s == id })
	return WriteSettings(dataDir, settings)
}

// Check loads and validates either all plugins in dataDir (when filePath == "")
// or a single candidate file alongside built-in plugins.
func Check(ctx context.Context, exec *Executor, dataDir, filePath string) (*Registry, error) {
	if exec == nil {
		var err error
		exec, err = NewExecutor()
		if err != nil {
			return nil, err
		}
	}
	if filePath == "" {
		return LoadWithExecutor(ctx, exec, dataDir)
	}
	builtins, err := BuiltinPlugins()
	if err != nil {
		return nil, err
	}
	return LoadCustom(ctx, exec, builtins, []string{filePath}, nil), nil
}
