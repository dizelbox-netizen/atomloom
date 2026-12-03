package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

type learningReportSpy struct {
	fakeTuneProvider
	reports int
}

func (p *learningReportSpy) Report(time.Time, float64, float64) { p.reports++ }

func admittedLearningTrade(id string, pnl float64, exit time.Time) trades.Trade {
	return syntheticOutcomeCash(trades.Trade{ID: id, Ticker: "A", Qty: 10, EntryPrice: 100, ExitPrice: 100 + (pnl+1)/10, EntryTime: exit.Add(-time.Hour).Format(time.RFC3339Nano), ExitTime: exit.Format(time.RFC3339Nano), PnL: pnl, PnLPct: pnl / 10, Commission: 1, CommissionSource: "broker", ContextSource: "snapshot", Win: pnl > 0})
}

func TestLearningAdmissionEngineRejectsUnconfirmedEconomics(t *testing.T) {
	for _, kind := range []string{"disputed", "estimated fee"} {
		t.Run(kind, func(t *testing.T) {
			p := &learningReportSpy{}
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, nil)
			e.SetParamProvider(p)
			// A verified broker fee is required in both entry and exit legs.
			source := "broker"
			if kind == "estimated fee" {
				source = "estimated"
			}
			e.fillMu.Lock()
			e.applyFillSerial("A", true, 10, 100, 1, "entry", "", nil, time.Now().Add(-time.Hour), true, source)
			e.fillMu.Unlock()
			if kind == "disputed" {
				e.mu.Lock()
				e.accountingHaltLocked("A", "test-only unresolved execution")
				e.mu.Unlock()
			}
			e.fillMu.Lock()
			e.applyFillSerial("A", false, 10, 110, 1, "exit", "", nil, time.Now(), true, "broker")
			e.fillMu.Unlock()
			if p.reports != 0 || len(p.observes) != 0 {
				t.Fatalf("unverified trade affected tuning: reports=%d observations=%d", p.reports, len(p.observes))
			}
		})
	}
}

func TestLearningAdmissionAdaptiveDoesNotResetLossesWithDisputedProfit(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	exit := time.Now().Add(-time.Minute)
	a.account(admittedLearningTrade("loss1", -10, exit))
	a.account(admittedLearningTrade("loss2", -10, exit))
	tr := admittedLearningTrade("profit", 1000, exit)
	tr.AccountingIssue = "unresolved execution"
	a.account(tr)
	if a.scale() != 0 || !a.status().NeedsRebuild || a.status().LossStreak != 2 || a.status().Admission.Excluded["accounting_issue"] != 1 {
		t.Fatal("disputed profit must preserve losses and hold new entries")
	}
}

func TestLearningAdmissionAdaptiveRejectsUnknownFeesAndNonfinite(t *testing.T) {
	for _, kind := range []string{"estimated", "nonfinite", "future"} {
		t.Run(kind, func(t *testing.T) {
			a := NewAdaptive(adaptiveConfig{Streak: 1, Scale: .5})
			tr := admittedLearningTrade("bad", -10, time.Now().Add(-time.Minute))
			switch kind {
			case "estimated":
				tr.CommissionSource = "estimated_or_unknown"
			case "nonfinite":
				tr.PnL = math.NaN()
			case "future":
				tr.ExitTime = time.Now().Add(time.Hour).Format(time.RFC3339Nano)
			}
			a.account(tr)
			if st := a.status(); st.Wins+st.Losses != 0 {
				t.Fatalf("unconfirmed outcome was learned: %+v", st)
			}
		})
	}
}

func TestLearningAdmissionAdaptiveHistoryExcludesDisputedRecords(t *testing.T) {
	s, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exit := time.Now().Add(-time.Minute)
	for i := 0; i < 2; i++ {
		if err := s.Add(admittedLearningTrade(fmt.Sprint(i), -10, exit)); err != nil {
			t.Fatal(err)
		}
	}
	bad := admittedLearningTrade("bad", 1000, exit.Add(time.Second))
	bad.AccountingIssue = "unresolved fee"
	if err := s.Add(bad); err != nil {
		t.Fatal(err)
	}
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	a.loadRecent(s, exit.Add(-time.Hour))
	a.loadRecent(s, exit.Add(-time.Hour))
	if st := a.status(); st.Losses != 2 || st.Wins != 0 || st.LossStreak != 2 {
		t.Fatalf("history learned disputed/duplicate records: %+v", st)
	}
}

func TestLearningAdmissionEngineReportsConfirmedCosts(t *testing.T) {
	p := &learningReportSpy{}
	b := &initialRiskFeeBroker{initialRiskFixtureBroker{fillStopBroker: fillStopBroker{first: -1}}}
	e := fillStopEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, false)
	if err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02}, time.Now()), nil); err != nil {
		t.Fatal(err)
	}
	e.SetParamProvider(p)
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 10, Price: 110}, nil); err != nil {
		t.Fatal(err)
	}
	// Gross 100 RUB less two explicitly reported 2-RUB fees.
	if p.reports != 1 || len(p.observes) != 1 || p.outcomes[0].PnL != 96 {
		t.Fatalf("verified net result not learned exactly once: %+v", p)
	}
}

func TestLearningAdmissionLegacyAdaptiveStateBlocksUntilRebuilt(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	a.restore(adaptiveStateJSON{LossStreak: 2, Losses: 2, Tickers: map[string]tickerStatJSON{"A": {N: 2, Pnl: -20}}})
	a.onDayStart(time.Now().AddDate(0, 0, 1))
	if !a.status().NeedsRebuild || a.scale() != 0 || !a.blocked("A") {
		t.Fatal("legacy aggregates resumed trading without record provenance")
	}
}

func TestLearningAdmissionConflictCannotBeClearedByRestart(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	tr := admittedLearningTrade("same", -10, time.Now().Add(-time.Minute))
	a.account(tr)
	tr.PnL = 100
	tr.PnLPct = 10
	tr.Win = true
	a.account(tr)
	r := NewAdaptive(a.cfg)
	r.restore(a.stateJSON())
	if !r.status().NeedsRebuild || r.scale() != 0 {
		t.Fatal("conflicting identity was learned or restart cleared hold")
	}
}

func TestLearningAdmissionHistoryRestoresOnlyCurrentDayStreak(t *testing.T) {
	s, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	yesterday := now.Add(-24 * time.Hour)
	for i := 0; i < 3; i++ {
		if err := s.Add(admittedLearningTrade(fmt.Sprint(i), -10, yesterday)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Add(admittedLearningTrade("today", -10, now)); err != nil {
		t.Fatal(err)
	}
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	a.loadRecent(s, now.Add(-48*time.Hour))
	if a.status().LossStreak != 1 || a.status().Losses != 4 {
		t.Fatal("previous-day losses extended today's streak")
	}
}

func TestLearningAdmissionManualResetSurvivesStoreAndStateRecovery(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5, BlockWR: .5, MinTrades: 1})
	tr := admittedLearningTrade("one", -10, time.Now().Add(-time.Minute))
	a.account(tr)
	if !a.unblock("A") {
		t.Fatal("fixture did not reset ticker")
	}
	state := a.stateJSON()
	r := NewAdaptive(a.cfg)
	r.restore(state)
	if r.blocked("A") || len(r.tickers) != 0 || r.losses != 1 {
		t.Fatal("state resurrected owner-reset ticker or erased account loss")
	}
	s, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Add(tr); err != nil {
		t.Fatal(err)
	}
	r = NewAdaptive(a.cfg)
	r.loadRecent(s, time.Now().Add(-time.Hour))
	r.restoreResets(state)
	if r.blocked("A") || len(r.tickers) != 0 || r.losses != 1 {
		t.Fatal("store recovery ignored manual reset")
	}
}

func TestLearningAdmissionAdaptiveAPIExplainsQuarantine(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	a.restore(adaptiveStateJSON{Losses: 1})
	d := &dashboard{eng: &Engine{ad: a}}
	w := httptest.NewRecorder()
	d.apiAdaptiveHandler(w, httptest.NewRequest("GET", "/api/adaptive", nil))
	var resp adaptiveResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.NeedsRebuild || resp.Scale != 0 || !strings.Contains(resp.Note, "пересборки") {
		t.Fatal("API hides unverified learning state")
	}
}

func TestLearningAdmissionReadFailureCannotBeClearedByCheckpoint(t *testing.T) {
	good := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	good.account(admittedLearningTrade("good", -10, time.Now().Add(-time.Minute)))
	state := good.stateJSON()
	s, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	msk := now.In(time.FixedZone("MSK", 3*60*60))
	path := filepath.Join(s.Dir(), msk.Format("2006"), msk.Format("01"), msk.Format("02")+".json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[broken"), 0600); err != nil {
		t.Fatal(err)
	}
	a := NewAdaptive(good.cfg)
	if a.loadRecent(s, now.Add(-time.Hour)) {
		t.Fatal("corrupt history reported success")
	}
	a.restore(state)
	if !a.status().NeedsRebuild || a.scale() != 0 {
		t.Fatal("checkpoint cleared a failed history-read hold")
	}
}

func TestLearningAdmissionUnconfirmedProfitCannotIncreaseNextDayRiskBudget(t *testing.T) {
	for _, tc := range []struct {
		name                string
		entry               time.Time
		dayPnL, previousPnL float64
	}{
		{"same MSK day", time.Date(2026, 11, 10, 12, 0, 0, 0, risk.MSK), -2, 0},
		{"across MSK midnight", time.Date(2026, 11, 10, 23, 30, 0, 0, risk.MSK), -1, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Test historical fill accounting without checkpointing against the
			// wall clock, which deliberately advances a live session to today.
			e := recoveryEngine(t, "", &fakeBroker{}, nil)
			e.cfg.Proactive = proactive.New(proactive.DefaultCfg())
			e.fillMu.Lock()
			defer e.fillMu.Unlock()
			exit := tc.entry.Add(time.Hour)
			e.applyFillSerial("A", true, 10, 100, 1, "entry", "", nil, tc.entry, true, "estimated")
			e.applyFillSerial("A", false, 10, 110, 1, "exit", "", nil, exit, true, "broker")
			state := e.cfg.Proactive.BudgetState()
			if state.Date != exit.In(risk.MSK).Format("2006-01-02") || state.PnL != tc.dayPnL || state.PreviousDayPnL != tc.previousPnL || state.PnL+state.PreviousDayPnL != -2 {
				t.Fatalf("unconfirmed profit must preserve each fee on its execution date: %+v", state)
			}
			e.cfg.Proactive.BeginSession(exit.AddDate(0, 0, 1).In(risk.MSK).Format("2006-01-02"))
			if next := e.cfg.Proactive.BudgetState(); next.PnL != 0 || next.PreviousDayPnL != tc.dayPnL {
				t.Fatalf("unconfirmed profit increased next-day risk budget: %+v", next)
			}
		})
	}
}
