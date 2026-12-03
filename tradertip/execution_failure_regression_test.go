package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"tradertip/internal/risk"
)

func lateFailureFixture(t *testing.T) (*Engine, Action) {
	t.Helper()
	at := time.Now()
	e := noTradeParityEngine(t, at, 0)
	cfg := risk.DefaultConfig()
	cfg.TradeOnGap = true
	e.rk = risk.New(cfg)
	e.rk.Update(10000, at)
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, at)
	return e, a
}

func TestLateExecutionFailureActualAutomaticReachesAPI(t *testing.T) {
	e, a := lateFailureFixture(t)
	cycle := "11111111-1111-4111-8111-111111111111/1"
	link := decisionCorrelation{CycleID: cycle, ActionID: cycle + "/execution/0"}
	ctx := context.WithValue(context.Background(), decisionCorrelationKey{}, link)
	err := e.placeAutomatic(ctx, a)
	if err == nil || !strings.Contains(err.Error(), "synthetic no-buy interval") {
		t.Fatal("invalid refusal control", err)
	}
	w := httptest.NewRecorder()
	(&dashboard{eng: e}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
	var view struct {
		Rejects []map[string]any `json:"rejects"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(view.Rejects) != 1 {
		t.Fatal("late automatic refusal absent from orders diagnostics", w.Body.String())
	}
	row := view.Rejects[0]
	if row["code"] != "historical_regime" || row["phase"] != "placement" || row["cycleID"] != link.CycleID || row["actionID"] != link.ActionID {
		t.Fatal("late refusal lost cause or original action", row)
	}
	if strings.Contains(w.Body.String(), "synthetic no-buy interval") || len(e.Orders()) != 0 {
		t.Fatal("raw source detail leaked or an unsent refusal became an order", w.Body.String())
	}
}

func TestLateExecutionFailureDurableReturnRetainsCause(t *testing.T) {
	e, a := lateFailureFixture(t)
	j, path := testDecisionJournal(t)
	c := &decisionCycleAudit{journal: j, id: j.cycleID()}
	if err := j.write(decisionAuditRecord{Cycle: c.id, Stage: "capture_error", ActionIndex: -1, Outcome: "synthetic_capture_unavailable"}); err != nil {
		t.Fatal(err)
	}
	c.stage("after_rebalance", []Action{a})
	c.stage("execution_candidates", []Action{a})
	if err := c.place(context.Background(), e, 0, a); err == nil {
		t.Fatal("veto did not refuse")
	}
	c.end()
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readDecisionAudit(bytes.NewReader(raw), 2<<20); err != nil {
		t.Fatal(err)
	}
	var failure map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		var record map[string]any
		if json.Unmarshal(line, &record) != nil {
			t.Fatal("invalid recorded JSON")
		}
		if record["Outcome"] == "placement_returned_error" {
			failure, _ = record["Failure"].(map[string]any)
		}
	}
	if failure["Code"] != "historical_regime" || failure["Version"] != float64(1) {
		t.Fatal("durable placement error lost safe reason", string(raw))
	}
	if strings.Contains(string(raw), "synthetic no-buy interval") {
		t.Fatal("private source detail written to audit")
	}
	// This intentionally records capture_error, so it cannot claim complete
	// decision evidence or a verified runtime chain; only the actual return is tested.
}
