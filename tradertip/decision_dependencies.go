package main

import (
	"time"
	"tradertip/internal/proactive"
)

// Narrow, synchronous decision boundary. Production supplies existing objects;
// isolated replay supplies recorded responses and in-memory diagnostic sinks.
type decisionProactive interface {
	Filter(string, string, time.Time, float64, int, float64) (bool, string, *proactive.Branch, float64)
	BranchByID(string, string) *proactive.Branch
	ExitCheck(*proactive.Branch, float64, float64, bool, int, int, float64) (bool, string)
	PlanATR(string) float64
	ResistAbove(string, float64) float64
}

type decisionRules interface {
	Enabled(string) bool
	ScalePct(string) float64
}

type decisionDependencies struct {
	replayRejection *rejectedRuleReplay
	Proactive       decisionProactive
	Rules           decisionRules
	Candidate       func(*Quote, string, string, time.Time)
	PlanCheck       func(cyclePlanCheck)
	ScaleEvent      func(proactive.S2Event)
	Debug           func(string, ...any)
}

func productionDecisionDependencies(cfg EngineConfig) decisionDependencies {
	d := decisionDependencies{Candidate: candJournalWrite, ScaleEvent: proactJournalWrite, Debug: debugf}
	// Do not turn nil concrete pointers into non-nil interface values.
	if cfg.Proactive != nil {
		d.Proactive = cfg.Proactive
	}
	if cfg.ProactiveRules != nil {
		d.Rules = cfg.ProactiveRules
	}
	return d
}
