package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type singleCancelBroker struct {
	lifetimeEngineBroker
	ids []string
}

func (b *singleCancelBroker) CancelOrderContext(ctx context.Context, id string) error {
	b.ids = append(b.ids, id)
	return b.lifetimeEngineBroker.CancelOrderContext(ctx, id)
}

func TestSingleWorkingOrderCancelUsesSharedFinalFillPath(t *testing.T) {
	for _, tc := range []struct {
		name, brokerStatus, expectedStatus string
		filled                             int
	}{
		{"without_fill", statusCanceled, statusCanceled, 0},
		{"partial_fill", statusCanceled, statusCanceled, 3},
		{"full_fill", statusFilled, statusFilled, 10},
		{"broker_rejected", broker.StatusRejected, statusError, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			filled := tc.filled
			fee := .3
			if filled == 0 {
				fee = 0
			}
			b := &singleCancelBroker{lifetimeEngineBroker: lifetimeEngineBroker{state: &broker.OrderState{Status: tc.brokerStatus, FilledShares: filled, Price: 101, Commission: &fee}}}
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
			addWorking(e, "target", "A", true, 10, 100)
			addWorking(e, "unrelated", "B", false, 2, 100)
			p, other := e.pending[0], e.pending[1]
			ctx, stop := context.WithTimeout(context.Background(), time.Second)
			defer stop()
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/orders/cancel", strings.NewReader(`{"id":"target","brokerOrderId":"bx-target"}`))
			(&dashboard{eng: e}).apiOrderCancelHandler(w, req.WithContext(ctx))
			var outcome struct {
				OK bool
				orderCancelResult
			}
			if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &outcome) != nil ||
				!outcome.OK || outcome.Status != tc.expectedStatus || outcome.RequestedShares != 10 || outcome.FilledShares != filled || outcome.Proposal {
				t.Fatalf("cancellation response did not describe verified outcome: HTTP %d %s", w.Code, w.Body.String())
			}
			if len(b.ids) != 1 || b.ids[0] != "bx-target" || b.contextualState != 1 || p.Status != tc.expectedStatus || p.Filled != filled || other.Status != statusWorking {
				t.Fatal("single cancellation changed wrong order or lost terminal fill", b.ids, p, other)
			}
			if filled > 0 && (e.ledger["A"].qty != filled || e.ledger["A"].commission != fee) {
				t.Fatal("late fill or fee lost")
			}
			if err := e.CancelContext(ctx, "target"); err == nil || len(b.ids) != 1 {
				t.Fatal("repeat cancellation sent another broker request")
			}
			r := recoveryEngine(t, e.statePath, b, nil)
			r.RestoreState()
			if filled > 0 && r.ledger["A"].qty != filled {
				t.Fatal("restart lost late fill")
			}
		})
	}
}

func TestSingleWorkingOrderCancelRetainsUnknownAndUnsent(t *testing.T) {
	for _, unsent := range []bool{false, true} {
		b := &singleCancelBroker{lifetimeEngineBroker: lifetimeEngineBroker{cancelErr: context.DeadlineExceeded}}
		if unsent {
			b.cancelErr = &broker.UnsentCancellationError{Cause: context.DeadlineExceeded}
		}
		e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
		addWorking(e, "target", "A", false, 10, 100)
		if err := e.CancelContext(context.Background(), "target"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		if e.pending[0].Status != statusWorking || e.uncertainTickers["A"] == unsent || b.contextualState != 0 || len(b.ids) != 1 {
			t.Fatal("unknown/unsent cancellation misclassified")
		}
	}
}

func TestSingleWorkingOrderCancelHTTPAndContinuation(t *testing.T) {
	b := &singleCancelBroker{lifetimeEngineBroker: lifetimeEngineBroker{state: &broker.OrderState{Status: statusCanceled}}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	addWorking(e, "target", "A", false, 10, 100)
	e.exitContinuations = map[string]exitContinuation{"A": {ID: "original-exit", Ticker: "A", Remaining: 10, CreatedAt: time.Now(), Reason: "original"}}
	e.pending[0].ExitIntentID = "original-exit"
	d := &dashboard{eng: e}
	w := httptest.NewRecorder()
	d.apiOrderCancelHandler(w, httptest.NewRequest(http.MethodPost, "/api/orders/cancel", strings.NewReader(`{"id":"target","brokerOrderId":"bx-target"}`)))
	if w.Code != 200 || len(b.ids) != 1 || !e.exitContinuations["A"].Suspended {
		t.Fatal(w.Code, w.Body.String(), "owner cancellation resumed automatic exit")
	}
}
