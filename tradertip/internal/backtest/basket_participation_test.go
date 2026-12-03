package backtest

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

func participationFixture(t *testing.T, source, window int, part, available float64, lot int) *BasketParticipationBudget {
	t.Helper()
	b, e := NewBasketParticipationBudget(BasketParticipationConfig{SourceMinutes: source, WindowMinutes: window, Participation: part, Availability: available, Lots: map[string]int{"A": lot, "B": lot}, Journal: true})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { participationEvidence(t, "PW1_AUDIT=", b.Snapshot()) })
	return b
}

// Verbose output allows an independent Decimal implementation to replay the
// actual observations and consumptions, without reusing the Go capacity kernel.
func participationEvidence(t *testing.T, prefix string, value interface{}) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(prefix + string(raw))
}
func participationAt() time.Time { return time.Date(2026, 1, 12, 10, 0, 0, 0, participationMSK) }
func participationObserve(t *testing.T, b *BasketParticipationBudget, at time.Time, v int) BasketParticipationWindow {
	t.Helper()
	w, e := b.Observe("A", at, v, at.Add(time.Duration(b.cfg.SourceMinutes)*time.Minute))
	if e != nil {
		t.Fatal(e)
	}
	return w
}
func TestBasketParticipationHandFractionalAllowanceAccumulatesToOneLot(t *testing.T) {
	b := participationFixture(t, 1, 5, .4, 1, 10)
	at := participationAt()
	first := participationObserve(t, b, at, 10)
	second := participationObserve(t, b, at.Add(time.Minute), 15)
	if first.Offered != 0 || second.KnownPeriodVolume != 25 || second.PeriodQuota != 10 || second.PhysicalCapacity != 10 || second.Offered != 10 {
		t.Fatal(first, second)
	}
	if e := b.Consume("A", second.Begin, 10); e != nil {
		t.Fatal(e)
	}
	if e := b.Consume("A", second.Begin, 10); e == nil {
		t.Fatal("one lot consumed twice")
	}
}
func TestBasketParticipationNoFillOnZeroCurrentVolumeAndNoPeriodCarry(t *testing.T) {
	b := participationFixture(t, 1, 5, .5, 1, 10)
	at := participationAt()
	if w := participationObserve(t, b, at, 100); w.Offered != 50 {
		t.Fatal(w)
	}
	zero := participationObserve(t, b, at.Add(time.Minute), 0)
	if zero.PeriodQuota != 50 || zero.Offered != 0 || b.Consume("A", zero.Begin, 10) == nil {
		t.Fatal("borrowed physical liquidity from the past", zero)
	}
	w := participationObserve(t, b, at.Add(2*time.Minute), 20)
	if w.PeriodQuota != 60 || w.Offered != 20 {
		t.Fatal(w)
	}
	if e := b.Consume("A", w.Begin, 20); e != nil {
		t.Fatal(e)
	}
	next := participationObserve(t, b, at.Add(5*time.Minute), 0)
	if next.KnownPeriodVolume != 0 || next.PeriodUsedBefore != 0 || next.Offered != 0 || b.Consume("A", w.Begin, 10) == nil {
		t.Fatal("stale allowance reused", next)
	}
}
func TestBasketParticipationEntriesAndProtectiveExitsShareOneAllowance(t *testing.T) {
	b := participationFixture(t, 1, 5, .5, .5, 10)
	at := participationAt()
	w := participationObserve(t, b, at, 100)
	if w.PeriodQuota != 20 || w.PhysicalCapacity != 50 || w.Offered != 20 {
		t.Fatal(w)
	}
	for i := 0; i < 2; i++ {
		if e := b.Consume("A", at, 10); e != nil {
			t.Fatal(e)
		}
	}
	if e := b.Consume("A", at, 10); e == nil {
		t.Fatal("separate side reused budget")
	}
	w = participationObserve(t, b, at.Add(time.Minute), 100)
	if w.PeriodQuota != 50 || w.PeriodUsedBefore != 20 || w.Offered != 30 {
		t.Fatal("availability double counted or consumption lost", w)
	}
}
func TestBasketParticipationForecastUsesCompletePastOnly(t *testing.T) {
	b := participationFixture(t, 1, 5, .5, 1, 10)
	at := participationAt()
	if q, _ := b.ForecastCapacity("A", at); q != 0 {
		t.Fatal("future forecast")
	}
	for i := 0; i < 5; i++ {
		participationObserve(t, b, at.Add(time.Duration(i)*time.Minute), 20)
		q, reason := b.ForecastCapacity("A", at.Add(time.Duration(i+1)*time.Minute))
		if i < 4 && (q != 0 || reason == "") {
			t.Fatal("incomplete history became forecast", q, reason)
		}
		if i == 4 && (q != 50 || reason != "") {
			t.Fatal(q, reason)
		}
	}
	for _, when := range []time.Time{at.Add(4 * time.Minute), at.Add(6 * time.Minute)} {
		if q, reason := b.ForecastCapacity("A", when); q != 0 || reason == "" {
			t.Fatal("stale/time-travel forecast", q, reason)
		}
	}
	gap := participationFixture(t, 1, 5, .5, 1, 10)
	for _, i := range []int{0, 2, 3, 4, 5} {
		participationObserve(t, gap, at.Add(time.Duration(i)*time.Minute), 20)
	}
	if q, reason := gap.ForecastCapacity("A", at.Add(6*time.Minute)); q != 0 || reason == "" {
		t.Fatal("gap imputed", q, reason)
	}
}
func TestBasketParticipationRejectsInvalidObservationsWithoutRearming(t *testing.T) {
	b := participationFixture(t, 1, 5, 1, 1, 10)
	at := participationAt()
	participationObserve(t, b, at, 100)
	if e := b.Consume("A", at, 90); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		ticker    string
		at        time.Time
		v         int
		available time.Time
	}{
		{"A", at, 100, at.Add(time.Minute)},
		{"A", at.Add(-time.Minute), 100, at},
		{"A", at.Add(time.Minute), 100, at.Add(time.Minute)},
		{"A", at.Add(time.Minute), 100, at.Add(3 * time.Minute)},
		{"A", at.Add(time.Minute), -1, at.Add(2 * time.Minute)},
		{"UNKNOWN", at.Add(time.Minute), 100, at.Add(2 * time.Minute)},
	} {
		if _, e := b.Observe(tc.ticker, tc.at, tc.v, tc.available); e == nil {
			t.Fatal("invalid observation accepted", tc)
		}
	}
	if e := b.Consume("A", at, 20); e == nil {
		t.Fatal("invalid observation reset use")
	}
	if e := b.Consume("A", at, 10); e != nil {
		t.Fatal(e)
	}
	if b.Snapshot().ConsumedShares != 100 {
		t.Fatal("consumption changed")
	}
}
func TestBasketParticipationMSKBoundaryAndTickerIndependence(t *testing.T) {
	b := participationFixture(t, 1, 5, 1, 1, 10)
	at := time.Date(2026, 1, 12, 23, 59, 0, 0, participationMSK)
	participationObserve(t, b, at, 100)
	if e := b.Consume("A", at, 90); e != nil {
		t.Fatal(e)
	}
	if _, e := b.Observe("B", at.UTC(), 100, at.Add(time.Minute).UTC()); e != nil {
		t.Fatal(e)
	}
	if e := b.Consume("B", at, 100); e != nil {
		t.Fatal("foreign ticker consumed quota", e)
	}
	next := participationObserve(t, b, at.Add(time.Minute), 0)
	if next.PeriodBegin.In(participationMSK).Hour() != 0 || next.PeriodBegin.In(participationMSK).Day() != 13 || next.PeriodUsedBefore != 0 || next.PeriodQuota != 0 {
		t.Fatal(next)
	}
}
func TestBasketParticipationSameIntervalParity(t *testing.T) {
	for _, lot := range []int{1, 10} {
		for _, part := range []float64{.001, .1, .5, 1} {
			for _, available := range []float64{.5, 1} {
				b := participationFixture(t, 1, 1, part, available, lot)
				limit := newBasketVolumeLimit(part, available)
				for i, v := range []int{0, 1, 30, 99, 100, 1001} {
					at := participationAt().Add(time.Duration(i) * time.Minute)
					w := participationObserve(t, b, at, v)
					want := limit.shares(float64(v), lot)
					if w.Offered != want {
						t.Fatalf("same interval: %d/%d", w.Offered, want)
					}
					if want > 0 {
						if e := b.Consume("A", at, want); e != nil {
							t.Fatal(e)
						}
					}
				}
			}
		}
	}
}
func TestBasketParticipationConfigSnapshotAndConcurrentConsumers(t *testing.T) {
	c := BasketParticipationConfig{SourceMinutes: 1, WindowMinutes: 5, Participation: .1, Availability: 1, Lots: map[string]int{"A": 10}, Journal: true}
	b, e := NewBasketParticipationBudget(c)
	if e != nil {
		t.Fatal(e)
	}
	c.Lots["A"] = 1
	at := participationAt()
	participationObserve(t, b, at, 1000)
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = b.Consume("A", at, 10) }()
	}
	wg.Wait()
	a := b.Snapshot()
	if a.ConsumedShares != 100 || a.ConsumptionCalls != 10 || a.Config.Lots["A"] != 10 || a.EconomicsValidated || a.LiveAuthorized {
		t.Fatal(a)
	}
	a.Config.Lots["A"] = 1
	a.Invalid["capacity_exhausted"] = 0
	a.Windows[0].Offered = 999
	if after := b.Snapshot(); after.Config.Lots["A"] != 10 || after.Invalid["capacity_exhausted"] != 30 || after.Windows[0].Offered != 100 {
		t.Fatal("mutable audit escaped", after)
	}
	participationEvidence(t, "PW1_AUDIT=", b.Snapshot())
}
func TestBasketParticipationInvalidConfigurationAndOverflow(t *testing.T) {
	base := BasketParticipationConfig{SourceMinutes: 1, WindowMinutes: 5, Participation: .1, Availability: 1, Lots: map[string]int{"A": 10}}
	for _, change := range []func(*BasketParticipationConfig){func(c *BasketParticipationConfig) { c.SourceMinutes = 0 }, func(c *BasketParticipationConfig) { c.SourceMinutes = 5; c.WindowMinutes = 1 }, func(c *BasketParticipationConfig) { c.WindowMinutes = 7 }, func(c *BasketParticipationConfig) { c.Participation = math.NaN() }, func(c *BasketParticipationConfig) { c.Availability = 0 }, func(c *BasketParticipationConfig) { c.Lots = map[string]int{"A": 0} }} {
		c := copyParticipationConfig(base)
		change(&c)
		if _, e := NewBasketParticipationBudget(c); e == nil {
			t.Fatal("invalid config accepted")
		}
	}
	b := participationFixture(t, 1, 5, 1, 1, 1)
	at := participationAt()
	participationObserve(t, b, at, int(participationMaxVolume))
	if _, e := b.Observe("A", at.Add(time.Minute), 1, at.Add(2*time.Minute)); e == nil {
		t.Fatal("period overflow accepted")
	}
}

func TestBasketParticipationEmptyStocksRejectBeforeExecution(t *testing.T) {
	p := liquidityRegressionParams(t, 0)
	p.Liquidity.ParticipationWindowMinutes = 5
	for _, stocks := range [][]BasketStock{nil, {{Ticker: "A", Lot: 10, IntervalMinutes: 1}}} {
		r := RunBasket(entryOnceCausal{}, stocks, p)
		if r.Full.InputError == "" || r.LiquidityExecution.RequestedOrders != 0 || r.Cash != p.Initial {
			t.Fatalf("empty input reached execution: %+v", r.Full)
		}
	}
}

func TestBasketParticipationEngineSameIntervalKeepsCashFeesAndPartialExits(t *testing.T) {
	cs := liquidityRegressionTape()
	cs[1].Volume = 30
	cs[2] = entryCausalCandle(cs[2].Begin, 110, 110)
	cs[2].Volume = 20
	cs[3] = entryCausalCandle(cs[3].Begin, 90, 90)
	cs[3].Volume = 10
	p := liquidityRegressionParams(t, 0)
	p.Cost = execution.CostModel{CommissionPct: .001}
	stocks := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}
	legacy := RunBasket(exitCausalControl{}, stocks, p)
	cfg := *p.Liquidity
	cfg.ParticipationWindowMinutes = 1
	p.Liquidity = &cfg
	current := RunBasket(exitCausalControl{}, stocks, p)
	if current.Full.InputError != "" || math.Abs(current.Cash-10009.39) > 1e-8 || current.Cash != legacy.Cash || !reflect.DeepEqual(current.Trades, legacy.Trades) || !reflect.DeepEqual(current.Accounting, legacy.Accounting) || !reflect.DeepEqual(current.EntryEvents, legacy.EntryEvents) || !reflect.DeepEqual(current.ExitEvents, legacy.ExitEvents) || !reflect.DeepEqual(current.LiquidityExecution.Requests, legacy.LiquidityExecution.Requests) || !reflect.DeepEqual(current.LiquidityExecution.Attempts, legacy.LiquidityExecution.Attempts) {
		t.Fatalf("same-clock semantics changed: %v %v", current.Full.InputError, current.Cash)
	}
	a := current.LiquidityExecution.Participation
	if a == nil || a.ConsumedShares != 6 || a.ConsumptionCalls != 3 || current.LiquidityExecution.Model != basketParticipationModel {
		t.Fatal(a)
	}
	participationEvidence(t, "PW1_AUDIT=", a)
	participationEvidence(t, "PW1_ENGINE=", map[string]interface{}{"Case": "same_interval_partial_fees", "Initial": p.Initial, "CommissionPct": p.Cost.CommissionPct, "Cash": current.Cash, "Accounting": current.Accounting, "Entries": current.EntryEvents, "Exits": current.ExitEvents})
}

type participationEntryAfterWarmup struct{}

func (participationEntryAfterWarmup) Signal(p []float64) (strategy.Signal, string) {
	if len(p) == 5 {
		return strategy.Buy, "known fifth close"
	}
	if len(p) == 6 {
		return strategy.Sell, "known sixth close"
	}
	return strategy.Hold, ""
}
func TestBasketParticipationEnginePastForecastAndZeroVolumeProtection(t *testing.T) {
	at := participationAt()
	var cs []moex.Candle
	for i := 0; i < 8; i++ {
		// One lot costs 500, safely inside the unchanged 10% position cap.
		// At price 100 the adverse 101 bound correctly rejects a 1000 lot.
		c := entryCausalCandle(at.Add(time.Duration(i)*time.Minute), 50, 50)
		c.Volume = 20
		if i == 5 || i == 7 {
			c.Volume = 100
		}
		if i == 6 {
			c.Volume = 0
		}
		cs = append(cs, c)
	}
	p := entryCausalParams()
	p.EntryJournal = true
	p.Risk.MaxDailyLoss = .25
	p.Liquidity = &BasketLiquidity{Participation: .1, Availability: 1, EntryPriceBoundPct: .01, ParticipationWindowMinutes: 5}
	r := RunBasket(participationEntryAfterWarmup{}, []BasketStock{{Ticker: "A", Lot: 10, IntervalMinutes: 1, Candles: cs}}, p)
	if r.Full.InputError != "" || r.EntryExecution.Filled != 1 || len(r.Trades) != 1 || r.Cash != 10000 || len(r.Positions) != 0 {
		t.Fatalf("pooled full flow: %s fills=%d trades=%d cash=%v", r.Full.InputError, r.EntryExecution.Filled, len(r.Trades), r.Cash)
	}
	for _, e := range r.ExitEvents {
		if e.Status == "filled" && e.ExecutionBar != 7 {
			t.Fatal("zero-volume exit fabricated", e)
		}
	}
	if r.LiquidityExecution.Participation.ConsumedShares != 20 {
		t.Fatal("entry/exit consumption not shared")
	}
	participationEvidence(t, "PW1_AUDIT=", r.LiquidityExecution.Participation)
	participationEvidence(t, "PW1_ENGINE=", map[string]interface{}{"Case": "pooled_zero_current_volume", "Initial": p.Initial, "CommissionPct": p.Cost.CommissionPct, "Cash": r.Cash, "Accounting": r.Accounting, "Entries": r.EntryEvents, "Exits": r.ExitEvents})
}
func TestBasketParticipationProfileModelAndLegacyJSONAreBound(t *testing.T) {
	ind, stocks, p := contractFixture(t)
	old, e := RegisterBasketResearch(ind, stocks, p)
	if e != nil {
		t.Fatal(e)
	}
	encoded, _ := json.Marshal(p.Liquidity)
	if strings.Contains(string(encoded), "ParticipationWindowMinutes") {
		t.Fatal("legacy JSON changed")
	}
	p.Liquidity.ParticipationWindowMinutes = 5
	profile, e := RegisterBasketResearch(ind, stocks, p)
	if e != nil || profile.Info().Model != basketParticipationModel || profile.Info().ConfigID == old.Info().ConfigID {
		t.Fatal("period not bound", e)
	}
	var doc basketResearchDocument
	json.Unmarshal(profile.Artifact(), &doc)
	doc.Model = basketLiquidityModel
	renamed, _ := json.Marshal(doc)
	if _, e := ParseBasketResearchProfile(renamed); e == nil {
		t.Fatal("new period disguised as old model")
	}
	if _, e := ParseBasketResearchProfile(old.Artifact()); e != nil {
		t.Fatal("old profile rejected", e)
	}
	p.ResearchProfile = profile
	r := RunBasket(ind, stocks, p)
	if r.Full.InputError != "" || r.Full.Research == nil || !r.Full.Research.BindingsConsistent {
		t.Fatal("registered model failed", r.Full.InputError)
	}
}
