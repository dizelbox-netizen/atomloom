package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

type aiEntryCostBroker struct {
	fakeBroker
	tick float64
}

func (b *aiEntryCostBroker) CachedInstrumentMetadata(string) (broker.InstrumentMetadata, bool) {
	return broker.InstrumentMetadata{Tick: b.tick, KnownAt: time.Now()}, b.tick > 0
}

func TestAIEntryCostAtSubmittedLimit(t *testing.T) {
	for _, tc := range []struct {
		name              string
		ask, target, tick float64
		limit             float64
		wantBuy           bool
	}{
		{name: "lift consumes margin", ask: 100.20, target: 100.30},
		{name: "sell tick consumes margin", ask: 100.10, target: 100.35, tick: .10},
		{name: "buy limit already includes spread", ask: 100.10, target: 100.31, wantBuy: true},
		{name: "rounded buy limit leaves sufficient margin", limit: 100.1999, ask: 100.10, target: 100.45, tick: .10, wantBuy: true},
		{name: "target still covers costs", ask: 100.10, target: 100.60, tick: .10, wantBuy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fee := 0.5
			b := &aiEntryCostBroker{fakeBroker: fakeBroker{bid: 99.90, ask: tc.ask, reportedCommission: &fee}, tick: tc.tick}
			e := NewEngine(EngineConfig{TakeProfit: true, LivePrice: true}, b, broker.NewJournal(""),
				risk.New(risk.Config{TradeOnGap: true}), execution.Default(), false)
			a := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: max(100, tc.limit), AIDriven: true, AITarget: tc.target}
			err := e.place(context.Background(), a, nil)
			if tc.wantBuy {
				if err != nil || b.buys != 1 {
					t.Fatalf("profitable target rejected: err=%v buys=%d", err, b.buys)
				}
			} else if err == nil || !strings.Contains(err.Error(), "цель ИИ") || b.buys != 0 || b.cancels != 0 {
				t.Fatalf("unprofitable target reached the broker: err=%v buys=%d cancels=%d", err, b.buys, b.cancels)
			}
		})
	}
}

func TestAIEntryCostRechecksConfirmedProposalAtNewAsk(t *testing.T) {
	b := &aiEntryCostBroker{fakeBroker: fakeBroker{bid: 99.90, ask: 100}, tick: .01}
	e := NewEngine(EngineConfig{TakeProfit: true, LivePrice: true, Manual: true}, b, broker.NewJournal(""),
		risk.New(risk.Config{TradeOnGap: true}), execution.Default(), false)
	a := freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100,
		AIDriven: true, AITarget: 100.30}, time.Now())
	observation, _, err := captureEntryAIObservation(a, Quote{Ticker: a.Ticker, AIDriven: true, AITarget: a.AITarget}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	e.entryAIObservations = map[string]entryAIObservation{a.EntryDecision.ID: observation}
	if err := e.proposeContext(context.Background(), a); err != nil {
		t.Fatal("the initial limit covers costs:", err)
	}
	orders := e.PendingOrders()
	if len(orders) != 1 {
		t.Fatal("expected a proposed buy", orders)
	}
	b.ask = 100.20
	err = e.Confirm(context.Background(), orders[0].ID, orders[0].Revision)
	if err == nil || cycleExecutionFailure(err, "") != "ai_entry_target_costs" || b.buys != 0 {
		t.Fatalf("confirmation reused the original limit: err=%v buys=%d", err, b.buys)
	}
}
