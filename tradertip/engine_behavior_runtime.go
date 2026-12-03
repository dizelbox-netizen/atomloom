package main

import (
	"encoding/json"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/moex"
	"tradertip/internal/trades"
)

// Record diagnostic evidence outside all engine/order locks. Failure invalidates
// the research capture; it never replaces the native behavior decision.
func captureBehaviorContext(passport any, primary []moex.Candle, h *behaviorHistoryResult, evidence *trades.EntryBehavior) (*behavior.ContextSnapshot, string) {
	if evidence == nil {
		return nil, "behavior_context_record_missing"
	}
	raw, e := json.Marshal(map[string]any{evidence.Ticker: passport})
	if e != nil {
		return nil, "behavior_context_record_invalid"
	}
	policy, _ := json.Marshal(behavior.PolicySnapshot())
	parameters, e := behavior.CaptureParameters(raw, policy)
	if e != nil {
		return nil, "behavior_context_record_invalid"
	}
	var history *behavior.HistoryContext
	if h != nil {
		history = &behavior.HistoryContext{Source: h.info.Source, MarketDay: h.info.MarketDay, RequestedAt: h.info.RequestedAt, ObservedAt: h.info.ObservedAt, ValidUntil: h.info.ValidUntil, Rows: h.info.Rows, InputsID: h.info.InputsID, CompletenessVerified: h.info.CompletenessVerified, Bars: append([]moex.Candle(nil), h.bars...)}
	}
	captured, e := behavior.CaptureContext(parameters, primary, history, evidence)
	if e != nil {
		return nil, "behavior_context_record_invalid"
	}
	return captured, ""
}

// Caller holds Engine.mu. Only immutable snapshots and scalar fields are copied; no
// JSON, component lock, context reconstruction, provider call or disk I/O.
func (e *Engine) behaviorProfileRecordsLocked() (map[string]behavior.RuntimeRecord, map[string]*behavior.ContextSnapshot) {
	records := make(map[string]behavior.RuntimeRecord, len(e.cfg.Behavior))
	contexts := make(map[string]*behavior.ContextSnapshot, len(e.cfg.Behavior))
	for ticker := range e.cfg.Behavior {
		r, ok := e.behRuntime[ticker]
		if !ok {
			records[ticker] = behavior.RuntimeRecord{Status: "UNOBSERVED"}
			continue
		}
		records[ticker] = behavior.RuntimeRecord{Status: r.Status, Issue: r.Issue, At: r.At.UTC().Round(0)}
		if r.contextSnapshot != nil {
			contexts[ticker] = r.contextSnapshot
		}
	}
	return records, contexts
}

func behaviorRuntimeAtArtifact(raw []byte, at time.Time) (*behavior.RuntimeSnapshot, error) {
	source, e := behavior.ParseRuntime(raw)
	if e != nil {
		return nil, e
	}
	_, e = source.HoldsAt(at)
	return source, e
}
