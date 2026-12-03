package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func cancelledFailureCommand(t *testing.T, e *Engine, phase string) (context.Context, Action, func() error, decisionCorrelation) {
	t.Helper()
	cycle := "11111111-1111-4111-8111-111111111111/1"
	link := decisionCorrelation{CycleID: cycle, ActionID: cycle + "/execution/0"}
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), decisionCorrelationKey{}, link))
	cancel()
	a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
	call := func() error { return e.placeAutomatic(ctx, a) }
	if phase == "proposal" {
		call = func() error { return e.proposeContext(ctx, a) }
	}
	return ctx, a, call, link
}

func TestFailureRecoveryCancelledCommandDoesNotWaitForDiagnostics(t *testing.T) {
	for _, phase := range []string{"placement", "proposal"} {
		t.Run(phase, func(t *testing.T) {
			e, _ := lateFailureFixture(t)
			_, _, call, _ := cancelledFailureCommand(t, e, phase)
			before := e.rk.State()
			done := make(chan error, 1)
			e.rejMu.Lock()
			go func() { done <- call() }()
			timely := false
			var got error
			select {
			case got = <-done:
				timely = true
			case <-time.After(time.Second):
			}
			e.rejMu.Unlock()
			if !timely {
				select {
				case got = <-done:
				case <-time.After(time.Second):
					t.Fatal("command leaked after diagnostic lock release")
				}
			}
			if !errors.Is(got, context.Canceled) {
				t.Fatal("original cancellation changed", got)
			}
			if !timely {
				t.Fatal("cancelled command waited for diagnostic ownership")
			}
			if e.rk.State() != before || e.entryAttempts != 0 || len(e.Orders()) != 0 {
				t.Fatal("cancelled observation changed risk or orders")
			}
			w := httptest.NewRecorder()
			(&dashboard{eng: e}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
			var view map[string]any
			if json.Unmarshal(w.Body.Bytes(), &view) != nil {
				t.Fatal(w.Body.String())
			}
			if view["failureDiagnosticsDropped"] != float64(1) || len(e.Rejections()) != 0 {
				t.Fatal("busy diagnostics were silently lost or delayed", w.Body.String())
			}
		})
	}
}

func TestFailureRecoveryEarlyCancellationKeepsOriginalCorrelation(t *testing.T) {
	for _, phase := range []string{"placement", "proposal"} {
		t.Run(phase, func(t *testing.T) {
			e, _ := lateFailureFixture(t)
			_, _, call, link := cancelledFailureCommand(t, e, phase)
			if err := call(); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			rows := e.Rejections()
			if len(rows) != 1 || rows[0].Code != "operation_cancelled" || rows[0].CycleID != link.CycleID || rows[0].ActionID != link.ActionID || rows[0].Phase != phase {
				t.Fatal("early cancellation lost original identity", rows)
			}
		})
	}
}
