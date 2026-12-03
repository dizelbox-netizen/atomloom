package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/proactive"
)

func TestBasketProactiveClockRejectsAtFirstForbiddenClose(t *testing.T) {
	s := accountingProactiveStock("A")
	p := entryCausalParams()
	p.EntryJournal = true
	cfg := accountingProactiveCfg("")
	// The signal candle opens at 10:00. Its close and only usable signal
	// become available at 10:01, the first minute of the forbidden window.
	cfg.Forbidden = []proactive.ForbiddenWin{{From: 1, To: 5, Reason: "test boundary"}}
	p.Proactive = &cfg
	r := RunBasket(accountingProactiveEntry{}, []BasketStock{s}, p)
	if r.Full.InputError != "" || r.Proactive == nil || r.Proactive.Reasons["окно запрещено: test boundary"] != 1 ||
		r.EntryExecution.Filled != 0 || len(r.Positions) != 0 {
		t.Fatalf("forbidden boundary not enforced: stats=%+v execution=%+v input=%s", r.Proactive, r.EntryExecution, r.Full.InputError)
	}
}

func TestBasketProactiveClockKeepsUnresolvedRejectionAtHistoryEnd(t *testing.T) {
	s := accountingProactiveStock("A")
	s.Candles = s.Candles[:32]
	s.AI = s.AI[:32]
	s.Candles[31] = entryCausalCandle(s.Candles[30].Begin.Add(time.Minute), 102, 104)
	p := entryCausalParams()
	p.MinStopPct = .1
	cfg := accountingProactiveCfg("")
	cfg.Forbidden = []proactive.ForbiddenWin{{From: 0, To: 5, Reason: "test rejection"}}
	p.Proactive = &cfg
	r := RunBasket(accountingProactiveEntry{}, []BasketStock{s}, p)
	if r.Full.InputError != "" || r.Proactive == nil || r.Proactive.Rejected != 1 ||
		r.Proactive.RejectedWins != 0 || r.Proactive.RejectedPL != 0 ||
		r.RejectedOutcomes == nil || r.RejectedOutcomes.Plan.Resolved != 0 ||
		r.RejectedOutcomes.Plan.Unavailable["history_end"] != 1 {
		t.Fatalf("end of history fabricated a rejected-candidate exit: stats=%+v input=%s", r.Proactive, r.Full.InputError)
	}
}

func TestBasketProactiveClockUsesExclusiveEndOfForbiddenWindow(t *testing.T) {
	s := accountingProactiveStock("A")
	p := entryCausalParams()
	cfg := accountingProactiveCfg("")
	cfg.Forbidden = []proactive.ForbiddenWin{{From: 0, To: 1, Reason: "test boundary"}}
	p.Proactive = &cfg
	r := RunBasket(accountingProactiveEntry{}, []BasketStock{s}, p)
	if r.Full.InputError != "" || r.Proactive == nil || r.Proactive.Rejected != 0 || r.EntryExecution.Filled != 1 {
		t.Fatalf("confirmed close outside forbidden period was rejected: %+v", r.Proactive)
	}
}

func TestRejectedScenarioStopFirstAndNetCostOnBothSides(t *testing.T) {
	begin := time.Date(2026, 1, 12, 10, 1, 0, 0, msk)
	end := begin.Add(time.Minute)
	identity := func(price float64) float64 { return price }
	tracker := newBasketRejectedTracker(.001, identity, identity)
	tracker.plan.start("A", begin, true, 100, .1, 100)
	tracker.plan.start("A", begin, true, 200, .1, 100)
	tracker.monteCarlo.start("A", begin, true, 100, .1, 200)
	tracker.observe("A", begin.Add(-time.Minute), begin, 85, 130, 80, 100, 50, true)
	if tracker.plan.stats.Resolved != 0 {
		t.Fatal("signal candle reached a scenario before its close")
	}
	tracker.observe("A", begin, end, 85, 130, 80, 100, 50, true)
	got := tracker.snapshot()
	// Both barriers are inside the range. The adverse opening receives the
	// stop price of 85. The entry and exit charges are 1 and .85 for 10 shares.
	if got.Plan.Candidates != 2 || got.Plan.Resolved != 1 || got.Plan.Wins != 0 ||
		got.Plan.Unavailable["overlapping_signal"] != 1 || math.Abs(got.Plan.NetRub+151.85) > 1e-8 ||
		got.MonteCarlo.Candidates != 1 || got.MonteCarlo.Resolved != 1 ||
		math.Abs(got.MonteCarlo.NetRub+303.70) > 1e-8 {
		t.Fatalf("unexpected rejection scenarios %+v", got)
	}
}

func TestRejectedScenarioUnverifiedPathRemainsUnpriced(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 1, 0, 0, msk)
	identity := func(price float64) float64 { return price }
	tracker := newBasketRejectedTracker(0, identity, identity)
	for _, ticker := range []string{"HALT", "GAP", "ZERO", "DAY_END"} {
		tracker.plan.start(ticker, at, true, 100, .1, 100)
	}
	tracker.observe("HALT", at, at.Add(time.Minute), 100, 125, 80, 90, 1, false)
	tracker.observe("GAP", at.Add(time.Minute), at.Add(2*time.Minute), 100, 125, 80, 90, 1, true)
	tracker.observe("ZERO", at, at.Add(time.Minute), 100, 125, 80, 90, 0, true)
	tracker.expire("session_rollover")
	got := tracker.snapshot().Plan
	for _, reason := range []string{"market_window_not_supported", "source_gap", "unusable_bar", "session_rollover"} {
		if got.Unavailable[reason] != 1 || got.Resolved != 0 || got.NetRub != 0 {
			t.Fatalf("unverified path %s changed result %+v", reason, got)
		}
	}
}

func TestRejectedScenarioTargetRequiresPenetration(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 1, 0, 0, msk)
	next := at.Add(time.Minute)
	identity := func(price float64) float64 { return price }
	tracker := newBasketRejectedTracker(.001, identity, identity)
	tracker.plan.start("A", at, true, 100, .1, 100)
	target := tracker.plan.active["A"].take
	tracker.observe("A", at, next, 100, target, 95, 110, 1, true)
	if tracker.plan.stats.Resolved != 0 {
		t.Fatal("exact target touch fabricated a priced outcome")
	}
	tracker.observe("A", next, next.Add(time.Minute), 110, target+1, 95, 110, 1, true)
	got := tracker.snapshot().Plan
	if got.Resolved != 1 || got.Wins != 1 || math.Abs(got.NetRub-197.8) > 1e-8 {
		t.Fatalf("unexpected target scenario: %+v", got)
	}
}
