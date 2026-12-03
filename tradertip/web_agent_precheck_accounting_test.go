package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

func TestAgentPrecheckAccountsForIndependentHoldWithoutMutation(t *testing.T) {
	for _, mode := range []string{"clear_entry", "global_financial", "symbol_financial", "other_symbol_financial", "global_uncertainty", "symbol_uncertainty", "other_symbol_uncertainty", "financial_reduction", "financial_cover", "uncertain_reduction", "uncertain_cover", "blocked_checkpoint"} {
		t.Run(mode, func(t *testing.T) {
			b := &agentPrecheckBroker{fakeBroker: fakeBroker{balance: 1000}, lot: 10}
			cfg := risk.DefaultConfig()
			cfg.TradeOnGap = true
			rk := risk.New(cfg)
			rk.Update(100000, time.Now())
			e := NewEngine(EngineConfig{}, b, nil, rk, execution.CostModel{}, false)
			d := &dashboard{br: b, eng: e, quotes: []Quote{{Ticker: "SBER", Price: 100}}}
			side := "buy"
			e.accountingIssues = map[string]string{}
			e.uncertainTickers = map[string]bool{}
			switch mode {
			case "global_financial", "financial_reduction", "financial_cover", "uncertain_reduction", "uncertain_cover":
				e.accountingIssues["*"] = "private financial evidence"
			case "symbol_financial":
				e.accountingIssues["SBER"] = "private financial evidence"
			case "other_symbol_financial":
				e.accountingIssues["OTHER"] = "private financial evidence"
			case "global_uncertainty":
				e.uncertainTickers["*"] = true
			case "symbol_uncertainty":
				e.uncertainTickers["SBER"] = true
			case "other_symbol_uncertainty":
				e.uncertainTickers["OTHER"] = true
			case "blocked_checkpoint":
				e.fillCheckpoint.blocked = true
			}
			if mode == "financial_reduction" || mode == "financial_cover" || mode == "uncertain_reduction" || mode == "uncertain_cover" {
				side = "sell"
				b.positions = []broker.Position{{Ticker: "SBER", Qty: 20, AvgPrice: 100}}
				e.ledger["SBER"] = &ledgerPos{qty: 20, avg: 100}
				e.agentOwned["SBER"] = true
				if mode == "financial_cover" || mode == "uncertain_cover" {
					side = "buy"
					b.positions[0].Qty = -20
					e.ledger["SBER"].qty = -20
				}
				if mode == "uncertain_reduction" || mode == "uncertain_cover" {
					e.uncertainTickers["SBER"] = true
				}
			}
			beforeIssues, _ := json.Marshal(e.accountingIssues)
			beforeUncertain, _ := json.Marshal(e.uncertainTickers)
			beforeRisk := rk.State()
			held, avg := e.PositionOf("SBER")
			body, _ := json.Marshal(map[string]any{"ticker": "SBER", "side": side, "qty": 10})
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/api/agent/precheck", strings.NewReader(string(body)))
			wrapBodyPost(d.agentPrecheckBody)(w, r)
			var out struct {
				OK         bool     `json:"ok"`
				Qty        int      `json:"suggestedQty"`
				Reasons    []string `json:"reasons"`
				ReadOnly   bool     `json:"readOnly"`
				Authorized bool     `json:"executionAuthorized"`
				Decision   string   `json:"accountingDecision"`
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
				t.Fatal("precheck unavailable", w.Code, w.Body.String())
			}
			allow := mode == "clear_entry" || mode == "other_symbol_uncertainty" || mode == "financial_reduction" || mode == "financial_cover"
			if out.OK != allow || out.Qty != 10 || !allow && len(out.Reasons) == 0 {
				t.Fatalf("advice contradicts independent hold: %+v", out)
			}
			if !out.ReadOnly || out.Authorized || out.Decision == "" || out.Decision == "not_checked" {
				t.Fatal("advisory accounting evidence unavailable or gained execution authority", out)
			}
			if strings.Contains(w.Body.String(), "private financial evidence") {
				t.Fatal("private restriction content escaped")
			}
			afterIssues, _ := json.Marshal(e.accountingIssues)
			afterUncertain, _ := json.Marshal(e.uncertainTickers)
			q, p := e.PositionOf("SBER")
			if !reflect.DeepEqual(beforeIssues, afterIssues) || !reflect.DeepEqual(beforeUncertain, afterUncertain) || rk.State() != beforeRisk || q != held || p != avg || b.buys+b.sells+b.cancels != 0 {
				t.Fatal("advisory check mutated execution, risk or accounting")
			}
		})
	}
}
