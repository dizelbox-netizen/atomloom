package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
)

type exitContinuationSource struct{ price float64 }

func (s *exitContinuationSource) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	return []moex.Candle{{Begin: time.Now(), Open: s.price, Close: s.price, High: s.price, Low: s.price, Volume: 100}}, nil
}

type exitContinuationBroker struct {
	urgentExitBroker
	terminal      bool
	terminalState *broker.OrderState
	immediate     *broker.Order
	submitErr     error
	onSell        func()
}

func (b *exitContinuationBroker) OrderState(id string) (*broker.OrderState, error) {
	if b.terminal && id == "urgent-1" {
		if b.terminalState != nil {
			s := *b.terminalState
			return &s, nil
		}
		return &broker.OrderState{Status: statusCanceled, FilledShares: 3, Price: 100}, nil
	}
	return b.urgentExitBroker.OrderState(id)
}

func (b *exitContinuationBroker) Sell(ticker string, qty int, price float64) (*broker.Order, error) {
	if b.onSell != nil {
		b.onSell()
	}
	if b.submitErr != nil {
		return nil, b.submitErr
	}
	o, err := b.urgentExitBroker.Sell(ticker, qty, price)
	if err == nil && b.immediate != nil && len(b.submitted) == 1 {
		o.Status, o.FilledShares, o.Price = b.immediate.Status, b.immediate.FilledShares, b.immediate.Price
	}
	return o, err
}

func continuationFixture(t *testing.T, b *exitContinuationBroker) (*Engine, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100, entryTime: time.Now().Add(-time.Hour)}
	e.prevPrice["A"] = 100
	return e, path
}

func TestExitContinuationDurableBeforeSubmission(t *testing.T) {
	b := &exitContinuationBroker{}
	e, path := continuationFixture(t, b)
	b.onSell = func() {
		st, err := LoadEngineState(path)
		if err != nil || st.ExitContinuations["A"].Remaining != 10 || st.ExitContinuations["A"].ID == "" {
			t.Fatalf("broker reached before durable exit intent: %+v %v", st, err)
		}
	}
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10, Reason: "stop"}); err != nil {
		t.Fatal(err)
	}
	b.terminal = true
	e.refreshWorking(context.Background())
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if r.ledger["A"].qty != 7 || r.ExitContinuations()[0].Remaining != 7 || len(r.pending) != 0 {
		t.Fatal("fill and continuation checkpoint diverged")
	}
}

func TestExitContinuationNoProgressSuspends(t *testing.T) {
	for _, status := range []string{statusCanceled, broker.StatusRejected} {
		t.Run(status, func(t *testing.T) {
			b := &exitContinuationBroker{terminalState: &broker.OrderState{Status: status}}
			e, path := continuationFixture(t, b)
			a := Action{Ticker: "A", Shares: 10}
			if err := e.placeAutomatic(context.Background(), a); err != nil {
				t.Fatal(err)
			}
			b.terminal = true
			e.refreshWorking(context.Background())
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if len(r.ExitContinuations()) != 1 || !r.ExitContinuations()[0].Suspended {
				t.Fatal("unproductive retry not durably suspended")
			}
			if acts := r.exitContinuationActions([]Action{a}, map[string]int{"A": 10}); len(acts) != 0 {
				t.Fatal("new signal bypassed suspension", acts)
			}
			if err := r.placeAutomatic(context.Background(), a); err == nil {
				t.Fatal("suspended automatic exit retried")
			}
			if err := r.checkSubmissionRisk(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil, time.Now()); err == nil {
				t.Fatal("entry increased exposure during unresolved exit")
			}
			if len(b.submitted) != 1 {
				t.Fatal("broker retry storm")
			}
		})
	}
}

func TestExitContinuationOwnerClearSurvivesRestart(t *testing.T) {
	b := &exitContinuationBroker{}
	e, path := continuationFixture(t, b)
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.CancelAllWorking(); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if len(r.ExitContinuations()) != 1 || !r.ExitContinuations()[0].Suspended {
		t.Fatal("owner clear lost on restart")
	}
	if len(r.exitContinuationActions(nil, map[string]int{"A": 10})) != 0 {
		t.Fatal("automatic exit recreated cleared orders")
	}
	// Owner can still reduce manually; clearing orders did not liquidate holdings.
	if err := r.place(context.Background(), Action{Ticker: "A", Shares: 10}, nil); err != nil {
		t.Fatal(err)
	}
	if b.sells != 2 {
		t.Fatal("manual resolution was blocked")
	}
}

func TestExitContinuationDoesNotAttachToManualOrPartialExit(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(fmt.Sprint(manual), func(t *testing.T) {
			b := &exitContinuationBroker{}
			e, _ := continuationFixture(t, b)
			var err error
			if manual {
				err = e.place(context.Background(), Action{Ticker: "A", Shares: 10}, nil)
			} else {
				err = e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 3})
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(e.ExitContinuations()) != 0 {
				t.Fatal("limited/manual order acquired automatic continuation")
			}
		})
	}
}

func TestExitContinuationCompletedGenerationCannotCloseNewPosition(t *testing.T) {
	b := &exitContinuationBroker{}
	e, path := continuationFixture(t, b)
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err != nil {
		t.Fatal(err)
	}
	stale := e.exitContinuationActions(nil, map[string]int{"A": 10})[0]
	b.terminal = true
	b.terminalState = &broker.OrderState{Status: statusFilled, FilledShares: 10, Price: 100}
	e.refreshWorking(context.Background())
	if len(e.ExitContinuations()) != 0 {
		t.Fatal("completed intent survived")
	}
	e.applyFill("A", true, 10, 100, 0, "new position", "", nil, time.Now(), true)
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if err := r.placeAutomatic(context.Background(), stale); err == nil {
		t.Fatal("stale exit closed another position")
	}
	if b.sells != 1 || r.ledger["A"].qty != 10 {
		t.Fatal("new position changed")
	}
}

func TestExitContinuationCancelsPendingEntriesBeforeClose(t *testing.T) {
	b := &exitContinuationBroker{}
	b.final = map[string]broker.OrderState{"bx-entry": {FilledShares: 2, Price: 100}, "bx-limit": {FilledShares: 3, Price: 100}}
	e, _ := continuationFixture(t, b)
	addWorking(e, "entry", "A", true, 2, 99)
	addWorking(e, "limit", "A", false, 10, 101)
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err != nil {
		t.Fatal(err)
	}
	// 10 originally held + 2 accepted earlier and filled on cancel - 3 exits = 9.
	if b.cancels != 2 || b.buys != 0 || b.sells != 1 || b.submitted[0].Shares != 9 || e.ExitContinuations()[0].Remaining != 9 {
		t.Fatalf("late entry/exit not reconciled: %+v", b.submitted)
	}
}

func TestExitContinuationBrokerDiscrepancySuspends(t *testing.T) {
	b := &exitContinuationBroker{}
	e, path := continuationFixture(t, b)
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err != nil {
		t.Fatal(err)
	}
	e.reconcile([]broker.Position{{Ticker: "A", Qty: 12, AvgPrice: 100}})
	e.saveState()
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if len(r.ExitContinuations()) != 1 || !r.ExitContinuations()[0].Suspended {
		t.Fatal("unexplained position mutation admitted")
	}
	if len(r.exitContinuationActions(nil, map[string]int{"A": 12})) != 0 {
		t.Fatal("intent retargeted without executions")
	}
}

func TestExitContinuationPersistenceFailurePreventsBrokerMutation(t *testing.T) {
	b := &exitContinuationBroker{}
	e, path := continuationFixture(t, b)
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	addWorking(e, "old", "A", false, 10, 101)
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err == nil {
		t.Fatal("missing durable checkpoint accepted")
	}
	if b.cancels+b.sells != 0 {
		t.Fatal("broker changed before intent checkpoint")
	}
}

func TestExitContinuationSubmissionFailureDoesNotSpin(t *testing.T) {
	b := &exitContinuationBroker{submitErr: errors.New("broker rejected")}
	e, path := continuationFixture(t, b)
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err == nil {
		t.Fatal("rejection accepted")
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if !r.ExitContinuations()[0].Suspended {
		t.Fatal("rejected intent auto retries")
	}
}

func TestExitContinuationConcurrentSubmissionsShareOneIntent(t *testing.T) {
	b := &exitContinuationBroker{}
	e, _ := continuationFixture(t, b)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(e.ExitContinuations()) != 1 || b.sells != 1 {
		t.Fatal("duplicate intent or submission")
	}
}

func TestExitContinuationOrdersAPIDisclosesSuspension(t *testing.T) {
	b := &exitContinuationBroker{}
	e, _ := continuationFixture(t, b)
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.CancelAllWorking(); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{eng: e, br: b}
	w := httptest.NewRecorder()
	d.apiOrdersHandler(w, httptest.NewRequest("GET", "/api/orders", nil))
	var resp ordersResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.ExitContinuations) != 1 || !resp.ExitContinuations[0].Suspended || resp.ExitContinuations[0].Remaining != 10 {
		t.Fatalf("invisible unresolved exit: %+v", resp.ExitContinuations)
	}
}

func TestExitContinuationProtectionCannotReappear(t *testing.T) {
	b := &exitContinuationBroker{}
	e, _ := continuationFixture(t, b)
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.CancelAllWorking(); err != nil {
		t.Fatal(err)
	}
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 10, Price: 101, Protect: true}, nil); err == nil {
		t.Fatal("automatic protection restarted owner-paused exit")
	}
	if b.sells != 1 {
		t.Fatal("unexpected protection submission")
	}
}

func TestExitContinuationImmediateOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, status      string
		filled, remaining int
		paused            bool
	}{
		{"filled", statusFilled, 10, 0, false},
		{"partial canceled", statusCanceled, 3, 7, false},
		{"rejected", broker.StatusRejected, 0, 10, true},
		{"canceled", statusCanceled, 0, 10, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &exitContinuationBroker{immediate: &broker.Order{Status: tc.status, FilledShares: tc.filled, Price: 100}}
			e, path := continuationFixture(t, b)
			if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err != nil {
				t.Fatal(err)
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			got := r.ExitContinuations()
			if tc.remaining == 0 {
				if len(got) != 0 {
					t.Fatal("completed exit retained")
				}
				return
			}
			if len(got) != 1 || got[0].Remaining != tc.remaining || got[0].Suspended != tc.paused {
				t.Fatalf("wrong immediate outcome: %+v", got)
			}
		})
	}
}

func TestExitContinuationCanceledProposalSuspends(t *testing.T) {
	b := &exitContinuationBroker{}
	e, path := continuationFixture(t, b)
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err != nil {
		t.Fatal(err)
	}
	b.terminal = true
	e.refreshWorking(context.Background())
	a := e.exitContinuationActions(nil, map[string]int{"A": 7})[0]
	e.propose(a)
	if err := e.Cancel(e.PendingOrders()[0].ID); err != nil {
		t.Fatal(err)
	}
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	if !r.ExitContinuations()[0].Suspended {
		t.Fatal("owner rejected proposal but exit resumed")
	}
}

func TestExitContinuationInterruptedSubmissionBlocksRestart(t *testing.T) {
	b := &exitContinuationBroker{}
	e, path := continuationFixture(t, b)
	b.onSell = func() { panic("crash after submitting intent") }
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("crash fixture did not fire")
			}
		}()
		_ = e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10})
	}()
	b.onSell = nil
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	a := r.exitContinuationActions(nil, map[string]int{"A": 10})[0]
	if err := r.placeAutomatic(context.Background(), a); err == nil {
		t.Fatal("unknown submission retried on restart")
	}
	if b.sells != 0 {
		t.Fatal("second order sent after uncertain interruption")
	}
}

func TestExitContinuationCorruptCheckpointFailsClosed(t *testing.T) {
	for _, fault := range []string{"missing intent", "wrong remaining", "wrong order identity"} {
		t.Run(fault, func(t *testing.T) {
			b := &exitContinuationBroker{}
			e, path := continuationFixture(t, b)
			if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err != nil {
				t.Fatal(err)
			}
			st, err := LoadEngineState(path)
			if err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "missing intent":
				st.ExitContinuations = nil
			case "wrong remaining":
				in := st.ExitContinuations["A"]
				in.Remaining = 9
				st.ExitContinuations["A"] = in
			case "wrong order identity":
				st.Pending[0].ExitIntentID = "other-generation"
			}
			if err := SaveEngineState(path, *st); err != nil {
				t.Fatal(err)
			}
			r := recoveryEngine(t, path, b, nil)
			r.RestoreState()
			if err := r.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 10}); err == nil {
				t.Fatal("corrupt identity admitted to execution")
			}
			if b.cancels != 0 || b.sells != 1 {
				t.Fatal("corrupt checkpoint caused broker mutation")
			}
		})
	}
}

func TestExitContinuationEODRemainderCoversWholePosition(t *testing.T) {
	b := &exitContinuationBroker{}
	e, _ := continuationFixture(t, b)
	addWorking(e, "partial-close", "A", false, 4, 100)
	e.pending[0].ExecutionType = "market"
	// Four shares already have an exit. EOD is responsible for the entire
	// position even though the planner proposes just the uncovered six.
	if err := e.placeAutomatic(context.Background(), Action{Ticker: "A", Shares: 6, EODExit: true}); err != nil {
		t.Fatal(err)
	}
	if b.cancels != 0 || b.sells != 1 || b.submitted[0].Shares != 6 {
		t.Fatal("EOD duplicated existing reduction")
	}
	if got := e.ExitContinuations(); len(got) != 1 || got[0].Remaining != 10 {
		t.Fatalf("EOD remainder lost full closure intent: %+v", got)
	}
}

func TestExitContinuationSurvivesReboundAndRestart(t *testing.T) {
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprint(restart), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			b := &exitContinuationBroker{}
			b.positions = []broker.Position{{Ticker: "SBER", Qty: 10, AvgPrice: 110}}
			e := recoveryEngine(t, path, b, nil)
			e.ledger["SBER"] = &ledgerPos{qty: 10, opened: 10, avg: 110, entryTime: time.Now().Add(-time.Hour)}
			e.stops["SBER"] = 108
			src := &exitContinuationSource{price: 100}
			cycle := func() {
				e.Cycle(context.Background(), src, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "SBER"}}, 5, 2, 0, 0)
			}
			cycle()
			if len(b.submitted) != 1 || b.submitted[0].Shares != 10 {
				t.Fatalf("fixture did not trigger full stop: %+v", b.submitted)
			}
			b.terminal = true
			b.positions[0].Qty = 7
			src.price = 109 // above the original stop, below the entry/take-profit
			if restart {
				e.refreshWorking(context.Background())
				e.saveState()
				e = recoveryEngine(t, path, b, nil)
				e.RestoreState()
			}
			cycle()
			if e.ledger["SBER"].qty != 7 {
				t.Fatal("partial fill did not reach ledger")
			}
			if len(b.submitted) != 2 || b.submitted[1].Shares != 7 || b.submitted[1].Price != 0 {
				t.Fatalf("triggered stop lost remaining 7 shares after cancellation/rebound: %+v", b.submitted)
			}
		})
	}
}
