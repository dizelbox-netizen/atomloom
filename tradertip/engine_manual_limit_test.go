package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type explicitLimitBroker struct {
	fakeBroker
	passive bool
	sent    []broker.Order
}

func (b *explicitLimitBroker) Quote(string) (broker.Quote, error) {
	return broker.Quote{Bid: 99, Ask: 110, At: time.Now()}, nil
}
func (b *explicitLimitBroker) send(ticker string, shares int, price float64, buy bool) (*broker.Order, error) {
	if buy {
		b.buys++
	} else {
		b.sells++
	}
	o := broker.Order{ID: fmt.Sprintf("explicit-%d", len(b.sent)+1), Ticker: ticker, IsBuy: buy, Shares: shares, Price: price, Commission: new(float64), Status: broker.StatusWorking}
	if !b.passive {
		o.Status, o.FilledShares, o.FilledPrice = broker.StatusFilled, shares, price
	}
	b.sent = append(b.sent, o)
	return &o, nil
}
func (b *explicitLimitBroker) Buy(ticker string, shares int, price float64) (*broker.Order, error) {
	return b.send(ticker, shares, price, true)
}
func (b *explicitLimitBroker) Sell(ticker string, shares int, price float64) (*broker.Order, error) {
	return b.send(ticker, shares, price, false)
}
func (b *explicitLimitBroker) MarketOrderSupported() bool { return true }

func TestManualExplicitLimitCannotCrossOwnerBoundary(t *testing.T) {
	for _, tc := range []struct {
		name  string
		held  int
		buy   bool
		limit float64
	}{
		{"buy-maximum", 0, true, 100}, {"sell-minimum", 10, false, 120}, {"inherited-cover-maximum", -10, true, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &explicitLimitBroker{fakeBroker: fakeBroker{balance: 10000}}
			e := manualReduceFixture(t, tc.held, b)
			e.cfg.LivePrice = true
			if err := e.ManualOrder(context.Background(), tc.buy, "A", 1, tc.limit, "explicit owner limit"); err != nil {
				t.Fatal(err)
			}
			if len(b.sent) != 1 || b.sent[0].Price != tc.limit || b.sent[0].Shares != 1 {
				t.Fatal("explicit owner limit was changed before broker submission", b.sent)
			}
		})
	}
}

func limitRequest(t *testing.T, e *Engine, b *explicitLimitBroker, fields map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	d := &dashboard{eng: e, br: &broker.Tinkoff{}}
	w := httptest.NewRecorder()
	d.apiPostHandler(d.handleReducePosition)(w, httptest.NewRequest(http.MethodPost, "/api/positions/reduce", strings.NewReader(string(raw))))
	return w
}

func TestPositionLimitReduceAPILeavesPassiveOrderAndRejectsReplay(t *testing.T) {
	for _, held := range []int{10, -10} {
		t.Run(fmt.Sprint(held), func(t *testing.T) {
			b := &explicitLimitBroker{passive: true}
			e := manualReduceFixture(t, held, b)
			e.cfg.LivePrice = true
			side, limit := "long", 120.0
			if held < 0 {
				side, limit = "short", 100
			}
			fields := map[string]any{"ticker": "A", "qty": 4, "side": side, "positionRef": positionReferenceForTest(t, e, "A", time.Now()), "limitPrice": limit}
			w := limitRequest(t, e, b, fields)
			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			if len(b.sent) != 1 || b.sent[0].Price != limit || b.sent[0].Shares != 4 || e.ledger["A"].qty != held {
				t.Fatal("passive limit mutated the position or price", b.sent)
			}
			orders := e.Orders()
			if len(orders) != 1 || orders[0].ExecutionType != "limit" || orders[0].Status != statusWorking {
				t.Fatal("passive native intent not tracked", orders)
			}
			w = limitRequest(t, e, b, fields)
			if w.Code != 400 || len(b.sent) != 1 || b.cancels != 0 {
				t.Fatal("replayed passive reduction created or replaced an order", w.Code, b.sent)
			}
		})
	}
}

func TestPositionLimitInvalidInputsPreservePositionAndProtection(t *testing.T) {
	for _, scenario := range []string{"no-ref", "stale-ref", "oversize", "wrong-side", "zero-price", "negative-price"} {
		t.Run(scenario, func(t *testing.T) {
			b := &explicitLimitBroker{passive: true}
			e := manualReduceFixture(t, 10, b)
			fields := map[string]any{"ticker": "A", "qty": 4, "side": "long", "positionRef": positionReferenceForTest(t, e, "A", time.Now()), "limitPrice": 120.0}
			switch scenario {
			case "no-ref":
				fields["positionRef"] = ""
			case "stale-ref":
				e.mu.Lock()
				e.positionChangedLocked("A", 10, 10)
				e.mu.Unlock()
			case "oversize":
				fields["qty"] = 11
			case "wrong-side":
				fields["side"] = "short"
			case "zero-price":
				fields["limitPrice"] = 0
			case "negative-price":
				fields["limitPrice"] = -1
			}
			addWorking(e, "protection", "A", false, 10, 125)
			e.pending[0].Protect = true
			w := limitRequest(t, e, b, fields)
			if w.Code != 400 || len(b.sent) != 0 || b.cancels != 0 || e.ledger["A"].qty != 10 || e.pending[0].Status != statusWorking {
				t.Fatal("invalid limit request changed position/protection", scenario, w.Code, w.Body.String())
			}
		})
	}
}

func TestPositionLimitRejectsWorkingOrderWithoutCancel(t *testing.T) {
	for _, buy := range []bool{false, true} {
		b := &explicitLimitBroker{passive: true}
		e := manualReduceFixture(t, 10, b)
		ref := positionReferenceForTest(t, e, "A", time.Now())
		addWorking(e, "existing", "A", buy, 1, 125)
		if err := e.ReduceObservedLimitPosition(context.Background(), "A", 4, "long", ref, 120); err == nil || len(b.sent) != 0 || b.cancels != 0 || e.pending[0].Status != statusWorking {
			t.Fatal("passive reduction churned a competing order", err)
		}
	}
}

func TestPositionLimitDefaultMarketCompatibility(t *testing.T) {
	b := &explicitLimitBroker{passive: true}
	e := manualReduceFixture(t, 10, b)
	e.cfg.LivePrice = true
	fields := map[string]any{"ticker": "A", "qty": 4, "side": "long", "positionRef": positionReferenceForTest(t, e, "A", time.Now())}
	w := limitRequest(t, e, b, fields)
	if w.Code != 200 || len(b.sent) != 1 || b.sent[0].Price != 0 || e.Orders()[0].ExecutionType != "market" {
		t.Fatal("omitted limit changed market contract", w.Code, w.Body.String(), b.sent)
	}
}

func TestPositionLimitHTTPRejectsNullAndMalformedPrice(t *testing.T) {
	for _, literal := range []string{"null", "\"120\"", "{}", "true", "1e999"} {
		b := &explicitLimitBroker{passive: true}
		e := manualReduceFixture(t, 10, b)
		ref := positionReferenceForTest(t, e, "A", time.Now())
		body := fmt.Sprintf(`{"ticker":"A","qty":4,"side":"long","positionRef":%q,"limitPrice":%s}`, ref, literal)
		d := &dashboard{eng: e, br: &broker.Tinkoff{}}
		w := httptest.NewRecorder()
		d.apiPostHandler(d.handleReducePosition)(w, httptest.NewRequest(http.MethodPost, "/api/positions/reduce", strings.NewReader(body)))
		if w.Code != 400 || len(b.sent) != 0 || b.cancels != 0 {
			t.Fatal("explicit malformed limit became a market request", literal, w.Code)
		}
	}
}
