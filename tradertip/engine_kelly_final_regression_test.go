package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/risk"
)

// Existing KL1 APIs only: reproducible on the exact archived pre-fix code.
func TestKellyFinalConfiguredMissingSourceCannotSubmit(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		b := validSnapshotBroker()
		e := recoveryEngine(t, "", b, nil)
		e.cfg.KellyCap = enabled
		err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100, StopDist: .05}, time.Now()), nil)
		if enabled && (err == nil || b.buys != 0) {
			t.Error("direct entry bypassed missing required Kelly source", err, b.buys)
		}
		if !enabled && (err != nil || b.buys != 1) {
			t.Fatal("explicitly disabled positive control failed", err, b.buys)
		}
	}
}

func TestKellyFinalDirectEntryCannotBypassPublishedReduction(t *testing.T) {
	for _, quantity := range []int{3, 4, 9} {
		b := validSnapshotBroker()
		e := recoveryEngine(t, "", b, kellyRawStore(t, kellyTenLosses(time.Now())))
		e.cfg.KellyCap, e.cfg.MaxShare = true, .2
		rc := e.rk.Config()
		rc.MaxPosShare = .2
		e.rk = risk.New(rc)
		if got := e.kellySizeFactor(); got != .2 {
			t.Fatal("loss-cap positive control missing", got)
		}
		err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: quantity, Price: 100, StopDist: .05}, time.Now()), nil)
		if quantity == 3 && (err != nil || b.buys != 1) {
			t.Fatal("valid bounded entry failed", err, b.buys)
		}
		if quantity > 3 && (err == nil || b.buys != 0) {
			t.Error("direct entry bypassed .2 Kelly capital/risk bounds", quantity, err, b.buys)
		}
	}
}

func TestKellyFinalHistoryMutationMustInvalidateOldControl(t *testing.T) {
	b := validSnapshotBroker()
	store := kellyRawStore(t, kellyTenLosses(time.Now()))
	e := recoveryEngine(t, "", b, store)
	e.cfg.KellyCap, e.cfg.MaxShare = true, .2
	rc := e.rk.Config()
	rc.MaxPosShare = .2
	e.rk = risk.New(rc)
	if f := e.kellySizeFactor(); f != .2 {
		t.Fatal(f)
	}
	tr := kellyFinancialTrade("new-uncertain", 20, time.Now().Add(-time.Second))
	tr.CommissionSource = "estimated"
	if err := store.Add(tr); err != nil {
		t.Fatal(err)
	}
	err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 3, Price: 100, StopDist: .05}, time.Now()), nil)
	if err == nil || b.buys != 0 {
		t.Error("changed history retained old Kelly admission", err, b.buys)
	}
}

func TestKellyFinalAdapterWaitMustRecheckNewHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &preflightContextBroker{executionOriginBroker: &executionOriginBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}, t: t, path: path}}
	store := kellyRawStore(t, kellyTenLosses(time.Now()))
	e := recoveryEngine(t, path, b, store)
	e.cfg.KellyCap, e.cfg.MaxShare = true, .2
	rc := e.rk.Config()
	rc.MaxPosShare = .2
	e.rk = risk.New(rc)
	if f := e.kellySizeFactor(); f != .2 {
		t.Fatal(f)
	}
	b.beforeGuard = func() {
		tr := kellyFinancialTrade("during-adapter-wait", 20, time.Now().Add(-time.Second))
		tr.CommissionSource = "estimated"
		if err := store.Add(tr); err != nil {
			t.Fatal(err)
		}
	}
	err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 3, Price: 100, StopDist: .05}, time.Now()), nil)
	if err == nil || len(b.requests) != 0 {
		t.Error("late history mutation reached broker", err, len(b.requests))
	}
}
