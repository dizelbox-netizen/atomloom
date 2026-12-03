package main

import (
	"context"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/risk"
	"tradertip/internal/trades"
)

// Keep these tests on existing APIs so the exact frozen AF1 implementation can
// reproduce the live-vs-reload admission discrepancy without altered production.
func TestAdaptiveAdmissionRegressionOnlineUnknownCostsMustHold(t *testing.T) {
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	tr := admittedLearningTrade("unknown-costs", -10, time.Now().Add(-time.Second))
	tr.CommissionSource = "estimated"
	a.account(tr)
	if !a.status().NeedsRebuild || a.scale() != 0 || !a.blocked("A") {
		t.Fatal("online rejection permitted new risk while store reload rejects the same history", a.status())
	}
}

type admissionMissingCommissionBroker struct{ *workflowTestBroker }

func (b *admissionMissingCommissionBroker) Buy(ticker string, quantity int, price float64) (*broker.Order, error) {
	order, err := b.workflowTestBroker.Buy(ticker, quantity, price)
	if order != nil {
		order.Commission = nil
	}
	return order, err
}

func (b *admissionMissingCommissionBroker) Sell(ticker string, quantity int, price float64) (*broker.Order, error) {
	order, err := b.workflowTestBroker.Sell(ticker, quantity, price)
	if order != nil {
		order.Commission = nil
	}
	return order, err
}

func TestAdaptiveAdmissionRegressionMissingCommissionIndependentOfLearner(t *testing.T) {
	b := &admissionMissingCommissionBroker{workflowTestBroker: &workflowTestBroker{cash: 10000}}
	e := recoveryEngine(t, "", b, nil)
	e.cfg.MaxShare = .1
	if e.adaptiveSource() != nil {
		t.Fatal("independent risk control must not depend on the adaptive learner")
	}
	first := freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 2, Price: 100}, time.Now())
	_ = e.place(context.Background(), first, nil) // the already executed fill must be retained even if a hold is returned
	if b.quantity != 2 || b.requests != 1 {
		t.Fatal("negative control must obtain one actual synthetic fill", b.requests, b.quantity)
	}
	if err := e.place(context.Background(), Action{Ticker: "SBER", Shares: 2, Price: 100}, nil); err != nil || b.quantity != 0 || b.requests != 2 {
		t.Fatal("unknown costs must not block a protective closing sale", err)
	}
	err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "SBER", IsBuy: true, Shares: 1, Price: 100}, time.Now()), nil)
	if err == nil || b.requests != 2 {
		t.Fatal("unconfirmed actual execution costs permitted new risk with the adaptive learner disabled", err, b.requests)
	}
}

func TestAdaptiveAdmissionRegressionLateFeeDisputeMustNotBlockKnownExit(t *testing.T) {
	revisedFee := .5
	b := &urgentExitBroker{final: map[string]broker.OrderState{"bx-old": {FilledShares: 7, Price: 100, Commission: &revisedFee}}}
	e := recoveryEngine(t, "", b, nil)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 15, avg: 100}
	e.prevPrice["A"] = 100
	addWorking(e, "old", "A", false, 10, 100.3)
	p := e.pending[0]
	p.Status, p.Filled, p.FilledNotional, p.FilledCommission, p.FeeSource = statusPartial, 5, 500, 1, "broker"
	if err := e.place(context.Background(), Action{Ticker: "A", Shares: 10, EODExit: true}, nil); err != nil {
		t.Fatal("a disputed fee must not freeze a confirmed remaining position", err)
	}
	// Seven cumulative sales minus five already consumed = two new shares.
	// The position therefore has eight shares left. The disputed fee stays held.
	if e.accountingIssues["A"] == "" || e.ledger["A"].qty != 8 || len(b.submitted) != 1 || b.submitted[0].Shares != 8 || b.submitted[0].IsBuy {
		t.Fatal("fee uncertainty changed verified quantity or weakened the entry hold", b.submitted)
	}
}

func TestAdaptiveAdmissionRegressionNativeCloseMustReportRejectedOutcome(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	e.SetAdaptive(a)
	var closed *trades.Trade
	e.onClosed = func(tr trades.Trade) { closed = &tr }
	entry := time.Now().Add(-time.Hour)
	e.fillMu.Lock()
	e.applyFillSerial("A", true, 10, 100, 1, "entry", "", nil, entry, true, "estimated")
	e.applyFillSerial("A", false, 10, 99, 1, "exit", "", nil, time.Now(), true, "broker")
	e.fillMu.Unlock()
	if closed == nil || trades.LearningOutcomeExclusion(*closed, time.Now()) != "unconfirmed_commission" {
		t.Fatal("negative control must close an outcome with unconfirmed entry costs", closed)
	}
	s := a.status()
	if !s.NeedsRebuild || s.Scale != 0 || s.Admission.InputRecords != 1 || s.Admission.Excluded["unconfirmed_commission"] != 1 {
		t.Fatal("native close disappeared before the adaptive admission boundary", s)
	}
}

func TestAdaptiveAdmissionRegressionUnknownOutcomeDuringRPCStopsDispatch(t *testing.T) {
	b := &adaptiveLateLossBroker{snapshotBroker: validSnapshotBroker()}
	e := recoveryEngine(t, "", b, nil)
	e.cfg.MaxShare = .1
	rc := e.rk.Config()
	rc.MaxPosShare = .2
	e.rk = risk.New(rc)
	a := NewAdaptive(adaptiveConfig{Streak: 2, Scale: .5})
	e.SetAdaptive(a)
	b.onRead = func() {
		tr := admittedLearningTrade("unknown-during-rpc", -10, time.Now().Add(-time.Second))
		tr.AccountingIssue = "unresolved execution"
		e.accountAdaptiveOutcome(tr)
	}
	err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 9, Price: 100}, time.Now()), nil)
	if err == nil || b.buys != 0 || !a.status().NeedsRebuild {
		t.Fatal("unknown financial outcome admitted during account RPC did not stop dispatch", err, a.status())
	}
}
