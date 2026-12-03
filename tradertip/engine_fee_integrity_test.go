package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
)

func TestLateFeeObservationPersistsWithoutRewritingTheEarlierFill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	p := &PendingOrder{OrderID: "order-17", Ticker: "A", Shares: 10, Filled: 10, FilledCommission: 2, FeeSource: "broker"}
	reported := 3.5
	fee, _ := e.cumulativeFeeLocked(p, 0, 0, &reported)
	if fee != 0 || p.FilledCommission != 2 {
		t.Fatal("late fee silently rewrote a settled fill")
	}
	data, err := os.ReadFile(path + ".fee-observations.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var event struct {
		OrderID  string  `json:"order_id"`
		Reported string  `json:"reported_commission"`
		Previous float64 `json:"previous_commission"`
	}
	if err = json.Unmarshal(data, &event); err != nil || event.OrderID != "order-17" || event.Reported != "3.5" || event.Previous != 2 {
		t.Fatalf("fee evidence lost: %+v %v", event, err)
	}
	restarted := recoveryEngine(t, path, &fakeBroker{}, nil)
	restarted.RestoreState()
	if restarted.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("restart cleared late-fee hold")
	}
}

func TestFeeEvidenceFailureMarksClosedTradeAsDisputed(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(parent, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	e := recoveryEngine(t, filepath.Join(parent, "engine.json"), &fakeBroker{}, nil)
	p := &PendingOrder{OrderID: "order-17", Ticker: "A", Shares: 1, Filled: 1}
	reported := 1.
	e.cumulativeFeeLocked(p, 1, 100, &reported)
	if e.accountingIssues["*"] == "" {
		t.Fatal("fee evidence failure did not hold the account")
	}
	closed := makeClosedTrade(e, "A", &ledgerPos{opened: 1, avg: 100, realized: 2, commission: 1, entryCaptured: true}, 102, false, "fixture", time.Now(), 1)
	if !strings.Contains(closed.AccountingIssue, "cannot persist broker commission evidence") {
		t.Fatal("global accounting dispute missing from closed trade")
	}
}

func TestExplicitBrokerZeroDoesNotReassignEarlierEstimatedFees(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	p := &PendingOrder{Ticker: "A", Shares: 10, Filled: 10, FilledCommission: 1, FeeSource: "estimated"}
	zero := 0.
	fee, source := e.cumulativeFeeLocked(p, 5, 100, &zero)
	if fee != 0 || source != "estimated" || p.FilledCommission != 1 || len(e.accountingIssues) == 0 {
		t.Fatal("earlier estimated fee was assigned as a refund to a later execution")
	}
}

func TestInvalidCumulativeCommissionCannotPassAsBrokerFact(t *testing.T) {
	for _, newly := range []int{0, 2} {
		for _, reported := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1} {
			e := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{CommissionPct: .001}, false)
			p := &PendingOrder{OrderID: "test", Ticker: "A", Shares: 10, Filled: 5 + newly, FilledCommission: 1, FeeSource: "broker"}
			fee, source := e.cumulativeFeeLocked(p, newly, 100, &reported)
			if len(e.accountingIssues) == 0 {
				t.Fatalf("newly=%d invalid reported fee %v was not held", newly, reported)
			}
			if math.IsNaN(fee) || math.IsInf(fee, 0) || fee < 0 || p.FilledCommission < 1 {
				t.Fatal("invalid fee corrupted recorded costs")
			}
			if newly > 0 && source == "broker" {
				t.Fatal("invalid fee presented as broker fact")
			}
		}
	}
}

func TestDecreasingConfirmedCumulativeFeeRequiresReconciliation(t *testing.T) {
	e := NewEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{CommissionPct: .001}, false)
	p := &PendingOrder{OrderID: "test", Ticker: "A", Shares: 10, Filled: 7, FilledCommission: 2, FeeSource: "broker"}
	reported := 1.5
	fee, source := e.cumulativeFeeLocked(p, 2, 100, &reported)
	if len(e.accountingIssues) == 0 || fee < 0 || source == "broker" || p.FilledCommission < 2 {
		t.Fatalf("broker correction silently reassigned to a later fill: %v %s %+v", fee, source, p)
	}
}
