package main

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/tune"
)

// Observation differs from isolated capture: evaluate the ORIGINAL state once,
// preserve provider return values/pointers and diagnostics, even if recording
// fails. An observation failure invalidates evidence, never changes a trade.
func observeDecision(a decisionArguments, codeID string, lot func(string) int, deps decisionDependencies, provider tune.ParamProvider, snapshotLock sync.Locker) ([]Action, *decisionEnvelope, error) {
	var policyErr error
	a.Config, provider, _, policyErr = prepareDecisionProfile(a.Config, provider)
	if snapshotLock != nil {
		snapshotLock.Lock()
	}
	input, captureErr := decisionInputSnapshot(a)
	if policyErr != nil {
		captureErr = policyErr
	}
	if snapshotLock != nil {
		snapshotLock.Unlock()
	}
	if !decisionValidHash(codeID) {
		captureErr = fmt.Errorf("explicit code SHA256 required")
	}
	if captureErr != nil {
		return decideWithDependencies(a.effectiveConfig(), a.Quotes, a.Positions, a.Free, a.Equity, lot, a.LastTrade, a.At, a.Average, a.Scaled, a.Hurdle, a.Peak, a.Gates, deps, provider), nil, captureErr
	}
	tape := &decisionTape{}
	services := decisionServices{Proactive: decisionNonNil(deps.Proactive), Rules: decisionNonNil(deps.Rules), Tune: decisionNonNil(provider), RejectSink: a.Config.NoteReject != nil}
	observed := deps
	if services.Proactive {
		observed.Proactive = &observedDecisionProactive{source: deps.Proactive, tape: tape}
	}
	if services.Rules {
		observed.Rules = &observedDecisionRules{source: deps.Rules, tape: tape}
	}
	if services.Tune {
		provider = &observedDecisionTune{ParamProvider: provider, tape: tape}
	}
	var output decisionOutputs
	observed.Candidate = func(q *Quote, dir, tag string, at time.Time) {
		snapshot, err := decisionQuoteSnapshot(*q)
		if err != nil {
			tape.err = err
		} else {
			output.Candidates = append(output.Candidates, decisionCandidate{Quote: snapshot, Direction: dir, Tag: tag, At: at})
		}
		if deps.Candidate != nil {
			deps.Candidate(q, dir, tag, at)
		}
	}
	observed.ScaleEvent = func(event proactive.S2Event) {
		output.ScaleEvents = append(output.ScaleEvents, event)
		if deps.ScaleEvent != nil {
			deps.ScaleEvent(event)
		}
	}
	cfg := a.effectiveConfig()
	if services.RejectSink {
		cfg.NoteReject = func(ticker, dir, reason string) {
			output.Rejections = append(output.Rejections, decisionRejection{ticker, dir, reason})
			a.Config.NoteReject(ticker, dir, reason)
		}
	}
	observedLot := func(ticker string) int {
		value := lot(ticker)
		if info, ok := input.Instruments[ticker]; !ok || info.Lot != value {
			tape.err = fmt.Errorf("instrument lot differs from observed decision input")
		}
		return value
	}
	acts := decideWithDependencies(cfg, a.Quotes, a.Positions, a.Free, a.Equity, observedLot, a.LastTrade, a.At, a.Average, a.Scaled, a.Hurdle, a.Peak, a.Gates, observed, provider)
	if tape.err != nil {
		return acts, nil, tape.err
	}
	if snapshotLock != nil {
		snapshotLock.Lock()
		defer snapshotLock.Unlock()
	}
	output.Actions = acts
	output.State = decisionStateSnapshot(a)
	if a.Quotes != nil {
		output.Quotes = make([]decisionQuote, 0, len(a.Quotes))
	}
	for _, q := range a.Quotes {
		snapshot, err := decisionQuoteSnapshot(q)
		if err != nil {
			return acts, nil, err
		}
		output.Quotes = append(output.Quotes, snapshot)
	}
	var err error
	output.Config, err = decisionEncodeFields(a.Config, decisionExternalFields, nil)
	if err != nil {
		return acts, nil, err
	}
	e := &decisionEnvelope{Version: decisionEnvelopeVersion, CodeID: codeID, SchemaID: decisionSchemaID(), Input: input, Services: services, Calls: tape.calls, Output: output}
	e.Digest, err = decisionEnvelopeDigest(e)
	if err != nil {
		return acts, nil, err
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return acts, nil, err
	}
	// Detach output too: subsequent risk sizing must not change the witness.
	var detached decisionEnvelope
	if err = decisionStrictJSON(raw, &detached); err != nil {
		return acts, nil, err
	}
	return acts, &detached, nil
}

func observeDecisionCall[T any](t *decisionTape, method string, request any, call func() T) T {
	// Marshal the request before calling a dependency which may mutate inputs.
	var req []byte
	var err error
	if t.err == nil {
		req, err = json.Marshal(request)
	}
	result := call() // Always exactly once, including after a prior capture error.
	if t.err != nil {
		return result
	}
	if err != nil {
		t.err = err
		return result
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.err = err
		return result
	}
	t.bytes += len(req) + len(raw) + len(method)
	if len(t.calls) >= decisionMaxCalls || t.bytes > decisionEnvelopeMaxBytes {
		t.err = fmt.Errorf("observation call/byte budget exceeded")
		return result
	}
	t.calls = append(t.calls, decisionCall{Method: method, Request: req, Response: raw})
	return result
}

type observedDecisionProactive struct {
	source decisionProactive
	tape   *decisionTape
}

func (p *observedDecisionProactive) Filter(ticker, day string, at time.Time, price float64, dir int, ai float64) (bool, string, *proactive.Branch, float64) {
	var original *proactive.Branch
	r := observeDecisionCall(p.tape, "proactive.Filter", decisionFilterRequest{ticker, day, at, price, dir, ai}, func() decisionFilterResponse {
		ok, why, b, m := p.source.Filter(ticker, day, at, price, dir, ai)
		original = b
		return decisionFilterResponse{ok, why, proactive.SnapshotBranch(b), m}
	})
	return r.Allowed, r.Reason, original, r.Multiplier
}
func (p *observedDecisionProactive) BranchByID(ticker, id string) *proactive.Branch {
	var original *proactive.Branch
	observeDecisionCall(p.tape, "proactive.BranchByID", decisionBranchRequest{ticker, id}, func() decisionBranchResponse {
		original = p.source.BranchByID(ticker, id)
		return decisionBranchResponse{proactive.SnapshotBranch(original)}
	})
	return original
}
func (p *observedDecisionProactive) ExitCheck(b *proactive.Branch, price, avg float64, long bool, bars, step int, vol float64) (bool, string) {
	r := observeDecisionCall(p.tape, "proactive.ExitCheck", decisionExitRequest{proactive.SnapshotBranch(b), price, avg, long, bars, step, vol}, func() decisionExitResponse {
		exit, why := p.source.ExitCheck(b, price, avg, long, bars, step, vol)
		return decisionExitResponse{exit, why}
	})
	return r.Exit, r.Reason
}
func (p *observedDecisionProactive) PlanATR(ticker string) float64 {
	return observeDecisionCall(p.tape, "proactive.PlanATR", ticker, func() float64 { return p.source.PlanATR(ticker) })
}
func (p *observedDecisionProactive) ResistAbove(ticker string, price float64) float64 {
	return observeDecisionCall(p.tape, "proactive.ResistAbove", decisionResistanceRequest{ticker, price}, func() float64 { return p.source.ResistAbove(ticker, price) })
}

type observedDecisionRules struct {
	source decisionRules
	tape   *decisionTape
}

func (r *observedDecisionRules) Enabled(id string) bool {
	return observeDecisionCall(r.tape, "rules.Enabled", id, func() bool { return r.source.Enabled(id) })
}
func (r *observedDecisionRules) ScalePct(id string) float64 {
	return observeDecisionCall(r.tape, "rules.ScalePct", id, func() float64 { return r.source.ScalePct(id) })
}

type observedDecisionTune struct {
	tune.ParamProvider
	tape *decisionTape
}

func (p *observedDecisionTune) Active(ctx tune.EntryCtx) tune.Thresholds {
	return observeDecisionCall(p.tape, "tune.Active", ctx, func() tune.Thresholds { return p.ParamProvider.Active(ctx) })
}
