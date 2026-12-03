package main

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/execution"
)

func TestFeeAttributionFirstExplicitZeroIsConfirmed(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cost = execution.CostModel{CommissionPct: .001}
	p := &PendingOrder{Ticker: "A", OrderID: "zero", Shares: 10, Filled: 10}
	zero := 0.
	e.mu.Lock()
	fee, source := e.cumulativeFeeLocked(p, 10, 100, &zero)
	e.mu.Unlock()
	if fee != 0 || source != "broker" || p.FilledCommission != 0 || len(e.accountingIssues) != 0 {
		t.Fatal("a complete first fill with explicit zero commission was not recorded")
	}
}

func TestFeeAttributionConfirmedWatermarkIsExactAndDuplicateIsNoop(t *testing.T) {
	amounts := []float64{0, 1e-9, .01, .1, .2, .3, .7, 1.1, 2.15, 5.3, 12.5}
	for _, previous := range amounts {
		for _, total := range amounts {
			if total < previous {
				continue
			}
			e := recoveryEngine(t, "", &fakeBroker{}, nil)
			p := &PendingOrder{Ticker: "A", OrderID: "exact", Shares: 10, Filled: 10, FilledCommission: previous, FeeSource: "broker"}
			e.mu.Lock()
			fee, source := e.cumulativeFeeLocked(p, 5, 100, &total)
			duplicate, _ := e.cumulativeFeeLocked(p, 0, 0, &total)
			e.mu.Unlock()
			if fee != total-previous || source != "broker" || p.FilledCommission != total || duplicate != 0 || len(e.accountingIssues) != 0 {
				t.Fatalf("confirmed prefix %v -> %v: fee=%v source=%s watermark=%v", previous, total, fee, source, p.FilledCommission)
			}
		}
	}
}

func TestFeeAttributionEqualEstimateIsStillUnconfirmedHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	p := &PendingOrder{Ticker: "A", OrderID: "same-amount", Shares: 10, Filled: 10, FilledCommission: 1, FeeSource: "estimated"}
	reported := 1.
	e.mu.Lock()
	fee, source := e.cumulativeFeeLocked(p, 0, 0, &reported)
	e.mu.Unlock()
	if fee != 0 || source != "estimated" || p.FilledCommission != 1 || len(e.accountingIssues) == 0 {
		t.Fatal("amount equality was treated as historical fee confirmation")
	}
	data, err := os.ReadFile(path + ".fee-observations.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var event struct {
		NewShares      int    `json:"new_shares"`
		Allocation     string `json:"allocation"`
		PreviousSource string `json:"previous_source"`
		Reported       string `json:"reported_commission"`
	}
	if json.Unmarshal(data, &event) != nil || event.NewShares != 0 || event.Reported != "1" || event.PreviousSource != "estimated" || event.Allocation != "cumulative_only_requires_reconciliation" {
		t.Fatalf("lost equal-but-unverified fee observation: %s", data)
	}
}

func TestFeeAttributionPartialFillCheckpointPreservesProvisionalBasisAndHold(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.cost = execution.CostModel{CommissionPct: .001}
	p := &PendingOrder{Ticker: "A", OrderID: "partial", IsBuy: true, Shares: 10, Price: 100, Status: statusPartial}
	e.pending = append(e.pending, p)
	apply := func(total int, reported *float64) {
		t.Helper()
		e.fillMu.Lock()
		defer e.fillMu.Unlock()
		e.mu.Lock()
		n, price := e.advanceFillLocked(p, total, 100)
		fee, source := e.cumulativeFeeLocked(p, n, price, reported)
		if total == p.Shares {
			p.Status = statusFilled
		}
		evidence := orderFillEvidenceLocked(p)
		e.mu.Unlock()
		e.applyFillRecordedSerial("A", true, n, price, fee, "fixture", "", nil, time.Now(), true, source, evidence)
	}
	apply(5, nil)
	total := .1
	apply(10, &total)
	journal, err := readOrderFillJournal(context.Background(), path+".fills.jsonl")
	local := journal.Orders["partial"]
	if err != nil || !local.CoverageComplete || local.FeesConfirmed || local.RecordedDeltas != 2 || local.CumulativeCommission != 1 || local.CumulativeShares != 10 {
		t.Fatalf("wrong durable fill watermarks: %+v %v", local, err)
	}
	data, err := os.ReadFile(path + ".fee-observations.jsonl")
	if err != nil || !strings.Contains(string(data), `"reported_commission":"0.1"`) || !strings.Contains(string(data), `"allocation":"unconfirmed_prefix_requires_reconciliation"`) {
		t.Fatal("broker observation was replaced by the provisional accounting basis")
	}
	restarted := recoveryEngine(t, path, &fakeBroker{}, nil)
	restarted.RestoreState()
	if restarted.ledger["A"].qty != 10 || restarted.ledger["A"].commission != 1 || !restarted.ledger["A"].commissionEstimated || restarted.accountingIssues["A"] == "" {
		t.Fatal("restart lost execution facts or unresolved fee hold")
	}
	if restarted.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1}) == nil {
		t.Fatal("restart permitted entries before financial reconciliation")
	}
	if err := restarted.checkAccountingOrder(Action{Ticker: "A", Shares: 10}); err != nil {
		t.Fatalf("accounting hold blocked an ordinary reduction: %v", err)
	}
}

func TestFeeAttributionKnownAndMissingSnapshotsDoNotChangeOldCommissionSource(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cost = execution.CostModel{CommissionPct: .001}
	p := &PendingOrder{Ticker: "A", OrderID: "mixed", Shares: 10, Filled: 5}
	first := .3
	e.mu.Lock()
	fee, source := e.cumulativeFeeLocked(p, 5, 100, &first)
	if fee != .3 || source != "broker" {
		t.Fatal("initial snapshot lost")
	}
	p.Filled = 7
	fee, source = e.cumulativeFeeLocked(p, 2, 100, nil)
	if fee != .2 || source != "estimated" {
		t.Fatal("missing next fee became a confirmed fee")
	}
	p.Filled = 10
	last := .7
	fee, source = e.cumulativeFeeLocked(p, 3, 100, &last)
	e.mu.Unlock()
	if math.Abs(fee-.3) > 1e-12 || source != "estimated" || math.Abs(p.FilledCommission-.8) > 1e-12 || len(e.accountingIssues) == 0 {
		t.Fatal("mixed fee prefix silently promoted after another fill")
	}
}

func TestFeeAttributionCommissionBaselineRequiresEarlierQuantity(t *testing.T) {
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cost = execution.CostModel{CommissionPct: .001}
	p := &PendingOrder{Ticker: "A", OrderID: "orphan-baseline", Shares: 10, Filled: 10, FilledCommission: 1, FeeSource: "broker"}
	total := 2.
	e.mu.Lock()
	fee, source := e.cumulativeFeeLocked(p, 10, 100, &total)
	e.mu.Unlock()
	if fee != 1 || source != "estimated" || p.FilledCommission != 2 || len(e.accountingIssues) == 0 {
		t.Fatal("orphan baseline subtracted from an unrelated first fill")
	}
	if cumulativeFeeAllocation(&PendingOrder{Filled: 10, FilledCommission: 1}, 10, 2) != "baseline_without_prefix_requires_reconciliation" {
		t.Fatal("wrong baseline observation classification")
	}
}

func TestFeeAttributionRepeatedUnresolvedObservationIsNotWrittenTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	p := &PendingOrder{Ticker: "A", OrderID: "repeated", Shares: 10, Filled: 10, FilledCommission: 1, FeeSource: "estimated"}
	reported := 1.
	e.mu.Lock()
	for i := 0; i < 10; i++ {
		e.cumulativeFeeLocked(p, 0, 0, &reported)
	}
	reported = 1.1
	for i := 0; i < 10; i++ {
		e.cumulativeFeeLocked(p, 0, 0, &reported)
	}
	e.mu.Unlock()
	data, err := os.ReadFile(path + ".fee-observations.jsonl")
	if err != nil || strings.Count(string(data), "\n") != 2 {
		t.Fatalf("identical observations were repeatedly fsynced: %s %v", data, err)
	}
	// JSON/checkpoints do not carry an authority to suppress new observations.
	encoded, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var restored PendingOrder
	if json.Unmarshal(encoded, &restored) != nil || restored.feeObservationDigest != [32]byte{} {
		t.Fatal("transient observation cache restored from checkpoint")
	}
	e.mu.Lock()
	e.cumulativeFeeLocked(&restored, 0, 0, &reported)
	e.mu.Unlock()
	data, err = os.ReadFile(path + ".fee-observations.jsonl")
	if err != nil || strings.Count(string(data), "\n") != 3 {
		t.Fatal("first post-restart observation was suppressed")
	}
}
