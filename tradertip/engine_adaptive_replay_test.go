package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/trades"
)

func TestAdaptiveReplayNativeChronologyAndRoundtrip(t *testing.T) {
	base := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	rows := []trades.Trade{admittedLearningTrade("a-loss", -10, base), admittedLearningTrade("b-loss", -10, base.Add(time.Minute)), admittedLearningTrade("z-win", 5, base.Add(time.Minute))}
	var want adaptiveStateJSON
	for i, order := range [][]int{{0, 1, 2}, {2, 1, 0}, {1, 0, 2}} {
		a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .25, BlockWR: .5, MinTrades: 2})
		for _, j := range order {
			a.account(rows[j])
		}
		if a.status().NeedsRebuild || a.lossStreak != 0 || a.wins != 1 || a.losses != 2 || a.scale() != 1 || !a.blocked("A") {
			t.Fatal("arrival order changed chronological risk arithmetic", order, a.status())
		}
		saved := a.stateJSON()
		restored := NewAdaptive(a.cfg)
		restored.restore(saved)
		got := restored.stateJSON()
		saved.History, got.History = nil, nil // admission order is not feedback state
		if restored.status().NeedsRebuild || !reflect.DeepEqual(saved, got) {
			t.Fatal("native checkpoint roundtrip changed admitted aggregates", restored.status())
		}
		view, err := restored.snapshot(base.Add(time.Hour))
		if err != nil || view.VerifyOutcomes(rows, base.Add(time.Hour)) != nil {
			t.Fatal("native state cannot be independently reconstructed", err)
		}
		// Admission order remains diagnostic; aggregate values are canonical.
		saved.History = nil
		if i == 0 {
			want = saved
		} else if !reflect.DeepEqual(want, saved) {
			t.Fatal("different aggregate after history permutation")
		}
	}
}

func TestAdaptiveReplayNativeResetsSurviveRebuildAndDelayedOutcome(t *testing.T) {
	base := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .25, BlockWR: .5, MinTrades: 1})
	a.account(admittedLearningTrade("before-reset", -10, base))
	if !a.unblock("A") || a.blocked("A") {
		t.Fatal("explicit ticker reset absent")
	}
	a.account(admittedLearningTrade("late-before-reset", -10, base.Add(time.Minute)))
	if a.blocked("A") || len(a.tickers) != 0 || a.losses != 2 || a.lossStreak != 2 || a.scale() != .25 {
		t.Fatal("ticker reset changed global risk or admitted a delayed old outcome into ticker table", a.status())
	}
	view, err := a.snapshot(time.Now())
	if err != nil || view.VerifyOutcomes(a.history, time.Now()) != nil {
		t.Fatal(err)
	}
	restored := NewAdaptive(a.cfg)
	restored.restore(a.stateJSON())
	if restored.status().NeedsRebuild || restored.scale() != .25 || restored.blocked("A") {
		t.Fatal("reset roundtrip changed source risk", restored.status())
	}
	fromStore := NewAdaptive(a.cfg)
	fromStore.loadRecent(kellyRawStore(t, a.history), base.Add(-time.Hour))
	fromStore.restoreResets(a.stateJSON())
	if fromStore.status().NeedsRebuild || fromStore.scale() != .25 || fromStore.blocked("A") {
		t.Fatal("authoritative store rebuild ignored persisted reset", fromStore.status())
	}
}

func TestAdaptiveReplayNativeTamperedAndLegacyCheckpointRemainHeld(t *testing.T) {
	a := adaptiveReplayLosses(t)
	for _, kind := range []string{"streak", "ticker", "winner", "day", "legacy", "unknown", "held"} {
		t.Run(kind, func(t *testing.T) {
			s := a.stateJSON()
			switch kind {
			case "streak":
				s.LossStreak = 0
			case "ticker":
				v := s.Tickers["A"]
				v.Pnl = 1
				s.Tickers["A"] = v
			case "winner":
				s.Wins++
				s.Losses--
			case "day":
				s.Day = s.Day.AddDate(0, 0, 1)
			case "legacy":
				s.FeedbackVersion = 0
			case "unknown":
				s.FeedbackVersion = 999
			case "held":
				s.NeedsRebuild = true
			}
			restored := NewAdaptive(a.cfg)
			restored.restore(s)
			if !restored.status().NeedsRebuild || restored.scale() != 0 || !restored.blocked("A") {
				t.Fatal("unverified checkpoint increased risk", restored.status())
			}
		})
	}
	// An empty current checkpoint is valid; replay does not manufacture a hold.
	empty := NewAdaptive(a.cfg)
	restored := NewAdaptive(a.cfg)
	restored.restore(empty.stateJSON())
	if restored.status().NeedsRebuild || restored.scale() != 1 {
		t.Fatal("valid empty state refused", restored.status())
	}
}

func adaptiveReplayEvidenceFixture(t *testing.T, mode string) (runtimeChainInputs, map[string]*runtimeCycle, map[string]entryPreflightPair) {
	t.Helper()
	tr, fills, at := runtimeOutcomeFixture(t)
	a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .25})
	a.account(tr)
	view, err := a.snapshot(at.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	raw := view.Artifact()
	switch mode {
	case "legacy":
		raw = bytes.Replace(raw, []byte(`"version":2`), []byte(`"version":1`), 1)
	case "changed":
		raw = bytes.Replace(raw, []byte(`"lossStreak":1`), []byte(`"lossStreak":0`), 1)
	}
	// Even the forgery is a canonical and structurally valid snapshot.
	if _, err := adaptation.Parse(raw); err != nil {
		t.Fatal(err)
	}
	blocking, _ := json.Marshal(adaptiveBlockingRead{Mode: "CAPTURED", State: string(raw), CapturedAt: at.Add(time.Minute)})
	cycles := map[string]*runtimeCycle{"cycle": {profile: decisionParameterAuditRecord{AdaptiveObservation: string(blocking)}, sizing: map[int]decisionAuditRecord{0: {AdaptiveSizing: &adaptiveSizingRead{Mode: "CAPTURED", State: string(raw), CapturedAt: at.Add(time.Minute)}}}}}
	pairs := map[string]entryPreflightPair{"request": {Concluded: entryPreflightRecord{AdaptiveChecks: []adaptiveCapitalCheck{{Control: adaptiveControlRead{Mode: "CAPTURED", State: string(raw), CapturedAt: at.Add(time.Minute)}}}}}}
	in := runtimeChainInputs{AdaptiveReplay: true, Fills: fills, OutcomeHistories: runtimeOutcomeCatalogueBytes(t, []trades.Trade{tr})}
	if mode == "missing" {
		in.OutcomeHistories = []byte(`{"datasets":[]}`)
	}
	return in, cycles, pairs
}

func TestAdaptiveReplayAllOriginalReadStagesRequireSourceArithmetic(t *testing.T) {
	for _, mode := range []string{"current", "legacy", "missing", "changed"} {
		t.Run(mode, func(t *testing.T) {
			in, cycles, pairs := adaptiveReplayEvidenceFixture(t, mode)
			result, gaps := runtimeChainResult{}, map[string]bool{}
			err := verifyRuntimeOutcomeEvidence(in, []string{"cycle"}, cycles, pairs, &result, gaps)
			if mode == "changed" {
				if err == nil {
					t.Fatal("coherent saved streak replaced original source arithmetic")
				}
				return
			}
			if err != nil || len(result.OutcomeEvidence) != 3 {
				t.Fatal(result, err)
			}
			for _, b := range result.OutcomeEvidence {
				if mode == "current" && (!b.AdaptiveAggregatesVerified || !b.ObservedSourcesMatched || b.AdaptiveReplayIssue != "") {
					t.Fatal(b)
				}
				if mode != "current" && (b.AdaptiveAggregatesVerified || b.AdaptiveReplayIssue == "") {
					t.Fatal("incomplete source acquired aggregate proof", b)
				}
			}
			if !gaps["adaptive_admission_and_hold_provenance"] || result.ExecutionAuthorized || result.FullProfileReady || result.LiveApproved {
				t.Fatal("arithmetic erased remaining admission provenance gap", gaps)
			}
		})
	}
}

func TestAdaptiveReplayFullOpeningChainAndCLI(t *testing.T) {
	in := runtimeOpeningFixture(t, false, "new-order")
	in.AdaptiveReplay = true
	r, err := verifyRuntimeChain(in)
	if err != nil || r.Schema != "recorded-runtime-chain-v4-adaptive-replay" || r.Opening == nil || !r.Opening.AccountLedgerMatched || !r.ClosingAccountMatched {
		t.Fatal("original native opening/feedback chain failed", err)
	}
	consumers := map[string]bool{}
	for _, b := range r.OutcomeEvidence {
		if !b.AdaptiveAggregatesVerified || !b.ObservedSourcesMatched {
			t.Fatal(b)
		}
		consumers[b.Consumer] = true
	}
	for _, name := range []string{"adaptive_blocking", "adaptive_sizing", "adaptive_final_capital"} {
		if !consumers[name] {
			t.Fatal("original feedback read omitted", name)
		}
	}
	if r.FullProfileReady || r.ExecutionAuthorized || r.LiveApproved || r.ValidatedOOS {
		t.Fatal("source replay granted release authority")
	}
	exportRuntimeChain(t, in, r, "adaptive-replay")
	in.OutcomeHistories = nil
	if _, err := verifyRuntimeChain(in); err == nil {
		t.Fatal("adaptive replay accepted no exact catalogue")
	}
	var out, stderr bytes.Buffer
	if err := runRuntimeChainCheck([]string{"--adaptive-replay"}, &out, &stderr); err == nil || out.Len() != 0 {
		t.Fatal("CLI replay without required source pins accepted")
	}
}
