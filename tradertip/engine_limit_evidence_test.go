package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"tradertip/internal/broker"
)

func TestLimitEvidenceOverpricedSubmissionBlocksRetryAfterRestart(t *testing.T) {
	b := &malformedSubmissionBroker{response: &broker.Order{ID: "external", Ticker: "A",
		IsBuy: true, Shares: 10, FilledShares: 3, Price: 101, Status: broker.StatusPartial}}
	path := filepath.Join(t.TempDir(), "state.json")
	e := recoveryEngine(t, path, b, nil)
	a := Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100}
	var uncertain *broker.UncertainExecutionError
	if err := e.place(context.Background(), a, nil); !errors.As(err, &uncertain) {
		t.Fatalf("expected uncertain limit execution, got %v", err)
	}
	pending, err := readPendingSubmissions(path + ".submissions.jsonl")
	if err != nil || len(pending) != 1 {
		t.Fatalf("unverified intent lost: count=%d err=%v", len(pending), err)
	}
	restored := recoveryEngine(t, path, b, nil)
	restored.RestoreState()
	if err := restored.place(context.Background(), a, nil); err == nil || b.buys != 1 {
		t.Fatalf("unexpected dispatch after restart: calls=%d err=%v", b.buys, err)
	}
}

func TestLimitEvidenceCancelledAdmissionSurvivesRestart(t *testing.T) {
	for _, filled := range []int{0, 4} {
		path := filepath.Join(t.TempDir(), "engine.json")
		e := proactiveBudgetFixture(t, path)
		fee := 0.0
		if filled > 0 {
			fee = 0.4
		}
		b := &malformedSubmissionBroker{response: &broker.Order{ID: "admitted", Ticker: "SBER", IsBuy: true,
			Shares: 10, FilledShares: filled, Price: 100, Status: statusCanceled, Commission: &fee}}
		e.br = b
		a := Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}
		if err := e.place(context.Background(), a, nil); err != nil {
			t.Fatal(err)
		}
		restored := proactiveBudgetFixture(t, path)
		restored.br = b
		restored.RestoreState()
		budget := restored.cfg.Proactive.BudgetState()
		if budget.Unknown || budget.Entries != 1 || restored.entryCountSnapshot() != 1 || budget.PnL != -fee {
			t.Errorf("filled=%d: lost admitted entry or cash on restart: %+v", filled, budget)
		}
		a.Ticker = "NEXT"
		if err := restored.place(context.Background(), a, nil); err == nil || b.buys != 1 {
			t.Errorf("second dispatch after exhausted admission: %v, calls=%d", err, b.buys)
		}
	}
}

func TestLimitEvidenceNewFillCannotHideInPreviousAverage(t *testing.T) {
	for _, buy := range []bool{true, false} {
		first, next := 90., 110.
		if !buy {
			first, next = 110, 90
		}
		p := &PendingOrder{Shares: 10, IsBuy: buy, ExecutionType: "limit", Price: 100, Filled: 5, FilledNotional: 5 * first}
		s := &broker.OrderState{Status: statusFilled, FilledShares: 10, Price: (first + next) / 2}
		if _, err := checkedEngineObservation(p, s); err == nil {
			t.Errorf("buy=%v: incremental execution at %v accepted", buy, next)
		}
		s.Price = (first + 100) / 2
		if _, err := checkedEngineObservation(p, s); err != nil {
			t.Fatal(err)
		}
		p.ExecutionType = "market"
		s.Price = (first + next) / 2
		if _, err := checkedEngineObservation(p, s); err != nil {
			t.Fatal("market reference treated as a limit", err)
		}
	}
}

func TestLimitEvidenceFeeWithoutFillSurvivesCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	fee := 1.25
	b := &malformedSubmissionBroker{response: &broker.Order{ID: "cancel-fee", Ticker: "A",
		IsBuy: true, Shares: 10, Price: 100, Status: statusCanceled, Commission: &fee}}
	e := recoveryEngine(t, path, b, nil)
	a := Action{Ticker: "A", IsBuy: true, Price: 100, Shares: 10}
	if err := e.place(context.Background(), a, nil); err != nil {
		t.Fatal(err)
	}
	restored := recoveryEngine(t, path, b, nil)
	restored.RestoreState()
	if restored.accountingIssues["A"] == "" || restored.checkAccountingOrder(a) == nil {
		t.Error("unattributed fee lost on restart")
	}
	if restored.ledger["A"] != nil || restored.entryCountSnapshot() != 1 {
		t.Error("expected one accepted order and zero positions")
	}
	if raw, err := os.ReadFile(path + ".fee-observations.jsonl"); err != nil || len(raw) == 0 {
		t.Error("fee evidence missing", err)
	}
}
