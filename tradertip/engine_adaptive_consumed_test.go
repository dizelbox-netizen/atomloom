package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/executionprofile"
	"tradertip/internal/model"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
	"tradertip/internal/tune"
)

func consumedAdaptiveLosses() *adaptive {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5, BlockWR: .5, MinTrades: 2})
	a.onDayStart(time.Now())
	for i := 0; i < 2; i++ {
		a.account(trustedAdaptiveFixture(trades.Trade{Ticker: "SBER", PnL: -10}))
	}
	return a
}

func adaptiveConsumedFixture(t *testing.T) (*Engine, *adaptive, *executionprofile.Snapshot, *decisionEnvelope, string) {
	t.Helper()
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	a := consumedAdaptiveLosses()
	e.SetAdaptive(a)
	at := time.Now()
	quotes := []Quote{{Ticker: "SBER", Price: 100}, {Ticker: "OTHER", Price: 100}}
	blocks, raw := e.adaptiveBlocksObserved(quotes, at, true)
	cfg := e.cfg
	cfg.BlockedTickers = blocks
	fields, err := decisionEncodeFields(cfg, decisionExternalFields, nil)
	if err != nil {
		t.Fatal(err)
	}
	envelope := &decisionEnvelope{Input: decisionInputs{At: at, Config: fields}}
	for _, q := range quotes {
		q.traceBlocked = blocks[q.Ticker]
		wire, err := decisionQuoteSnapshot(q)
		if err != nil {
			t.Fatal(err)
		}
		envelope.Input.Quotes = append(envelope.Input.Quotes, wire)
	}
	profile, err := e.captureDecisionParameterProfile(nil)
	if err == nil {
		profile, err = bindOriginalAdaptiveProfile(profile, raw)
	}
	if err != nil {
		t.Fatal(err)
	}
	return e, a, profile, envelope, raw
}

func TestAdaptiveConsumedOriginalReadSurvivesUnblockAndLaterOutcomes(t *testing.T) {
	e, a, profile, envelope, raw := adaptiveConsumedFixture(t)
	first, err := verifyConsumedAdaptive(string(profile.Artifact()), envelope, raw, time.Now())
	if err != nil || first == nil || first.BlockedTickers != 1 || first.ScaleAtBlockingRead != .5 || first.FinalSizingVerified || first.FinalCapitalChecksVerified {
		t.Fatal(first, err)
	}
	if !a.unblock("SBER") {
		t.Fatal("unblock control absent")
	}
	e.accountAdaptiveOutcome(trustedAdaptiveFixture(trades.Trade{Ticker: "OTHER", PnL: 100}))
	again, err := verifyConsumedAdaptive(string(profile.Artifact()), envelope, raw, time.Now())
	if err != nil || !reflect.DeepEqual(first, again) || a.blocked("SBER") {
		t.Fatal("current controller replaced original read", err)
	}
}

func TestAdaptiveConsumedCoherentReadMatchesNativeIncludingDisabledQuarantine(t *testing.T) {
	for _, quarantined := range []bool{false, true} {
		for _, enabled := range []bool{false, true} {
			e := recoveryEngine(t, "", &fakeBroker{}, nil)
			a := NewAdaptive(adaptiveConfig{Scale: .5})
			if enabled {
				a.cfg.Streak = 2
			}
			a.needsRebuild = quarantined
			e.SetAdaptive(a)
			quotes := []Quote{{Ticker: "SBER"}, {Ticker: "OTHER"}}
			at := time.Now()
			blocks, raw := e.adaptiveBlocksObserved(quotes, at, true)
			var doc adaptiveBlockingRead
			if json.Unmarshal([]byte(raw), &doc) != nil || doc.Issue != "" {
				t.Fatal("capture failed", raw)
			}
			view, err := adaptation.Parse([]byte(doc.State))
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range quotes {
				block, scale, err := view.ReadNative(q.Ticker, doc.CapturedAt)
				if err != nil || block != a.blocked(q.Ticker) || block != blocks[q.Ticker] || scale != a.scale() || doc.ObservedScale != scale {
					t.Fatal("native decision changed", enabled, quarantined, err)
				}
			}
			plain, noReceipt := e.adaptiveBlocksObserved(quotes, at, false)
			if !reflect.DeepEqual(plain, blocks) || noReceipt != "" {
				t.Fatal("audit changed native result")
			}
		}
	}
}

func TestAdaptiveConsumedRejectsAlteredSourceBlocksClocksAndProfile(t *testing.T) {
	_, a, profile, envelope, raw := adaptiveConsumedFixture(t)
	for name, change := range map[string]func(*adaptiveBlockingRead){
		"snapshot":      func(d *adaptiveBlockingRead) { d.State = "{}" },
		"block":         func(d *adaptiveBlockingRead) { delete(d.Blocked, "SBER") },
		"unknown block": func(d *adaptiveBlockingRead) { d.Blocked["UNKNOWN"] = true },
		"false block":   func(d *adaptiveBlockingRead) { d.Blocked["OTHER"] = false },
		"scale":         func(d *adaptiveBlockingRead) { d.ObservedScale = 1 },
		"ticker order":  func(d *adaptiveBlockingRead) { d.Tickers[0], d.Tickers[1] = d.Tickers[1], d.Tickers[0] },
		"clock":         func(d *adaptiveBlockingRead) { d.CapturedAt = d.StartedAt.Add(-time.Second) },
		"mode":          func(d *adaptiveBlockingRead) { d.Mode = "UNAVAILABLE" },
	} {
		t.Run(name, func(t *testing.T) {
			var doc adaptiveBlockingRead
			if json.Unmarshal([]byte(raw), &doc) != nil {
				t.Fatal("fixture")
			}
			change(&doc)
			changed, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := verifyConsumedAdaptive(string(profile.Artifact()), envelope, string(changed), time.Now()); err == nil {
				t.Fatal("altered read accepted")
			}
		})
	}
	if _, err := verifyConsumedAdaptive(string(profile.Artifact()), envelope, "", time.Now()); err == nil {
		t.Fatal("missing adaptive read accepted")
	}
	a.unblock("SBER")
	other, err := a.snapshot(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	changed, err := replaceObservedProfileComponent(profile, "adaptive", other.Artifact(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifyConsumedAdaptive(string(changed.Artifact()), envelope, raw, time.Now()); err == nil {
		t.Fatal("different valid current state accepted")
	}
	var doc adaptiveBlockingRead
	json.Unmarshal([]byte(raw), &doc)
	envelope.Input.CycleInputsID = strings.Repeat("a", 64)
	if _, err := verifyConsumedAdaptive(string(profile.Artifact()), envelope, raw, doc.CompletedAt.Add(-time.Nanosecond)); err == nil {
		t.Fatal("read after consumption accepted")
	}
}

func TestAdaptiveConsumedActualCyclePreservesOriginalStateAndExperience(t *testing.T) {
	dir := t.TempDir()
	br := &decisionSandboxBroker{fakeBroker: fakeBroker{balance: 10000}}
	e := recoveryEngine(t, filepath.Join(dir, "state.json"), br, nil)
	e.cfg.MaxShare, e.cfg.MinEntryScore = .2, .99
	e.SetManual(true)
	a := consumedAdaptiveLosses()
	e.SetAdaptive(a)
	an, _ := model.NewAnalyzer("")
	an.Rebuild(experienceIsolationTrades(t, true))
	e.SetModel(an)
	if err := configureDecisionAudit(e, filepath.Join(dir, "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	e.decisionAudit.parameters = func(p tune.ParamProvider) (*executionprofile.Snapshot, error) {
		profile, err := e.captureDecisionParameterProfile(p)
		if !a.unblock("SBER") {
			t.Fatal("late reset control absent")
		}
		return profile, err
	}
	set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{}})
	e.Cycle(context.Background(), workflowTestSource{}, set, []Stock{{Ticker: "SBER"}}, 1, 2, 0, 0)
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	events, err := os.ReadFile(filepath.Join(dir, "audit/events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := os.ReadFile(filepath.Join(dir, "audit/parameter-profiles.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	result, err := verifyDecisionParameterAudit(events, profiles, decisionParametersCode(), 8<<20)
	if err != nil || len(result.Bindings) != 1 {
		t.Fatal("actual Cycle binding failed", err)
	}
	binding := result.Bindings[0].Binding
	if binding.ConsumedAdaptive == nil || binding.ConsumedAdaptive.BlockedTickers != 1 || !binding.ConsumedAdaptive.ClockBoundToCycle || binding.ConsumedAdaptive.FinalSizingVerified || binding.ConsumedAdaptive.FinalCapitalChecksVerified || binding.ConsumedExperience == nil || binding.ConsumedExperience.ModelID != e.modelState().Snapshot.ID || result.FullProfileReady || result.ExecutionAuthorized || result.LiveApproved || br.buys+br.sells != 0 || a.blocked("SBER") {
		t.Fatal("original adaptive/experience tuple lost or granted execution", binding)
	}
	var row decisionParameterAuditRecord
	if json.Unmarshal(bytes.TrimSpace(profiles), &row) != nil {
		t.Fatal("sidecar")
	}
	captured, err := executionprofile.Parse([]byte(row.Profile))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"adaptive", "experienceModel"} {
		if part := candidatePart(t, captured, name); part.State != "CAPTURED" {
			t.Fatal(name, part)
		}
	}
	if root := os.Getenv("TRADERTIP_ADAPTIVE_CONSUMED_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(result)
		for name, data := range map[string][]byte{"events.jsonl": events, "parameter-profiles.jsonl": profiles, "result.json": append(raw, '\n')} {
			if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestAdaptiveConsumedConcurrentOutcomesDoNotChangeRetainedRead(t *testing.T) {
	_, a, profile, envelope, raw := adaptiveConsumedFixture(t)
	want, err := verifyConsumedAdaptive(string(profile.Artifact()), envelope, raw, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	list := make([]trades.Trade, 20)
	for i := range list {
		list[i] = trustedAdaptiveFixture(trades.Trade{ID: fmt.Sprintf("later-adaptive-%d", i), Ticker: "SBER", PnL: -10})
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for _, tr := range list {
			a.account(tr)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			got, err := verifyConsumedAdaptive(string(profile.Artifact()), envelope, raw, time.Now())
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Error("retained adaptive state drifted", err)
				return
			}
		}
	}()
	wg.Wait()
}

func TestAdaptiveConsumedSnapshotFailureCannotBecomeDisabled(t *testing.T) {
	e, a, _, _, _ := adaptiveConsumedFixture(t)
	a.mu.Lock()
	a.losses++ // coherent copying still refuses counters not established by history
	a.mu.Unlock()
	_, raw := e.adaptiveBlocksObserved([]Quote{{Ticker: "SBER"}}, time.Now(), true)
	var doc adaptiveBlockingRead
	if raw == "" || json.Unmarshal([]byte(raw), &doc) != nil || doc.Issue == "" {
		t.Fatal("failed capture disguised as absent controller")
	}
	profile, err := e.captureDecisionParameterProfile(nil)
	if err != nil {
		t.Fatal(err)
	}
	if bound, err := bindOriginalAdaptiveProfile(profile, raw); err == nil || bound != nil {
		t.Fatal("invalid original state entered profile")
	}
}

func TestAdaptiveConsumedRuntimeChainKeepsFinalSizingGapExplicit(t *testing.T) {
	in := runtimeChainFixture(t, false, "adaptive-blocking")
	result, err := verifyRuntimeChain(in)
	if err != nil || result.Requests != 0 || result.FullProfileReady || result.ExecutionAuthorized || result.LiveApproved {
		t.Fatal(result, err)
	}
	foundGap := false
	for _, gap := range result.MissingBindings {
		if gap == "adaptive_sizing_and_final_capital_inputs" {
			foundGap = true
		}
	}
	if !foundGap {
		t.Fatal("blocking receipt overstated final sizing coverage")
	}
	for _, cycle := range result.Cycles {
		found := false
		for _, part := range cycle.Components {
			if part.Name == "adaptive" {
				found = part.State == "VERIFIED_ORIGINAL_BLOCKING_INPUTS"
			}
		}
		if !found {
			t.Fatal("original adaptive blocking coverage missing")
		}
	}
	exportRuntimeChain(t, in, result, "adaptive-blocking")
}

func TestAdaptiveConsumedAbsentRequiredSourceDoesNotBecomeDisabled(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	at := time.Now()
	quotes := []Quote{{Ticker: "SBER", Price: 100}}
	if _, raw := e.adaptiveBlocksObserved(quotes, at, true); raw != "" {
		t.Fatal("disabled source fabricated consumption")
	}
	e.adaptiveRequired = true
	blocks, raw := e.adaptiveBlocksObserved(quotes, at, true)
	profile, err := e.captureDecisionParameterProfile(nil)
	if err == nil {
		profile, err = bindOriginalAdaptiveProfile(profile, raw)
	}
	if err != nil {
		t.Fatal(err)
	}
	cfg := e.cfg
	cfg.BlockedTickers = blocks
	fields, _ := decisionEncodeFields(cfg, decisionExternalFields, nil)
	wire, _ := decisionQuoteSnapshot(quotes[0])
	envelope := &decisionEnvelope{Input: decisionInputs{At: at, Config: fields, Quotes: []decisionQuote{wire}}}
	result, err := verifyConsumedAdaptive(string(profile.Artifact()), envelope, raw, time.Now())
	if err != nil || result == nil || result.Mode != "UNAVAILABLE" || result.SnapshotID != "" || result.FinalCapitalChecksVerified {
		t.Fatal(result, err)
	}
	if _, err := e.adaptiveEntryControl(Action{Ticker: "SBER", IsBuy: true}); err == nil {
		t.Fatal("missing required source allowed entry")
	}
}

func TestAdaptiveConsumedQuarantinedQuoteKeepsNativeTraceSemantics(t *testing.T) {
	e, _, _, _, _ := adaptiveConsumedFixture(t)
	for _, original := range []Quote{
		{Ticker: "SBER", Price: 100, EntryDataIssue: "auxiliary_timeframe_unavailable"},
		{Ticker: "SBER", Error: "primary_source_unavailable"},
	} {
		at := time.Now()
		quotes := []Quote{original}
		blocks, raw := e.adaptiveBlocksObserved(quotes, at, true)
		quotes[0].traceBlocked = blocks[quotes[0].Ticker]
		sanitizePriceQuotes(quotes, time.Now(), false)
		profile, err := e.captureDecisionParameterProfile(nil)
		if err == nil {
			profile, err = bindOriginalAdaptiveProfile(profile, raw)
		}
		if err != nil {
			t.Fatal(err)
		}
		cfg := e.cfg
		cfg.BlockedTickers = blocks
		fields, _ := decisionEncodeFields(cfg, decisionExternalFields, nil)
		wire, _ := decisionQuoteSnapshot(quotes[0])
		envelope := &decisionEnvelope{Input: decisionInputs{At: at, Config: fields, Quotes: []decisionQuote{wire}}}
		binding, err := verifyConsumedAdaptive(string(profile.Artifact()), envelope, raw, time.Now())
		if err != nil || binding == nil || binding.BlockedTickers != 1 {
			t.Fatal("quarantined quote confused native blocking trace", err)
		}
	}
}
