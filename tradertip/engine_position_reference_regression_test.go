package main

// Uses only pre-fix APIs so the same file reproduces the defects in the frozen
// source-before archive. Every broker is a local fake with no network client.
import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
)

func positionReferenceRegressionReopen(e *Engine) {
	e.fillMu.Lock()
	e.applyFillSerial("A", false, 10, 100, 0, "fixture close", "", nil, time.Now(), false, "broker")
	e.applyFillSerial("A", true, 10, 100, 0, "fixture reopen", "", nil, time.Now(), false, "broker")
	e.fillMu.Unlock()
}

func TestPositionReferenceRegressionOldProposalCannotCloseNewLife(t *testing.T) {
	b := &fakeBroker{}
	e := manualReduceFixture(t, 10, b)
	e.propose(Action{Ticker: "A", Shares: 4, Price: 100})
	id := e.PendingOrders()[0].ID
	positionReferenceRegressionReopen(e)
	if err := e.Confirm(context.Background(), id); err == nil || b.sells != 0 || e.ledger["A"].qty != 10 {
		t.Fatal("old proposal sold a newly reopened position")
	}
}

func TestPositionReferenceRegressionNewLifeNeedsNewProposalID(t *testing.T) {
	b := &fakeBroker{}
	e := manualReduceFixture(t, 10, b)
	e.propose(Action{Ticker: "A", Shares: 4, Price: 100})
	id := e.PendingOrders()[0].ID
	positionReferenceRegressionReopen(e)
	e.propose(Action{Ticker: "A", Shares: 5, Price: 100})
	if e.PendingOrders()[0].ID == id {
		t.Fatal("new position reused an old confirmation ID")
	}
	if err := e.Confirm(context.Background(), id); err == nil || b.sells != 0 {
		t.Fatal("old ID executed a new proposal")
	}
}

func TestPositionReferenceRegressionQuickSellPreservesProtectionWithoutObservation(t *testing.T) {
	b := &urgentExitBroker{}
	e := manualReduceFixture(t, 10, b)
	addWorking(e, "protect", "A", false, 10, 110)
	d := &dashboard{eng: e, br: &broker.Tinkoff{}, ctx: context.Background()}
	if err := d.handleQuickSell(context.Background(), []byte(`{"ticker":"A","qty":4}`)); err == nil || b.cancels+b.sells != 0 || e.pending[0].Status != statusWorking {
		t.Fatal("quick sell canceled protection without an observed position")
	}
}

func TestPositionReferenceRegressionHTTPConfirmNeedsShownRevision(t *testing.T) {
	b := &fakeBroker{}
	e := manualReduceFixture(t, 10, b)
	e.propose(Action{Ticker: "A", Shares: 4, Price: 100})
	d := &dashboard{eng: e, ctx: context.Background()}
	w := httptest.NewRecorder()
	d.handleOrderAction(w, httptest.NewRequest(http.MethodPost, "/api/orders/confirm", strings.NewReader(`{"id":"`+e.PendingOrders()[0].ID+`"}`)), false)
	if w.Code != 400 || b.sells != 0 {
		t.Fatal("HTTP confirmed a proposal without its shown revision")
	}
}
