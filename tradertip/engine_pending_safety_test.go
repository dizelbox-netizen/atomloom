package main

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/trades"
)

func TestPendingSafetyRecoveryKeepsDistinctProposals(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	for _, ticker := range []string{"SBER", "GAZP"} {
		if err := e.proposeContext(context.Background(), Action{Ticker: ticker, IsBuy: true, Shares: 10, Price: 100}); err != nil {
			t.Fatal(err)
		}
	}
	e.saveState()
	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	for i := 0; i < 2; i++ {
		r.RestoreState()
		got := r.PendingOrders()
		if len(got) != 2 || got[0].Ticker != "SBER" || got[1].Ticker != "GAZP" {
			t.Fatalf("recovery %d lost independent proposals: %+v", i, got)
		}
	}
	if err := r.proposeContext(context.Background(), Action{Ticker: "LKOH", IsBuy: true, Shares: 1, Price: 100}); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, p := range r.PendingOrders() {
		if p.ID == "" || ids[p.ID] {
			t.Fatal("recovery reused a confirmation identity", p.ID)
		}
		ids[p.ID] = true
	}
}

func TestPendingSafetyLegacyWorkingIdentityRestoreIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	st := engineStateJSON{Ledger: map[string]ledgerPosJSON{"A": {Qty: 10, Avg: 100}}, Pending: []pendingOrderJSON{{OrderID: "legacy-broker", Ticker: "A", Shares: 10, Price: 100, Status: statusWorking}}}
	if err := SaveEngineState(path, st); err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	for i := 0; i < 2; i++ {
		e.RestoreState()
		if e.requiresReconciliation() || len(e.Orders()) != 1 {
			t.Fatal("unchanged legacy broker identity created a conflict", i, e.accountingIssues)
		}
	}
}

func TestPendingSafetyRecoveryDoesNotDiscardMalformedWorkingOrder(t *testing.T) {
	for _, kind := range []string{"no-broker-id", "overfilled", "negative-fill", "negative-quantity", "unknown-status", "duplicate-broker-id", "duplicate-proposal-id", "null-row"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			p := pendingOrderJSON{ID: "ord10", OrderID: "broker-A", Ticker: "A", Shares: 10, Price: 100, Status: statusWorking}
			switch kind {
			case "no-broker-id":
				p.OrderID = ""
			case "overfilled":
				p.Filled = 11
			case "negative-fill":
				p.Filled = -1
			case "negative-quantity":
				p.Shares = -1
			case "unknown-status":
				p.Status = "unrecognized"
			case "duplicate-proposal-id":
				p.Status, p.OrderID = statusProposed, ""
			}
			rows := []pendingOrderJSON{p}
			if kind == "duplicate-broker-id" || kind == "duplicate-proposal-id" {
				rows = append(rows, p)
			}
			if err := SaveEngineState(path, engineStateJSON{Pending: rows, Ledger: map[string]ledgerPosJSON{"A": {Qty: 5, Avg: 100}}}); err != nil {
				t.Fatal(err)
			}
			if kind == "null-row" {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var doc map[string]json.RawMessage
				if err := json.Unmarshal(raw, &doc); err != nil {
					t.Fatal(err)
				}
				doc["pending"] = json.RawMessage(`[null]`)
				raw, err = json.Marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(path)
			b := &fakeBroker{}
			e := recoveryEngine(t, path, b, nil)
			e.RestoreState()
			if !e.requiresReconciliation() || e.checkAccountingOrder(Action{Ticker: "NEW", IsBuy: true, Shares: 1, Price: 100}) == nil {
				t.Fatal("malformed checkpoint did not hold new entries")
			}
			if len(e.pending) == 0 {
				t.Fatal("malformed pending evidence disappeared")
			}
			e.refreshWorking(context.Background())
			if e.ledger["A"].qty != 5 || b.buys+b.sells != 0 {
				t.Fatal("corrupt row changed financial facts")
			}
			e.saveState()
			after, _ := os.ReadFile(path)
			if !bytes.Equal(before, after) {
				t.Fatal("corrupt checkpoint was silently rewritten")
			}
		})
	}
}

func TestPendingSafetyNilConsumersFailClosedWithoutPanic(t *testing.T) {
	for _, name := range []string{"orders", "proposals", "working", "prune", "refresh", "protects", "working-sell", "protect-remainder", "ensure-protects", "cancel-protects", "cancel-all", "confirm", "cancel-proposal", "safety", "save", "agent"} {
		t.Run(name, func(t *testing.T) {
			b := &fakeBroker{}
			e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
			e.pending = []*PendingOrder{nil}
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("%s panicked on corrupt pending: %v", name, r)
				}
			}()
			switch name {
			case "orders":
				_ = e.Orders()
			case "proposals":
				_ = e.PendingOrders()
			case "working":
				_ = e.workingFor("A", true)
			case "prune":
				e.pruneOrders(time.Now())
			case "refresh":
				e.refreshWorking(context.Background())
			case "protects":
				_ = e.protectsFor("A")
			case "working-sell":
				_ = e.hasWorkingSell("A")
			case "protect-remainder":
				_, _ = e.protectRemainder("A")
			case "ensure-protects":
				e.maintainPositionProtectsContext(context.Background())
			case "cancel-protects":
				_ = e.cancelProtectsSerialContext(context.Background(), "A", "test")
			case "cancel-all":
				_, _ = e.CancelAllWorkingContext(context.Background())
			case "confirm":
				_ = e.Confirm(context.Background(), "missing")
			case "cancel-proposal":
				_ = e.Cancel("missing")
			case "safety":
				_ = e.checkSubmissionSafety(Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil, time.Now())
			case "save":
				e.saveState()
			case "agent":
				_ = e.AgentOrders()
			}
			if !e.requiresReconciliation() {
				t.Fatal("corruption was hidden without a reconciliation hold")
			}
			if b.buys+b.sells != 0 || len(e.pending) != 1 || e.pending[0] != nil {
				t.Fatal("reader discarded evidence or submitted an order")
			}
		})
	}
}

func TestPendingSafetyOrdersAPIStillReportsInvalidState(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.pending = []*PendingOrder{nil, {ID: "ord1", Ticker: "A", Status: statusProposed, IsBuy: true, Shares: 10, Price: math.NaN()}}
	d := &dashboard{eng: e, br: e.br, jn: e.jn}
	w := httptest.NewRecorder()
	d.apiOrdersHandler(w, httptest.NewRequest("GET", "/api/orders", nil))
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatal("orders API failed to return JSON for corrupt state", err, w.Body.String())
	}
	if !bytes.Contains(doc["orders"], []byte(`"stateIssue"`)) {
		t.Fatal("corrupt row was hidden from the dashboard")
	}
	if string(doc["pending"]) != "[]" {
		t.Fatal("corrupt proposal exposed as actionable", string(doc["pending"]))
	}
}

func TestPendingSafetyOverflowDoesNotBreakOrderEnrichment(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.pending = []*PendingOrder{{ID: "ord1", Ticker: "A", IsBuy: true, Shares: 10, Price: math.MaxFloat64, Status: statusProposed}}
	views := enrichOrders(e.Orders(), []Position{{Ticker: "A", Qty: 1, AvgPrice: 100}}, 0)
	if _, err := json.Marshal(views); err != nil {
		t.Fatal("pending overflow broke account-enriched order JSON", err)
	}
	if len(e.PendingOrders()) != 0 || !e.requiresReconciliation() || len(views) != 1 || views[0].StateIssue == "" {
		t.Fatal("overflow remained actionable or disappeared")
	}
}

func TestPendingSafetyNestedInvalidMetadataDoesNotBreakProposals(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.pending = []*PendingOrder{{ID: "ord1", Ticker: "A", IsBuy: true, Shares: 1, Price: 100, Status: statusProposed, EntryDecision: &trades.EntryDecision{Score: math.NaN()}}}
	d := &dashboard{eng: e, br: e.br, jn: e.jn}
	w := httptest.NewRecorder()
	d.apiOrdersHandler(w, httptest.NewRequest("GET", "/api/orders", nil))
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
		t.Fatal("nested invalid metadata broke orders API", err)
	}
	if string(doc["pending"]) != "[]" || !bytes.Contains(doc["status"], []byte("сверк")) || !e.requiresReconciliation() {
		t.Fatal("first response did not report metadata rejection", w.Body.String())
	}
}

func TestPendingSafetyActualBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_PENDING_BROWSER_NODE"), os.Getenv("TRADERTIP_PENDING_BROWSER_SCRIPT"), os.Getenv("TRADERTIP_PENDING_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated browser required")
	}
	root := t.TempDir()
	b := &workflowTestBroker{cash: 10000}
	e := recoveryEngine(t, filepath.Join(root, "engine.json"), b, nil)
	e.pending = []*PendingOrder{nil, {ID: "ord1", Ticker: "SBER", Status: statusProposed, IsBuy: true, Shares: 10, Price: math.NaN(), Reason: `<img src=x onerror="window.pendingInjection=1">`}}
	source := workflowTestSource{}
	d := &dashboard{eng: e, br: b, jn: e.jn, pf: &Portfolio{Deposit: 10000}, ctx: context.Background(), stocks: []Stock{{Ticker: "SBER"}}, client: source, histClient: source, ind: mandatoryChoiceIndicator{}, interval: 1, history: 2, histCache: map[string]histEntry{}, tuneDataDir: filepath.Join(root, "tune")}
	h := d.handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read only fixture", http.StatusMethodNotAllowed)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, srv.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := cmd.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("pending state browser", err)
	}
	if b.requests != 0 || b.quantity != 0 || b.cash != 10000 || len(e.pending) != 2 || e.pending[0] != nil || !math.IsNaN(e.pending[1].Price) {
		t.Fatal("display changed financial state")
	}
}
