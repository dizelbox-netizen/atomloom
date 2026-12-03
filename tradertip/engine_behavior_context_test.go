package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func behaviorReadyEngine(t *testing.T, at time.Time) (*Engine, *trades.EntryBehavior) {
	t.Helper()
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": behaviorFixturePassport(at)})
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 100)}, at, 5)
	records := e.behaviorRuntimeAt(at)
	if len(records) != 1 || records[0].Status != "CONTEXT_READY" || records[0].Evidence == nil {
		t.Fatal("invalid ready fixture", records)
	}
	return e, records[0].Evidence
}

func behaviorBoundAction(t *testing.T, b *trades.EntryBehavior) Action {
	t.Helper()
	d, err := trades.SealEntryDecision(trades.EntryDecision{At: b.At, Ticker: b.Ticker, Buy: true, ReferencePrice: 100, Behavior: b})
	if err != nil {
		t.Fatal(err)
	}
	return Action{Ticker: b.Ticker, IsBuy: true, Shares: 1, Price: 100, EntryDecision: d}
}

func TestBehaviorContextExpiryCannotUseCachedPrior(t *testing.T) {
	e, b := behaviorReadyEngine(t, behNow())
	a := behaviorBoundAction(t, b)
	if err := e.checkBehaviorEntry(a, b.At); err != nil {
		t.Fatal(err)
	}
	if err := e.checkBehaviorEntry(a, b.ValidUntil); err == nil {
		t.Fatal("expired context accepted")
	}
	e.mu.Lock()
	prior := e.behaviorPriorsAtLocked(b.ValidUntil)["SBER"]
	e.mu.Unlock()
	if !prior.VetoLong || !prior.VetoShort {
		t.Fatal("stale neutral context became permission")
	}
}

func TestBehaviorContextSameInputsDoNotChurnButDoNotExtendOldDecision(t *testing.T) {
	at := behNow()
	e, b := behaviorReadyEngine(t, at)
	a := behaviorBoundAction(t, b)
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 100)}, at.Add(time.Second), 5)
	later := e.behaviorRuntimeAt(at.Add(time.Second))[0].Evidence
	if later.StateID != b.StateID || later.ID == b.ID {
		t.Fatal("state and observation identities conflated")
	}
	if err := e.checkBehaviorEntry(a, at.Add(time.Second)); err != nil {
		t.Fatal("same inputs invalidated a fresh decision", err)
	}
	if err := e.checkBehaviorEntry(a, b.ValidUntil); err == nil {
		t.Fatal("refresh extended the original decision")
	}
}

func TestBehaviorContextChangedInputsOrPassportInvalidateDecision(t *testing.T) {
	at := behNow()
	e, b := behaviorReadyEngine(t, at)
	a := behaviorBoundAction(t, b)
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 99)}, at.Add(time.Second), 5)
	if err := e.checkBehaviorEntry(a, at.Add(time.Second)); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("changed inputs accepted", err)
	}
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": behaviorFixturePassport(at)})
	if err := e.checkBehaviorEntry(a, at.Add(time.Second)); err == nil {
		t.Fatal("replacement restored a previous context")
	}
}

func TestBehaviorContextOriginalEvidenceSurvivesDecisionCopyAndMutationIsRejected(t *testing.T) {
	_, b := behaviorReadyEngine(t, behNow())
	a := behaviorBoundAction(t, b)
	copy := trades.CopyEntryDecision(a.EntryDecision)
	b.GapPct = 999
	if copy.Validate() != nil {
		t.Fatal("caller changed sealed decision context")
	}
	copy.Behavior.GapPct = 999
	if copy.Validate() == nil {
		t.Fatal("context mutation preserved decision integrity")
	}
}

func TestBehaviorContextCoverageDependsOnActiveRuleRequirements(t *testing.T) {
	at := behNow()
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	sb := behaviorFixturePassport(at)
	sb.Drawdowns = []behavior.DDStat{{Bucket: 1, N: 100, Stable: true, Up5: .2}}
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": sb})
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 90)}, at)
	r := e.behaviorRuntimeAt(at)[0]
	if r.Status != "CONTEXT_BLOCKED" || r.Days != 2 || r.RequiredDays != 21 || r.Issue != "behavior_coverage_insufficient" {
		t.Fatal("short history impersonated a twenty-day window", r)
	}
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 21, 90)}, at)
	if r = e.behaviorRuntimeAt(at)[0]; r.Status != "CONTEXT_READY" || !r.Evidence.VetoLong {
		t.Fatal("adequate causal coverage did not recover", r)
	}
}

func TestBehaviorContextRejectsDuplicatesAndSourceErrors(t *testing.T) {
	at := behNow()
	bars := behaviorFixtureBars(at, 2, 100)
	for _, cs := range [][]moex.Candle{append(append([]moex.Candle{}, bars...), bars[1]), {bars[1], bars[0]}} {
		if _, _, _, _, issue := causalBehaviorDayCtx(cs, at, 5); issue != "behavior_bars_unordered" {
			t.Fatal("unordered bars accepted", issue)
		}
	}
	if _, _, _, _, issue := causalBehaviorDayCtx(bars, at, 7); issue != "behavior_interval_invalid" {
		t.Fatal("unknown interval accepted")
	}
}

func TestBehaviorContextCannotAuthorizeBrokerOrBypassByDetaching(t *testing.T) {
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": behaviorFixturePassport(behNow())})
	e.SetBehavior(nil)
	if e.checkEntryRelease(time.Now(), Action{Ticker: "SBER", IsBuy: true}) == nil {
		t.Fatal("detaching a learned rule granted broker authority")
	}
}

func TestBehaviorContextPreservesLongReductionAndShortCover(t *testing.T) {
	for _, held := range []int{10, -10} {
		e, b, _ := exitPreflightFixture(t)
		e.SetBehavior(map[string]*behavior.StockBehavior{"A": nil})
		e.ledger["A"].qty, b.positions[0].Qty = held, held
		a := Action{Ticker: "A", Shares: 5, Price: 100}
		if held < 0 {
			a.IsBuy, a.Cover = true, true
		}
		if err := e.place(context.Background(), a, nil); err != nil || b.buys+b.sells != 1 {
			t.Fatal("behavior uncertainty blocked a bounded reduction", held, err)
		}
	}
}

func TestBehaviorContextQuoteCannotAcquireNewerAttribution(t *testing.T) {
	at := behNow()
	e, b := behaviorReadyEngine(t, at)
	q := clientFreshnessQuote(at)
	q.Ticker = "SBER"
	q.BehaviorStateID = b.StateID
	q.Strats = make([]float64, strategy.NStrategies)
	e.mu.Lock()
	_, err := e.behaviorQuoteEvidenceLocked("SBER", q.BehaviorStateID, at)
	e.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	e.behaviorUpdate(map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 99)}, at.Add(time.Second))
	e.mu.Lock()
	_, err = e.behaviorQuoteEvidenceLocked("SBER", q.BehaviorStateID, at.Add(time.Second))
	e.mu.Unlock()
	if err == nil {
		t.Fatal("stale quote adopted a later context")
	}
}

func TestBehaviorContextConcurrentReadUpdateAndReplacement(t *testing.T) {
	at := behNow()
	e, _ := behaviorReadyEngine(t, at)
	passports := map[string]*behavior.StockBehavior{"SBER": behaviorFixturePassport(at)}
	bars := map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 2, 100)}
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 30; i++ {
			e.SetBehavior(passports)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 30; i++ {
			e.behaviorUpdate(bars, at)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			e.behaviorRuntimeAt(at)
			e.mu.Lock()
			_ = e.behaviorPriorsAtLocked(at)
			e.mu.Unlock()
		}
	}()
	wg.Wait()
}
