package main

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/intraday"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func agentSafetyEngine(t *testing.T, b broker.Broker) *Engine {
	t.Helper()
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100, entryTime: time.Now().Add(-time.Hour)}
	e.agentOwned["SBER"] = true
	e.prevPrice["SBER"] = 100
	return e
}

func TestAgentSafetyOwnershipCannotSuppressReduction(t *testing.T) {
	e := agentSafetyEngine(t, &fakeBroker{})
	if !e.filterAgentOwned(Action{Ticker: "SBER", Shares: 10, Reason: "стоп-лосс"}) {
		t.Fatal("agent ownership suppressed a bounded stop exit")
	}
}

func TestAgentSafetyEngineCannotAddToAgentPosition(t *testing.T) {
	e := agentSafetyEngine(t, &fakeBroker{})
	if e.filterAgentOwned(Action{Ticker: "SBER", IsBuy: true, Shares: 2, Price: 100}) {
		t.Fatal("engine can increase agent-owned exposure")
	}
}

func TestAgentSafetyCycleStopReachesFakeBroker(t *testing.T) {
	b := &urgentExitBroker{}
	b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 110}}
	e := agentSafetyEngine(t, b)
	e.ledger["SBER"].avg = 110
	e.stops["SBER"] = 108
	e.Cycle(context.Background(), &exitContinuationSource{price: 100}, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
	if len(b.submitted) != 1 || b.submitted[0].Shares != 10 || b.submitted[0].Price != 0 {
		t.Fatalf("owned position has no market stop: %+v", b.submitted)
	}
}

func TestAgentSafetyConditionsSurviveCheckpoint(t *testing.T) {
	e := agentSafetyEngine(t, &fakeBroker{})
	e.SetAgentProtect("SBER", 95, 110)
	e.saveState()
	r := recoveryEngine(t, e.statePath, &fakeBroker{}, nil)
	r.RestoreState()
	if p := r.agentProtects["SBER"]; p.Stop != 95 || p.Take != 110 {
		t.Fatal("restart erased agent protection conditions")
	}
}

func TestAgentSafetyTriggerCreatesDurableMarketExit(t *testing.T) {
	b := &urgentExitBroker{}
	b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}}
	e := agentSafetyEngine(t, b)
	e.SetAgentProtect("SBER", 95, 0)
	e.Cycle(context.Background(), &exitContinuationSource{price: 90}, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
	if len(b.submitted) != 1 || b.submitted[0].Price != 0 || len(e.ExitContinuations()) != 1 {
		t.Fatalf("trigger was not a durable market reduction: orders=%+v exits=%+v", b.submitted, e.ExitContinuations())
	}
}

func TestAgentSafetyClosedPositionCannotLeakOwnershipOrConditions(t *testing.T) {
	e := agentSafetyEngine(t, &fakeBroker{})
	e.SetAgentProtect("SBER", 95, 110)
	e.applyFill("SBER", false, 10, 100, 0, "стоп-лосс", "", nil, time.Now(), true)
	if e.IsAgentOwned("SBER") || len(e.agentProtects) != 0 {
		t.Fatal("flat position retained agent ownership or protection")
	}
}

func TestAgentSafetyReductionBoundsBothSides(t *testing.T) {
	for _, held := range []int{10, -10} {
		e := agentSafetyEngine(t, &fakeBroker{})
		e.ledger["SBER"].qty = held
		for _, qty := range []int{-1, 0, 5, 10, 11} {
			a := Action{Ticker: "SBER", IsBuy: held < 0, Cover: held < 0, Shares: qty}
			if got, want := e.filterAgentOwned(a), qty > 0 && qty <= 10; got != want {
				t.Fatalf("held=%d qty=%d allowed=%v want=%v", held, qty, got, want)
			}
		}
	}
}

func TestAgentSafetyTimeAndEODExitsIgnoreOwnership(t *testing.T) {
	for _, kind := range []string{"time", "eod"} {
		t.Run(kind, func(t *testing.T) {
			b := &urgentExitBroker{}
			e := agentSafetyEngine(t, b)
			now := time.Date(2026, 11, 3, 22, 42, 0, 0, risk.MSK)
			wantReason := hardSessionExitReason
			if kind == "time" {
				now = now.Add(-time.Hour)
				wantReason = timeStopExitReason
			}
			e.ledger["SBER"].entryTime = now.Add(-2 * time.Hour)
			e.cfg.TimeStop = time.Minute
			e.iday = intraday.New(intraday.DefaultConfig())
			pos := map[string]int{"SBER": 10}
			acts := e.mandatoryScheduledExits(now, pos, nil, nil)
			if len(acts) != 1 || acts[0].Reason != wantReason || !e.filterAgentOwned(acts[0]) {
				t.Fatalf("required exit suppressed: %+v", acts)
			}
			e.HoldNewEntries("synthetic entry halt")
			if err := e.placeAutomatic(context.Background(), acts[0]); err != nil || len(b.submitted) != 1 || b.submitted[0].Price != 0 {
				t.Fatalf("required exit failed: %v %+v", err, b.submitted)
			}
		})
	}
}

func TestAgentSafetyIndependentProtectIsMaintainedOnce(t *testing.T) {
	b := &urgentExitBroker{}
	e := agentSafetyEngine(t, b)
	e.cfg.ProtectTake, e.cfg.ProtectPct = true, .015
	// Production capability/session guards stay in ensureProtects. This tests
	// the shared maintenance body with a broker incapable of network access.
	e.maintainPositionProtects()
	e.maintainPositionProtects()
	if len(b.submitted) != 1 || len(e.pending) != 1 || !e.pending[0].Protect || e.pending[0].Shares != 10 {
		t.Fatalf("independent protection missing or duplicated: %+v", e.pending)
	}
	if math.Abs(b.submitted[0].Price-101.5) > 1e-9 {
		t.Fatal("protection price differs from configured 1.5%")
	}
}

func TestAgentSafetyInvalidConditionCannotReplaceExisting(t *testing.T) {
	e := agentSafetyEngine(t, &fakeBroker{})
	if err := e.SetAgentProtect("SBER", 95, 110); err != nil {
		t.Fatal(err)
	}
	before := e.agentProtects["SBER"]
	for _, levels := range [][2]float64{{-1, 0}, {0, -1}, {math.NaN(), 110}, {95, math.Inf(1)}, {110, 95}, {100, 100}} {
		if err := e.SetAgentProtect("SBER", levels[0], levels[1]); err == nil || e.agentProtects["SBER"] != before {
			t.Fatalf("invalid protection replaced a valid condition: %+v %v", levels, err)
		}
	}
	delete(e.agentOwned, "SBER")
	if err := e.SetAgentProtect("SBER", 94, 111); err == nil {
		t.Fatal("agent modified engine-owned conditions")
	}
}

func TestAgentSafetyConditionsRequireCurrentUnambiguousQuote(t *testing.T) {
	e := agentSafetyEngine(t, &fakeBroker{})
	if err := e.SetAgentProtect("SBER", 95, 110); err != nil {
		t.Fatal(err)
	}
	e.prevPrice["SBER"] = 90 // stale cache must not trigger a new exit
	pos := map[string]int{"SBER": 10}
	for _, quotes := range [][]Quote{nil, {{Ticker: "SBER", Price: 90, Error: "unavailable"}}, {{Ticker: "SBER", Price: 90, SanityBad: true}}, {{Ticker: "SBER", Price: math.NaN()}}, {{Ticker: "SBER", Price: math.Inf(1)}}, {{Ticker: "SBER", Price: 90}, {Ticker: "SBER", Price: 91}}} {
		if acts := e.agentProtectionActions(quotes, pos, nil); len(acts) != 0 {
			t.Fatalf("unusable quote triggered protection: %+v", acts)
		}
	}
	if acts := e.agentProtectionActions([]Quote{{Ticker: "SBER", Price: 90}}, pos, nil); len(acts) != 1 {
		t.Fatal("positive control did not trigger protection")
	}
}

func TestAgentSafetyTriggerSupersedesConflictingCycleActions(t *testing.T) {
	e := agentSafetyEngine(t, &fakeBroker{})
	if err := e.SetAgentProtect("SBER", 95, 110); err != nil {
		t.Fatal(err)
	}
	acts := []Action{{Ticker: "SBER", Shares: 4, Price: 96}, {Ticker: "SBER", IsBuy: true, Shares: 10, Price: 90}, {Ticker: "OTHER", IsBuy: true, Shares: 1, Price: 100}}
	out := e.agentProtectionActions([]Quote{{Ticker: "SBER", Price: 90}}, map[string]int{"SBER": 10}, acts)
	if len(out) != 2 || out[0].Ticker != "OTHER" || out[1].Shares != 10 || !urgentMarketExit(out[1]) {
		t.Fatalf("same-position actions conflict with triggered exit: %+v", out)
	}
}

func TestAgentSafetyPartialExitContinuesAfterReboundAndRestart(t *testing.T) {
	b := &exitContinuationBroker{}
	b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}}
	e := agentSafetyEngine(t, b)
	if err := e.SetAgentProtect("SBER", 95, 110); err != nil {
		t.Fatal(err)
	}
	src := &exitContinuationSource{price: 90}
	cycle := func() {
		e.Cycle(context.Background(), src, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
	}
	cycle()
	if len(b.submitted) != 1 || len(e.ExitContinuations()) != 1 {
		t.Fatal("positive control has no exit")
	}
	b.terminal, b.positions[0].Qty = true, 7
	e.refreshWorking(context.Background())
	if e.ledger["SBER"].qty != 7 || !e.IsAgentOwned("SBER") || len(e.agentProtects) != 1 {
		t.Fatal("partial fill erased attribution or conditions")
	}
	e.saveState()
	r := recoveryEngine(t, e.statePath, b, nil)
	r.RestoreState()
	e, src.price = r, 99 // price recovered above the condition; obligation remains
	cycle()
	if len(b.submitted) != 2 || b.submitted[1].Shares != 7 || b.submitted[1].Price != 0 {
		t.Fatalf("confirmed remainder was lost or duplicated: %+v", b.submitted)
	}
}

func TestAgentSafetyUncertainCancellationCannotSubmitReplacement(t *testing.T) {
	b := &urgentExitBroker{cancelErr: errors.New("timeout")}
	e := agentSafetyEngine(t, b)
	if err := e.SetAgentProtect("SBER", 95, 110); err != nil {
		t.Fatal(err)
	}
	addWorking(e, "old", "SBER", false, 10, 101.5)
	e.pending[0].Protect = true
	acts := e.agentProtectionActions([]Quote{{Ticker: "SBER", Price: 90}}, map[string]int{"SBER": 10}, nil)
	if len(acts) != 1 {
		t.Fatal("invalid trigger control")
	}
	if err := e.placeAutomatic(context.Background(), acts[0]); err == nil || b.sells != 0 || b.cancels != 1 {
		t.Fatalf("unconfirmed cancellation submitted replacement: %v", err)
	}
	r := recoveryEngine(t, e.statePath, b, nil)
	r.RestoreState()
	if err := r.placeAutomatic(context.Background(), acts[0]); err == nil || b.sells != 0 || b.cancels != 1 {
		t.Fatal("restart bypassed uncertain cancellation")
	}
}

func TestAgentSafetyExistingShortConditionsOnlyCover(t *testing.T) {
	for _, price := range []float64{89, 100, 111} {
		b := &urgentExitBroker{}
		e := agentSafetyEngine(t, b)
		e.ledger["SBER"].qty = -10 // inherited synthetic short, no short entry
		if e.ShortEnabled() {
			t.Fatal("fixture unexpectedly allows short entries")
		}
		if err := e.SetAgentProtect("SBER", 110, 90); err != nil {
			t.Fatal(err)
		}
		acts := e.agentProtectionActions([]Quote{{Ticker: "SBER", Price: price}}, map[string]int{"SBER": -10}, nil)
		if price == 100 {
			if len(acts) != 0 {
				t.Fatal("short condition triggered in the middle")
			}
			continue
		}
		if len(acts) != 1 || !acts[0].IsBuy || !acts[0].Cover || acts[0].Shares != 10 {
			t.Fatalf("short condition can increase exposure: %+v", acts)
		}
		if err := e.placeAutomatic(context.Background(), acts[0]); err != nil || b.buys != 1 || b.sells != 0 {
			t.Fatalf("inherited short cannot be safely covered: %v", err)
		}
	}
}

func TestAgentSafetyConditionRemovalPreservesIndependentStopAndHold(t *testing.T) {
	e := agentSafetyEngine(t, &fakeBroker{})
	e.stops["SBER"] = 98
	e.HoldNewEntries("synthetic hold")
	if err := e.SetAgentProtect("SBER", 95, 110); err != nil {
		t.Fatal(err)
	}
	if err := e.SetAgentProtect("SBER", 0, 0); err != nil {
		t.Fatal(err)
	}
	if len(e.agentProtects) != 0 || e.stops["SBER"] != 98 {
		t.Fatal("agent removal changed independent protection")
	}
	if err := e.checkAccountingOrder(Action{Ticker: "NEW", IsBuy: true, Shares: 1, Price: 100}); err == nil {
		t.Fatal("condition removal cleared entry hold")
	}
}

func TestAgentSafetyDelayedFillOwnsOnlyNewAgentPosition(t *testing.T) {
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), &fakeBroker{}, nil)
	e.fillMu.Lock()
	e.applyFillSerial("SBER", true, 10, 100, 0, "ИИ-агент: вход", "", nil, time.Now(), false)
	e.fillMu.Unlock()
	if !e.IsAgentOwned("SBER") || e.ledger["SBER"].entryStrat != "ИИ-агент" {
		t.Fatal("delayed agent fill lost ownership")
	}
	e.ledger["OTHER"] = &ledgerPos{qty: 10, opened: 10, avg: 100, entryStrat: "engine-strategy"}
	e.applyFill("OTHER", true, 1, 100, 0, "ИИ-агент: добавление", "", nil, time.Now(), false)
	if e.IsAgentOwned("OTHER") || e.ledger["OTHER"].entryStrat != "engine-strategy" {
		t.Fatal("agent add stole engine position attribution")
	}
}

func TestAgentSafetyCorruptConditionCheckpointHoldsEntries(t *testing.T) {
	e := agentSafetyEngine(t, &fakeBroker{})
	if err := e.SetAgentProtect("SBER", 95, 110); err != nil {
		t.Fatal(err)
	}
	st, err := LoadEngineState(e.statePath)
	if err != nil {
		t.Fatal(err)
	}
	p := st.AgentProtects["SBER"]
	p.EntryTime = p.EntryTime.Add(time.Hour)
	st.AgentProtects["SBER"] = p
	if err := SaveEngineState(e.statePath, *st); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, e.statePath, &fakeBroker{}, nil)
	r.RestoreState()
	if len(r.agentProtects) != 0 || r.checkAccountingOrder(Action{Ticker: "NEW", IsBuy: true, Shares: 1, Price: 100}) == nil {
		t.Fatal("corrupt condition silently restored or failed to hold entries")
	}
}

func TestAgentSafetyAPIFailsForInvalidAndUnpersistedConditions(t *testing.T) {
	e := agentSafetyEngine(t, &fakeBroker{})
	d := &dashboard{eng: e, br: e.br, quotes: []Quote{{Ticker: "SBER", Price: 100}}}
	if _, err := d.agentProtectBody(context.Background(), []byte(`{"ticker":"SBER","stop":110,"take":95}`)); err == nil {
		t.Fatal("API acknowledged an invalid bracket")
	}
	if _, err := d.agentProtectBody(context.Background(), []byte(`{"ticker":"SBER","stop":95,"take":110}`)); err != nil {
		t.Fatal("valid API request failed", err)
	}
	positions := e.AgentPositions()
	if len(positions) != 1 || positions[0]["riskExempt"] != false || positions[0]["agentProtection"] == nil {
		t.Fatal("position API omits active conditions or claims a risk exemption")
	}
	previous := e.agentProtects["SBER"]
	e.SetStatePath(t.TempDir()) // directory cannot be replaced with a checkpoint
	if _, err := d.agentProtectBody(context.Background(), []byte(`{"ticker":"SBER","stop":94,"take":111}`)); err == nil {
		t.Fatal("API acknowledged a failed checkpoint")
	}
	if e.agentProtects["SBER"] != previous {
		t.Fatal("failed update discarded the previous condition")
	}
	e.SetStatePath("")
	if err := e.SetAgentProtect("SBER", 0, 0); err == nil {
		t.Fatal("missing checkpoint silently acknowledged condition removal")
	}
}

func TestAgentSafetyConcurrentConditionUpdatesAreAtomic(t *testing.T) {
	e := agentSafetyEngine(t, &fakeBroker{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			if err := e.SetAgentProtect("SBER", 95, 110); err != nil {
				t.Error(err)
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 30; i++ {
			acts := e.agentProtectionActions([]Quote{{Ticker: "SBER", Price: 90}}, map[string]int{"SBER": 10}, nil)
			if len(acts) > 1 || (len(acts) == 1 && !strings.Contains(acts[0].Reason, "стоп-лосс")) {
				t.Error("torn condition")
			}
		}
	}()
	wg.Wait()
}
