package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"tradertip/internal/broker"
)

func TestOrderIdentityRestartAfterTerminalPruningDoesNotReuseHandle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.mu.Lock()
	first := e.nextPendingIDLocked()
	e.mu.Unlock()
	e.pending = append(e.pending, &PendingOrder{ID: first, Ticker: "A", Shares: 1, Price: 1, Status: statusCanceled})
	if err := e.saveStateSerial(); err != nil {
		t.Fatal(err)
	}
	st, err := LoadEngineState(path)
	if err != nil || len(st.Pending) != 0 {
		t.Fatal("fixture did not prune terminal history", err)
	}
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.RestoreState()
	r.mu.Lock()
	next := r.nextPendingIDLocked()
	r.mu.Unlock()
	if first == next || !strings.HasPrefix(first, "ord1-") || !strings.HasPrefix(next, "ord1-") {
		t.Fatal("same ordinal acquired the same handle across processes", first, next)
	}
	r.observePendingIDLocked("ord20")
	r.observePendingIDLocked("ord30-" + e.positionSigner.prefix)
	if r.nextOrdID != 30 {
		t.Fatal("qualified/legacy checkpoint ordinals no longer readable")
	}
	r.observePendingIDLocked("ord100-malformed")
	if r.nextOrdID != 30 {
		t.Fatal("invalid namespace affected allocator")
	}
}

func TestOrderIdentityUnavailableSignerCannotCreateUsableRequest(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.positionSigner.ready = false
	e.mu.Lock()
	_ = e.nextPendingIDLocked()
	err := e.checkPendingStateLocked()
	e.mu.Unlock()
	if err == nil || len(e.accountingIssues) == 0 {
		t.Fatal("missing runtime identity became a usable handle")
	}
}

func TestOrderIdentityStaleCancelCannotTouchReusedLegacyHandle(t *testing.T) {
	b := &singleCancelBroker{lifetimeEngineBroker: lifetimeEngineBroker{state: &broker.OrderState{Status: statusCanceled}}}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
	addWorking(e, "ord11", "FESH", false, 4, 73.9)
	e.pending[0].OrderID = "new-FESH-broker-id"
	d := &dashboard{eng: e}
	for _, body := range []string{`{"id":"ord11"}`, `{"id":"ord11","brokerOrderId":"old-AFKS-broker-id"}`, `{"id":"ord11","revision":"old-proposal"}`, `{"id":"ord11","brokerOrderId":"new-FESH-broker-id","revision":"ambiguous"}`} {
		w := httptest.NewRecorder()
		d.apiOrderCancelHandler(w, httptest.NewRequest(http.MethodPost, "/api/orders/cancel", strings.NewReader(body)))
		if w.Code != 400 || len(b.ids) != 0 || e.pending[0].Status != statusWorking {
			t.Fatal("stale browser canceled a different order", w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	d.apiOrderCancelHandler(w, httptest.NewRequest(http.MethodPost, "/api/orders/cancel", strings.NewReader(`{"id":"ord11","brokerOrderId":"new-FESH-broker-id"}`)))
	if w.Code != 200 || len(b.ids) != 1 || b.ids[0] != "new-FESH-broker-id" {
		t.Fatal(w.Code, w.Body.String(), b.ids)
	}
}

func TestOrderIdentityProposalCancellationRequiresCurrentRevision(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "state.json"), b, nil)
	e.propose(Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, Reason: "synthetic observation"})
	p := e.pending[0]
	old := proposalRevision(p)
	p.Price = 101
	d := &dashboard{eng: e}
	w := httptest.NewRecorder()
	d.apiOrderCancelHandler(w, httptest.NewRequest(http.MethodPost, "/api/orders/cancel", strings.NewReader(`{"id":"`+p.ID+`","revision":"`+old+`"}`)))
	if w.Code != 400 || p.Status != statusProposed || b.cancels != 0 {
		t.Fatal("stale proposal revision changed state", w.Code)
	}
	w = httptest.NewRecorder()
	d.apiOrderCancelHandler(w, httptest.NewRequest(http.MethodPost, "/api/orders/cancel", strings.NewReader(`{"id":"`+p.ID+`","revision":"`+proposalRevision(p)+`"}`)))
	var outcome struct {
		OK bool
		orderCancelResult
	}
	if w.Code != 200 || p.Status != statusCanceled || b.cancels != 0 || json.Unmarshal(w.Body.Bytes(), &outcome) != nil ||
		!outcome.OK || !outcome.Proposal || outcome.Status != statusCanceled || outcome.RequestedShares != 10 || outcome.FilledShares != 0 {
		t.Fatal(w.Code, w.Body.String())
	}
}
