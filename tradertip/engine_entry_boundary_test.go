package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

func TestFinancialFractionFlagsRejectNonfiniteValues(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -.1, 1.1} {
		for _, zero := range []bool{false, true} {
			if validFractionFlag(value, zero) {
				t.Errorf("invalid fraction accepted: %v allowZero=%v", value, zero)
			}
		}
	}
	if validFractionFlag(0, false) || !validFractionFlag(0, true) || !validFractionFlag(.01, false) {
		t.Fatal("ordinary financial flag behavior changed")
	}
}

func TestEntryQuotaCoversManualAgentAndConfirmation(t *testing.T) {
	for _, route := range []string{"manual", "agent", "confirmation"} {
		t.Run(route, func(t *testing.T) {
			b := &fakeBroker{}
			e := NewEngine(EngineConfig{MaxEntriesDay: 1}, b, broker.NewJournal(""), risk.New(risk.Config{TradeOnGap: true}), execution.CostModel{}, false)
			place := func(ticker string) error {
				if route != "confirmation" {
					return e.ManualOrder(context.Background(), true, ticker, 1, 100, route)
				}
				e.propose(Action{Ticker: ticker, IsBuy: true, Shares: 1, Price: 100})
				for _, p := range e.PendingOrders() {
					if p.Ticker == ticker {
						return e.Confirm(context.Background(), p.ID)
					}
				}
				return errors.New("proposal not found")
			}
			if err := place("A"); err != nil {
				t.Fatal(err)
			}
			if err := place("B"); err == nil || b.buys != 1 {
				t.Fatalf("quota bypass: %v buys=%d", err, b.buys)
			}
			if err := e.ManualOrder(context.Background(), false, "A", 1, 100, "exit"); err != nil {
				t.Fatal("quota blocked reduction:", err)
			}
			if e.entryCountSnapshot() != 1 {
				t.Fatal("exit consumed entry quota")
			}
		})
	}
}

func TestEntryQuotaConcurrentDifferentTickers(t *testing.T) {
	b := &fakeBroker{}
	e := newExecutionTestEngine(EngineConfig{MaxEntriesDay: 1}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = e.place(context.Background(), Action{Ticker: fmt.Sprintf("T%d", i), IsBuy: true, Shares: 1, Price: 100}, nil)
		}(i)
	}
	wg.Wait()
	if b.buys != 1 || e.entryCountSnapshot() != 1 {
		t.Fatalf("concurrent quota bypass buys=%d count=%d", b.buys, e.entryCountSnapshot())
	}
}

func TestEntryQuotaRejectedOrderAndWorkingOrder(t *testing.T) {
	b := &fakeBroker{buyErr: errors.New("definite rejection")}
	e := newExecutionTestEngine(EngineConfig{MaxEntriesDay: 1}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
	a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
	if e.place(context.Background(), a, nil) == nil || e.entryCountSnapshot() != 0 {
		t.Fatal("rejection consumed accepted-entry quota")
	}
	b.buyErr = nil
	if err := e.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	w := &workingBroker{}
	e = newExecutionTestEngine(EngineConfig{MaxEntriesDay: 1}, w, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if err := e.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	if e.entryCountSnapshot() != 1 {
		t.Fatal("accepted working order did not consume quota")
	}
	e.refreshWorking(context.Background())
	if e.entryCountSnapshot() != 1 {
		t.Fatal("later fill counted again")
	}
}

func TestEntryQuotaSurvivesCheckpointAndLegacyMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &fakeBroker{}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MaxEntriesDay = 1
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, b, nil)
	r.cfg.MaxEntriesDay = 1
	r.RestoreState()
	if !r.entryQuotaExhausted(time.Now()) || r.entryCountSnapshot() != 1 {
		t.Fatal("restart granted a new quota")
	}
	if err := r.place(context.Background(), Action{Ticker: "B", IsBuy: true, Shares: 1, Price: 100}, nil); err == nil {
		t.Fatal("restored quota bypassed")
	}
	st, err := LoadEngineState(path)
	if err != nil {
		t.Fatal(err)
	}
	st.EntryQuota = nil // real legacy checkpoint with no consumed-budget evidence
	if err := SaveEngineState(path, *st); err != nil {
		t.Fatal(err)
	}
	r = recoveryEngine(t, path, b, nil)
	r.cfg.MaxEntriesDay = 1
	r.RestoreState()
	if !r.entryQuotaExhausted(time.Now()) {
		t.Fatal("legacy quota silently reset")
	}
	r.saveState()
	r = recoveryEngine(t, path, b, nil)
	r.cfg.MaxEntriesDay = 1
	r.RestoreState()
	if !r.entryQuotaExhausted(time.Now()) {
		t.Fatal("legacy uncertainty lost after another restart")
	}
	if r.entryQuotaExhausted(time.Now().Add(24 * time.Hour)) {
		t.Fatal("next MSK day failed to reset legacy quota hold")
	}
	if !r.entryQuotaExhausted(time.Now()) {
		t.Fatal("backward clock granted another day")
	}
}

func TestSubmissionBoundaryCountsManualEntriesAgainstDailyQuota(t *testing.T) {
	b := &fakeBroker{}
	e := newExecutionTestEngine(EngineConfig{MaxEntriesDay: 1}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	err := e.place(context.Background(), Action{Ticker: "B", IsBuy: true, Shares: 1, Price: 100}, nil)
	if err == nil || b.buys != 1 {
		t.Fatalf("manual entry bypassed daily quota: err=%v broker orders=%d", err, b.buys)
	}
}

func TestEntryAttemptRejectionBudgetPersistsBeforeRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &fakeBroker{buyErr: errors.New("rejected")}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MaxEntryAttemptsDay = 1
	a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
	if e.place(context.Background(), a, nil) == nil {
		t.Fatal("expected broker rejection")
	}
	if b.buys != 1 || e.entryCountSnapshot() != 0 {
		t.Fatal("wrong rejection accounting")
	}
	r := recoveryEngine(t, path, b, nil)
	r.cfg.MaxEntryAttemptsDay = 1
	r.RestoreState()
	if r.entryAttempts != 1 || r.lastEntryAttempt.IsZero() {
		t.Fatal("attempt lost on restart")
	}
	b.buyErr = nil
	a.Ticker = "B"
	if r.place(context.Background(), a, nil) == nil || b.buys != 1 {
		t.Fatal("rejection budget bypassed")
	}
	r.mu.Lock()
	err := r.entryAttemptBlockedLocked(time.Now().Add(24 * time.Hour))
	r.mu.Unlock()
	if err != nil {
		t.Fatal("attempt quota did not roll over:", err)
	}
}

func TestEntryAttemptIntervalSurvivesRestartAndMidnight(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &fakeBroker{}
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MinEntryInterval = time.Hour
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, b, nil)
	r.cfg.MinEntryInterval = time.Hour
	r.RestoreState()
	if r.place(context.Background(), Action{Ticker: "B", IsBuy: true, Shares: 1, Price: 100}, nil) == nil || b.buys != 1 {
		t.Fatal("restart erased global interval")
	}
	if err := r.place(context.Background(), Action{Ticker: "A", Shares: 1, Price: 100}, nil); err != nil {
		t.Fatal("interval blocked reduction", err)
	}
	late := time.Date(2027, 1, 1, 23, 59, 0, 0, risk.MSK)
	r.entryCountDay, r.lastEntryAttempt = "2027-01-01", late
	r.mu.Lock()
	err := r.entryAttemptBlockedLocked(late.Add(2 * time.Minute))
	r.mu.Unlock()
	if err == nil {
		t.Fatal("midnight bypassed interval")
	}
	r.mu.Lock()
	err = r.entryAttemptBlockedLocked(late.Add(time.Hour))
	r.mu.Unlock()
	if err != nil {
		t.Fatal("elapsed interval blocked", err)
	}
}

func TestDrawdownHaltPersistsEvenWithoutSuccessfulOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	cfg := risk.Config{MaxDrawdown: .1, TradeOnGap: true}
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.rk = risk.New(cfg)
	if _, err := e.updateRiskCheckpoint(1000, time.Now()); err != nil {
		t.Fatal(err)
	}
	st, err := e.updateRiskCheckpoint(800, time.Now())
	if err != nil || !st.DrawdownHalted {
		t.Fatal("drawdown not checkpointed", st, err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.rk = risk.New(cfg)
	r.RestoreState()
	if !r.rk.Update(1100, time.Now().AddDate(0, 0, 1)).Halted {
		t.Fatal("restart cleared drawdown")
	}
	if r.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil) == nil {
		t.Fatal("halt bypassed")
	}
	r.ledger["B"] = &ledgerPos{qty: 1, opened: 1, avg: 100}
	if err := r.place(context.Background(), Action{Ticker: "B", Shares: 1, Price: 100}, nil); err != nil {
		t.Fatal("drawdown blocked reduction", err)
	}
}

func TestSubmissionBoundaryRejectsCumulativePositionOverRiskLimit(t *testing.T) {
	b := validSnapshotBroker()
	b.snapshot.Positions = []broker.Position{{Ticker: "A", Qty: 4, AvgPrice: 100}}
	e := recoveryEngine(t, "", b, nil)
	e.rk = risk.New(risk.Config{MaxPosShare: .05}) // 500 RUB maximum on 10,000 RUB equity
	e.ledger["A"] = &ledgerPos{qty: 4, opened: 4, avg: 100}
	err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil)
	// Conservative ask 100.1 * (4+1) = 500.5 exceeds the 500 RUB cap.
	if err == nil || b.buys != 0 {
		t.Fatalf("position limit bypassed: err=%v buys=%d", err, b.buys)
	}
}
