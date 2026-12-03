package main

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

func TestAgentPrecheckConfiguredMinimumMatchesExecution(t *testing.T) {
	for _, mode := range []string{"below", "one_share_below", "exact", "budget_below", "budget_exact", "disabled", "nan", "infinite", "negative", "reduction"} {
		t.Run(mode, func(t *testing.T) {
			minimum := 1000.0
			b := &agentPrecheckBroker{fakeBroker: fakeBroker{balance: 10000}, lot: 1}
			cfg := risk.DefaultConfig()
			cfg.TradeOnGap = true
			rk := risk.New(cfg)
			rk.Update(100000, time.Now())
			request := map[string]any{"ticker": "A", "side": "buy", "qty": 10}
			allow := mode == "exact" || mode == "budget_exact" || mode == "disabled" || mode == "reduction"
			switch mode {
			case "below":
				request["qty"] = 1
			case "one_share_below":
				request["qty"] = 9
			case "budget_below":
				delete(request, "qty")
				request["budget"] = 999.99
			case "budget_exact":
				delete(request, "qty")
				request["budget"] = 1000
			case "disabled":
				minimum = 0
				request["qty"] = 1
			case "nan":
				minimum = math.NaN()
			case "infinite":
				minimum = math.Inf(1)
			case "negative":
				minimum = -1
			case "reduction":
				request["side"] = "sell"
				request["qty"] = 1
				b.positions = []broker.Position{{Ticker: "A", Qty: 20, AvgPrice: 100}}
			}
			e := NewEngine(EngineConfig{MinPositionValue: minimum}, b, nil, rk, execution.CostModel{}, false)
			if mode == "reduction" {
				e.ledger["A"] = &ledgerPos{qty: 20, avg: 100}
				e.agentOwned["A"] = true
			}
			d := &dashboard{eng: e, br: b, quotes: []Quote{{Ticker: "A", Price: 100}}}
			before := rk.State()
			raw, _ := json.Marshal(request)
			value, err := d.agentPrecheckBody(context.Background(), raw)
			if err != nil {
				t.Fatal(err)
			}
			out := value.(map[string]any)
			if out["ok"] != allow {
				t.Fatalf("advice contradicts configured minimum: %+v", out)
			}
			if !allow && len(out["reasons"].([]string)) == 0 {
				t.Fatal("minimum refusal unexplained")
			}
			if b.buys+b.sells+b.cancels != 0 || rk.State() != before {
				t.Fatal("minimum preview mutated execution or risk")
			}
		})
	}
}

func TestAgentPrecheckPublishesFiniteMinimumWithoutBlockingReduction(t *testing.T) {
	for _, minimum := range []float64{0, 1000, -1, math.NaN(), math.Inf(1)} {
		b := &agentPrecheckBroker{fakeBroker: fakeBroker{balance: 10000, positions: []broker.Position{{Ticker: "A", Qty: 20, AvgPrice: 100}}}, lot: 1}
		e := NewEngine(EngineConfig{MinPositionValue: minimum}, b, nil, risk.New(risk.Config{TradeOnGap: true}), execution.CostModel{}, false)
		e.ledger["A"] = &ledgerPos{qty: 20, avg: 100}
		e.agentOwned["A"] = true
		d := &dashboard{br: b, eng: e, quotes: []Quote{{Ticker: "A", Price: 100}}}
		value, err := d.agentPrecheckBody(context.Background(), []byte(`{"ticker":"A","side":"sell","qty":1}`))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal("invalid minimum corrupted JSON transport", err)
		}
		var result struct {
			OK      bool     `json:"ok"`
			Minimum *float64 `json:"entryMinimumValueRUB"`
		}
		if json.Unmarshal(raw, &result) != nil || !result.OK {
			t.Fatal("entry minimum blocked verified reduction", string(raw))
		}
		valid := minimum >= 0 && !math.IsNaN(minimum) && !math.IsInf(minimum, 0)
		if valid != (result.Minimum != nil) || valid && *result.Minimum != minimum {
			t.Fatal("zero/unknown minimum confused", string(raw))
		}
	}
}
