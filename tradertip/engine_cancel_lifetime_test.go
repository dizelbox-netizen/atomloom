package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type lifetimeEngineBroker struct {
	fakeBroker
	legacyCancel, contextualCancel int
	legacyState, contextualState   int
	onCancel                       func()
	state                          *broker.OrderState
	stateErr                       error
	cancelErr                      error
	deadline                       time.Time
}

func (b *lifetimeEngineBroker) CancelOrder(string) error {
	b.legacyCancel++
	if b.onCancel != nil {
		b.onCancel()
	}
	return nil
}
func (b *lifetimeEngineBroker) CancelOrderContext(ctx context.Context, _ string) error {
	b.contextualCancel++
	b.deadline, _ = ctx.Deadline()
	if b.onCancel != nil {
		b.onCancel()
	}
	if b.cancelErr != nil {
		return b.cancelErr
	}
	return ctx.Err()
}
func (b *lifetimeEngineBroker) OrderState(string) (*broker.OrderState, error) {
	b.legacyState++
	return b.state, b.stateErr
}
func (b *lifetimeEngineBroker) OrderStateContext(ctx context.Context, _ string) (*broker.OrderState, error) {
	b.contextualState++
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return b.state, b.stateErr
}

func TestCancelLifetimeEngineUsesCallerContext(t *testing.T) {
	for _, manual := range []bool{false, true} {
		t.Run(map[bool]string{false: "urgent", true: "manual"}[manual], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			wantDeadline, _ := ctx.Deadline()
			b := &lifetimeEngineBroker{onCancel: cancel, state: &broker.OrderState{Status: statusCanceled}}
			e := recoveryEngine(t, path, b, nil)
			e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
			addWorking(e, "competing", "A", manual, 5, 100)
			p := e.pending[0]
			e.saveState()
			var err error
			if manual {
				err = e.ReducePosition(ctx, "A", 5, "long")
			} else {
				e.orderMu.Lock()
				a := Action{Ticker: "A", Shares: 5}
				_, err = e.prepareUrgentExitSerial(ctx, &a, nil)
				e.orderMu.Unlock()
			}
			if !errors.Is(err, context.Canceled) || b.legacyCancel != 0 || b.contextualCancel != 1 || b.legacyState+b.contextualState != 0 || !b.deadline.Equal(wantDeadline) {
				t.Fatalf("caller context lost during cancellation: legacy=%d contextual=%d state=%d/%d err=%v", b.legacyCancel, b.contextualCancel, b.legacyState, b.contextualState, err)
			}
			if p.Status != statusWorking || e.ledger["A"].qty != 10 || !e.uncertainTickers["A"] || b.sells+b.buys != 0 {
				t.Fatal("ambiguous cancel lost pending/hold or submitted a replacement")
			}
			restored := recoveryEngine(t, path, b, nil)
			restored.RestoreState()
			if !restored.uncertainTickers["A"] || len(restored.pending) != 1 || restored.ledger["A"].qty != 10 {
				t.Fatal("restart lost an unconfirmed cancellation")
			}
		})
	}
}

func TestCancelLifetimeEngineFinalStateKeepsCumulativeFillAndFee(t *testing.T) {
	for _, full := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "engine.json")
		fee := .3
		filled, status := 3, statusCanceled
		if full {
			filled, status = 10, statusFilled
		}
		b := &lifetimeEngineBroker{state: &broker.OrderState{Status: status, FilledShares: filled, Price: 101, Commission: &fee}}
		e := recoveryEngine(t, path, b, nil)
		addWorking(e, "buy", "A", true, 10, 100)
		p := e.pending[0]
		if n, err := e.CancelTicker("A"); err != nil || n != 1 {
			t.Fatal(n, err)
		}
		if b.legacyCancel+b.legacyState != 0 || b.contextualCancel != 1 || b.contextualState != 1 || p.Filled != filled || p.Status != status || e.ledger["A"].qty != filled || e.ledger["A"].commission != fee {
			t.Fatal("contextual cancellation lost terminal fill or fee")
		}
		if err := e.refreshFinalFill(p); err != nil || e.ledger["A"].qty != filled || e.ledger["A"].commission != fee {
			t.Fatal("repeated terminal state duplicated accounting", err)
		}
		restored := recoveryEngine(t, path, b, nil)
		restored.RestoreState()
		if restored.ledger["A"].qty != filled || restored.ledger["A"].commission != fee || len(restored.pending) != 0 || len(restored.accountingIssues) != 0 {
			t.Fatal("terminal cancellation accounting changed after restart")
		}
	}
}

func TestCancelLifetimeEngineUnsentRefusalKeepsPendingWithoutUnknown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &lifetimeEngineBroker{cancelErr: &broker.UnsentCancellationError{Cause: context.DeadlineExceeded}}
	e := recoveryEngine(t, path, b, nil)
	addWorking(e, "buy", "A", true, 10, 100)
	if n, err := e.CancelTickerContext(context.Background(), "A"); n != 0 || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("unsent cancellation result changed", n, err)
	}
	if len(e.pending) != 1 || e.pending[0].Status != statusWorking || len(e.accountingIssues) != 0 || b.contextualCancel != 1 || b.contextualState != 0 {
		t.Fatal("unsent cancellation created an unknown fill or removed a working order")
	}
	restored := recoveryEngine(t, path, b, nil)
	restored.RestoreState()
	if len(restored.pending) != 1 || len(restored.accountingIssues) != 0 {
		t.Fatal("restart misclassified an unsent cancellation")
	}
}

func TestCancelLifetimeEngineUnconfirmedStateRetainsPendingAndFills(t *testing.T) {
	for _, partial := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "engine.json")
		b := &lifetimeEngineBroker{stateErr: context.DeadlineExceeded}
		if partial {
			b.stateErr = nil
			b.state = &broker.OrderState{Status: statusPartial, FilledShares: 3, Price: 101}
		}
		e := recoveryEngine(t, path, b, nil)
		addWorking(e, "buy", "A", true, 10, 100)
		if n, err := e.CancelTickerContext(context.Background(), "A"); n != 0 || err == nil || !e.uncertainTickers["A"] || len(e.pending) != 1 {
			t.Fatal("cancel acknowledgement erased an unconfirmed order", n, err)
		}
		restored := recoveryEngine(t, path, b, nil)
		restored.RestoreState()
		if !restored.uncertainTickers["A"] || len(restored.pending) != 1 || partial && (restored.pending[0].Filled != 3 || restored.ledger["A"].qty != 3) {
			t.Fatal("restart lost uncertainty or an observed partial fill")
		}
	}
}

func TestCancelLifetimeEnginePollingUsesOperationContext(t *testing.T) {
	b := &lifetimeEngineBroker{state: &broker.OrderState{Status: statusPartial, FilledShares: 3, Price: 101}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	addWorking(e, "buy", "A", true, 10, 100)
	e.refreshWorking(context.Background())
	if b.contextualState != 1 || b.legacyState != 0 || e.pending[0].Filled != 3 || e.ledger["A"].qty != 3 {
		t.Fatal("polling lost the contextual state or partial fill")
	}
}

func TestCancelLifetimeWebClearPreservesContextAndReportsFailures(t *testing.T) {
	for _, kind := range []string{"success", "partial", "cancelled", "get"} {
		t.Run(kind, func(t *testing.T) {
			b := &lifetimeEngineBroker{state: &broker.OrderState{Status: statusCanceled}}
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
			addWorking(e, "first", "A", true, 10, 100)
			addWorking(e, "second", "B", true, 10, 100)
			b.onCancel = func() {
				if kind == "partial" && b.contextualCancel == 2 {
					b.cancelErr = context.DeadlineExceeded
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			wantDeadline, _ := ctx.Deadline()
			if kind == "cancelled" {
				cancel()
			}
			method := http.MethodPost
			if kind == "get" {
				method = http.MethodGet
			}
			request := httptest.NewRequest(method, "/api/orders/clear", nil).WithContext(ctx)
			w := httptest.NewRecorder()
			(&dashboard{eng: e}).apiOrderClearHandler(w, request)
			if kind == "get" {
				if w.Code != http.StatusMethodNotAllowed || b.contextualCancel != 0 || len(e.pending) != 2 {
					t.Fatal("GET unexpectedly cancelled orders")
				}
				return
			}
			var result struct {
				OK        bool   `json:"ok"`
				Cancelled int    `json:"cancelled"`
				Error     string `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal("clear response is not JSON", err)
			}
			wantCancelled := map[string]int{"success": 2, "partial": 1, "cancelled": 0}[kind]
			if result.Cancelled != wantCancelled || result.OK != (kind == "success") || len(e.pending) != 2-wantCancelled || (w.Code == http.StatusOK) != result.OK || !result.OK && result.Error == "" {
				t.Fatalf("clear concealed an unresolved order: kind=%s status=%d body=%s pending=%d", kind, w.Code, w.Body.String(), len(e.pending))
			}
			if kind != "cancelled" && !b.deadline.Equal(wantDeadline) {
				t.Fatal("HTTP operation context was lost")
			}
		})
	}
}
