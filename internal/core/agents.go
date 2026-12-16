package core

import (
	"context"

	"github.com/what1f/kitter/internal/core/adoption"
	"github.com/what1f/kitter/internal/core/effective"
	"github.com/what1f/kitter/internal/core/library"
	"github.com/what1f/kitter/internal/core/preset"
	"github.com/what1f/kitter/internal/domain"
	"github.com/what1f/kitter/internal/ext/agent"
)

// ReloadAgents reloads agent plugins from disk and rebinds all dependent core services.
func (s *Service) ReloadAgents(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reloadAgentsLocked(ctx)
}

func (s *Service) reloadAgentsLocked(ctx context.Context) error {
	exec, err := agent.NewExecutor()
	if err != nil {
		return err
	}
	reg, err := agent.LoadWithExecutor(ctx, exec, s.dataDir)
	if err != nil {
		return err
	}
	lib, err := library.OpenWithAgents(s.dataDir, reg)
	if err != nil {
		return err
	}
	s.linker.Bind(reg, lib, s.homeDir)
	presetStore, err := preset.Open(s.dataDir, reg, s.linker)
	if err != nil {
		return err
	}
	presetStore.WithHomeDir(s.homeDir)

	s.agents = reg
	s.lib = lib
	s.presets = presetStore
	s.effective = effective.New(reg)
	s.adoption = adoption.NewScanner(reg)
	return nil
}

// AddAgents fetches and installs custom agent plugins from a local path or GitHub source.
func (s *Service) AddAgents(ctx context.Context, sourceInput string, onlyIDs []string) ([]string, []agent.Candidate, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	dataDir := s.dataDir
	s.mu.RUnlock()

	src, err := agent.ParseSource(sourceInput)
	if err != nil {
		return nil, nil, err
	}
	exec, err := agent.NewExecutor()
	if err != nil {
		return nil, nil, err
	}
	fetched, err := agent.Fetch(ctx, exec, dataDir, src)
	if err != nil {
		return nil, nil, err
	}
	defer fetched.Close()

	selected := onlyIDs
	if len(selected) == 0 {
		for _, c := range fetched.Candidates {
			if c.Status == agent.CandidateReady || c.Status == agent.CandidateOverride {
				selected = append(selected, c.ID)
			}
		}
	}
	if len(selected) == 0 {
		return nil, fetched.Candidates, nil
	}
	if err := agent.Add(dataDir, fetched, selected); err != nil {
		return nil, fetched.Candidates, err
	}
	if err := s.ReloadAgents(ctx); err != nil {
		return selected, fetched.Candidates, err
	}
	return selected, fetched.Candidates, nil
}

// RemoveAgent deletes a managed user agent plugin and reloads the registry.
func (s *Service) RemoveAgent(ctx context.Context, id string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := agent.Remove(s.dataDir, id); err != nil {
		return err
	}
	return s.reloadAgentsLocked(ctx)
}

// UpdateAgent refreshes one managed agent plugin (or all managed plugins when id is empty) and reloads.
func (s *Service) UpdateAgent(ctx context.Context, id string) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	dataDir := s.dataDir
	settings := s.agents.Settings()
	s.mu.RUnlock()

	exec, err := agent.NewExecutor()
	if err != nil {
		return nil, err
	}

	var ids []string
	if id != "" {
		ids = []string{id}
	} else {
		for k := range settings.Sources {
			ids = append(ids, k)
		}
	}

	var updated []string
	for _, targetID := range ids {
		changed, err := agent.Refresh(ctx, exec, dataDir, targetID)
		if err != nil {
			return updated, err
		}
		if changed {
			updated = append(updated, targetID)
		}
	}
	if err := s.ReloadAgents(ctx); err != nil {
		return updated, err
	}
	return updated, nil
}

// CheckAgentUpdates checks all managed agent plugins for upstream updates.
func (s *Service) CheckAgentUpdates(ctx context.Context) (agent.UpdateCheckResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	dataDir := s.dataDir
	s.mu.RUnlock()
	return agent.CheckUpdates(ctx, dataDir)
}

// SetAgentEnabled enables or disables an agent plugin and reloads.
func (s *Service) SetAgentEnabled(ctx context.Context, id string, enabled bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	exec, err := agent.NewExecutor()
	if err != nil {
		return err
	}
	if err := agent.SetEnabled(ctx, exec, s.dataDir, id, enabled); err != nil {
		return err
	}
	return s.reloadAgentsLocked(ctx)
}

// MoveAgent reorders an agent relative to targetID and reloads.
func (s *Service) MoveAgent(ctx context.Context, id, targetID string, after bool) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	exec, err := agent.NewExecutor()
	if err != nil {
		return err
	}
	if err := agent.Move(ctx, exec, s.dataDir, id, targetID, after); err != nil {
		return err
	}
	return s.reloadAgentsLocked(ctx)
}

// AgentsCheckResult captures plugin inspection and effective evaluation for `agents check`.
type AgentsCheckResult struct {
	Registry    *agent.Registry
	ProjectDir  string
	Estimates   []domain.AgentContextEstimate
	Diagnostics []domain.PluginDiagnostic
}

// CheckAgents validates either a single plugin file or the installed registry against projectDir.
func (s *Service) CheckAgents(ctx context.Context, pluginFile, projectDir string) (*AgentsCheckResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.RLock()
	dataDir := s.dataDir
	homeDir := s.homeDir
	libDir := s.lib.LibraryDir()
	reg := s.agents
	s.mu.RUnlock()

	if pluginFile != "" {
		exec, err := agent.NewExecutor()
		if err != nil {
			return nil, err
		}
		checked, err := agent.Check(ctx, exec, dataDir, pluginFile)
		if err != nil {
			return nil, err
		}
		reg = checked
	}

	projDir, err := CanonicalProjectDir(projectDir)
	if err != nil {
		return nil, err
	}

	eng := effective.New(reg)
	evalRes, err := eng.Evaluate(ctx, effective.EvalOptions{
		HomeDir:    homeDir,
		ProjectDir: projDir,
		LibraryDir: libDir,
		View:       effective.ViewAll,
		Parallel:   true,
	})
	if err != nil {
		return nil, err
	}

	estimates := evalRes.Estimates
	if estimates == nil {
		estimates = []domain.AgentContextEstimate{}
	}
	return &AgentsCheckResult{
		Registry:    reg,
		ProjectDir:  projDir,
		Estimates:   estimates,
		Diagnostics: evalRes.Diagnostics,
	}, nil
}
