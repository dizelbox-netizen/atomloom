package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
	"tradertip/internal/tune"
)

type agentReductionPreviewBroker struct {
	agentPrecheckBroker
	positionErr, ordersErr      error
	positionCalls, balanceCalls int
	afterQty                    *int
}

func (b *agentReductionPreviewBroker) Positions() ([]broker.Position, error) {
	b.positionCalls++
	if b.positionErr != nil {
		return nil, b.positionErr
	}
	if b.afterQty != nil && b.positionCalls > 1 {
		if *b.afterQty == 0 {
			return []broker.Position{}, nil
		}
		return []broker.Position{{Ticker: "SBER", Qty: *b.afterQty, AvgPrice: 100}}, nil
	}
	return append([]broker.Position(nil), b.positions...), nil
}
func (b *agentReductionPreviewBroker) Balance() (float64, error) {
	b.balanceCalls++
	return b.agentPrecheckBroker.Balance()
}
func (b *agentReductionPreviewBroker) WorkingOrders() ([]broker.Order, error) {
	return append([]broker.Order(nil), b.working...), b.ordersErr
}

func TestAgentPrecheckReductionUsesVerifiedPosition(t *testing.T) {
	for _, kind := range []string{"sell_qty", "sell_budget", "cover_qty", "pending_capacity", "pending_exceeded", "positions_unavailable", "orders_unavailable", "position_changed", "ledger_changed", "ledger_unknown", "not_agent_owned", "oversize", "increasing_buy", "wrong_side", "duplicate_position", "invalid_position", "invalid_orders", "policy_ban"} {
		t.Run(kind, func(t *testing.T) {
			b := &agentReductionPreviewBroker{agentPrecheckBroker: agentPrecheckBroker{fakeBroker: fakeBroker{balance: 0, positions: []broker.Position{{Ticker: "SBER", Qty: 100, AvgPrice: 100}}}, lot: 10, balanceErr: errors.New("synthetic cash service outage")}}
			cfg := risk.DefaultConfig()
			cfg.TradeOnGap = true
			rk := risk.New(cfg)
			rk.Update(100000, time.Now())
			if kind == "sell_qty" || kind == "sell_budget" || kind == "cover_qty" || kind == "pending_capacity" || kind == "increasing_buy" {
				rk.Update(94000, time.Now())
			}
			e := NewEngine(EngineConfig{}, b, nil, rk, execution.CostModel{}, false)
			e.ledger["SBER"] = &ledgerPos{qty: 100, avg: 100}
			e.agentOwned["SBER"] = true
			d := &dashboard{br: b, eng: e, quotes: []Quote{{Ticker: "SBER", Price: 100}}}
			request := map[string]any{"ticker": "SBER", "side": "sell", "qty": 10}
			allowed := kind == "sell_qty" || kind == "sell_budget" || kind == "cover_qty" || kind == "pending_capacity"
			want := 10
			switch kind {
			case "sell_budget":
				delete(request, "qty")
				request["budget"] = 2500
				want = 20
			case "cover_qty":
				b.positions[0].Qty = -100
				e.ledger["SBER"].qty = -100
				request["side"] = "buy"
			case "pending_capacity", "pending_exceeded":
				b.working = []broker.Order{{ID: "reserved", Ticker: "SBER", Shares: 50, Price: 100, Status: broker.StatusWorking}}
				request["qty"] = 40
				want = 40
				if kind == "pending_exceeded" {
					request["qty"] = 60
				}
			case "positions_unavailable":
				b.positionErr = errors.New("synthetic portfolio outage")
			case "orders_unavailable":
				b.ordersErr = errors.New("synthetic order outage")
			case "position_changed":
				q := 0
				b.afterQty = &q
			case "ledger_changed":
				e.ledger["SBER"].qty = 80
			case "ledger_unknown":
				delete(e.ledger, "SBER")
			case "not_agent_owned":
				e.agentOwned["SBER"] = false
			case "oversize":
				request["qty"] = 110
			case "increasing_buy":
				request["side"] = "buy"
			case "wrong_side":
				b.positions[0].Qty = -100
				e.ledger["SBER"].qty = -100
			case "duplicate_position":
				b.positions = append(b.positions, b.positions[0])
			case "invalid_position":
				b.positions[0].AvgPrice = 0
			case "invalid_orders":
				b.working = []broker.Order{{ID: "", Ticker: "SBER", Shares: 10, Price: 100, Status: broker.StatusWorking}}
			case "policy_ban":
				root := t.TempDir()
				if err := os.MkdirAll(filepath.Join(root, "tune"), 0700); err != nil {
					t.Fatal(err)
				}
				table := tune.LiveTable{SchemaVersion: tune.PolicyStateSchema, Version: 1, Cells: map[string]*tune.CellState{}, Axes: map[string]*tune.CellState{"тикер SBER": {Forbidden: true}}}
				raw, err := json.Marshal(table)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "tune", "tune-live.json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
				provider, err := tune.NewLiveProvider(root, tune.ModeApply, false)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(provider.Close)
				e.tuneP = provider
				if _, blocked := e.BlockedTickers()["SBER"]; !blocked {
					t.Fatal("policy fixture does not actually block the symbol")
				}
			}
			before := rk.State()
			held, _ := e.PositionOf("SBER")
			raw, _ := json.Marshal(request)
			value, err := d.agentPrecheckBody(context.Background(), raw)
			if err != nil {
				t.Fatal(err)
			}
			out := value.(map[string]any)
			if out["ok"] != allowed {
				t.Fatalf("incorrect position reduction advice: %+v", out)
			}
			if allowed && out["suggestedQty"] != want {
				t.Fatal("hand-calculated quantity differs", out)
			}
			if allowed && (b.positionCalls != 2 || b.balanceCalls != 0) {
				t.Fatal("reduction needs two position reads and no cash read", b.positionCalls, b.balanceCalls)
			}
			if !allowed && len(out["reasons"].([]string)) == 0 {
				t.Fatal("unexplained refusal", out)
			}
			if b.buys+b.sells+b.cancels != 0 || rk.State() != before {
				t.Fatal("preview submitted or changed risk")
			}
			if got, _ := e.PositionOf("SBER"); got != held {
				t.Fatal("preview changed ledger")
			}
		})
	}
}
