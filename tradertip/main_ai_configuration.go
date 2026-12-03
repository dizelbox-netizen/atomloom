package main

import (
	"sync"
	"tradertip/internal/aistrat"
)

// One owned startup observation serves normal startup and early research CLI
// branches. Creating a reader does not open files, models or broker connections.
type startupAIConfiguration struct {
	once     sync.Once
	mu       sync.RWMutex
	path     string
	cfg      aistrat.Config
	evidence aistrat.ConfigEvidence
	err      error
}

func newStartupAIConfiguration(path string) *startupAIConfiguration {
	return &startupAIConfiguration{path: path}
}
func (s *startupAIConfiguration) Load() (aistrat.Config, error) {
	s.once.Do(func() {
		cfg, evidence, err := aistrat.ReadConfigSource(s.path)
		s.mu.Lock()
		s.cfg, s.evidence, s.err = cfg, evidence, err
		s.mu.Unlock()
	})
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Clone(), s.err
}
func (s *startupAIConfiguration) Preflight(enabled bool) error {
	if !enabled {
		return nil
	}
	_, err := s.Load()
	return err
}
func (s *startupAIConfiguration) Evidence() aistrat.ConfigEvidence {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.evidence.Clone()
}
