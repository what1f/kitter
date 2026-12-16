package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/what1f/kitter/internal/core/config"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
	"github.com/what1f/kitter/internal/platform"
)

// RegistryFileName is the skill registry filename inside the Kitter data directory.
const RegistryFileName = "registry.json"

// Registry mirrors <dataDir>/registry.json with 100% compatibility with existing Rust data dirs.
type Registry struct {
	Skills               map[string]domain.SkillRecord       `json:"skills"`
	Sources              map[string]domain.SkillSourceRecord `json:"sources"`
	Groups               []domain.SkillGroup                 `json:"groups"`
	SourceGroupsMigrated bool                                `json:"source_groups_migrated"`
	AdoptedSources       map[string]domain.AdoptedSource     `json:"adopted_sources"`
	TriggerOverrides     map[string]domain.TriggerOverride   `json:"trigger_overrides"`
	RemoteSkillSources   map[string]persistedRemoteSkill     `json:"remote_skill_sources"`
}

// persistedRemoteSkill decodes both Rust v1 (repository/reference/skill_path)
// and Go v2 (repo/ref/subdir/commit/hash) RemoteSkill JSON records.
type persistedRemoteSkill struct {
	domain.RemoteSkill
}

func (p *persistedRemoteSkill) UnmarshalJSON(data []byte) error {
	var raw struct {
		Repo       string `json:"repo"`
		Ref        string `json:"ref"`
		Subdir     string `json:"subdir"`
		Commit     string `json:"commit"`
		Hash       string `json:"hash"`
		Repository string `json:"repository"`
		Reference  string `json:"reference"`
		SkillPath  string `json:"skill_path"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	r := domain.RemoteSkill{
		Repo:   raw.Repo,
		Ref:    raw.Ref,
		Subdir: raw.Subdir,
		Commit: raw.Commit,
		Hash:   raw.Hash,
	}
	if r.Repo == "" {
		r.Repo = raw.Repository
	}
	if r.Ref == "" {
		r.Ref = raw.Reference
	}
	if r.Subdir == "" {
		r.Subdir = raw.SkillPath
	}
	p.RemoteSkill = r
	return nil
}

func (p persistedRemoteSkill) MarshalJSON() ([]byte, error) {
	return json.Marshal(p.RemoteSkill)
}

func newEmptyRegistry() Registry {
	return Registry{
		Skills:             map[string]domain.SkillRecord{},
		Sources:            map[string]domain.SkillSourceRecord{},
		Groups:             []domain.SkillGroup{},
		AdoptedSources:     map[string]domain.AdoptedSource{},
		TriggerOverrides:   map[string]domain.TriggerOverride{},
		RemoteSkillSources: map[string]persistedRemoteSkill{},
	}
}

func (r *Registry) ensureMaps() {
	if r.Skills == nil {
		r.Skills = map[string]domain.SkillRecord{}
	}
	if r.Sources == nil {
		r.Sources = map[string]domain.SkillSourceRecord{}
	}
	if r.Groups == nil {
		r.Groups = []domain.SkillGroup{}
	}
	if r.AdoptedSources == nil {
		r.AdoptedSources = map[string]domain.AdoptedSource{}
	}
	if r.TriggerOverrides == nil {
		r.TriggerOverrides = map[string]domain.TriggerOverride{}
	}
	if r.RemoteSkillSources == nil {
		r.RemoteSkillSources = map[string]persistedRemoteSkill{}
	}
}

func (r Registry) clone() Registry {
	data, _ := json.Marshal(&r)
	out := newEmptyRegistry()
	_ = json.Unmarshal(data, &out)
	out.ensureMaps()
	return out
}

// Library manages Kitter's skill library, registry.json, groups, and trigger overrides.
type Library struct {
	Config   domain.AppConfig
	dataDir  string
	registry Registry
	agentReg *agent.Registry
}

// OpenDefault opens the skill library in platform.ResolveDataDir().
func OpenDefault() (*Library, error) {
	return OpenWithAgents(platform.ResolveDataDir(), nil)
}

// Open opens the skill library in dataDir without an attached agent registry.
func Open(dataDir string) (*Library, error) {
	return OpenWithAgents(dataDir, nil)
}

// OpenWithAgents opens the skill library in dataDir, initializing the built-in
// $kitter skill, normalizing registry.json, and attaching agentReg for
// plugin-driven trigger rules and installation inspection.
func OpenWithAgents(dataDir string, agentReg *agent.Registry) (*Library, error) {
	if dataDir == "" {
		return nil, fmt.Errorf("dataDir is empty: %w", domain.ErrInvalidArgument)
	}
	cfg, err := config.LoadFrom(dataDir)
	if err != nil {
		return nil, err
	}
	if err := platform.EnsureDir(cfg.LibraryDir); err != nil {
		return nil, err
	}
	if err := ensureBuiltinSkill(cfg.LibraryDir); err != nil {
		return nil, err
	}

	regPath := filepath.Join(dataDir, RegistryFileName)
	reg := newEmptyRegistry()
	if err := platform.LoadJSON(regPath, &reg); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("load %s: %w", RegistryFileName, err)
		}
	}
	reg.ensureMaps()

	changed := normalizeRegistry(&reg)

	lib := &Library{
		Config:   cfg,
		dataDir:  dataDir,
		registry: reg,
		agentReg: agentReg,
	}

	if err := lib.syncBuiltinTriggerOverride(&changed); err != nil {
		return nil, err
	}
	if changed {
		if err := lib.Save(); err != nil {
			return nil, err
		}
	}
	return lib, nil
}

// SetAgentRegistry attaches or replaces the agent registry used for trigger rules
// and project installation resolution.
func (l *Library) SetAgentRegistry(reg *agent.Registry) {
	l.agentReg = reg
}

// AgentRegistry returns the attached agent registry, if any.
func (l *Library) AgentRegistry() *agent.Registry {
	return l.agentReg
}

// TriggerRules returns all plugin-declared trigger rules from the attached agent registry.
func (l *Library) TriggerRules() []domain.AgentTriggerRule {
	if l.agentReg == nil {
		return nil
	}
	return l.agentReg.AllTriggerRules()
}

// DataDir returns the Kitter data directory backing this library.
func (l *Library) DataDir() string {
	return l.dataDir
}

// LibraryDir returns the active skills storage directory.
func (l *Library) LibraryDir() string {
	return l.Config.LibraryDir
}

// Save atomically persists both config.json and registry.json.
func (l *Library) Save() error {
	if err := config.SaveTo(l.dataDir, l.Config); err != nil {
		return err
	}
	l.registry.ensureMaps()
	return platform.SaveJSON(filepath.Join(l.dataDir, RegistryFileName), &l.registry)
}

// RemoteSkillSource returns persisted remote metadata for record, if present.
func (l *Library) RemoteSkillSource(record domain.SkillRecord) (domain.RemoteSkill, bool) {
	p, ok := l.registry.RemoteSkillSources[record.IdentityKey()]
	if !ok {
		return domain.RemoteSkill{}, false
	}
	return p.RemoteSkill, true
}

// SetRemoteSkillSource persists remote metadata for a skill identity key.
func (l *Library) SetRemoteSkillSource(identity string, src domain.RemoteSkill) error {
	l.registry.RemoteSkillSources[identity] = persistedRemoteSkill{RemoteSkill: src}
	return l.Save()
}

// RecordSource records discovered and added skill names for a source in registry.json.
func (l *Library) RecordSource(src domain.SkillSource, discovered, added []string) error {
	disc := dedupSorted(discovered)
	key := src.Key()
	rec, ok := l.registry.Sources[key]
	if !ok {
		rec = domain.SkillSourceRecord{Source: src}
	}
	rec.Source = src
	rec.DiscoveredSkills = disc
	rec.AddedSkills = dedupSorted(append(rec.AddedSkills, added...))
	l.registry.Sources[key] = rec
	return l.Save()
}

// SourceRecords returns all recorded skill sources sorted by default label.
func (l *Library) SourceRecords() []domain.SkillSourceRecord {
	out := make([]domain.SkillSourceRecord, 0, len(l.registry.Sources))
	for _, rec := range l.registry.Sources {
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		li, lj := out[i].Source.DefaultLabel(), out[j].Source.DefaultLabel()
		if li != lj {
			return li < lj
		}
		return out[i].Source.Key() < out[j].Source.Key()
	})
	return out
}

// UpdateCheckOutcome carries one skill's update availability result.
type UpdateCheckOutcome struct {
	Record    domain.SkillRecord
	Available bool
}

// ApplyUpdateResults reloads registry.json so concurrent edits are preserved and
// updates UpdateAvailable only for records whose identity and timestamp still match.
func (l *Library) ApplyUpdateResults(outcomes []UpdateCheckOutcome) (int, error) {
	latest, err := OpenWithAgents(l.dataDir, l.agentReg)
	if err != nil {
		return 0, err
	}
	available := 0
	for _, item := range outcomes {
		storage := item.Record.EffectiveStorageName()
		rec, ok := latest.registry.Skills[storage]
		if !ok {
			continue
		}
		if rec.IdentityKey() == item.Record.IdentityKey() && rec.LastOperatedAt == item.Record.LastOperatedAt {
			rec.UpdateAvailable = item.Available
			latest.registry.Skills[storage] = rec
			if item.Available {
				available++
			}
		}
	}
	if err := latest.Save(); err != nil {
		return 0, err
	}
	l.Config = latest.Config
	l.registry = latest.registry
	return available, nil
}

// AdoptedSource returns persisted adoption metadata for a skill storage name.
func (l *Library) AdoptedSource(storageName string) (domain.AdoptedSource, bool) {
	src, ok := l.registry.AdoptedSources[storageName]
	return src, ok
}

// SetAdoptedSource records adoption metadata for a skill storage name.
func (l *Library) SetAdoptedSource(storageName string, src domain.AdoptedSource) error {
	l.registry.AdoptedSources[storageName] = src
	return l.Save()
}
