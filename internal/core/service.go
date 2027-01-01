package core

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/what1f/kitter/internal/core/adoption"
	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/core/effective"
	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/core/tags"
	"github.com/what1f/kitter/internal/core/updater"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	extsource "github.com/what1f/kitter/internal/ext/source"
	extsync "github.com/what1f/kitter/internal/ext/sync"
	"github.com/what1f/kitter/internal/i18n"
	"github.com/what1f/kitter/internal/platform"
)

// Option customizes core.Open behavior (primarily for desktop wiring and tests).
type Option func(*openOptions)

type openOptions struct {
	homeDir        string
	defaultDataDir string
	currentVersion string
	updaterClient  *updater.Client
	agentRegistry  *agent.Registry
}

// WithHomeDir overrides the user home directory.
func WithHomeDir(homeDir string) Option {
	return func(o *openOptions) { o.homeDir = homeDir }
}

// WithDefaultDataDir overrides the default data directory baseline.
func WithDefaultDataDir(dir string) Option {
	return func(o *openOptions) { o.defaultDataDir = dir }
}

// WithCurrentVersion sets the running application version string.
func WithCurrentVersion(ver string) Option {
	return func(o *openOptions) { o.currentVersion = ver }
}

// WithUpdaterClient overrides the update checker client.
func WithUpdaterClient(client *updater.Client) Option {
	return func(o *openOptions) { o.updaterClient = client }
}

// WithAgentRegistry injects a prebuilt agent.Registry (useful in tests).
func WithAgentRegistry(reg *agent.Registry) Option {
	return func(o *openOptions) { o.agentRegistry = reg }
}

// Service is the unified non-UI core facade shared by both the CLI (cmd/kitter)
// and the desktop GUI (internal/app). All domain orchestration, conflict rules,
// persistence, and cross-module coordination live here.
type Service struct {
	mu             sync.RWMutex
	deployMu       sync.Mutex
	dataDir        string
	defaultDataDir string
	homeDir        string
	cfg            domain.AppConfig
	agents         *agent.Registry
	sourceReg      *extsource.Registry
	syncReg        *extsync.Registry
	lib            *library.Library
	tags           *tags.Store
	presets        *preset.Store
	effective      *effective.Engine
	adoption       *adoption.Scanner
	updater        *updater.Client
	currentVersion string
	linker         *ProjectSkillLinker
}

// OpenDefault opens a Service backed by platform.ResolveDataDir().
func OpenDefault(opts ...Option) (*Service, error) {
	if _, err := platform.EnsureValidTempDir(); err != nil {
		return nil, err
	}
	defaults := []Option{WithDefaultDataDir(platform.DefaultDataDir())}
	defaults = append(defaults, opts...)
	return Open(platform.ResolveDataDir(), defaults...)
}

// Open initializes a unified core Service rooted at dataDir.
func Open(dataDir string, opts ...Option) (*Service, error) {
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
	} else {
		defaultDataDir = platform.NormalizePath(defaultDataDir)
	}

	upd := cfgOpts.updaterClient
	if upd == nil {
		upd = updater.NewClient()
	}

	ver := cfgOpts.currentVersion
	if ver == "" {
		ver = "2.2.1"
	}

	s := &Service{
		dataDir:        dataDir,
		defaultDataDir: defaultDataDir,
		homeDir:        homeDir,
		updater:        upd,
		currentVersion: ver,
	}

	if err := s.loadAllLocked(context.Background(), dataDir, cfgOpts.agentRegistry); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) loadAllLocked(ctx context.Context, dataDir string, overrideReg *agent.Registry) error {
	cfg, err := config.LoadFrom(dataDir)
	if err != nil {
		return err
	}
	i18n.SetLanguage(cfg.Language)

	reg := overrideReg
	if reg == nil {
		exec, err := agent.NewExecutor()
		if err != nil {
			return err
		}
		reg, err = agent.LoadWithExecutor(ctx, exec, dataDir)
		if err != nil {
			return err
		}
	}

	sourceReg, err := extsource.Load(ctx, dataDir)
	if err != nil {
		return err
	}
	syncReg, err := extsync.Load(ctx, dataDir)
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

	if s.linker == nil {
		s.linker = NewProjectSkillLinker(reg, lib, s.homeDir)
		s.linker.SetDeployMutex(&s.deployMu)
	} else {
		s.linker.Bind(reg, lib, s.homeDir)
		s.linker.SetDeployMutex(&s.deployMu)
	}
	s.linker.SetInstallMode(cfg.DefaultInstallMode)

	presetStore, err := preset.Open(dataDir, reg, s.linker)
	if err != nil {
		return err
	}
	presetStore.WithHomeDir(s.homeDir)

	platform.SetNetworkProxy(cfg.NetworkProxy)
	s.dataDir = dataDir
	s.cfg = cfg
	s.agents = reg
	s.sourceReg = sourceReg
	s.syncReg = syncReg
	s.lib = lib
	s.tags = tagStore
	s.presets = presetStore
	s.effective = effective.New(reg)
	s.adoption = adoption.NewScanner(reg)
	return nil
}

// ReloadForDataDir switches the service to newDataDir and reloads all underlying stores.
func (s *Service) ReloadForDataDir(ctx context.Context, newDataDir string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadAllLocked(ctx, platform.NormalizePath(newDataDir), nil)
}

// DataDir returns the active Kitter data directory path.
func (s *Service) DataDir() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.dataDir
}

// DefaultDataDir returns the default Kitter data directory path.
func (s *Service) DefaultDataDir() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.defaultDataDir
}

// HomeDir returns the resolved user home directory.
func (s *Service) HomeDir() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.homeDir
}

// LibraryDir returns the active skills library directory path.
func (s *Service) LibraryDir() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lib.LibraryDir()
}

// Config returns a deep copy of the current AppConfig.
func (s *Service) Config() domain.AppConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Clone()
}

// AgentRegistry returns the active agent.Registry.
func (s *Service) AgentRegistry() *agent.Registry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.agents
}

// SourceRegistry returns the active Source plugin registry.
func (s *Service) SourceRegistry() *extsource.Registry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sourceReg
}

// SyncRegistry returns the active Sync plugin registry.
func (s *Service) SyncRegistry() *extsync.Registry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.syncReg
}

// Library returns the active library.Library.
func (s *Service) Library() *library.Library {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lib
}

// TagStore returns the active tags.Store.
func (s *Service) TagStore() *tags.Store {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tags
}

// PresetStore returns the active preset.Store.
func (s *Service) PresetStore() *preset.Store {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.presets
}

// EffectiveEngine returns the active effective.Engine.
func (s *Service) EffectiveEngine() *effective.Engine {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.effective
}

// AdoptionScanner returns the active adoption.Scanner.
func (s *Service) AdoptionScanner() *adoption.Scanner {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.adoption
}

// Updater returns the active updater.Client.
func (s *Service) Updater() *updater.Client {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.updater
}

// CurrentVersion returns the configured application version.
func (s *Service) CurrentVersion() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.currentVersion
}

// SetLanguage persists the configured display language and updates i18n.
func (s *Service) SetLanguage(lang domain.Language) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Language = lang
	if err := config.SaveTo(s.dataDir, s.cfg); err != nil {
		return err
	}
	s.lib.Config = s.cfg
	i18n.SetLanguage(lang)
	return nil
}

// SetThemeMode persists the light/dark/system theme mode.
func (s *Service) SetThemeMode(mode domain.ThemeMode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Theme = mode
	if err := config.SaveTo(s.dataDir, s.cfg); err != nil {
		return err
	}
	s.lib.Config = s.cfg
	return nil
}

// SetThemeStyle persists the selected theme package ID.
func (s *Service) SetThemeStyle(styleID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.ThemeStyle = styleID
	if err := config.SaveTo(s.dataDir, s.cfg); err != nil {
		return err
	}
	s.lib.Config = s.cfg
	return nil
}

func (s *Service) SetNetworkProxy(value string) error {
	if value != "" && value != "off" && !platform.ValidProxyURL(value) {
		return domain.ErrInvalidArgument
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := config.LoadFrom(s.dataDir)
	if err != nil {
		return err
	}
	cfg.NetworkProxy = value
	if err := config.SaveTo(s.dataDir, cfg); err != nil {
		return err
	}
	s.cfg = cfg
	s.lib.Config = cfg
	platform.SetNetworkProxy(value)
	return nil
}

// SetDefaultInstallMode persists the default skill deployment mode (symlink or copy)
// and keeps the shared ProjectSkillLinker synchronized.
func (s *Service) SetDefaultInstallMode(mode domain.InstallMode) error {
	normalized := domain.NormalizeInstallMode(mode)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.DefaultInstallMode = normalized
	if err := config.SaveTo(s.dataDir, s.cfg); err != nil {
		return err
	}
	s.lib.Config = s.cfg
	if s.linker != nil {
		s.linker.SetInstallMode(normalized)
	}
	return nil
}

// ReloadConfig reloads config.json from disk and updates Service, Library, and Linker config.
func (s *Service) ReloadConfig() (domain.AppConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := config.LoadFrom(s.dataDir)
	if err != nil {
		return s.cfg.Clone(), err
	}
	s.cfg = cfg
	if s.lib != nil {
		s.lib.Config = cfg.Clone()
	}
	if s.linker != nil {
		s.linker.SetInstallMode(cfg.DefaultInstallMode)
	}
	return cfg.Clone(), nil
}

// ToggleGroupCollapsed atomically toggles groupID in CollapsedSkillGroups and persists config.json.
func (s *Service) ToggleGroupCollapsed(groupID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg.Clone()
	cur := slices.Contains(next.CollapsedSkillGroups, groupID)
	config.SetCollapsedGroup(&next, groupID, !cur)
	if err := config.SaveTo(s.dataDir, next); err != nil {
		return err
	}
	s.cfg = next
	if s.lib != nil {
		s.lib.Config = next.Clone()
	}
	return nil
}

// SetCollapsedGroups persists the set of collapsed group keys in config.
func (s *Service) SetCollapsedGroups(groups []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.CollapsedSkillGroups = append([]string(nil), groups...)
	s.cfg.CollapsedSkillGroupsInit = true
	if err := config.SaveTo(s.dataDir, s.cfg); err != nil {
		return err
	}
	s.lib.Config = s.cfg
	return nil
}

// InspectDataDir inspects target as a candidate Kitter data directory.
func (s *Service) InspectDataDir(target string) (config.DataFolder, error) {
	s.mu.RLock()
	cur := s.dataDir
	def := s.defaultDataDir
	s.mu.RUnlock()
	return config.InspectLocationIn(cur, def, target)
}

// MoveDataDir moves or switches Kitter's data directory to target and reloads the service.
func (s *Service) MoveDataDir(ctx context.Context, target string, extraRoots ...string) (config.DataFolder, config.MoveReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	folder, report, err := config.ChangeLocationIn(ctx, s.agents, s.dataDir, s.defaultDataDir, target, extraRoots...)
	if err != nil {
		return "", config.MoveReport{}, err
	}
	nextDir := platform.NormalizePath(target)
	if err := s.loadAllLocked(ctx, nextDir, nil); err != nil {
		return folder, report, err
	}
	return folder, report, nil
}
