package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/strategy"
)

// This broker has no network client. Final fills become visible only on cancel.
type urgentExitBroker struct {
	fakeBroker
	cancelErr, stateErr error
	final               map[string]broker.OrderState
	canceled            map[string]bool
	submitted           []broker.Order
}

func (b *urgentExitBroker) MarketOrderSupported() bool { return true }
func (b *urgentExitBroker) CancelOrder(id string) error {
	b.cancels++
	if b.cancelErr != nil {
		return b.cancelErr
	}
	if b.canceled == nil {
		b.canceled = make(map[string]bool)
	}
	b.canceled[id] = true
	return nil
}
func (b *urgentExitBroker) OrderState(id string) (*broker.OrderState, error) {
	if b.stateErr != nil {
		return nil, b.stateErr
	}
	if b.canceled[id] {
		s := b.final[id]
		s.Status = statusCanceled
		return &s, nil
	}
	return &broker.OrderState{Status: statusWorking}, nil
}

func TestUrgentExitQuantityAfterCancellation(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		requested, filled, remaining int
	}{
		{"partial", 10, 3, 7}, {"fully filled", 10, 10, 0},
		{"partial requested reduction", 5, 3, 2}, {"request already filled", 5, 5, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &urgentExitBroker{final: map[string]broker.OrderState{"bx-old": {FilledShares: tc.filled, Price: 100}}}
			e := recoveryEngine(t, "", b, nil)
			e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
			e.prevPrice["A"] = 100
			addWorking(e, "old", "A", false, 10, 100.3)
			if err := e.place(context.Background(), Action{Ticker: "A", Shares: tc.requested, EODExit: true}, nil); err != nil {
				t.Fatal(err)
			}
			if tc.remaining == 0 {
				if len(b.submitted) != 0 {
					t.Fatal("already filled exit submitted again", b.submitted)
				}
			} else if len(b.submitted) != 1 || b.submitted[0].Shares != tc.remaining {
				t.Fatalf("wrong replacement quantity: %+v", b.submitted)
			}
			if e.ledger["A"].qty != 10-tc.filled {
				t.Fatal("late fill missing or duplicated")
			}
		})
	}
}

func TestUrgentExitUncertaintySurvivesRestart(t *testing.T) {
	for _, cancelFailure := range []bool{false, true} {
		t.Run(fmt.Sprint(cancelFailure), func(t *testing.T) {
			b := &urgentExitBroker{}
			if cancelFailure {
				b.cancelErr = errors.New("timeout")
			} else {
				b.stateErr = errors.New("timeout")
			}
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, b, nil)
			e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
			e.prevPrice["A"] = 100
			addWorking(e, "old", "A", false, 10, 100.3)
			e.saveState()
			a := Action{Ticker: "A", Shares: 10, EODExit: true}
			if err := e.place(context.Background(), a, nil); err == nil {
				t.Fatal("unconfirmed cancel accepted")
			}
			if b.sells != 0 || e.pending[0].Status != statusWorking {
				t.Fatal("pending lost or replacement submitted")
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if err := r.place(context.Background(), a, nil); err == nil {
				t.Fatal("restart bypassed uncertainty")
			}
			if b.cancels != 1 || b.sells != 0 {
				t.Fatal("uncertain order retried")
			}
		})
	}
}

func TestUrgentExitPreservesSubmittedMarketAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &urgentExitBroker{}
	e := recoveryEngine(t, path, b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	e.prevPrice["A"] = 100
	a := Action{Ticker: "A", Shares: 10, EODExit: true}
	if err := e.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	if len(e.pending) != 1 || e.pending[0].Price != 100 || e.pending[0].ExecutionType != "market" {
		t.Fatal("accounting price confused with execution type")
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if len(r.pending) != 1 || r.pending[0].ExecutionType != "market" {
		t.Fatal("market type lost on restart")
	}
	if err := r.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	if b.cancels != 0 || b.sells != 1 {
		t.Fatal("existing market exit churned or duplicated")
	}
}

func TestUrgentExitSubtractsAllWorkingMarketRemainders(t *testing.T) {
	b := &urgentExitBroker{}
	e := recoveryEngine(t, "", b, nil)
	e.ledger["A"] = &ledgerPos{qty: 7, opened: 10, avg: 100}
	e.prevPrice["A"] = 100
	addWorking(e, "one", "A", false, 5, 100)
	addWorking(e, "two", "A", false, 2, 100)
	e.pending[0].Filled, e.pending[0].FilledNotional = 3, 300
	e.pending[0].ExecutionType, e.pending[1].ExecutionType = "market", "market"
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 7}, nil); err != nil {
		t.Fatal(err)
	}
	// 7 shares held - (5-3) in first market - 2 in second market = 3.
	if b.cancels != 0 || len(b.submitted) != 1 || b.submitted[0].Shares != 3 {
		t.Fatalf("wrong market remainder: %+v", b.submitted)
	}
}

func TestUrgentExitConcurrentRequestsDoNotDuplicate(t *testing.T) {
	b := &urgentExitBroker{}
	e := recoveryEngine(t, "", b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	e.prevPrice["A"] = 100
	addWorking(e, "old", "A", false, 10, 100.3)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := e.place(context.Background(), Action{Ticker: "A", Shares: 10, EODExit: true}, nil); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if b.cancels != 1 || b.sells != 1 {
		t.Fatalf("duplicate exit: cancels=%d sells=%d", b.cancels, b.sells)
	}
}
func (b *urgentExitBroker) Sell(ticker string, qty int, price float64) (*broker.Order, error) {
	b.sells++
	o := broker.Order{ID: fmt.Sprintf("urgent-%d", b.sells), Ticker: ticker, Shares: qty, Price: price, Status: broker.StatusWorking}
	b.submitted = append(b.submitted, o)
	return &o, nil
}

func (b *urgentExitBroker) Buy(ticker string, qty int, price float64) (*broker.Order, error) {
	b.buys++
	o := broker.Order{ID: fmt.Sprintf("cover-%d", b.buys), Ticker: ticker, IsBuy: true, Shares: qty, Price: price, Status: broker.StatusWorking}
	b.submitted = append(b.submitted, o)
	return &o, nil
}

func TestUrgentExitLegacyTypeRequiresConfirmedCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &urgentExitBroker{}
	e := recoveryEngine(t, path, b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	addWorking(e, "legacy", "A", false, 10, 0)
	e.saveState()
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if r.pending[0].ExecutionType != "" {
		t.Fatal("legacy order type invented")
	}
	if err := r.place(context.Background(), Action{Ticker: "A", Shares: 10}, nil); err != nil {
		t.Fatal(err)
	}
	if b.cancels != 1 || b.sells != 1 {
		t.Fatal("unknown legacy order treated as a known market")
	}
}

func TestUrgentExitCoverAndProtectLateFills(t *testing.T) {
	for _, cover := range []bool{false, true} {
		t.Run(fmt.Sprint(cover), func(t *testing.T) {
			b := &urgentExitBroker{final: map[string]broker.OrderState{"bx-old": {FilledShares: 3, Price: 100}}}
			e := recoveryEngine(t, "", b, nil)
			qty := 10
			if cover {
				qty = -10
			}
			e.ledger["A"] = &ledgerPos{qty: qty, opened: 10, avg: 100}
			e.prevPrice["A"] = 100
			addWorking(e, "old", "A", cover, 10, 100.3)
			e.pending[0].Protect = !cover
			a := Action{Ticker: "A", Shares: 10, IsBuy: cover, Cover: cover, Short: cover, EODExit: true}
			if err := e.place(context.Background(), a, nil); err != nil {
				t.Fatal(err)
			}
			if b.cancels != 1 || len(b.submitted) != 1 || b.submitted[0].Shares != 7 || b.submitted[0].IsBuy != cover {
				t.Fatalf("wrong reduce-only remainder: %+v", b.submitted)
			}
		})
	}
}

func TestUrgentExitProposedReferenceUsesActualQuantity(t *testing.T) {
	b := &urgentExitBroker{final: map[string]broker.OrderState{"bx-old": {FilledShares: 3, Price: 100}}}
	e := recoveryEngine(t, "", b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	e.prevPrice["A"] = 100
	addWorking(e, "old", "A", false, 10, 100.3)
	a := Action{Ticker: "A", Shares: 10}
	e.propose(a)
	ref := e.pending[len(e.pending)-1]
	if err := e.Confirm(context.Background(), ref.ID); err != nil {
		t.Fatal(err)
	}
	if ref.Shares != 7 || ref.ExecutionType != "market" || ref.Status != statusWorking {
		t.Fatalf("reference no longer matches broker order: %+v", ref)
	}
	if err := e.Confirm(context.Background(), ref.ID); err == nil {
		t.Fatal("reference confirmed twice")
	}
	if b.cancels != 1 || b.sells != 1 {
		t.Fatal("second confirmation changed broker state")
	}
}

func TestUrgentExitInvalidMarketReservationBlocks(t *testing.T) {
	for _, missingID := range []bool{false, true} {
		t.Run(fmt.Sprint(missingID), func(t *testing.T) {
			b := &urgentExitBroker{}
			e := recoveryEngine(t, "", b, nil)
			e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
			addWorking(e, "market", "A", false, 11, 100)
			e.pending[0].ExecutionType = "market"
			if missingID {
				e.pending[0].Shares, e.pending[0].OrderID = 10, ""
			}
			a := Action{Ticker: "A", Shares: 10}
			if err := e.place(context.Background(), a, nil); err == nil {
				t.Fatal("invalid outstanding exit accepted")
			}
			if err := e.checkAccountingOrder(a); err == nil {
				t.Fatal("missing reconciliation hold")
			}
			if b.cancels+b.sells != 0 {
				t.Fatal("unresolved state caused a broker mutation")
			}
		})
	}
}

func TestUrgentExitReplacesNearbyLimit(t *testing.T) {
	for _, last := range []float64{100, 0} {
		t.Run(fmt.Sprint(last), func(t *testing.T) {
			b := &urgentExitBroker{}
			e := recoveryEngine(t, "", b, nil)
			e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 110, entryTime: time.Now().Add(-time.Hour)}
			e.prevPrice["A"] = last
			addWorking(e, "old", "A", false, 10, 100.3)
			a := Action{Ticker: "A", Shares: 10, Reason: "stop"}
			if skip, why := e.dedupeWorking(&a, 10); skip {
				t.Fatalf("market stop swallowed by unfilled limit: %s", why)
			}
			if err := e.place(context.Background(), a, nil); err != nil {
				t.Fatal(err)
			}
			if b.cancels != 1 || len(b.submitted) != 1 || b.submitted[0].Shares != 10 || b.submitted[0].Price != 0 {
				t.Fatalf("expected confirmed cancel and market exit: cancels=%d orders=%+v", b.cancels, b.submitted)
			}
		})
	}
}

func TestUrgentExitCycleReconcilesLateFills(t *testing.T) {
	for _, multiple := range []bool{false, true} {
		t.Run(fmt.Sprint(multiple), func(t *testing.T) {
			b := &urgentExitBroker{final: map[string]broker.OrderState{"bx-old": {FilledShares: 3, Price: 100}}}
			b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 100}}
			e := recoveryEngine(t, "", b, nil)
			e.cfg.TimeStop = time.Minute
			e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 100, entryTime: time.Now().Add(-time.Hour)}
			e.prevPrice["SBER"] = 100
			oldQty, cancels := 10, 1
			if multiple {
				oldQty, cancels = 5, 2
			}
			addWorking(e, "old", "SBER", false, oldQty, 100.3)
			if multiple {
				addWorking(e, "other", "SBER", false, 5, 100.4)
			}
			e.Cycle(context.Background(), &behFakeSource{}, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
			if b.cancels != cancels || len(b.submitted) != 1 || b.submitted[0].Shares != 7 || b.submitted[0].Price != 0 {
				t.Fatalf("10 held - 3 filled on cancel must leave one market exit of 7: cancels=%d orders=%+v", b.cancels, b.submitted)
			}
		})
	}
}
