package backtest

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/strategy"
)

func sessionFixture(t *testing.T) (*sessionstrategy.OpeningRange, []BasketStock, BasketParams) {
	t.Helper()
	ind, err := sessionstrategy.NewOpeningRange(sessionstrategy.DefaultOpeningRangeConfig())
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, msk)
	fine := make([]moex.Candle, 85)
	for i := range fine {
		fine[i] = moex.Candle{Begin: at.Add(time.Duration(i) * time.Minute), Open: 100, Close: 100, High: 100.5, Low: 99.5, Volume: 10000}
		if i >= 60 {
			fine[i].Open, fine[i].Close, fine[i].High, fine[i].Low = 101, 101, 101.05, 100.95
		}
	}
	fine[59].Close, fine[59].High, fine[59].Low, fine[59].Volume = 101, 101.1, 100, 100000
	fine[60].Volume, fine[61].Volume = 2000, 2000
	s := clockStock("A", fine)
	p := BasketParams{Initial: 10000, EntryJournal: true, MinStopPct: .01, MaxPositions: 3, MaxHoldBars: 2,
		Cost: execution.CostModel{CommissionPct: .001},
		Risk: risk.Config{PerTradeRisk: .0025, MaxPosShare: .05, MaxDailyLoss: .01, MaxDrawdown: .1},
		Liquidity: &BasketLiquidity{Participation: .001, Availability: .5, EntryPriceBoundPct: .002,
			ParticipationWindowMinutes: 5, ExecutionIntervalMinutes: 1, EntryTTLMinutes: 5}}
	return ind, []BasketStock{s}, p
}

func TestBasketSessionHandMoneyPartialFillsAndCachedDirectParity(t *testing.T) {
	ind, stocks, p := sessionFixture(t)
	direct := RunBasket(ind, stocks, p)
	p.Signals = PrecomputeSignals(ind, stocks, p)
	if p.Signals == nil || p.Signals.InputError != "" || p.Signals.Binding.DecisionID == "" || len(p.Signals.Decisions["A"]) != 17 {
		t.Fatal("session cache/journal missing", p.Signals)
	}
	cached := RunBasket(ind, stocks, p)
	if direct.Full.InputError != "" || cached.Full.InputError != "" || len(cached.Trades) != 1 || len(cached.Positions) != 0 {
		t.Fatal("valid session execution unavailable", direct.Full.InputError, cached.Full.InputError, cached.EntryExecution)
	}
	if !reflect.DeepEqual(direct.EntryEvents, cached.EntryEvents) || !reflect.DeepEqual(direct.ExitEvents, cached.ExitEvents) ||
		!reflect.DeepEqual(direct.Trades, cached.Trades) || !reflect.DeepEqual(direct.Clock, cached.Clock) ||
		direct.Cash != cached.Cash || !reflect.DeepEqual(direct.Accounting, cached.Accounting) {
		t.Fatal("cached and direct session paths disagree")
	}
	// Hand-computed:4 shares bought at101.05, sold at100.95; gross−0.40,
	// two-sided turnover808, commission0.808, net−1.208, cash9998.792.
	if math.Abs(cached.Cash-9998.792) > 1e-9 || math.Abs(cached.Accounting.PaidCommission-.808) > 1e-12 ||
		math.Abs(cached.Accounting.Turnover-808) > 1e-10 || cached.Trades[0].Financials.Shares != 4 {
		t.Fatal("manual money calculation differs", cached.Cash, cached.Accounting, cached.Trades)
	}
	var quantities []int
	for _, e := range cached.EntryEvents {
		if e.Reason != "filled" {
			continue
		}
		quantities = append(quantities, e.Shares)
		if e.RequestAt.Before(stocks[0].Candles[11].Begin.Add(5*time.Minute)) || !e.AvailableAt.After(e.RequestAt) {
			t.Fatal("future/early fill", e)
		}
	}
	if !reflect.DeepEqual(quantities, []int{1, 1, 2}) {
		t.Fatal("expected partial fills", quantities)
	}
	raw, err := json.Marshal(map[string]interface{}{"Cash": cached.Cash, "Accounting": cached.Accounting, "Entries": cached.EntryEvents,
		"Exits": cached.ExitEvents, "Trades": cached.Trades, "Clock": cached.Clock, "Decisions": p.Signals.Decisions})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("OB1_EXECUTION=" + string(raw))
}

func TestBasketSessionJournalTamperingRejectsBeforeSimulation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*SignalCache)
	}{
		{"reason", func(c *SignalCache) { c.Decisions["A"][11].Reason = "approve_anything" }},
		{"time", func(c *SignalCache) { c.Decisions["A"][11].At = c.Decisions["A"][11].At.Add(time.Minute) }},
		{"range", func(c *SignalCache) { c.Decisions["A"][11].OpeningHigh = 200 }},
		{"missing", func(c *SignalCache) { c.Decisions = nil }},
		{"empty_identity", func(c *SignalCache) { c.Binding.DecisionID = "" }},
		{"extra_symbol", func(c *SignalCache) { c.Decisions["OTHER"] = c.Decisions["A"] }},
		{"values", func(c *SignalCache) { c.ByTk["A"][11].Score = .5 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ind, stocks, p := sessionFixture(t)
			p.Signals = PrecomputeSignals(ind, stocks, p)
			tc.change(p.Signals)
			r := RunBasket(ind, stocks, p)
			if r.Full.InputError == "" || r.Dates != 0 || r.Cash != p.Initial || r.EntryExecution.Filled != 0 {
				t.Fatal("tampered journal reached trading", r.Full.InputError, r.EntryExecution)
			}
		})
	}
}

func TestBasketSessionDefinitionAndDataAreBound(t *testing.T) {
	ind, stocks, p := sessionFixture(t)
	p.Signals = PrecomputeSignals(ind, stocks, p)
	cfg := sessionstrategy.DefaultOpeningRangeConfig()
	cfg.RangeMinutes = 15
	other, _ := sessionstrategy.NewOpeningRange(cfg)
	if r := RunBasket(other, stocks, p); r.Full.InputError == "" || r.Dates != 0 {
		t.Fatal("changed ORB parameters reused cache")
	}
	stocks[0].Candles[0].Open -= .01
	stocks[0].ExecutionCandles[0].Open -= .01
	if r := RunBasket(ind, stocks, p); r.InputAudit.FailureCodes["cache_data_mismatch"] != 1 || r.Dates != 0 {
		t.Fatal("changed opening price reused cache")
	}
	var absent *sessionstrategy.OpeningRange
	p.Signals = nil
	if r := RunBasket(absent, stocks, p); r.Full.InputError == "" || r.Dates != 0 {
		t.Fatal("nil session strategy silently simulated no trade")
	}
}

func TestBasketSessionRehashedInvalidDecisionsStillReject(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		change       func(*sessionstrategy.Decision)
	}{
		{"future_clock", "cache_session_decisions_invalid", func(d *sessionstrategy.Decision) { d.At = d.At.Add(time.Minute) }},
		{"no_reason", "cache_session_decisions_invalid", func(d *sessionstrategy.Decision) { d.Reason = "" }},
		{"invalid_range", "cache_session_decisions_invalid", func(d *sessionstrategy.Decision) { d.OpeningLow = d.OpeningHigh + 1 }},
		{"impossible_history", "cache_session_decisions_invalid", func(d *sessionstrategy.Decision) { d.SourceBars = 999999 }},
		{"different_values", "cache_session_values_disagree", func(d *sessionstrategy.Decision) { d.Score = .5 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ind, stocks, p := sessionFixture(t)
			p.Signals = PrecomputeSignals(ind, stocks, p)
			tc.change(&p.Signals.Decisions["A"][11])
			p.Signals.Binding.DecisionID, _ = sessionDecisionID(p.Signals.Decisions)
			r := RunBasket(ind, stocks, p)
			if r.InputAudit.FailureCodes[tc.reason] != 1 || r.Dates != 0 || r.EntryExecution.Filled != 0 {
				t.Fatal("self-consistent hashes bypassed structural/clock checks", r.InputAudit)
			}
		})
	}
}

func TestBasketSessionFutureSuffixDoesNotChangePastSignals(t *testing.T) {
	ind, stocks, p := sessionFixture(t)
	a := PrecomputeSignals(ind, stocks, p)
	changed := append([]moex.Candle(nil), stocks[0].Candles...)
	for i := 12; i < len(changed); i++ {
		changed[i].Open, changed[i].Close, changed[i].High, changed[i].Low = 90, 90, 95, 85
		changed[i].Volume = 999999
	}
	// Separate signal-only stock avoids intentionally inconsistent physical
	// aggregation after changing its source tail.
	s := stocks[0]
	s.ExecutionCandles = nil
	original := PrecomputeSignals(ind, []BasketStock{s}, BasketParams{Initial: p.Initial})
	s.Candles = changed
	b := PrecomputeSignals(ind, []BasketStock{s}, BasketParams{Initial: p.Initial})
	if a.InputError != "" || original.InputError != "" || b.InputError != "" ||
		!reflect.DeepEqual(original.ByTk["A"][:12], b.ByTk["A"][:12]) ||
		!reflect.DeepEqual(original.Decisions["A"][:12], b.Decisions["A"][:12]) {
		t.Fatal("future suffix rewrote the past", original.InputError, b.InputError)
	}
}

func TestBasketSessionWindowCannotReplaceMissingOpening(t *testing.T) {
	ind, stocks, p := sessionFixture(t)
	p.EvalWindow = 6
	c := PrecomputeSignals(ind, stocks, p)
	if c.InputError != "" {
		t.Fatal(c.InputError)
	}
	for _, v := range c.ByTk["A"] {
		if v.Sig != 0 {
			t.Fatal("truncated opening generated a signal")
		}
	}
	if c.Decisions["A"][11].Reason != "orb_opening_history_missing" {
		t.Fatal(c.Decisions["A"][11])
	}
	stocks[0].IntervalMinutes = 0
	stocks[0].ExecutionCandles = nil
	p.Liquidity, p.Signals = nil, nil
	if r := RunBasket(ind, stocks, p); r.Full.InputError == "" || r.Dates != 0 {
		t.Fatal("session strategy accepted an unknown source clock")
	}
}

func TestBasketSessionLegacySetCannotAdoptSessionJournal(t *testing.T) {
	_, stocks, p := sessionFixture(t)
	set := strategy.NewSet(strategy.SetConfig{})
	c := PrecomputeSignals(set, stocks, p)
	if c.Decisions != nil || c.Binding.DecisionID != "" {
		t.Fatal("legacy cache shape changed")
	}
	p.Signals = c
	ind, _ := sessionstrategy.NewOpeningRange(sessionstrategy.DefaultOpeningRangeConfig())
	if r := RunBasket(ind, stocks, p); r.Full.InputError == "" || r.Dates != 0 {
		t.Fatal("unlogged legacy values adopted as session signals")
	}
}
