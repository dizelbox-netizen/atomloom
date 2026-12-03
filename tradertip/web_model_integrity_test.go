package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"tradertip/internal/model"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func TestModelRebuildUsesSelectedAccountOnly(t *testing.T) {
	account, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pooled, err := trades.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tr := trades.Trade{ID: "selected", Ticker: "SBER", EntryTime: "2026-09-01T10:00:00+03:00", ExitTime: "2026-09-01T12:00:00+03:00",
		ContextSource: "snapshot", CommissionSource: "broker", Qty: 100, EntryPrice: 100, ExitPrice: 101, Win: true, Ind: make([]float64, 14), EntryStrats: make([]float64, strategy.NStrategies), PnL: 100, PnLPct: 1}
	tr = syntheticRecordedTradeDecision(t, tr)
	if err := account.Add(tr); err != nil {
		t.Fatal(err)
	}
	tr.ID, tr.Ticker, tr.PnL, tr.PnLPct = "another-account", "GAZP", -10000, -10
	tr.Qty, tr.ExitPrice, tr.Win = 1000, 90, false
	tr = syntheticRecordedTradeDecision(t, tr)
	if err := pooled.Add(tr); err != nil {
		t.Fatal(err)
	}
	an, _ := model.NewAnalyzer("")
	d := &dashboard{tr: account, allTr: pooled, modelAn: an}
	w := httptest.NewRecorder()
	d.apiModelLearnHandler(w, httptest.NewRequest(http.MethodPost, "/api/model/learn", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	var response struct {
		OK   bool
		Info model.Info
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.OK || response.Info.Trades != 1 || response.Info.Global.EV != 1 || response.Info.ByTicker[0].Ticker != "SBER" {
		t.Fatalf("pooled account contaminated training: %+v", response)
	}
	// No selected store must fail closed even when a pooled store exists.
	d.tr = nil
	w = httptest.NewRecorder()
	d.apiModelLearnHandler(w, httptest.NewRequest(http.MethodPost, "/api/model/learn", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing account store silently fell back to pooled history: %d", w.Code)
	}
}

func TestModelRebuildCannotBeTriggeredByGET(t *testing.T) {
	w := httptest.NewRecorder()
	(&dashboard{}).apiModelLearnHandler(w, httptest.NewRequest(http.MethodGet, "/api/model/learn", nil))
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("unsafe method accepted: %d", w.Code)
	}
}

func TestPortfolioResponseAlwaysSpecifiesExecutionEnvironment(t *testing.T) {
	for _, env := range []portfolioResp{{}, {Live: true, Sandbox: true}, {Live: true}} {
		data, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		var result map[string]json.RawMessage
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		if result["live"] == nil || result["sandbox"] == nil {
			t.Fatalf("missing mode flags are indistinguishable from unknown state: %s", data)
		}
	}
}
