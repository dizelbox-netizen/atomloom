package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

var entryNoTradeTestTime = time.Date(2026, time.November, 19, 12, 0, 0, 0, risk.MSK)

// Only synthetic cached observations, a fake broker and private temp storage.
func noTradeParityEngine(t *testing.T, at time.Time, held int) *Engine {
	t.Helper()
	e := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	e.SetStatePath(filepath.Join(t.TempDir(), "engine.json"))
	e.ai2Store = &AI2{data: &ai2File{Tickers: map[string]AI2Rec{"A": {
		SchemaVersion: "causal-v2", ExecutionApproval: "approved", AsOf: at.Add(-time.Minute), ValidUntil: at.Add(time.Minute), NoBuy: true, NoBuyReason: "synthetic no-buy interval",
	}}}}
	if held != 0 {
		e.ledger["A"] = &ledgerPos{qty: held}
	}
	return e
}

func TestEntryNoTradePreparationReflectsSubmissionVeto(t *testing.T) {
	at := entryNoTradeTestTime
	for _, held := range []int{0, 10} {
		e := noTradeParityEngine(t, at, held)
		q := mq("A", strategy.Buy, .8)
		q.Held = held
		original := q
		if err := e.checkHistoricalRegime(Action{Ticker: "A", IsBuy: true, Shares: 1}, at); err == nil {
			t.Fatal("invalid denial control")
		}
		rows := prepList([]Quote{q}, 100000, e, at)
		if len(rows) != 1 {
			t.Fatal(rows)
		}
		p := rows[0]
		if p.Ready || p.EnterOK || p.BuyBudget != 0 || p.ShortBudget != 0 || len(p.Gates) != 1 || p.Gates[0].Name != "historical_regime" || !strings.Contains(p.Gates[0].Detail, "synthetic no-buy interval") {
			t.Fatalf("preparation advertises an entry denied by submission: %+v", p)
		}
		if !reflect.DeepEqual(q, original) {
			t.Fatal("diagnostic query changed the quote")
		}
		raw, err := json.Marshal(p)
		if err != nil || !strings.Contains(string(raw), `"ready":false`) || !strings.Contains(string(raw), "historical_regime") {
			t.Fatal("UI response lost NO_TRADE", string(raw), err)
		}
	}
}

func TestEntryNoTradeProposalDeniedWithoutMutation(t *testing.T) {
	at := time.Now()
	e := noTradeParityEngine(t, at, 0)
	a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100, Reason: "synthetic candidate"}
	err := e.proposeContext(context.Background(), a)
	if err == nil || !strings.Contains(err.Error(), "synthetic no-buy interval") {
		t.Fatalf("vetoed proposal was published: %v", err)
	}
	if len(e.PendingOrders()) != 0 {
		t.Fatal("denial created an actionable proposal")
	}
	w := httptest.NewRecorder()
	(&dashboard{eng: e}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
	var view ordersResp
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(e.Orders()) != 0 {
		t.Fatal("orders API exposed a denied proposal")
	}
	if len(view.Pending) != 0 || len(view.Rejects) != 1 || view.Rejects[0].Ticker != "A" || view.Rejects[0].Code != "historical_regime" || view.Rejects[0].Phase != "proposal" || strings.Contains(view.Rejects[0].Reason, "synthetic no-buy interval") {
		t.Fatal("orders API lost the denial reason", w.Body.String())
	}
}

func TestEntryNoTradeReductionsRemainAvailable(t *testing.T) {
	at := entryNoTradeTestTime
	for _, a := range []Action{
		{Ticker: "A", Shares: 5, Price: 100},
		{Ticker: "A", IsBuy: true, Cover: true, Shares: 5, Price: 100},
	} {
		held := 10
		if a.Cover {
			held = -10
		}
		e := noTradeParityEngine(t, at, held)
		if err := e.checkHistoricalRegime(a, at); err != nil {
			t.Fatal("reduction blocked", err)
		}
		if err := e.proposeContext(context.Background(), a); err != nil {
			t.Fatal("reduction proposal blocked", err)
		}
		if len(e.PendingOrders()) != 1 {
			t.Fatal("reduction proposal missing")
		}
		q := mq("A", strategy.Sell, -.8)
		if a.Cover {
			q = mq("A", strategy.Buy, .8)
		}
		q.Held = held
		rows := prepList([]Quote{q}, 100000, e, at)
		if len(rows) != 1 || !rows[0].Ready {
			t.Fatalf("reduction preparation blocked: %+v", rows)
		}
	}
}

func TestEntryNoTradeExpiryAndMissingDataKeepExistingContract(t *testing.T) {
	at := entryNoTradeTestTime
	e := noTradeParityEngine(t, at, 0)
	a := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
	for _, clock := range []time.Time{at.Add(-2 * time.Minute), at.Add(time.Minute)} {
		if err := e.checkHistoricalRegime(a, clock); err == nil {
			t.Fatal("stale/future no-buy released the existing veto", clock)
		}
		if p := prepList([]Quote{mq("A", strategy.Buy, .8)}, 100000, e, clock)[0]; p.Ready {
			t.Fatal("stale/future veto missing in preparation", p)
		}
	}
	// An unrelated/disabled source cannot create a global grant or veto.
	e.ai2Store = nil
	if err := e.checkHistoricalRegime(a, at); err != nil {
		t.Fatal(err)
	}
	if p := prepList([]Quote{mq("A", strategy.Buy, .8)}, 100000, e, at)[0]; !p.Ready {
		t.Fatal("unconfigured optional source changed preparation", p)
	}
}
