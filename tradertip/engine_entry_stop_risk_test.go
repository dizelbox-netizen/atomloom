package main

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func entryStopRiskConfig() risk.Config {
	c := risk.DefaultConfig()
	c.PerTradeRisk, c.MaxPosShare, c.TradeOnGap = .001, 1, true
	return c
}

func TestEntryStopQuoteFloor(t *testing.T) {
	for _, c := range []struct {
		name              string
		stop, floor, want float64
	}{
		{"wide", 98, .01, 98},
		{"close", 99.5, .01, 99},
		{"boundary", 99, .01, 99},
		{"disabled", 99.5, 0, 99.5},
		{"rounding", 99.5, .01003, 98.99},
	} {
		t.Run(c.name, func(t *testing.T) {
			set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{strategy.AIStrategyName: true}})
			set.SetAISignal(func(string) strategy.Result {
				return strategy.Result{Name: strategy.AIStrategyName, Signal: strategy.Buy, Score: .6, Fired: true, TP: 104, SL: c.stop}
			})
			q := baseQuote(set, Stock{Ticker: "A"}, providerNoticeCandles(), 0, 0, 0, 0, nil, 0, nil, c.floor, strategy.MTFCandles{})
			if q.Raw != strategy.Buy || math.Abs(q.StopLoss-c.want) > 1e-9 {
				t.Fatalf("stop floor: price=%g strategy stop=%g floor=%g got=%g want=%g", q.Price, c.stop, c.floor, q.StopLoss, c.want)
			}
		})
	}
}

func TestEntryStopSizingAbsoluteRisk(t *testing.T) {
	for _, c := range []struct {
		price     float64
		lot, want int
	}{
		{100, 1, 50}, {101, 1, 33}, {102, 1, 25}, {99, 1, 50},
		{101, 10, 30}, {102, 10, 20},
	} {
		e := NewEngine(EngineConfig{MinStopPct: .01}, &boundaryLotBroker{lot: c.lot}, broker.NewJournal(""), risk.New(entryStopRiskConfig()), execution.CostModel{}, false)
		q := Quote{Ticker: "A", Price: 100, StopLoss: 98, BuyLimit: c.price}
		a := applyRiskToBuy(e, Action{Ticker: "A", IsBuy: true}, []Quote{q}, 100000, 100000)
		loss := float64(a.Shares) * (a.Price - q.StopLoss)
		if a.Shares != c.want || a.Shares%c.lot != 0 || loss > 100+1e-9 || a.StopDist*a.Price < a.Price-q.StopLoss-1e-9 {
			t.Errorf("absolute risk: price=%g lot=%d shares=%d want=%d loss=%g stopDist=%g", c.price, c.lot, a.Shares, c.want, loss, a.StopDist)
		}
	}
}

func TestEntryStopPriceLiftPreservesAbsoluteAnchor(t *testing.T) {
	b := &fakeBroker{bid: 101, ask: 102}
	e := NewEngine(EngineConfig{LivePrice: true}, b, broker.NewJournal(""), risk.New(entryStopRiskConfig()), execution.CostModel{}, false)
	a := Action{Ticker: "A", IsBuy: true, Price: 100, Shares: 50, StopDist: .02}
	a = e.livePriceLift(a)
	capEntryToRisk(e, &a, 100000, 1)
	if a.Price != 102 || a.Shares != 25 || math.Abs(a.Price*a.StopDist-4) > 1e-9 {
		t.Errorf("first reprice lost stop anchor: %+v", a)
	}
	b.ask = 103
	a = e.livePriceLift(a)
	capEntryToRisk(e, &a, 100000, 1)
	if a.Price != 103 || a.Shares != 20 || math.Abs(a.Price*a.StopDist-5) > 1e-9 {
		t.Errorf("second reprice lost stop anchor: %+v", a)
	}
	// Reduction must not inherit an entry-sizing adjustment.
	cover := Action{Ticker: "A", IsBuy: true, Cover: true, Price: 100, Shares: 7, StopDist: .02}
	if got := e.livePriceLift(cover); got.StopDist != cover.StopDist || got.Shares != cover.Shares {
		t.Fatal("entry sizing altered a reduction", got)
	}
}

func entryStopEvidenceEngine(t *testing.T) (*Engine, *evidenceQuoteBroker, Action) {
	t.Helper()
	e, b, a := evidenceEngine(t, "", false)
	e.rk = risk.New(entryStopRiskConfig())
	b.snapshot.Equity, b.snapshot.Cash, b.snapshot.AvailableCash = 100000, 100000, 100000
	a.Price, a.Shares, a.StopDist = 102, 25, 4.0/102
	return e, b, a
}

func TestEntryStopFinalBrokerBoundary(t *testing.T) {
	for _, c := range []struct {
		name     string
		distance float64
		shares   int
		reject   bool
	}{
		{"at limit", 4.0 / 102, 25, false},
		{"over limit", 4.0 / 102, 26, true},
		{"nan", math.NaN(), 1, true},
		{"infinite", math.Inf(1), 1, true},
		{"negative", -.01, 1, true},
		{"legacy unspecified", 0, 1, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, b, a := entryStopEvidenceEngine(t)
			a.Shares, a.StopDist = c.shares, c.distance
			_, err := e.checkBrokerAccountEvidence(a, false)
			if (err != nil) != c.reject || err != nil && !strings.Contains(err.Error(), "stop risk") {
				t.Fatalf("final stop risk check: reject=%v err=%v", c.reject, err)
			}
			if b.buys != 0 {
				t.Fatal("preflight submitted an order")
			}
		})
	}
}

func TestEntryStopDispatchRechecksRiskPolicy(t *testing.T) {
	e, _, a := entryStopEvidenceEngine(t)
	basis, err := e.checkBrokerAccountEvidence(a, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.checkCurrentBrokerEntryEvidence(a, basis); err != nil {
		t.Fatal(err)
	}
	c := e.rk.Config()
	c.PerTradeRisk = .0005
	e.rk = risk.New(c)
	if err := e.checkCurrentBrokerEntryEvidence(a, basis); err == nil || !strings.Contains(err.Error(), "stop risk") {
		t.Fatal("dispatch did not observe tightened risk policy", err)
	}
}

func TestEntryStopDispatchBindsDistance(t *testing.T) {
	e, _, a := entryStopEvidenceEngine(t)
	basis, err := e.checkBrokerAccountEvidence(a, false)
	if err != nil {
		t.Fatal(err)
	}
	a.StopDist /= 2
	if err := e.checkCurrentBrokerEntryEvidence(a, basis); err == nil {
		t.Fatal("detached evidence permitted replacing the checked stop distance")
	}
}

type entryStopRepriceBroker struct {
	*snapshotBroker
	ask float64
}

func (b *entryStopRepriceBroker) Quote(ticker string) (broker.Quote, error) {
	q, err := b.snapshotBroker.Quote(ticker)
	q.Bid, q.Ask = b.ask-.1, b.ask
	return q, err
}

func TestEntryStopSecondLiftCannotReachBroker(t *testing.T) {
	b := &entryStopRepriceBroker{snapshotBroker: validSnapshotBroker(), ask: 103}
	b.snapshot.Equity, b.snapshot.Cash, b.snapshot.AvailableCash = 100000, 100000, 100000
	e := recoveryEngine(t, "", b, nil)
	e.rk = risk.New(entryStopRiskConfig())
	e.cfg.LivePrice = true
	a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Price: 102, Shares: 25, StopDist: 4.0 / 102}, b.quoteAt)
	if err := e.place(context.Background(), a, nil); err == nil || !strings.Contains(err.Error(), "stop risk") || b.buys != 0 {
		t.Fatalf("second lift reached broker above stop risk budget: err=%v calls=%d", err, b.buys)
	}
}

type entryLiftSequenceBroker struct {
	*snapshotBroker
	first      broker.Quote
	buyLimit   float64
	quoteReads int
}

func (b *entryLiftSequenceBroker) Quote(ticker string) (broker.Quote, error) {
	b.quoteReads++
	if b.quoteReads == 1 {
		return b.first, nil
	}
	return b.snapshotBroker.Quote(ticker)
}

func (b *entryLiftSequenceBroker) Buy(ticker string, shares int, limit float64) (*broker.Order, error) {
	b.buyLimit = limit
	return b.fakeBroker.Buy(ticker, shares, limit)
}

func TestOrderEntryPriceLiftIgnoresExpiredQuote(t *testing.T) {
	for _, tc := range []struct {
		name string
		age  time.Duration
		bid  float64
		want float64
	}{
		{"expired", broker.EntryQuoteTTL + time.Second, 104.9, 100.1},
		{"wide spread", time.Second, 100, 100.1},
		{"fresh", time.Second, 104.9, 105},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &entryLiftSequenceBroker{snapshotBroker: validSnapshotBroker(),
				first: broker.Quote{At: time.Now().Add(-tc.age), Bid: tc.bid, Ask: 105}}
			b.snapshot.Equity, b.snapshot.Cash, b.snapshot.AvailableCash = 100000, 100000, 100000
			fee := .5
			b.reportedCommission = &fee
			e := recoveryEngine(t, "", b, nil)
			e.rk = risk.New(entryStopRiskConfig())
			e.cfg.LivePrice = true
			a := freshnessAction(t, Action{Ticker: "A", IsBuy: true, Price: 100.1, Shares: 5, StopDist: .01}, b.quoteAt)
			if err := e.place(context.Background(), a, nil); err != nil || b.buys != 1 || b.quoteReads < 2 || b.buyLimit != tc.want {
				t.Fatalf("submission limit=%v want=%v buys=%d quote reads=%d error=%v", b.buyLimit, tc.want, b.buys, b.quoteReads, err)
			}
		})
	}
}

func TestEntryStopProposalCheckpointAndRevision(t *testing.T) {
	e := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), risk.New(entryStopRiskConfig()), execution.CostModel{}, false)
	a := Action{Ticker: "A", IsBuy: true, Shares: 25, Price: 102, StopDist: 4.0 / 102}
	e.propose(a)
	before := e.PendingOrders()[0].Revision
	a.StopDist = 5.0 / 102
	e.propose(a)
	p := e.PendingOrders()[0]
	if before == p.Revision {
		t.Error("proposal revision omitted stop distance")
	}
	assertDistance := func(p *PendingOrder) {
		t.Helper()
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var values map[string]json.RawMessage
		if json.Unmarshal(raw, &values) != nil {
			t.Fatal("invalid proposal JSON")
		}
		var got float64
		if json.Unmarshal(values["stopDist"], &got) != nil || got != a.StopDist {
			t.Errorf("proposal lost stop distance: %s", raw)
		}
	}
	assertDistance(p)
	state := filepath.Join(t.TempDir(), "state.json")
	e.SetStatePath(state)
	e.saveState()
	restored := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), risk.New(entryStopRiskConfig()), execution.CostModel{}, false)
	restored.SetStatePath(state)
	restored.RestoreState()
	if ps := restored.PendingOrders(); len(ps) == 1 {
		assertDistance(ps[0])
	} else {
		t.Fatalf("restore lost proposal: %v", ps)
	}
}

func TestEntryStopConfirmationCannotLoseRisk(t *testing.T) {
	e, b, a := entryStopEvidenceEngine(t)
	a.Shares = 26 // 26 * 4 = 104 > 100 RUB risk budget.
	e.propose(a)
	id := e.PendingOrders()[0].ID
	if err := e.Confirm(context.Background(), id); err == nil || !strings.Contains(err.Error(), "stop risk") || b.buys != 0 {
		t.Fatalf("confirmation bypassed stop risk: err=%v calls=%d", err, b.buys)
	}
}

func TestEntryStopAllowedOrderKeepsDistance(t *testing.T) {
	for _, confirm := range []bool{false, true} {
		t.Run(map[bool]string{false: "automatic", true: "confirmed"}[confirm], func(t *testing.T) {
			e, b, a := entryStopEvidenceEngine(t)
			var err error
			if confirm {
				e.propose(a)
				err = e.Confirm(context.Background(), e.PendingOrders()[0].ID)
			} else {
				err = e.place(context.Background(), a, nil)
			}
			if err != nil || b.buys != 1 {
				t.Fatalf("valid entry blocked: err=%v calls=%d", err, b.buys)
			}
			orders := e.Orders()
			if len(orders) != 1 {
				t.Fatal("order history lost", orders)
			}
			raw, err := json.Marshal(orders[0])
			var row struct {
				StopDist float64 `json:"stopDist"`
			}
			if err != nil || json.Unmarshal(raw, &row) != nil || row.StopDist != a.StopDist {
				t.Fatalf("submitted order lost checked stop distance: %s err=%v", raw, err)
			}
		})
	}
}
