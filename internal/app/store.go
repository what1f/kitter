package app

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
	"github.com/what1f/kitter/internal/core/adoption"
	"github.com/what1f/kitter/internal/core/effective"
	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/core/updater"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// Page identifies a top-level desktop navigation destination.
type Page string

const (
	PageSkills   Page = "skills"
	PageProjects Page = "projects"
	PagePresets  Page = "presets"
	PageSettings Page = "settings"
)

// ToastKind classifies global notification severity.
type ToastKind string

const (
	ToastInfo    ToastKind = "info"
	ToastSuccess ToastKind = "success"
	ToastWarning ToastKind = "warning"
	ToastError   ToastKind = "error"
)

// ToastMessage is emitted on Store.ToastEvent for the desktop shell's ToastHost.
type ToastMessage struct {
	ID          uint64
	Kind        ToastKind
	Title       string
	Description string
	ActionLabel string
	OnAction    func()
}

// OpenOption customizes Store construction (primarily for desktop wiring and tests).
type OpenOption func(*openOptions)

type openOptions struct {
	updaterClient  *updater.Client
	currentVersion string
	homeDir        string
	defaultDataDir string
	dispatcher     func(func())
	dirOpener      func(string) error
}

// WithUpdaterClient overrides the GitHub Releases updater client.
func WithUpdaterClient(client *updater.Client) OpenOption {
	return func(o *openOptions) { o.updaterClient = client }
}

// WithCurrentVersion sets the running desktop app version used for update checks.
func WithCurrentVersion(version string) OpenOption {
	return func(o *openOptions) { o.currentVersion = version }
}

// WithHomeDir overrides the resolved user home directory.
func WithHomeDir(homeDir string) OpenOption {
	return func(o *openOptions) { o.homeDir = homeDir }
}

// WithDefaultDataDir overrides the default data directory where location.json is stored.
func WithDefaultDataDir(dir string) OpenOption {
	return func(o *openOptions) { o.defaultDataDir = dir }
}

// WithDispatcher sets a custom main-thread dispatch function used by Store.Post.
func WithDispatcher(fn func(func())) OpenOption {
	return func(o *openOptions) { o.dispatcher = fn }
}

// WithDirOpener overrides the OS directory opener invoked by SettingsStore.OpenThemesDir.
func WithDirOpener(fn func(string) error) OpenOption {
	return func(o *openOptions) { o.dirOpener = fn }
}

// Store is the root L5 application state container for the Kitter desktop app.
// It owns all core services, orchestrates off-thread I/O, and exposes MyGO signals
// consumed by the L6 UI shell and feature modules.
type Store struct {
	// Global navigation, theme, locale, and feedback signals.
	ActivePage    *ui.Signal[Page]
	ThemeMode     *ui.Signal[domain.ThemeMode]
	ThemeStyle    *ui.Signal[string]
	ResolvedTheme *ui.Signal[*domain.ResolvedTheme]
	Themes        *ui.Signal[[]domain.ThemeListEntry]
	Language      *ui.Signal[domain.Language]
	LocaleVersion *ui.Signal[int]
	Busy          *ui.Signal[bool]
	ToastEvent    *ui.Signal[*ToastMessage]
	DataDir       *ui.Signal[string]

	// Domain-scoped feature sub-stores.
	Skills   *SkillsStore
	Projects *ProjectsStore
	Presets  *PresetsStore
	Adoption *AdoptionStore
	Settings *SettingsStore

	// Core services protected by mu.
	mu             sync.RWMutex
	dataDir        string
	defaultDataDir string
	homeDir        string
	cfg            domain.AppConfig
	agents         *agent.Registry
	lib            *library.Library
	tags           *tags.Store
	presets        *preset.Store
	effective      *effective.Engine
	adoption       *adoption.Scanner
	updater        *updater.Client
	currentVersion string
	dirOpener      func(string) error
	linker         *SkillLinker

	// UI thread dispatch and background task lifecycle.
	postMu     sync.Mutex
	uiCtx      *ui.Context
	dispatcher func(func())
	bgWG       sync.WaitGroup
	busyCount  atomic.Int64
	toastSeq   atomic.Uint64
}

// OpenDefault initializes a Store backed by platform.ResolveDataDir().
func OpenDefault(opts ...OpenOption) (*Store, error) {
	if _, err := platform.EnsureValidTempDir(); err != nil {
		return nil, err
	}
	defaults := []OpenOption{WithDefaultDataDir(platform.DefaultDataDir())}
	defaults = append(defaults, opts...)
	return Open(platform.ResolveDataDir(), defaults...)
}

// Open initializes a Store rooted at dataDir, loading all core services and populating
// initial signal state synchronously so callers can render immediately.
func Open(dataDir string, opts ...OpenOption) (*Store, error) {
	if dataDir == "" {
		return nil, fmt.Errorf("dataDir is required: %w", domain.ErrInvalidArgument)
	}
	dataDir = platform.NormalizePath(dataDir)
	if err := platform.EnsureDir(dataDir); err != nil {
		return nil, err
	}

	var cfgOpts openOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&cfgOpts)
		}
	}

	homeDir := cfgOpts.homeDir
	if homeDir == "" {
		h, err := platform.UserHome()
		if err != nil {
			return nil, err
		}
		homeDir = h
	}
	homeDir = platform.NormalizePath(homeDir)

	defaultDataDir := cfgOpts.defaultDataDir
	if defaultDataDir == "" {
		defaultDataDir = dataDir
	}
	defaultDataDir = platform.NormalizePath(defaultDataDir)

	updaterClient := cfgOpts.updaterClient
	if updaterClient == nil {
		updaterClient = updater.NewClient()
	}

	dirOpener := cfgOpts.dirOpener
	if dirOpener == nil {
		dirOpener = openDirOS
	}

	s := &Store{
		ActivePage:     ui.NewSignal(PageSkills),
		ThemeMode:      ui.NewSignal(domain.ThemeModeSystem),
		ThemeStyle:     ui.NewSignal(domain.DefaultThemeStyle),
		ResolvedTheme:  ui.NewSignalFunc[*domain.ResolvedTheme](nil, nil),
		Themes:         ui.NewSignalFunc[[]domain.ThemeListEntry](nil, nil),
		Language:       ui.NewSignal(domain.LanguageSystem),
		LocaleVersion:  ui.NewSignal(0),
		Busy:           ui.NewSignal(false),
		ToastEvent:     ui.NewSignalFunc[*ToastMessage](nil, nil),
		DataDir:        ui.NewSignal(dataDir),
		dataDir:        dataDir,
		defaultDataDir: defaultDataDir,
		homeDir:        homeDir,
		updater:        updaterClient,
		currentVersion: cfgOpts.currentVersion,
		dirOpener:      dirOpener,
		dispatcher:     cfgOpts.dispatcher,
	}
	s.linker = NewSkillLinker(s)

	s.Skills = newSkillsStore(s)
	s.Projects = newProjectsStore(s)
	s.Presets = newPresetsStore(s)
	s.Adoption = newAdoptionStore(s)
	s.Settings = newSettingsStore(s)

	if err := s.loadServices(context.Background(), dataDir); err != nil {
		return nil, err
	}
	if err := s.RefreshAll(); err != nil {
		return nil, err
	}
	return s, nil
}

// loadServices initializes or reloads all core services for dataDir.
func (s *Store) loadServices(ctx context.Context, dataDir string) error {
	reg, err := agent.Load(ctx, dataDir)
	if err != nil {
		return err
	}
	lib, err := library.OpenWithAgents(dataDir, reg)
	if err != nil {
		return err
	}
	tagStore, err := tags.Load(dataDir)
	if err != nil {
		return err
	}
	s.linker.Bind(reg, lib, s.homeDir)
	presetStore, err := preset.Open(dataDir, reg, s.linker)
	if err != nil {
		return err
	}
	presetStore.WithHomeDir(s.homeDir)

	s.mu.Lock()
	s.dataDir = dataDir
	s.cfg = lib.Config
	s.agents = reg
	s.lib = lib
	s.tags = tagStore
	s.presets = presetStore
	s.effective = effective.New(reg)
	s.adoption = adoption.NewScanner(reg)
	s.mu.Unlock()

	i18n.SetLanguage(lib.Config.Language)
	return nil
}

// AttachUI binds a MyGO window context so Post dispatches onto the window's main thread.
func (s *Store) AttachUI(c *ui.Context) {
	s.postMu.Lock()
	s.uiCtx = c
	s.postMu.Unlock()
}

// BindCurrentUI captures ui.Current() when called inside a MyGO view or handler.
// If called outside any window (e.g. headless tests), it is a safe no-op.
func (s *Store) BindCurrentUI() {
	defer func() {
		_ = recover()
	}()
	if c := ui.Current(); c != nil {
		s.AttachUI(c)
	}
}

// DetachUI clears the bound MyGO window context (typically called from ui.OnCleanup).
func (s *Store) DetachUI() {
	s.postMu.Lock()
	s.uiCtx = nil
	s.postMu.Unlock()
}

// SetDispatcher sets a custom dispatch function for Post (overrides headless execution).
func (s *Store) SetDispatcher(fn func(func())) {
	s.postMu.Lock()
	s.dispatcher = fn
	s.postMu.Unlock()
}

// Post runs fn on the UI thread when attached to a MyGO window (or custom dispatcher),
// or executes fn synchronously under a mutex in headless mode.
func (s *Store) Post(fn func()) {
	if fn == nil {
		return
	}
	s.postMu.Lock()
	disp := s.dispatcher
	ctx := s.uiCtx
	if disp != nil {
		s.postMu.Unlock()
		disp(fn)
		return
	}
	if ctx != nil {
		s.postMu.Unlock()
		ctx.Post(fn)
		return
	}
	defer s.postMu.Unlock()
	fn()
}

// WaitIdle blocks until all background goroutines launched by this Store have completed.
func (s *Store) WaitIdle() {
	s.bgWG.Wait()
}

// Close cancels in-flight scans and waits for all background operations to finish.
func (s *Store) Close() {
	if s.Projects != nil {
		s.Projects.CancelEffectiveScan()
	}
	if s.Adoption != nil {
		s.Adoption.CancelScan()
	}
	s.WaitIdle()
}
