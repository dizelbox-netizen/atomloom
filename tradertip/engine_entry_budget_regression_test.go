package main

import (
	"context"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
)

// Uses pre-existing APIs so these cases can run on the exact SZ1 archive.
func TestEntryBudgetNilActionsCannotPanic(t *testing.T) {
	e := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), risk.New(risk.DefaultConfig()), execution.CostModel{}, false)
	for name, run := range map[string]func(){
		"risk": func() { capEntryToRisk(e, nil, 10000, 1) },
		"cash": func() { entryCashReserve(e, nil, 10000) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Error("nil action panicked instead of refusing entry", recovered)
				}
			}()
			run()
		})
	}
}

func TestEntryBudgetIndependentSubmissionMinimumCannotBeBypassed(t *testing.T) {
	for _, quantity := range []int{1, 5} {
		b := validSnapshotBroker()
		e := recoveryEngine(t, "", b, nil)
		e.cfg.MinPositionValue, e.cfg.MaxShare = 500, .2
		rc := e.rk.Config()
		rc.MaxPosShare = .2
		e.rk = risk.New(rc)
		err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: quantity, Price: 100}, time.Now()), nil)
		if quantity == 1 && (err == nil || b.buys != 0) {
			t.Error("direct entry bypassed configured minimum", err, b.buys)
		}
		if quantity == 5 && (err != nil || b.buys != 1) {
			t.Fatal("valid minimum-sized positive control failed", err, b.buys)
		}
	}
}

func TestEntryBudgetCashShrinkPreservesConfiguredMinimum(t *testing.T) {
	e := NewEngine(EngineConfig{MinPositionValue: 500}, &fakeBroker{}, broker.NewJournal(""), risk.New(risk.DefaultConfig()), execution.CostModel{}, false)
	a := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, StopDist: .05}
	capEntryToRisk(e, &a, 100000, 1)
	reserved := entryCashReserve(e, &a, 150)
	if a.Shares != 0 || reserved != 0 {
		t.Errorf("cash shrink bypassed configured minimum: %d shares, %.2f RUB reserved below 500 RUB minimum", a.Shares, reserved)
	}
	control := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100, StopDist: .05}
	capEntryToRisk(e, &control, 100000, 1)
	if reserved := entryCashReserve(e, &control, 550); control.Shares != 5 || reserved != 500 {
		t.Fatal("five-share positive control failed", control.Shares, reserved)
	}
}
