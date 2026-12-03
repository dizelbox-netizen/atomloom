package main

import (
	"math"
	"testing"
	"time"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func proactiveRuntimeAt() time.Time { return time.Date(2026, 10, 8, 11, 0, 0, 0, risk.MSK) }
func proactiveRuntimeController(t *testing.T, at time.Time) *proactive.Controller {
	t.Helper()
	cfg := proactive.DefaultCfg()
	cfg.SoftMode = false
	cfg.Forbidden = nil
	c := proactive.NewIsolated(cfg)
	aggs := map[string]proactive.DayAgg{at.AddDate(0, 0, -1).Format("2006-01-02"): {High: 100, Low: 90, VWAP: 95, ATR: 1, MedianVol: 1000, Close: 95}}
	firstAt := at.Add(-5 * time.Minute)
	if firstAt.In(risk.MSK).Format("2006-01-02") != at.In(risk.MSK).Format("2006-01-02") {
		// Callers testing live-clock order provenance can run just after
		// midnight. Their synthetic confirmation bars must share the declared
		// session; a previous-day timestamp labelled today is invalid input.
		local := at.In(risk.MSK)
		firstAt = time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, risk.MSK)
	}
	c.Feed("SBER", at.Format("2006-01-02"), firstAt, 100.2, 1500, aggs)
	c.Feed("SBER", at.Format("2006-01-02"), at, 100.3, 1500, aggs)
	return c
}

func TestProactiveRuntimeFixtureUsesCurrentSessionAfterMidnight(t *testing.T) {
	at := time.Date(2026, 11, 12, 0, 0, 30, 0, risk.MSK)
	actions := proactiveRuntimeActions(proactiveRuntimeController(t, at), at)
	if len(actions) != 1 || actions[0].ProactBranch == "" || actions[0].ProactExit == nil {
		t.Fatal("valid synthetic current-session confirmation was lost", actions)
	}
}
func proactiveRuntimeActions(c *proactive.Controller, at time.Time) []Action {
	q := mkQuote("SBER", 100, 0, 0, strategy.Buy)
	q.Score = .5
	return decide(EngineConfig{MaxShare: .2, MinEntryScore: .25, Proactive: c, ProactivePlanSoftMul: .5}, []Quote{q}, map[string]int{}, 10000, 10000, constLot(""), nil, at, nil, nil, 0, nil, nil, nil)
}
func TestProactiveRuntimeNoPlanCannotBypassForbiddenWindow(t *testing.T) {
	c := proactive.NewIsolated(proactive.DefaultCfg())
	at := proactiveRuntimeAt().Add(-55 * time.Minute)
	if actions := proactiveRuntimeActions(c, at); len(actions) != 0 {
		t.Fatal("missing plan softened forbidden time into an entry", actions)
	}
}
func TestProactiveRuntimeNoPlanCannotBypassDayBudget(t *testing.T) {
	c := proactive.NewIsolated(proactive.DefaultCfg())
	c.SetBudget(.01, 10000)
	c.OnRealized(-100)
	if actions := proactiveRuntimeActions(c, proactiveRuntimeAt()); len(actions) != 0 {
		t.Fatal("missing plan softened exhausted budget into an entry", actions)
	}
}
func TestProactiveRuntimeFutureBarsCannotConfirmPastSignal(t *testing.T) {
	at := proactiveRuntimeAt()
	c := proactiveRuntimeController(t, at.Add(10*time.Minute))
	if ok, _, _, _ := c.Filter("SBER", at.Format("2006-01-02"), at, 100.3, 1, 0); ok {
		t.Fatal("future closed bars confirmed a past breakout")
	}
}
func TestProactiveRuntimePreviousSessionPlanCannotAuthorizeToday(t *testing.T) {
	at := proactiveRuntimeAt()
	c := proactiveRuntimeController(t, at)
	next := at.AddDate(0, 0, 1)
	if ok, _, _, _ := c.Filter("SBER", next.Format("2006-01-02"), next, 100.3, 1, 0); ok {
		t.Fatal("previous-session plan authorized new entry")
	}
}
func TestProactiveRuntimeOldFeedCannotResetCurrentBudget(t *testing.T) {
	at := proactiveRuntimeAt()
	cfg := proactive.DefaultCfg()
	cfg.MaxTradesPerDay = 1
	c := proactive.NewIsolated(cfg)
	c.BeginDay(at.Format("2006-01-02"))
	c.OnEntry("SBER", nil)
	old := at.AddDate(0, 0, -1)
	c.Feed("SBER", old.Format("2006-01-02"), old, 100, 1000, nil)
	if ok, _ := c.EntryBudgetAllowed(); ok {
		t.Fatal("late previous-session feed reset current day trade limit")
	}
}

func TestProactiveCycleRecoversLateHistory(t *testing.T) {
	at := proactiveRuntimeAt()
	cfg := proactive.DefaultCfg()
	cfg.SoftMode, cfg.Forbidden = false, nil
	c := proactive.NewIsolated(cfg)
	e := &Engine{cfg: EngineConfig{Proactive: c}}
	day := at.Format("2006-01-02")
	c.SetSessionBudget(day, .01, 10000)
	c.OnEntry("SBER", nil)
	c.OnRealized(-5)
	budget := c.BudgetState()

	quotes := []Quote{{Ticker: "SBER", Price: 100.3}}
	first := moex.Candle{Begin: at.Add(-5 * time.Minute), Close: 100.2, Volume: 1500}
	next := moex.Candle{Begin: at, Close: 100.3, Volume: 1500}
	e.proactiveCycle(quotes, map[string][]moex.Candle{"SBER": {first, next}}, 5, at)
	if c.PlanATR("SBER") != 0 {
		t.Fatal("current session supplied its own plan")
	}

	yesterday := at.AddDate(0, 0, -1)
	rows := make([]moex.Candle, 0, 32)
	for i := 0; i < 30; i++ {
		rows = append(rows, moex.Candle{
			Begin: yesterday.Add(time.Duration(i) * 5 * time.Minute).UTC(),
			High:  100, Low: 98, Close: 99, Volume: 1000,
		})
	}
	rows = append(rows, first, next)
	candles := map[string][]moex.Candle{"SBER": rows}
	e.proactiveCycle(quotes, candles, 5, at.Add(time.Second))
	if c.PlanATR("SBER") != 2 {
		t.Fatal("plan did not recover when history arrived without a new close")
	}
	if ok, reason, _, _ := c.Filter("SBER", day, at.Add(time.Second), 100.3, 1, 0); ok {
		t.Fatal("a duplicate or unclosed bar confirmed the breakout", reason)
	}
	e.proactiveCycle(quotes, candles, 5, at.Add(5*time.Minute))
	if ok, reason, branch, _ := c.Filter("SBER", day, at.Add(5*time.Minute), 100.3, 1, 0); !ok || branch == nil || branch.ID != "SBER|breakoutHigh|prevHigh|100" {
		t.Fatal("confirmed breakout did not recover", reason, branch)
	}
	if c.BudgetState() != budget {
		t.Fatal("plan recovery changed execution accounting", c.BudgetState(), budget)
	}
}
func TestProactiveRuntimeNonfiniteBudgetFailsClosed(t *testing.T) {
	c := proactive.NewIsolated(proactive.DefaultCfg())
	c.SetBudget(.01, 10000)
	c.OnRealized(math.NaN())
	if ok, _ := c.EntryBudgetAllowed(); ok {
		t.Fatal("unknown day PnL bypassed budget")
	}
}
func TestProactiveRuntimeReturnedBranchCannotChangePlan(t *testing.T) {
	at := proactiveRuntimeAt()
	c := proactiveRuntimeController(t, at)
	ok, _, br, _ := c.Filter("SBER", at.Format("2006-01-02"), at, 100.3, 1, 0)
	if !ok || br == nil {
		t.Fatal("positive branch control")
	}
	id := br.ID
	br.Level.Price = 999
	br.SizeMul = 99
	if fresh := c.BranchByID("SBER", id); fresh == nil || fresh.Level.Price != 100 || fresh.SizeMul != .5 {
		t.Fatal("returned branch aliases active plan", fresh)
	}
}
func TestProactiveRuntimeProfileCapturesActiveController(t *testing.T) {
	at := proactiveRuntimeAt()
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cfg.Proactive = proactiveRuntimeController(t, at)
	source, err := e.captureCandidateProfileAt(at)
	if err != nil {
		t.Fatal(err)
	}
	if part := candidatePart(t, source, "proactive"); part.State != "CAPTURED" || part.ID == "" {
		t.Fatal("active controller has no runtime adapter", part)
	}
}
