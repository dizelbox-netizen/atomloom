package main

import (
	"math"
	"path/filepath"
	"testing"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/edge"
	"tradertip/internal/execution"
)

func TestAccountingHoldPersistsAndOnlyAllowsReduction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	makeEngine := func() *Engine {
		e := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
		e.SetStatePath(path)
		return e
	}
	e := makeEngine()
	e.prevPrice["A"] = 100
	e.applyFill("A", true, 10, 1, 0, "test", "", nil, time.Now(), false)
	if err := e.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1}); err == nil {
		t.Fatal("accounting dispute must block account entries")
	}
	if err := e.checkAccountingOrder(Action{Ticker: "A", Shares: 10}); err != nil {
		t.Fatal("protective reduction blocked", err)
	}
	if err := e.checkAccountingOrder(Action{Ticker: "A", Shares: 11}); err == nil {
		t.Fatal("reversal allowed while halted")
	}
	r := makeEngine()
	r.RestoreState() // no periodic checkpoint was needed to persist the hold
	if err := r.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1}); err == nil {
		t.Fatal("restart cleared accounting hold")
	}
}

func TestAI2NoBuyBlocksNewLongButAllowsCover(t *testing.T) {
	now := time.Now()
	rec := AI2Rec{SchemaVersion: "causal-v2", ExecutionApproval: "approved", AsOf: now.Add(-time.Minute), ValidUntil: now.Add(time.Minute), NoBuy: true, NoBuyReason: "test-only veto"}
	e := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.ai2Store = &AI2{data: &ai2File{Tickers: map[string]AI2Rec{"A": rec}}}
	if err := e.checkHistoricalRegime(Action{Ticker: "A", IsBuy: true, Shares: 1}, now); err == nil {
		t.Fatal("no-buy veto bypassed")
	}
	e.ledger["A"] = &ledgerPos{qty: -10}
	if err := e.checkHistoricalRegime(Action{Ticker: "A", IsBuy: true, Shares: 10}, now); err != nil {
		t.Fatal("short cover blocked")
	}
	if err := e.checkHistoricalRegime(Action{Ticker: "A", IsBuy: true, Shares: 11}, now); err == nil {
		t.Fatal("long reversal bypassed veto")
	}
}

func TestCumulativeFillVWAPAndDuplicate(t *testing.T) {
	e := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	p := &PendingOrder{OrderID: "order-1", Ticker: "A", Shares: 10, Price: 100}
	e.mu.Lock()
	n, price := e.advanceFillLocked(p, 2, 100)
	if n != 2 || price != 100 {
		t.Fatal("first fill", n, price)
	}
	n, price = e.advanceFillLocked(p, 10, 110)
	if n != 8 || price != 112.5 || p.FilledNotional != 1100 {
		t.Fatal("cumulative average reapplied to incremental fill", n, price)
	}
	n, _ = e.advanceFillLocked(p, 10, 110)
	if n != 0 {
		t.Fatal("duplicate execution")
	}
	e.advanceFillLocked(p, 10, 109)
	if e.accountingIssues["A"] == "" {
		t.Fatal("broker correction silently ignored")
	}
	e.mu.Unlock()
}

func TestShortBorrowUsesCalendarDays(t *testing.T) {
	x := shortsNetsMargin([]edge.ExitTrade{{EntryDay: "2026-10-30", ExitDay: "2026-11-02", CalendarDays: 3, Hold: 1, Ret: 1}}, .1, .365)
	if math.Abs(x[0]-.6) > 1e-9 {
		t.Fatalf("Friday to Monday borrow: %v", x)
	}
	x = shortsNetsMargin([]edge.ExitTrade{{Hold: 1, Ret: 1}}, .1, .365)
	if !math.IsNaN(x[0]) {
		t.Fatal("legacy record without dates must not invent borrowing cost")
	}
}

func TestCumulativeFeesUseBrokerDifferenceAndFlagRevision(t *testing.T) {
	e := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	p := &PendingOrder{Ticker: "A", Shares: 10, Price: 100, IsBuy: true}
	e.mu.Lock()
	defer e.mu.Unlock()
	n, price := e.advanceFillLocked(p, 2, 100)
	total := 1.25
	fee, source := e.cumulativeFeeLocked(p, n, price, &total)
	if fee != 1.25 || source != "broker" {
		t.Fatal("actual first fee lost", fee, source)
	}
	n, price = e.advanceFillLocked(p, 10, 110)
	total = 3.5
	fee, source = e.cumulativeFeeLocked(p, n, price, &total)
	if fee != 2.25 || source != "broker" || p.FilledCommission != 3.5 {
		t.Fatal("cumulative fee double counted", fee)
	}
	if fee, _ = e.cumulativeFeeLocked(p, 0, 0, &total); fee != 0 {
		t.Fatal("duplicate charged again")
	}
	total = 3.6
	e.cumulativeFeeLocked(p, 0, 0, &total)
	if e.accountingIssues["A"] == "" {
		t.Fatal("late fee revision silently lost")
	}
}
