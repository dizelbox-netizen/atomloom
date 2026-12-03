package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
)

func TestOrderVisibilityRetainsOldFillAndFailure(t *testing.T) {
	now := time.Now()
	orders := []*PendingOrder{
		{ID: "old-fill", Created: now.Add(-4 * time.Minute), Updated: now.Add(-3 * time.Minute), Status: statusFilled},
		{ID: "failure", Created: now.Add(-2 * time.Minute), Status: statusError},
		{ID: "active", Created: now.Add(-time.Minute), Status: statusWorking},
	}
	out := recentOrders(orders, now)
	if len(out) != 3 || out[0].ID != "active" || out[2].ID != "old-fill" {
		t.Fatalf("old execution disappeared: %+v", out)
	}
	if orders[0].ID != "old-fill" {
		t.Fatal("presentation mutated engine order slice")
	}
}

func TestOrderVisibilityBoundsOnlyTerminalHistory(t *testing.T) {
	now := time.Now()
	orders := []*PendingOrder{}
	for i := 0; i < 130; i++ {
		orders = append(orders, &PendingOrder{ID: fmt.Sprint(i), Created: now.Add(time.Duration(i) * time.Second), Status: statusFilled})
	}
	for i, status := range []string{statusWorking, statusPartial, statusProposed, "unknown_state"} {
		orders = append(orders, &PendingOrder{ID: "active-" + fmt.Sprint(i), Created: now.Add(-time.Hour), Status: status})
	}
	orders = append(orders, nil)
	out := recentOrders(orders, now)
	if len(out) != 104 || out[0].ID != "129" {
		t.Fatalf("expected latest 100 terminal plus every active/unknown order, got %d", len(out))
	}
	seen := map[string]bool{}
	for _, order := range out {
		seen[order.ID] = true
	}
	for i := 0; i < 4; i++ {
		if !seen["active-"+fmt.Sprint(i)] {
			t.Fatal("active order hidden by history limit", i)
		}
	}
}

func TestOrderVisibilityJournalSortsBeforeLimitIncludesFailure(t *testing.T) {
	base := time.Now()
	entries := []broker.Entry{
		{Ticker: "SBER", Status: statusError, Time: base.Add(3 * time.Minute), Message: "failure"},
		{Ticker: "GAZP", Status: statusFilled, Time: base.Add(time.Minute)},
		{Ticker: "LKOH", Status: statusCanceled, Time: base.Add(2 * time.Minute)},
	}
	out := cleanEvents(entries, 2)
	if len(out) != 2 || out[0].Ticker != "SBER" || out[0].Status != statusError || out[1].Ticker != "LKOH" {
		t.Fatalf("latest failure hidden or cut before sorting: %+v", out)
	}
	if entries[0].Ticker != "SBER" || entries[1].Ticker != "GAZP" {
		t.Fatal("presentation mutated original journal")
	}
	if len(cleanEvents(entries, 0)) != 0 {
		t.Fatal("zero count returned journal")
	}
}

func TestOrderVisibilityAPIKeepsExecutionAndError(t *testing.T) {
	br := &workflowTestBroker{cash: 10000}
	journal := broker.NewJournal("")
	e := newExecutionTestEngine(EngineConfig{}, br, journal, nil, execution.CostModel{}, false)
	old := time.Now().Add(-2 * time.Minute)
	e.pending = []*PendingOrder{{ID: "executed", Ticker: "SBER", Shares: 10, Filled: 10, Created: old, Updated: old, Status: statusFilled}}
	journal.Add(broker.Entry{Ticker: "GAZP", Status: statusError, Time: old, Message: "order refused"})
	d := &dashboard{eng: e, br: br, jn: journal}
	w := httptest.NewRecorder()
	d.apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
	var response ordersResp
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Orders) != 1 || len(response.Recent) != 1 || response.Recent[0].Status != statusError {
		t.Fatal("order API concealed known execution or failure", w.Body.String())
	}
	if br.requests != 0 {
		t.Fatal("read-only diagnostics submitted an order")
	}
}

type orderDisplayBroker struct {
	*snapshotBroker
	reads int
}

func (b *orderDisplayBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	b.reads++
	return b.snapshotBroker.AccountSnapshot()
}

func TestOrderVisibilityAccountReads(t *testing.T) {
	br := &orderDisplayBroker{snapshotBroker: validSnapshotBroker()}
	br.snapshot.Positions = []broker.Position{{Ticker: "A", Qty: 2, AvgPrice: 100}}
	e := recoveryEngine(t, "", br, nil)
	d := &dashboard{br: br, eng: e}
	read := func() ordersResp {
		t.Helper()
		w := httptest.NewRecorder()
		d.apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
		var out ordersResp
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("invalid orders response, HTTP %d", w.Code)
		}
		return out
	}
	for i := 0; i < 12; i++ {
		if rows := read().Orders; rows == nil || len(rows) != 0 {
			t.Fatalf("expected empty order table, got %+v", rows)
		}
	}
	if br.reads != 0 {
		t.Errorf("12 empty order polls read the account %d times", br.reads)
	}
	before := br.reads
	addWorking(e, "fixture", "A", true, 2, 101)
	if rows := read().Orders; br.reads != before+1 || len(rows) != 1 || rows[0].PfAvg != 100 || rows[0].DeltaTotal != 2 {
		t.Fatalf("order display lost current position basis: %+v", rows)
	}
	br.snapshotErr = fmt.Errorf("fixture account unavailable")
	if rows := read().Orders; br.reads != before+2 || len(rows) != 1 || rows[0].PfAvg != 0 || rows[0].DeltaTotal != 0 {
		t.Fatalf("order display reused an earlier position basis: %+v", rows)
	}
}
