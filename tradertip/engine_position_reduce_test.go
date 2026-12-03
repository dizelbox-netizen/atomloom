package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/broker"
)

func manualReduceFixture(t *testing.T, held int, b broker.Broker) *Engine {
	t.Helper()
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
	e.ledger["A"] = &ledgerPos{qty: held, opened: held, avg: 100}
	e.prevPrice["A"] = 100
	return e
}

func TestPositionReduceLongAndInheritedShort(t *testing.T) {
	for _, side := range []string{"long", "short"} {
		t.Run(side, func(t *testing.T) {
			b := &fakeBroker{}
			held := 10
			if side == "short" {
				held = -10
			}
			e := manualReduceFixture(t, held, b)
			if err := e.ReducePosition(context.Background(), "A", 4, side); err != nil {
				t.Fatal(err)
			}
			want := 6
			if side == "short" {
				want = -6
			}
			if e.ledger["A"].qty != want || b.buys+b.sells != 1 || (side == "short" && b.buys != 1) || (side == "long" && b.sells != 1) || e.ShortEnabled() {
				t.Fatal("wrong reduction or enabled short entries", e.ledger["A"].qty, b.buys, b.sells)
			}
			st, err := LoadEngineState(e.statePath)
			if err != nil || st.Ledger["A"].Qty != want || len(e.ExitContinuations()) != 0 {
				t.Fatal("manual reduction not checkpointed or acquired automatic policy", err)
			}
		})
	}
}

func TestPositionReduceInvalidOrStaleRequestHasNoSideEffects(t *testing.T) {
	for _, tc := range []struct {
		name, ticker, side string
		held, qty          int
	}{
		{"flat", "A", "long", 0, 1},
		{"stale long", "A", "long", -10, 1},
		{"stale short", "A", "short", 10, 1},
		{"oversize long", "A", "long", 10, 11},
		{"oversize short", "A", "short", -10, 11},
		{"missing side", "A", "", 10, 1},
		{"wrong side", "A", "sell", 10, 1},
		{"negative", "A", "short", -10, -10},
		{"zero", "A", "long", 10, 0},
		{"missing ticker", "", "long", 10, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &urgentExitBroker{}
			e := manualReduceFixture(t, tc.held, b)
			addWorking(e, "protection", "A", false, 10, 110)
			if err := e.ReducePosition(context.Background(), tc.ticker, tc.qty, tc.side); err == nil {
				t.Fatal("invalid or stale reduction accepted")
			}
			if b.buys+b.sells+b.cancels != 0 || e.ledger["A"].qty != tc.held || e.pending[0].Status != statusWorking {
				t.Fatal("invalid request changed position/protection")
			}
		})
	}
}

func TestPositionReduceRejectsNonLotWithoutCancel(t *testing.T) {
	b := &lotBroker{}
	e := manualReduceFixture(t, -20, b)
	if err := e.ReducePosition(context.Background(), "A", 3, "short"); err == nil || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("non-lot reduction accepted", err)
	}
}

func TestPositionReduceCoverCancelsLateLimitAndUsesRemaining(t *testing.T) {
	b := &urgentExitBroker{final: map[string]broker.OrderState{"bx-old": {FilledShares: 3, Price: 100}}}
	e := manualReduceFixture(t, -10, b)
	addWorking(e, "old", "A", true, 10, 100)
	if err := e.ReducePosition(context.Background(), "A", 5, "short"); err != nil {
		t.Fatal(err)
	}
	if b.cancels != 1 || len(b.submitted) != 1 || !b.submitted[0].IsBuy || b.submitted[0].Shares != 2 || b.submitted[0].Price != 0 || e.ledger["A"].qty != -7 {
		t.Fatal("late cover fill duplicated or market changed to limit", b.submitted)
	}
}

func TestPositionReduceCancelsOppositeEntryButDoesNotEnlargeRequest(t *testing.T) {
	b := &urgentExitBroker{final: map[string]broker.OrderState{"bx-entry": {FilledShares: 3, Price: 100}}}
	e := manualReduceFixture(t, 10, b)
	addWorking(e, "entry", "A", true, 5, 100)
	if err := e.ReducePosition(context.Background(), "A", 5, "long"); err != nil {
		t.Fatal(err)
	}
	if b.cancels != 1 || e.ledger["A"].qty != 13 || len(b.submitted) != 1 || b.submitted[0].Shares != 5 || b.submitted[0].IsBuy {
		t.Fatal("entry was left working or bounded reduction enlarged", b.submitted)
	}
}

func TestPositionReduceUncertainCancelSurvivesRestart(t *testing.T) {
	b := &urgentExitBroker{cancelErr: errors.New("timeout")}
	e := manualReduceFixture(t, -10, b)
	addWorking(e, "old", "A", true, 10, 100)
	if err := e.ReducePosition(context.Background(), "A", 10, "short"); err == nil || b.buys != 0 {
		t.Fatal("unconfirmed cancellation followed by cover")
	}
	r := recoveryEngine(t, e.statePath, b, nil)
	r.RestoreState()
	if err := r.ReducePosition(context.Background(), "A", 10, "short"); err == nil || b.buys != 0 || b.cancels != 1 {
		t.Fatal("restart bypassed uncertain cancel", err)
	}
}

func TestPositionReduceConcurrentCoversCannotDuplicate(t *testing.T) {
	b := &urgentExitBroker{}
	e := manualReduceFixture(t, -10, b)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = e.ReducePosition(context.Background(), "A", 10, "short")
		}()
	}
	wg.Wait()
	if b.buys != 1 || b.sells != 0 || b.cancels != 0 {
		t.Fatal("concurrent close duplicated or churned working market")
	}
	r := recoveryEngine(t, e.statePath, b, nil)
	r.RestoreState()
	if err := r.ReducePosition(context.Background(), "A", 10, "short"); err == nil || b.buys != 1 {
		t.Fatal("restart duplicated working market cover")
	}
}

func TestPositionReduceCanceledContextPreservesOrders(t *testing.T) {
	b := &urgentExitBroker{}
	e := manualReduceFixture(t, -10, b)
	addWorking(e, "entry", "A", false, 10, 100)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := e.ReducePosition(ctx, "A", 10, "short"); !errors.Is(err, context.Canceled) || b.cancels+b.buys+b.sells != 0 {
		t.Fatal("canceled context mutated broker orders", err)
	}
}

func TestPositionReduceCompletedRowCannotBecomeEntry(t *testing.T) {
	b := &fakeBroker{}
	e := manualReduceFixture(t, -10, b)
	if err := e.ReducePosition(context.Background(), "A", 10, "short"); err != nil {
		t.Fatal(err)
	}
	if err := e.ReducePosition(context.Background(), "A", 10, "short"); err == nil || e.ledger["A"].qty != 0 || b.buys != 1 || b.sells != 0 {
		t.Fatal("completed position row opened a new long", err)
	}
}

func TestPositionReducePartiallyFilledMarketIsNotCanceledOrRepeated(t *testing.T) {
	b := &urgentExitBroker{}
	e := manualReduceFixture(t, -7, b)
	addWorking(e, "cover", "A", true, 10, 100)
	p := e.pending[0]
	p.Status, p.ExecutionType, p.Filled, p.FilledNotional = statusPartial, "market", 3, 300
	if err := e.ReducePosition(context.Background(), "A", 5, "short"); err == nil || b.cancels+b.buys+b.sells != 0 || p.Filled != 3 {
		t.Fatal("partially filled market churned or duplicated", err)
	}
}

func TestPositionReduceAccountingHoldPreservesProtection(t *testing.T) {
	b := &urgentExitBroker{}
	e := manualReduceFixture(t, -10, b)
	addWorking(e, "cover", "A", true, 10, 100)
	e.mu.Lock()
	e.uncertainExecutionLocked("A", "unresolved previous submission")
	e.mu.Unlock()
	if err := e.ReducePosition(context.Background(), "A", 5, "short"); err == nil || b.cancels+b.buys+b.sells != 0 || e.pending[0].Status != statusWorking {
		t.Fatal("accounting hold bypassed or protection canceled", err)
	}
}

func TestPositionReducePreservesBrokerOrderAndPositionChecks(t *testing.T) {
	for _, problem := range []string{"unavailable orders", "external order", "position mismatch"} {
		t.Run(problem, func(t *testing.T) {
			e, b, _ := exitPreflightFixture(t)
			b.positions[0].Qty = -10
			e.ledger["A"].qty = -10
			switch problem {
			case "unavailable orders":
				b.workingErr = errors.New("offline")
			case "external order":
				b.working = []broker.Order{{ID: "external", Ticker: "A", IsBuy: true, Shares: 10, Price: 100, Status: broker.StatusWorking}}
			case "position mismatch":
				b.positions[0].Qty = -5
			}
			if err := e.ReducePosition(context.Background(), "A", 10, "short"); err == nil || b.buys+b.sells+b.cancels != 0 {
				t.Fatal("manual cover bypassed broker verification", err)
			}
		})
	}
}

func TestPositionReduceWebExplicitSideAndNoLocalExecution(t *testing.T) {
	b := &fakeBroker{}
	e := manualReduceFixture(t, -10, b)
	d := &dashboard{br: &broker.Tinkoff{}, eng: e}
	// Tinkoff is only a disconnected marker for the existing web-mode gate.
	// All order and account access in this test is through the fake engine.
	ref := positionReferenceForTest(t, e, "A", time.Now())
	if err := d.handleReducePosition(context.Background(), []byte(`{"ticker":"A","qty":4,"side":"short","positionRef":"`+ref+`"}`)); err != nil || b.buys != 1 || e.ledger["A"].qty != -6 {
		t.Fatal("web did not cover existing short", err)
	}
	for _, body := range []string{`{`, `{"ticker":"A","qty":2}`, `{"ticker":"A","qty":2,"side":"long"}`, `{"ticker":"A","qty":-2,"side":"short"}`} {
		if err := d.handleReducePosition(context.Background(), []byte(body)); err == nil || b.buys != 1 || b.sells != 0 {
			t.Fatal("web accepted ambiguous request", err)
		}
	}
	if err := (&dashboard{}).handleReducePosition(context.Background(), []byte(`{"ticker":"A","qty":1,"side":"short"}`)); err == nil || !strings.Contains(err.Error(), "не подключён") {
		t.Fatal("local execution restored", err)
	}
	if err := (&dashboard{br: &broker.Tinkoff{}}).handleReducePosition(context.Background(), []byte(`{"ticker":"A","qty":1,"side":"short"}`)); err == nil || !strings.Contains(err.Error(), "движок недоступен") {
		t.Fatal("missing engine accepted", err)
	}
}

func TestPositionReduceHTTPRouteRejectsGETAndDisconnectedPOST(t *testing.T) {
	d := &dashboard{}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/api/positions/reduce", strings.NewReader(`{"ticker":"A","qty":1,"side":"short"}`))
		d.handler().ServeHTTP(w, r)
		want := http.StatusMethodNotAllowed
		if method == http.MethodPost {
			want = http.StatusBadRequest
		}
		if w.Code != want {
			t.Fatalf("route %s: %d %s", method, w.Code, w.Body.String())
		}
	}
}
