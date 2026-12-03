package main

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func proactiveBudgetFixture(t *testing.T, path string) *Engine {
	t.Helper()
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	cfg := proactive.DefaultCfg()
	cfg.MaxTradesPerDay = 1
	e.cfg.Proactive = proactive.NewIsolated(cfg)
	e.cfg.Proactive.BeginDay(time.Now().In(risk.MSK).Format("2006-01-02"))
	e.cfg.Proactive.SetBudget(.005, 10000)
	return e
}

func proactiveBudgetFill(e *Engine, buy bool, qty int, price, fee float64, at time.Time, original ...*trades.EntryDecision) {
	d := e.fixtureEntryDecision("SBER", buy, price, "fixture", nil, at)
	if len(original) > 0 {
		d = original[0]
	}
	e.fillMu.Lock()
	defer e.fillMu.Unlock()
	e.fixtureNativeFill("SBER", buy, qty, price, fee, "fixture", "fixture", nil, at, false, d)
}

func TestProactiveBudgetEntryFeeAndPartialLossAreImmediate(t *testing.T) {
	e := proactiveBudgetFixture(t, "")
	at := time.Now()
	proactiveBudgetFill(e, true, 10, 100, 1, at)
	if got := e.cfg.Proactive.Stats().DayPnL; got != -1 {
		t.Errorf("entry commission absent from day budget: got %v want -1", got)
	}
	// This is a cash-accounting test, not a session-rollover simulation. A
	// fabricated future minute crosses midnight and correctly resets day P/L.
	proactiveBudgetFill(e, false, 5, 90, .45, at)
	if got := e.cfg.Proactive.Stats().DayPnL; math.Abs(got-(-51.45)) > 1e-9 {
		t.Errorf("partial loss absent from day budget: got %v want -51.45", got)
	}
	if ok, _ := e.cfg.Proactive.EntryBudgetAllowed(); ok {
		t.Error("partial realized loss did not stop new risk at 50 RUB day limit")
	}
}

func TestProactiveBudgetCompletedBranchDoesNotDoubleCount(t *testing.T) {
	e := proactiveBudgetFixture(t, "")
	st, err := trades.NewStore(filepath.Join(t.TempDir(), "trades"))
	if err != nil {
		t.Fatal(err)
	}
	e.SetTrades(st)
	at := time.Now()
	proactiveBudgetFill(e, true, 10, 100, 1, at)
	e.ledger["SBER"].proactMul = .5
	proactiveBudgetFill(e, false, 10, 110, 1.1, at)
	list, err := st.All()
	if err != nil || len(list) != 1 {
		t.Fatalf("closed history: %v %v", list, err)
	}
	if reason := trades.LearningOutcomeExclusion(list[0], at); reason != "" {
		t.Fatalf("fixture must exercise eligible branch close: %s", reason)
	}
	if got := e.cfg.Proactive.Stats(); math.Abs(got.DayPnL-97.9) > 1e-9 || math.Abs(got.ApprovedPL-97.9) > 1e-9 || got.SoftN != 1 {
		t.Fatalf("cash and lifecycle must each count once: %+v; want 97.9", got)
	}
}

func TestProactiveBudgetCashSurvivesCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := proactiveBudgetFixture(t, path)
	at := time.Now()
	proactiveBudgetFill(e, true, 10, 100, 1, at)
	proactiveBudgetFill(e, false, 5, 90, .45, at)
	r := proactiveBudgetFixture(t, path)
	r.RestoreState()
	if got := r.cfg.Proactive.Stats().DayPnL; math.Abs(got-(-51.45)) > 1e-9 {
		t.Fatalf("restart erased cash risk budget: got %v want -51.45", got)
	}
	if ok, _ := r.cfg.Proactive.EntryBudgetAllowed(); ok {
		t.Fatal("restart granted new risk")
	}
}

func TestProactiveBudgetAdmittedUnfilledEntrySurvivesCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &identityBroker{t: t, path: path, outcome: "accepted"}
	e := proactiveBudgetFixture(t, path)
	e.br = b
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 5, Price: 101, ProactMul: .5}, nil); err != nil {
		t.Fatal(err)
	}
	r := proactiveBudgetFixture(t, path)
	r.RestoreState()
	if ok, _ := r.cfg.Proactive.EntryBudgetAllowed(); ok {
		t.Fatal("admitted working order missing from restored proactive daily quota")
	}
}

func TestProactiveBudgetPartialExitPreservesOriginalEntryDecision(t *testing.T) {
	for _, long := range []bool{true, false} {
		e := proactiveBudgetFixture(t, "")
		at := time.Now()
		proactiveBudgetFill(e, long, 10, 100, 1, at)
		original := e.ledger["SBER"].entryDecision.ID
		proactiveBudgetFill(e, !long, 5, 101, .5, at.Add(time.Second))
		if lp := e.ledger["SBER"]; !lp.entryCaptured || lp.entryDecisionIssue != "" || lp.entryDecision.ID != original {
			t.Fatalf("reduction corrupted original entry (long=%v): captured=%v issue=%s", long, lp.entryCaptured, lp.entryDecisionIssue)
		}
	}
}

func dailyRiskBudgetEngine(t *testing.T, path string, b broker.Broker) *Engine {
	t.Helper()
	rc := risk.DefaultConfig()
	rc.MaxDailyLoss = .005
	rc.TradeOnGap = true
	cfg := proactive.DefaultCfg()
	cfg.MCSim = 0
	e := recoveryEngine(t, path, b, nil)
	e.rk = risk.New(rc)
	e.cfg.Proactive = proactive.NewIsolated(cfg)
	return e
}

func TestProactiveBudgetGrowthCannotReopenEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &workflowTestBroker{cash: 10000}
	e := dailyRiskBudgetEngine(t, path, b)
	cycle := func(eng *Engine) {
		eng.Cycle(context.Background(), workflowTestSource{}, nil, nil, 5, 2, 0, 0)
		if state := eng.CycleObservation(); state.State != "completed" {
			t.Fatalf("fixture cycle did not complete: %+v", state)
		}
	}
	entry := Action{Ticker: "SBER", IsBuy: true, Price: 100, Shares: 1}
	check := func(eng *Engine) error {
		now := time.Now()
		return eng.checkSubmissionSafety(freshnessAction(t, entry, now), nil, now)
	}
	assertBlocked := func(eng *Engine, at string) {
		t.Helper()
		if err := check(eng); err == nil || !strings.Contains(err.Error(), "бюджет дня исчерпан") {
			t.Errorf("%s: realized loss did not block new risk: %v", at, err)
		}
	}
	cycle(e)
	if err := check(e); err != nil {
		t.Fatalf("fixture entry denied before the loss: %v", err)
	}
	e.cfg.Proactive.ObserveCash(time.Now().In(risk.MSK).Format(time.DateOnly), -51)
	assertBlocked(e, "initial equity")
	b.cash = 20000
	cycle(e)
	assertBlocked(e, "grown equity")
	cycle(e)
	assertBlocked(e, "repeated valuation")
	if s := e.RiskState(); s.Halted || s.DayStart != 10000 {
		t.Fatalf("unexpected independent risk state: %+v", s)
	}
	r := dailyRiskBudgetEngine(t, path, b)
	r.RestoreState()
	assertBlocked(r, "restart before next cycle")
	cycle(r)
	assertBlocked(r, "restart after new valuation")

	r.ledger["SBER"] = &ledgerPos{qty: 1}
	exit := Action{Ticker: "SBER", Protect: true, Price: 99, Shares: 1}
	if err := r.checkSubmissionSafety(exit, nil, time.Now()); err != nil {
		t.Fatalf("daily entry hold denied a protective reduction: %v", err)
	}
}

func TestProactiveBudgetFreshPreflightTightensCashLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &workflowTestBroker{cash: 9951}
	e := dailyRiskBudgetEngine(t, path, b)
	e.cfg.MaxShare = .1
	now := time.Now()
	if _, err := e.updateRiskCheckpoint(10000, now); err != nil {
		t.Fatal(err)
	}
	e.cfg.Proactive.ObserveCash(now.In(risk.MSK).Format(time.DateOnly), -49.90)
	entry := freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Price: 100, Shares: 1}, now)
	if err := e.checkSubmissionSafety(entry, nil, now); err != nil {
		t.Fatalf("entry unexpectedly denied on the prior valuation: %v", err)
	}
	err := e.place(context.Background(), entry, nil)
	if err == nil || !strings.Contains(err.Error(), "бюджет дня исчерпан") || b.requests != 0 {
		t.Fatalf("lower equity did not stop dispatch: err=%v requests=%d", err, b.requests)
	}
	if state := e.RiskState(); state.Halted || state.DayStart != 10000 || math.Abs(state.DayPnL-(-.0049)) > 1e-12 {
		t.Fatalf("fixture must trigger the realized limit before the mark-to-market limit: %+v", state)
	}
	r := dailyRiskBudgetEngine(t, path, b)
	r.RestoreState()
	if allowed, reason := r.cfg.Proactive.EntryBudgetAllowed(); allowed || reason != "бюджет дня исчерпан" {
		t.Fatalf("restart lost the lower equity bound: allowed=%v reason=%q", allowed, reason)
	}
}

func TestWorkingEntryCancelsOnReconciledLossBeforeQuotes(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		balance, pnl float64
		maxDrawdown  float64
		halted       bool
	}{
		{name: "quota already counted this entry", balance: 10000},
		{name: "realized budget tightens at lower capital", balance: 9951, pnl: -49.90, reason: "бюджет дня исчерпан"},
		{name: "daily valuation loss", balance: 9940, reason: "дневной лимит просадки"},
		{name: "total drawdown", balance: 9970, maxDrawdown: .002, reason: "лимит общей просадки"},
		{name: "restored halt without a reason", balance: 10000, halted: true, reason: "контур риска приостановил входы"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &adaptiveRestingBroker{portfolioRestingBroker: &portfolioRestingBroker{account: "fixture"}}
			b.balance = 10000
			b.state = &broker.OrderState{Status: statusWorking}
			open := func() *Engine {
				e := dailyRiskBudgetEngine(t, path, b)
				rc := e.rk.Config()
				rc.MaxDrawdown = tc.maxDrawdown
				e.rk = risk.New(rc)
				cfg := e.cfg.Proactive.Config()
				cfg.MaxTradesPerDay = 1
				e.cfg.Proactive = proactive.NewIsolated(cfg)
				return e
			}
			e := open()
			ctx := context.Background()
			now := time.Now().In(risk.MSK)
			at := time.Date(now.Year(), now.Month(), now.Day(), 11, 0, 0, 0, risk.MSK)
			if _, err := e.updateRiskCheckpoint(10000, now); err != nil {
				t.Fatal(err)
			}
			if err := e.place(ctx, Action{Ticker: "B", IsBuy: true, Shares: 5, Price: 100}, nil); err != nil {
				t.Fatal(err)
			}
			addWorking(e, "exit", "C", false, 10, 110)
			e.pending[1].Protect = true
			if count := e.cfg.Proactive.BudgetState().Entries; count != 1 {
				t.Fatal("the existing order was not charged to today's quota", count)
			}
			b.balance = tc.balance
			e.cfg.Proactive.ObserveCash(now.Format(time.DateOnly), tc.pnl)
			if tc.halted {
				state := e.RiskState()
				state.Halted = true
				e.rk.SetState(state)
			}
			fee := .20
			b.onCancel = func() {
				b.state = &broker.OrderState{Status: statusCanceled, FilledShares: 2, Price: 100, Commission: &fee}
				b.positions = []broker.Position{{Ticker: "B", Qty: 2, AvgPrice: 100}}
				b.balance -= 200 + fee
			}
			wantCancels := 0
			if tc.reason != "" {
				wantCancels = 1
			}
			cycle := func(engine *Engine) {
				t.Helper()
				calls := 0
				source := portfolioRestingSource{check: func() {
					calls++
					if b.contextualCancel != wantCancels || engine.heldShares("B") != 2*wantCancels {
						t.Errorf("first quote preceded cancellation or fill reconciliation: cancels=%d, position=%d", b.contextualCancel, engine.heldShares("B"))
					}
				}}
				engine.cycleWithDecisionClock(ctx, source, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "B"}}, 5, 2, 0, 0, func() time.Time { return at })
				if calls == 0 || engine.CycleObservation().State != "completed" {
					t.Fatal("fixture did not complete the normal trade cycle", engine.CycleObservation())
				}
			}
			cycle(e)
			if b.contextualCancel != wantCancels || b.buys != 1 {
				t.Fatalf("unexpected broker mutations: buys=%d, cancels=%d", b.buys, b.contextualCancel)
			}
			if wantCancels == 0 {
				if len(e.pending) != 2 || e.pending[0].Status != statusWorking {
					t.Fatal("a purchase already counted in the quota was cancelled")
				}
				return
			}
			if len(e.pending) != 1 || !e.pending[0].Protect {
				t.Fatal("loss limit did not preserve the protective order", e.pending)
			}
			found := false
			for _, event := range e.jn.Snapshot() {
				found = found || event.OrderID == "resting-entry" && event.Status == statusCanceled && strings.Contains(event.Message, tc.reason)
			}
			if !found {
				t.Fatal("loss limit not shown in the cancellation history")
			}
			restarted := open()
			restarted.RestoreState()
			cycle(restarted)
			p := restarted.ledger["B"]
			if p == nil || p.qty != 2 || p.commission != fee || len(restarted.pending) != 1 ||
				!restarted.pending[0].Protect || restarted.cfg.Proactive.BudgetState().Entries != 1 {
				t.Fatal("restart changed protection, order count or recorded partial fill", p)
			}
		})
	}
}

func TestProactiveBudgetBasisChangesAtMoscowMidnight(t *testing.T) {
	e := dailyRiskBudgetEngine(t, "", &fakeBroker{})
	before := time.Date(2026, 11, 18, 20, 59, 59, 0, time.UTC)
	after := before.Add(time.Second)
	if _, err := e.updateRiskCheckpoint(10000, before); err != nil {
		t.Fatal(err)
	}
	e.cfg.Proactive.ObserveCash("2026-11-18", -51)
	if _, err := e.updateRiskCheckpoint(20000, after); err != nil {
		t.Fatal(err)
	}
	e.cfg.Proactive.ObserveCash("2026-11-19", -51)
	if allowed, reason := e.cfg.Proactive.EntryBudgetAllowed(); !allowed {
		t.Fatalf("new session did not start on the new baseline: %s", reason)
	}
	if budget := e.cfg.Proactive.BudgetState(); budget.Date != "2026-11-19" || budget.PreviousDayPnL != -51 || budget.PnL != -51 {
		t.Fatalf("rollover did not retain separate daily cash results: %+v", budget)
	}
	if _, err := e.updateRiskCheckpoint(0, after.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if allowed, reason := e.cfg.Proactive.EntryBudgetAllowed(); allowed || reason != "нет подтверждённой оценки капитала для дневного лимита убытка" {
		t.Fatalf("unavailable valuation manufactured a budget: allowed=%v reason=%q", allowed, reason)
	}
}

func TestProactiveBudgetRestoreNeedsValuationForItsOwnDay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	now := time.Now()
	local := now.In(risk.MSK)
	previousDay := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, risk.MSK).AddDate(0, 0, -1)
	budget := proactive.BudgetState{Version: 1, Date: local.Format(time.DateOnly), Entries: 1, PnL: -3}
	saved := risk.State{Day: previousDay, DayStart: 10000}
	if err := SaveEngineState(path, engineStateJSON{RiskState: &saved, ProactiveBudget: &budget}); err != nil {
		t.Fatal(err)
	}
	e := dailyRiskBudgetEngine(t, path, &fakeBroker{})
	e.RestoreState()
	if state, reason := e.cfg.Proactive.BudgetStatus(); state != budget || reason != "нет подтверждённой оценки капитала для дневного лимита убытка" {
		t.Fatalf("today's counters without today's valuation must hold entries: %+v, %q", state, reason)
	}
	if _, err := e.updateRiskCheckpoint(8000, now); err != nil {
		t.Fatal(err)
	}
	r := dailyRiskBudgetEngine(t, path, &fakeBroker{})
	r.RestoreState()
	if state, reason := r.cfg.Proactive.BudgetStatus(); state != budget || reason != "" {
		t.Fatalf("restart lost a same-day basis or the previously booked trades: %+v, %q", state, reason)
	}
}
