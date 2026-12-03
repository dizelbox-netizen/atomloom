package main

import (
	"path/filepath"
	"sync"
	"time"

	"tradertip/internal/behavior"
)

type startupBehaviorConfiguration struct {
	once     sync.Once
	data     string
	on       bool
	at       time.Time
	file     *behavior.File
	evidence behavior.SourceEvidence
}

func newStartupBehaviorConfiguration(data string, on bool, at time.Time) *startupBehaviorConfiguration {
	return &startupBehaviorConfiguration{data: data, on: on, at: at}
}
func (s *startupBehaviorConfiguration) load() {
	s.once.Do(func() {
		s.evidence = behavior.NewSourceEvidence(s.at, s.on)
		if s.on {
			s.file, s.evidence, _ = behavior.ReadSource(filepath.Join(s.data, "behavior"), s.at)
		}
	})
}
func (s *startupBehaviorConfiguration) Evidence() behavior.SourceEvidence {
	s.load()
	return s.evidence.Clone()
}
func (s *startupBehaviorConfiguration) File() *behavior.File { s.load(); return s.file.Clone() }

// Call after RestoreState and before broker synchronization or background
// cycles. A missing/bad source latches the existing durable entry-only hold.
func (s *startupBehaviorConfiguration) Apply(e *Engine) {
	s.load()
	if e == nil || !s.on {
		return
	}
	if s.evidence.EntryBlocked {
		e.HoldNewEntries("behavior startup: " + s.evidence.Status + " / " + s.evidence.Reason)
		return
	}
	e.SetBehavior(s.file.Tickers)
}

// Prefer the frozen consumed source; an uninitialized display-only dashboard
// may inspect its explicit local root without granting any execution authority.
func (d *dashboard) behaviorStartupFile() *behavior.File {
	if d.behStartup != nil {
		return d.behStartup.File()
	}
	file, _, err := behavior.ReadSource(filepath.Dir(d.behaviorPaths().rulesPath()), time.Now())
	if err != nil {
		return nil
	}
	return file
}
