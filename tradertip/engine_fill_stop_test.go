package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type fillStopBroker struct {
	fakeBroker
	first int // -1 means immediate complete execution
	fill  float64
	state broker.OrderState
}

func (b *fillStopBroker) Buy(ticker string, shares int, limit float64) (*broker.Order, error) {
	b.buys++
	n := b.first
	if n < 0 {
		n = shares
	}
	status := broker.StatusWorking
	if n == shares {
		status = broker.StatusFilled
	} else if n > 0 {
		status = broker.StatusPartial
	}
	price := b.fill
	if price <= 0 {
		price = limit
	}
	return &broker.Order{ID: fmt.Sprintf("fill-stop-%d", b.buys), Ticker: ticker, IsBuy: true,
		Shares: shares, FilledShares: n, Price: limit, FilledPrice: price, Commission: b.reportedCommission, Status: status}, nil
}

func (b *fillStopBroker) OrderState(string) (*broker.OrderState, error) { return &b.state, nil }

func (b *fillStopBroker) Sell(ticker string, shares int, limit float64) (*broker.Order, error) {
	b.sells++
	return &broker.Order{ID: fmt.Sprintf("fill-stop-sell-%d", b.sells), Ticker: ticker,
		Shares: shares, FilledShares: shares, Price: limit, FilledPrice: limit, Commission: b.reportedCommission, Status: broker.StatusFilled}, nil
}

func fillStopEngine(t *testing.T, path string, b broker.Broker, trailing bool) *Engine {
	t.Helper()
	e := recoveryEngine(t, path, b, nil)
	e.cfg.MinStopPct, e.cfg.Trailing = .01, trailing
	return e
}

func assertFillStop(t *testing.T, e *Engine, path string, qty int, average, stop, distance float64) {
	t.Helper()
	p := e.ledger["A"]
	if p == nil || p.qty != qty || math.Abs(p.avg-average) > 1e-9 || math.Abs(e.stops["A"]-stop) > 1e-9 || math.Abs(e.entryStops["A"]-distance) > 1e-9 {
		t.Fatalf("fill lost sizing stop: ledger=%+v stop=%g distance=%g want qty=%d avg=%g stop=%g distance=%g", p, e.stops["A"], e.entryStops["A"], qty, average, stop, distance)
	}
	state, err := LoadEngineState(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(state)
	var saved struct {
		Ledger map[string]struct {
			SizingStop float64 `json:"sizingStop"`
		} `json:"ledger"`
	}
	if err != nil || json.Unmarshal(raw, &saved) != nil || math.Abs(saved.Ledger["A"].SizingStop-98) > 1e-9 {
		t.Fatalf("fill checkpoint lacks sizing boundary: %s err=%v", raw, err)
	}
}

func TestFillStopImmediateAndImprovedExecution(t *testing.T) {
	for _, trailing := range []bool{false, true} {
		for _, fill := range []float64{100, 102} {
			t.Run(fmt.Sprintf("trailing=%v/fill=%g", trailing, fill), func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "engine.json")
				e := fillStopEngine(t, path, &fillStopBroker{first: -1, fill: fill}, trailing)
				if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 102, StopDist: 4.0 / 102}, nil); err != nil {
					t.Fatal(err)
				}
				distance := (fill - 98) / fill
				assertFillStop(t, e, path, 10, fill, 98, distance)
				q := []Quote{{Ticker: "A", Price: 102, Volatility: 20}}
				e.trailStops(q, map[string]int{"A": 10}, map[string]float64{"A": fill})
				if q[0].StopLoss < 98-1e-9 {
					t.Fatal("future volatility widened planned risk", q[0].StopLoss)
				}
			})
		}
	}
}

func TestFillStopPartialFillSurvivesRestart(t *testing.T) {
	for _, trailing := range []bool{false, true} {
		t.Run(fmt.Sprint(trailing), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &fillStopBroker{first: 5, fill: 100, state: broker.OrderState{Status: broker.StatusFilled, FilledShares: 10, Price: 101}}
			e := fillStopEngine(t, path, b, trailing)
			if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 102, StopDist: 4.0 / 102}, nil); err != nil {
				t.Fatal(err)
			}
			assertFillStop(t, e, path, 5, 100, 98, .02)
			r := fillStopEngine(t, path, b, trailing)
			r.RestoreState()
			assertFillStop(t, r, path, 5, 100, 98, .02)
			r.refreshWorking(context.Background())
			r.refreshWorking(context.Background())
			assertFillStop(t, r, path, 10, 101, 98, 3.0/101)
			q := []Quote{{Ticker: "A", Price: 101, Volatility: 20}}
			r.trailStops(q, map[string]int{"A": 10}, map[string]float64{"A": 101})
			if q[0].StopLoss < 98-1e-9 {
				t.Fatal("restored stop widened", q[0].StopLoss)
			}
			j, err := readOrderFillJournal(context.Background(), path+".fills.jsonl")
			if err != nil || j.Orders["fill-stop-1"].RecordedDeltas != 2 {
				t.Fatal("fill duplication or corrupt journal", j, err)
			}
		})
	}
}

func TestFillStopDeferredAndCancellationPaths(t *testing.T) {
	for _, first := range []int{0, 5} {
		t.Run(fmt.Sprint(first), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &fillStopBroker{first: first, fill: 100, state: broker.OrderState{Status: statusCanceled, FilledShares: 7, Price: 100}}
			e := fillStopEngine(t, path, b, false)
			if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 102, StopDist: 4.0 / 102}, nil); err != nil {
				t.Fatal(err)
			}
			if first == 0 && (e.stops["A"] != 0 || e.ledger["A"] != nil) {
				t.Fatal("unfilled order fabricated a position stop")
			}
			r := fillStopEngine(t, path, b, false)
			r.RestoreState()
			p := r.pending[0]
			if err := r.refreshFinalFill(p); err != nil {
				t.Fatal(err)
			}
			if err := r.refreshFinalFill(p); err != nil {
				t.Fatal(err)
			}
			assertFillStop(t, r, path, 7, 100, 98, .02)
		})
	}
}

func TestFillStopAdditionalFillCannotLoosenProtection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &fillStopBroker{first: -1}
	b.reportedCommission = new(float64)
	e := fillStopEngine(t, path, b, false)
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 5, Price: 100, StopDist: .02}, nil); err != nil {
		t.Fatal(err)
	}
	e.stops["A"] = 99 // Already tightened protection.
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 5, Price: 102, StopDist: 7.0 / 102}, nil); err != nil {
		t.Fatal(err)
	}
	q := []Quote{{Ticker: "A", Price: 101, Volatility: 20}}
	e.trailStops(q, map[string]int{"A": 10}, map[string]float64{"A": 101})
	if q[0].StopLoss < 99-1e-9 || e.stops["A"] < 99-1e-9 {
		t.Fatal("additional fill loosened active protection", q[0].StopLoss, e.stops["A"])
	}
}

func TestFillStopBoundaryEndsWithPositionLife(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := fillStopEngine(t, path, &fillStopBroker{fakeBroker: fakeBroker{reportedCommission: new(float64)}, first: -1}, false)
	for _, a := range []Action{
		{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02},
		{Ticker: "A", Shares: 4, Price: 101},
		{Ticker: "A", Shares: 6, Price: 101},
		{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .05},
	} {
		if err := e.place(context.Background(), a, nil); err != nil {
			t.Fatal(err)
		}
	}
	if e.ledger["A"].qty != 10 || math.Abs(e.stops["A"]-95) > 1e-9 {
		t.Fatal("new lifecycle inherited an old stop", e.stops["A"])
	}
	if _, err := readOrderFillJournal(context.Background(), path+".fills.jsonl"); err != nil {
		t.Fatal("lifecycle fixture generated an invalid journal", err)
	}
}

func TestFillStopRestoresDerivedMapsFromSavedBoundary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := fillStopEngine(t, path, &fillStopBroker{first: -1}, false)
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02}, nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		t.Fatal(err)
	}
	delete(values, "stops")
	delete(values, "entryStops")
	raw, err = json.Marshal(values)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	r := fillStopEngine(t, path, &fakeBroker{}, false)
	r.RestoreState()
	if r.stops["A"] != 98 || r.entryStops["A"] != .02 {
		t.Fatal("restore used missing/future market data", r.stops["A"], r.entryStops["A"])
	}
}

func TestFillStopInvalidMetadataPreservesKnownFinancialFact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := fillStopEngine(t, path, &fillStopBroker{first: -1}, false)
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 5, Price: 100, StopDist: .02}, nil); err != nil {
		t.Fatal(err)
	}
	bad := orderFillEvidenceLocked(&PendingOrder{OrderID: "bad-metadata", Ticker: "A", IsBuy: true, Shares: 5, Price: 100, StopDist: -.02, Filled: 5, FilledNotional: 500})
	e.fillMu.Lock()
	e.applyFillRecordedSerial("A", true, 5, 100, 0, "known execution", "", nil, time.Now(), true, "broker", bad)
	e.fillMu.Unlock()
	if e.ledger["A"].qty != 10 || e.stops["A"] != 98 || e.accountingIssues["A"] == "" {
		t.Fatal("invalid metadata erased a fill or old protection", e.ledger["A"].qty, e.stops["A"], e.accountingIssues["A"])
	}
	if err := e.checkAccountingOrder(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}); err == nil {
		t.Fatal("unresolved metadata permitted more exposure")
	}
}

func TestFillStopInvalidCheckpointHoldsNewEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := fillStopEngine(t, path, &fillStopBroker{first: -1}, false)
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, StopDist: .02}, nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var checkpoint map[string]any
	if err := json.Unmarshal(raw, &checkpoint); err != nil {
		t.Fatal(err)
	}
	checkpoint["ledger"].(map[string]any)["A"].(map[string]any)["sizingStop"] = -1.0
	raw, err = json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	r := fillStopEngine(t, path, &fakeBroker{}, false)
	r.RestoreState()
	if r.accountingIssues["A"] == "" {
		t.Fatal("invalid saved sizing boundary accepted")
	}
	if err := r.checkAccountingOrder(Action{Ticker: "A", Shares: 5, Price: 100}); err != nil {
		t.Fatal("known risk reduction blocked", err)
	}
}

func TestFillStopOrderEvidenceOwnsSizingInputs(t *testing.T) {
	p := &PendingOrder{OrderID: "order", Ticker: "A", IsBuy: true, Shares: 10, Price: 102, StopDist: 4.0 / 102, Filled: 5, FilledNotional: 500}
	evidence := orderFillEvidenceLocked(p)
	p.Price, p.StopDist = 900, .9
	raw, err := json.Marshal(evidence)
	var saved struct {
		Price    float64 `json:"sizing_limit_price"`
		Distance float64 `json:"sizing_stop_dist"`
	}
	if err != nil || json.Unmarshal(raw, &saved) != nil || saved.Price != 102 || saved.Distance != 4.0/102 {
		t.Fatalf("detached fill evidence lost sizing inputs: %s %v", raw, err)
	}
}

// Legacy fills carry no sizing declaration; a current quote cannot add one.
func TestFillStopLegacyExecutionRemainsUnbound(t *testing.T) {
	e := fillStopEngine(t, filepath.Join(t.TempDir(), "engine.json"), &fakeBroker{}, false)
	e.applyFill("A", true, 10, 100, 0, "legacy", "", nil, time.Now(), true)
	if e.stops["A"] != 0 || e.entryStops["A"] != 0 {
		t.Fatal("legacy fill invented a sizing anchor")
	}
}
