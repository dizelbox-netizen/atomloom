package main

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

type boundaryLotBroker struct {
	fakeBroker
	lot int
}

func (b *boundaryLotBroker) Lot(string) int { return b.lot }

func TestSubmissionBoundaryRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		a    Action
		lot  int
	}{
		{"empty ticker", Action{IsBuy: true, Shares: 10, Price: 100}, 10},
		{"zero shares", Action{Ticker: "A", IsBuy: true, Price: 100}, 10},
		{"negative shares", Action{Ticker: "A", IsBuy: true, Shares: -10, Price: 100}, 10},
		{"partial lot", Action{Ticker: "A", IsBuy: true, Shares: 11, Price: 100}, 10},
		{"unknown lot", Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100}, 0},
		{"negative price", Action{Ticker: "A", IsBuy: true, Shares: 10, Price: -1}, 10},
		{"nan", Action{Ticker: "A", IsBuy: true, Shares: 10, Price: math.NaN()}, 10},
		{"infinity", Action{Ticker: "A", IsBuy: true, Shares: 10, Price: math.Inf(1)}, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &boundaryLotBroker{lot: tc.lot}
			e := newExecutionTestEngine(EngineConfig{}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
			if err := e.place(context.Background(), tc.a, nil); err == nil || b.buys+b.sells != 0 {
				t.Fatalf("invalid input reached broker: err=%v buy=%d sell=%d", err, b.buys, b.sells)
			}
		})
	}
}

func TestSubmissionBoundaryCanceledContext(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := e.place(ctx, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil); err != context.Canceled || b.buys != 0 {
		t.Fatalf("canceled request reached broker: %v", err)
	}
}

func TestSubmissionBoundaryConcurrentDuplicates(t *testing.T) {
	b := &hungBroker{}
	e := recoveryEngine(t, "", b, nil)
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < cap(errs); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100}, nil)
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	accepted := 0
	for err := range errs {
		if err == nil {
			accepted++
		}
	}
	if accepted != 1 || b.buys != 1 || len(e.Orders()) != 1 {
		t.Fatalf("duplicate orders accepted: successes=%d broker=%d orders=%d", accepted, b.buys, len(e.Orders()))
	}
}

func TestSubmissionBoundaryOutstandingExits(t *testing.T) {
	for _, buy := range []bool{false, true} {
		t.Run(map[bool]string{false: "long", true: "short"}[buy], func(t *testing.T) {
			b := &fakeBroker{}
			e := recoveryEngine(t, "", b, nil)
			held := 10
			if buy {
				held = -10
			}
			e.ledger["A"] = &ledgerPos{qty: held, avg: 100}
			addWorking(e, "exit", "A", buy, 6, 101)
			a := Action{Ticker: "A", IsBuy: buy, Shares: 5, Price: 101}
			if err := e.place(context.Background(), a, nil); err == nil || b.sells+b.buys != 0 {
				t.Fatalf("oversubscribed exit reached broker: %v", err)
			}
			a.Shares = 4
			if err := e.place(context.Background(), a, nil); err != nil || b.sells+b.buys != 1 {
				t.Fatalf("valid residual exit blocked: %v", err)
			}
		})
	}
}

func TestSubmissionBoundaryDailyHaltsAllowReduction(t *testing.T) {
	for _, kind := range []string{"daily risk", "daily losers"} {
		t.Run(kind, func(t *testing.T) {
			b := &fakeBroker{}
			e := newExecutionTestEngine(EngineConfig{MaxDailyLosers: 2}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
			e.ledger["A"] = &ledgerPos{qty: 10, avg: 100}
			if kind == "daily risk" {
				e.rk.SetState(risk.State{Day: time.Now(), Halted: true, HaltReason: "daily loss"})
			} else {
				e.dayLosers, e.dayLosersDay = 2, time.Now().In(risk.MSK).Format("2006-01-02")
			}
			if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil); err == nil || b.buys != 0 {
				t.Fatalf("halt bypassed: %v", err)
			}
			if err := e.place(context.Background(), Action{Ticker: "A", Shares: 5, Price: 101}, nil); err != nil || b.sells != 1 {
				t.Fatalf("risk reduction blocked: %v", err)
			}
		})
	}
}

func TestManualWebOrderRequiresEngine(t *testing.T) {
	b := &fakeBroker{}
	d := &dashboard{br: b}
	for _, buy := range []bool{false, true} {
		if err := d.placeManual(context.Background(), buy, "A", 1, 100, "test"); err == nil {
			t.Fatal("manual order bypassed missing engine")
		}
	}
	if b.buys+b.sells != 0 {
		t.Fatal("web called broker directly")
	}
}

func TestProtectTopUpCountsAllRemainingSells(t *testing.T) {
	for _, scale := range []float64{1, .5} {
		b := &fakeBroker{}
		e := newExecutionTestEngine(EngineConfig{ProtectTake: true, ProtectPct: .015, ProtectScale: scale}, b, broker.NewJournal(""), nil, execution.CostModel{}, false)
		e.ledger["A"] = &ledgerPos{qty: 200, avg: 100}
		p := protectOrder(e, "A")
		p.Shares, p.Filled = 50, 20                    // 30 reserved
		addWorking(e, "ordinary", "A", false, 40, 101) // 40 more reserved
		e.placeProtect("A", 100)
		orders := e.Orders()
		want := int(200*scale) - 70
		if b.sells != 1 || len(orders) != 3 || orders[2].Shares != want {
			t.Fatalf("scale=%v: expected residual=%d, orders=%+v", scale, want, orders)
		}
	}
}

func TestSubmissionBoundaryStaleExitsCannotReversePosition(t *testing.T) {
	for _, a := range []Action{
		{Ticker: "A", Shares: 10, Price: 100},
		{Ticker: "A", Shares: 10, Price: 100, Protect: true},
		{Ticker: "A", Shares: 10, Price: 100, IsBuy: true, Cover: true},
	} {
		b := &fakeBroker{}
		e := recoveryEngine(t, "", b, nil)
		// The position has already been closed by a competing execution.
		if err := e.place(context.Background(), a, nil); err == nil || b.buys+b.sells != 0 {
			t.Fatalf("stale exit reversed a closed position: %+v %v", a, err)
		}
	}
}

func TestSubmissionBoundaryConcurrentFullExits(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, avg: 100}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = e.place(context.Background(), Action{Ticker: "A", Shares: 10, Price: 100}, nil)
		}()
	}
	wg.Wait()
	if b.sells != 1 || e.ledger["A"].qty != 0 {
		t.Fatalf("concurrent full exits oversold position: orders=%d qty=%d", b.sells, e.ledger["A"].qty)
	}
}

func TestSubmissionBoundaryShortDisabled(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, "", b, nil)
	if err := e.place(context.Background(), Action{Ticker: "A", Short: true, Shares: 10, Price: 100}, nil); err == nil || b.sells != 0 {
		t.Fatalf("short entry bypassed disabled shorts: %v", err)
	}
}

func TestSubmissionBoundaryReferenceCannotBeReused(t *testing.T) {
	for _, working := range []bool{false, true} {
		var b broker.Broker = &fakeBroker{}
		if working {
			b = &hungBroker{}
		}
		e := recoveryEngine(t, "", b, nil)
		ref := &PendingOrder{ID: "proposal", Ticker: "A", IsBuy: true, Shares: 10, Price: 100, Status: statusProposed}
		e.pending = append(e.pending, ref)
		a := Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100}
		if err := e.place(context.Background(), a, ref); err != nil {
			t.Fatal(err)
		}
		if err := e.place(context.Background(), a, ref); err == nil {
			t.Fatal("processed order reference reused")
		}
		if len(e.Orders()) != 1 {
			t.Fatal("duplicate reference created")
		}
	}
}

func TestConcurrentConfirmSubmitsOnce(t *testing.T) {
	b := &fakeBroker{}
	e := NewEngine(EngineConfig{}, b, broker.NewJournal(""), risk.New(risk.Config{TradeOnGap: true}), execution.CostModel{}, false)
	e.propose(Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100})
	id := e.PendingOrders()[0].ID
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _ = e.Confirm(context.Background(), id) }()
	}
	wg.Wait()
	orders := e.Orders()
	if b.buys != 1 || len(orders) != 1 || orders[0].Status != statusFilled {
		t.Fatalf("duplicate confirmation changed execution: buys=%d orders=%+v", b.buys, orders)
	}
}
