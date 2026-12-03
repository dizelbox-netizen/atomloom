package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

type admissionPreviewBroker struct{ *snapshotBroker }

func (b *admissionPreviewBroker) Balance() (float64, error) { return b.snapshot.AvailableCash, nil }
func (b *admissionPreviewBroker) Positions() ([]broker.Position, error) {
	return append([]broker.Position(nil), b.snapshot.Positions...), nil
}

func admissionPreviewFixture(t *testing.T) (*dashboard, *admissionPreviewBroker) {
	t.Helper()
	b := &admissionPreviewBroker{validSnapshotBroker()}
	cfg := risk.DefaultConfig()
	cfg.TradeOnGap = true
	rk := risk.New(cfg)
	rk.Update(10000, time.Now())
	e := NewEngine(EngineConfig{}, b, broker.NewJournal(""), rk, execution.CostModel{}, false)
	return &dashboard{br: b, eng: e, quotes: []Quote{{Ticker: "A", Price: 100}}}, b
}

func TestAgentAdmissionPreviewKnownVetoDoesNotApprove(t *testing.T) {
	for _, kind := range []string{"no_buy", "future_no_buy", "expired_no_buy", "experience_model", "behavior"} {
		t.Run(kind, func(t *testing.T) {
			d, b := admissionPreviewFixture(t)
			at := time.Now()
			rec := AI2Rec{SchemaVersion: "causal-v2", ExecutionApproval: "approved", AsOf: at.Add(-time.Minute), ValidUntil: at.Add(time.Minute), NoBuy: true, NoBuyReason: "private-preview-detail"}
			if kind == "future_no_buy" {
				rec.AsOf = at.Add(time.Minute)
			}
			if kind == "expired_no_buy" {
				rec.ValidUntil = at.Add(-time.Minute)
			}
			marker := filepath.Join(t.TempDir(), "predictions.json")
			sentinel := []byte("not a prediction: advisory must not read this file")
			if err := os.WriteFile(marker, sentinel, 0600); err != nil {
				t.Fatal(err)
			}
			d.eng.ai2Store = &AI2{path: marker, data: &ai2File{Tickers: map[string]AI2Rec{"A": rec}}}
			wantCode := "historical_regime"
			if kind == "experience_model" {
				d.eng.modelConfigured = true
				wantCode = "independent_release"
			}
			if kind == "behavior" {
				d.eng.behCovered["A"] = true
				wantCode = "independent_release"
			}
			before := d.eng.rk.State()
			data := d.eng.ai2Store.data
			value, err := d.agentPrecheckBody(context.Background(), []byte(`{"ticker":"A","side":"buy","qty":1}`))
			if err != nil {
				t.Fatal(err)
			}
			out := value.(map[string]any)
			if out["ok"] != false || out["entryAdmissionDecision"] != wantCode || out["readOnly"] != true || out["executionAuthorized"] != false {
				t.Fatalf("advisory approved a known entry veto: %+v", out)
			}
			raw, _ := json.Marshal(out)
			if strings.Contains(string(raw), "private-preview-detail") {
				t.Fatal("private source detail leaked", string(raw))
			}
			got, _ := os.ReadFile(marker)
			if !reflect.DeepEqual(before, d.eng.rk.State()) || d.eng.ai2Store.fails != 0 || d.eng.ai2Store.data != data || string(got) != string(sentinel) || len(d.eng.Rejections()) != 0 || len(d.eng.Orders()) != 0 || b.buys+b.sells+b.cancels != 0 {
				t.Fatal("advisory mutated risk/cache/orders or read source disk")
			}
		})
	}
}

func TestAgentAdmissionPreviewReductionIgnoresEntryOnlyHolds(t *testing.T) {
	for _, held := range []int{10, -10} {
		d, b := admissionPreviewFixture(t)
		b.snapshot.Positions = []broker.Position{{Ticker: "A", Qty: held, AvgPrice: 100}}
		d.eng.ledger["A"] = &ledgerPos{qty: held, avg: 100}
		d.eng.agentOwned["A"] = true
		d.eng.modelConfigured = true
		d.eng.behCovered["A"] = true
		d.eng.ai2Store = &AI2{data: &ai2File{Tickers: map[string]AI2Rec{"A": {SchemaVersion: "causal-v2", ExecutionApproval: "approved", NoBuy: true}}}}
		side := "sell"
		if held < 0 {
			side = "buy"
		}
		body, _ := json.Marshal(map[string]any{"ticker": "A", "side": side, "qty": 5})
		value, err := d.agentPrecheckBody(context.Background(), body)
		if err != nil {
			t.Fatal(err)
		}
		out := value.(map[string]any)
		if out["ok"] != true || out["entryAdmissionDecision"] != "not_applicable_reduction" || out["executionAuthorized"] != false || b.buys+b.sells+b.cancels != 0 {
			t.Fatal("entry-only hold blocked a verified reduction", out)
		}
	}
}

func TestAgentAdmissionPreviewAbsentOptionalSourceIsNoGrant(t *testing.T) {
	d, _ := admissionPreviewFixture(t)
	value, err := d.agentPrecheckBody(context.Background(), []byte(`{"ticker":"A","side":"buy","qty":1}`))
	if err != nil {
		t.Fatal(err)
	}
	out := value.(map[string]any)
	if out["ok"] != true || out["entryAdmissionDecision"] != "no_known_veto" || out["executionAuthorized"] != false {
		t.Fatal("advisory invented veto or authorization", out)
	}
}

func TestAgentPrecheckUsesAdaptiveCapitalLimit(t *testing.T) {
	for _, tc := range []struct {
		name, side, reason string
		qty                int
		tickerBan          bool
		restoreSize        bool
		quoteUnavailable   bool
		previousDay        bool
	}{
		{name: "inside_cap", side: "buy", qty: 4},
		{name: "current_ask_exceeds_cap", side: "buy", qty: 5, reason: "500.50 ₽"},
		{name: "short_position_limit", side: "short", qty: 4, reason: "300.00 ₽"},
		{name: "ticker_ban", side: "buy", qty: 4, tickerBan: true, reason: "заблокирована адаптацией"},
		{name: "restored_size_after_profit", side: "buy", qty: 5, restoreSize: true},
		{name: "restored_size_next_day", side: "buy", qty: 5, previousDay: true},
		{name: "ticker_ban_survives_next_day", side: "buy", qty: 4, tickerBan: true, previousDay: true, reason: "заблокирована адаптацией"},
		{name: "unverified_price", side: "buy", qty: 4, quoteUnavailable: true, reason: "котировка"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, b := admissionPreviewFixture(t)
			b.snapshot.Equity, b.snapshot.Cash, b.snapshot.AvailableCash = 250000, 250000, 250000
			if tc.quoteUnavailable {
				b.quoteAt = time.Time{}
			}
			d.eng.cfg.MaxShare = .1
			rc := d.eng.rk.Config()
			rc.MaxPosShare, rc.MaxShortShare = .2, .06
			d.eng.rk = risk.New(rc)
			d.eng.rk.Update(b.snapshot.Equity, time.Now())
			d.eng.SetShort(true)
			cfg := adaptiveConfig{Streak: 2, Scale: .02}
			if tc.tickerBan {
				cfg.BlockWR, cfg.MinTrades = .5, 2
			}
			controller := NewAdaptive(cfg)
			d.eng.SetAdaptive(controller)
			closeAt := time.Now()
			if tc.previousDay {
				closeAt = closeAt.AddDate(0, 0, -1)
			}
			controller.account(admittedLearningTrade("loss-1", -10, closeAt))
			controller.account(admittedLearningTrade("loss-2", -10, closeAt))
			if tc.restoreSize {
				controller.account(admittedLearningTrade("win", 10, time.Now()))
			}
			before := controller.stateJSON()
			_, refBefore, err := controller.sourceEvidence()
			if err != nil {
				t.Fatal(err)
			}
			body, _ := json.Marshal(map[string]any{"ticker": "A", "side": tc.side, "qty": tc.qty})
			value, err := d.agentPrecheckBody(context.Background(), body)
			if err != nil {
				t.Fatal(err)
			}
			out := value.(map[string]any)
			if out["ok"] != (tc.reason == "") || out["executionAuthorized"] != false ||
				tc.reason != "" && !strings.Contains(strings.Join(out["reasons"].([]string), " "), tc.reason) {
				t.Fatalf("precheck disagrees with the adaptive risk limit: %+v", out)
			}
			_, refAfter, err := controller.sourceEvidence()
			if err != nil || !reflect.DeepEqual(before, controller.stateJSON()) || !reflect.DeepEqual(refBefore, refAfter) ||
				len(d.eng.Orders()) != 0 || b.buys+b.sells+b.cancels != 0 {
				t.Fatal("advisory changed adaptive feedback or orders", err)
			}
		})
	}
}
