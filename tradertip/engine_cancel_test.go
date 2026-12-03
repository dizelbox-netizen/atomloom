package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type cancelStateBroker struct {
	fakeBroker
	cancelErr, stateErr error
	state               *broker.OrderState
	entered, resume     chan struct{}
	stateCalls          int
}

func (b *cancelStateBroker) CancelOrder(string) error {
	b.cancels++
	if b.entered != nil {
		close(b.entered)
		<-b.resume
	}
	return b.cancelErr
}
func (b *cancelStateBroker) OrderState(string) (*broker.OrderState, error) {
	b.stateCalls++
	return b.state, b.stateErr
}

func TestCancellationUncertaintyKeepsPendingAndHold(t *testing.T) {
	for _, tc := range []struct {
		name                string
		cancelErr, stateErr error
		state               *broker.OrderState
	}{
		{"cancel timeout", errors.New("timeout"), nil, nil},
		{"state timeout", nil, errors.New("timeout"), nil},
		{"nil state", nil, nil, nil},
		{"still working", nil, nil, &broker.OrderState{Status: broker.StatusWorking}},
		{"partial before cancel confirmed", nil, nil, &broker.OrderState{Status: broker.StatusPartial, FilledShares: 3, Price: 100}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &cancelStateBroker{cancelErr: tc.cancelErr, stateErr: tc.stateErr, state: tc.state}
			e := recoveryEngine(t, path, b, nil)
			addWorking(e, "pending", "A", true, 10, 100)
			e.saveState()
			if n, err := e.CancelTicker("A"); err == nil || n != 0 {
				t.Fatalf("unconfirmed cancellation removed %d: %v", n, err)
			}
			if len(e.Orders()) != 1 {
				t.Fatal("lost pending order")
			}
			saved, err := LoadEngineState(path)
			if err != nil || len(saved.Pending) != 1 {
				t.Fatalf("lost durable pending: %v", err)
			}
			if tc.state != nil && tc.state.FilledShares > 0 {
				if saved.Ledger["A"].Qty != 3 || saved.Pending[0].Filled != 3 {
					t.Fatal("partial fill was lost")
				}
			}
			restored := recoveryEngine(t, path, &fakeBroker{}, nil)
			restored.RestoreState()
			if err := restored.checkAccountingOrder(Action{Ticker: "A", Shares: 1, Price: 100}); err == nil {
				t.Fatal("restart forgot uncertainty hold")
			}
		})
	}
}

func TestCancellationCheckpointWhileBrokerBlocked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &cancelStateBroker{state: &broker.OrderState{Status: "отменена", FilledShares: 3, Price: 100}, entered: make(chan struct{}), resume: make(chan struct{})}
	var once sync.Once
	release := func() { once.Do(func() { close(b.resume) }) }
	defer release()
	e := recoveryEngine(t, path, b, nil)
	addWorking(e, "pending", "A", true, 10, 100)
	p := e.pending[0]
	done := make(chan error, 1)
	go func() { _, err := e.CancelTicker("A"); done <- err }()
	select {
	case <-b.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("cancel not called")
	}
	e.saveState()
	saved, err := LoadEngineState(path)
	if err != nil || len(saved.Pending) != 1 || saved.Pending[0].OrderID != p.OrderID {
		t.Fatalf("in-flight cancel vanished: %v", err)
	}
	release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel hung")
	}
	if err := e.refreshFinalFill(p); err != nil {
		t.Fatal(err)
	} // repeated identical observation
	saved, err = LoadEngineState(path)
	if err != nil || len(saved.Pending) != 0 || saved.Ledger["A"].Qty != 3 || saved.Ledger["A"].Avg != 100 {
		t.Fatalf("final fill/checkpoint inconsistent: %+v %v", saved, err)
	}
	fills, err := os.ReadFile(path + ".fills.jsonl")
	if err != nil || strings.Count(string(fills), "\n") != 1 {
		t.Fatalf("fill duplicated: %s %v", fills, err)
	}
}

func TestProtectCancelFailureBlocksNewOrder(t *testing.T) {
	for _, tc := range []struct {
		name              string
		buy, cancelBefore bool
		held              int
	}{
		{name: "exit with existing protection", held: 100},
		{name: "new buy with orphaned protection", buy: true},
		{name: "addition after unconfirmed cancel", buy: true, held: 100, cancelBefore: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &cancelStateBroker{cancelErr: errors.New("cancel timeout")}
			e := recoveryEngine(t, "", b, nil)
			e.ledger["A"] = &ledgerPos{qty: tc.held, avg: 100}
			protectOrder(e, "A")
			if tc.cancelBefore && e.cancelProtects("A", "test cancellation") != 0 {
				t.Fatal("cancellation appeared confirmed")
			}
			if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: tc.buy, Shares: 10, Price: 100}, nil); err == nil {
				t.Fatal("order followed unconfirmed cancel")
			}
			if b.cancels != 1 || b.buys+b.sells != 0 || len(e.Orders()) != 1 || e.Orders()[0].Status != statusWorking {
				t.Fatal("new order submitted or protection forgotten")
			}
		})
	}
}

func TestQuickSellStopsAfterCancellationError(t *testing.T) {
	b := &cancelStateBroker{cancelErr: errors.New("cancel timeout")}
	e := recoveryEngine(t, "", b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, avg: 100}
	addWorking(e, "exit", "A", false, 10, 100)
	d := &dashboard{eng: e, br: &broker.Tinkoff{}}
	ref := positionReferenceForTest(t, e, "A", time.Now())
	if err := d.handleQuickSell(context.Background(), []byte(`{"ticker":"A","qty":10,"positionRef":"`+ref+`"}`)); err == nil || b.cancels != 1 || e.pending[0].Status != statusWorking {
		t.Fatalf("quick sell continued after failed cancel: %v", err)
	}
	if b.sells != 0 {
		t.Fatal("quick sell reached broker")
	}
}

func TestCancellationFullFillPreservesTerminalStatus(t *testing.T) {
	b := &cancelStateBroker{state: &broker.OrderState{Status: broker.StatusFilled, FilledShares: 100, Price: 101}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.ledger["A"] = &ledgerPos{qty: 100, avg: 100}
	p := protectOrder(e, "A")
	if n := e.cancelProtects("A", "test"); n != 1 {
		t.Fatal("cancel not resolved")
	}
	if p.Status != statusFilled || e.ledger["A"].qty != 0 {
		t.Fatalf("full fill mislabeled/lost: status=%s qty=%d", p.Status, e.ledger["A"].qty)
	}
	saved, err := LoadEngineState(e.statePath)
	if err != nil || len(saved.Pending) != 0 || saved.Ledger["A"].Qty != 0 {
		t.Fatalf("resolved protection resurrected in checkpoint: %v", err)
	}
}

func TestCancellationMissingBrokerIDRetainsOrder(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.ledger["A"] = &ledgerPos{qty: 100, avg: 100}
	p := protectOrder(e, "A")
	p.OrderID = ""
	if n := e.cancelProtects("A", "test"); n != 0 || b.cancels != 0 {
		t.Fatal("unknown order was treated as canceled")
	}
	if _, err := e.CancelTicker("A"); err == nil || len(e.Orders()) != 1 {
		t.Fatal("unknown order was removed")
	}
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 100, Price: 100}, nil); err == nil || b.sells != 0 {
		t.Fatalf("order with unknown ID did not block sale: %v", err)
	}
}
