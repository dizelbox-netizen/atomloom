package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/broker"
)

func TestCompletedSubmissionInspectionDetectsLateCommissionReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &inspectingBroker{identityBroker: identityBroker{t: t, path: path}}
	e := recoveryEngine(t, path, b, nil)
	r, err := e.beginSubmission(Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, ProactBranch: "branch", ProactMul: .5}, 100)
	if err != nil {
		t.Fatal(err)
	}
	id := "exchange-" + r.RequestID
	e.finishSubmission(r.RequestID, "A", id)
	writeEvidence(t, path+".fills.jsonl", evidenceRecord(id, 10, 10, 100, 1000, 1, 1))
	before := inspectionFiles(t, path)
	b.lookup = func(r broker.OrderRequest) (broker.SubmissionObservation, error) {
		o := inspectionObservation(r)
		fee := 2.
		o.Order.Commission = &fee
		return o, nil
	}
	report, err := e.InspectSubmissionHistory(context.Background(), 0, "completed")
	if err != nil || report.TotalPending != 0 || report.TotalMatched != 1 || len(report.Items) != 1 {
		t.Fatalf("completed request missing: %+v %v", report, err)
	}
	item := report.Items[0]
	if !item.Completed || item.BrokerOrderID != id || item.Comparison != "commission_mismatch" || item.ProactBranch != "branch" || !report.RequiresReconciliation {
		t.Fatalf("late fee missed: %+v", report)
	}
	if len(e.ledger) != 0 || len(e.accountingIssues) != 0 || !reflect.DeepEqual(before, inspectionFiles(t, path)) || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("read-only inspection mutated trading")
	}
	old, err := e.InspectSubmissions(context.Background(), 0)
	if err != nil || len(old.Items) != 0 {
		t.Fatal("legacy pending API contract changed")
	}
}

func TestCompletedSubmissionInspectionRejectsOtherBrokerOrder(t *testing.T) {
	e, b := inspectionEngine(t)
	pending, err := readPendingSubmissions(e.statePath + ".submissions.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	e.finishSubmission(pending[0].ID, "A", "different-order")
	b.lookup = func(r broker.OrderRequest) (broker.SubmissionObservation, error) {
		return inspectionObservation(r), nil
	}
	r, err := e.InspectSubmissionHistory(context.Background(), 0, "all")
	if err != nil || r.Items[0].Status != "identity_mismatch" || r.Items[0].Observation != nil {
		t.Fatalf("wrong order accepted: %+v %v", r, err)
	}
}

func TestCompletedSubmissionInspectionRejectsSharedExchangeIDAcrossAccounts(t *testing.T) {
	e, b := inspectionEngine(t)
	pending, err := readPendingSubmissions(e.statePath + ".submissions.jsonl")
	if err != nil || len(pending) != 1 {
		t.Fatal("missing selected-account intent", err)
	}
	id := "exchange-" + pending[0].ID
	e.finishSubmission(pending[0].ID, "A", id)
	b.account = "another-account"
	other, err := e.beginSubmission(Action{Ticker: "A", IsBuy: true, Shares: 5}, 100)
	if err != nil {
		t.Fatal(err)
	}
	e.finishSubmission(other.RequestID, "A", id)
	b.account = "selected"
	writeEvidence(t, e.statePath+".fills.jsonl", evidenceRecord(id, 5, 5, 100, 500, 1, 1))
	r, err := e.InspectSubmissionHistory(context.Background(), 0, "completed")
	if err != nil || len(r.Items) != 2 || b.reads != 1 || r.Items[0].Status != "identity_mismatch" ||
		r.Items[1].Status != "submission_account_mismatch" || r.Items[0].LocalFills != nil || r.Items[1].LocalFills != nil {
		t.Fatalf("ambiguous exchange ID claimed local executions: %+v, %v (reads=%d)", r, err, b.reads)
	}
}

func TestSubmissionHistoryValidatesCompleteStream(t *testing.T) {
	for _, bad := range []string{"truncated", "unknown field", "duplicate completion", "backward completion", "invalid suffix"} {
		t.Run(bad, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, &fakeBroker{}, nil)
			r, err := e.beginSubmission(Action{Ticker: "A", IsBuy: true, Shares: 1}, 100)
			if err != nil {
				t.Fatal(err)
			}
			e.finishSubmission(r.RequestID, "A", "order")
			side := path + ".submissions.jsonl"
			raw, err := os.ReadFile(side)
			if err != nil {
				t.Fatal(err)
			}
			switch bad {
			case "truncated":
				err = os.WriteFile(side, raw[:len(raw)-1], 0600)
			case "unknown field":
				err = appendAccountingJSON(side, map[string]any{"id": "legacy", "ticker": "A", "unexpected": true})
			case "duplicate completion":
				err = appendAccountingJSON(side, submissionEvent{Version: 1, ID: r.RequestID, Ticker: "A", Done: true, At: time.Now()})
			case "backward completion":
				events := readSubmissionEvents(t, path)
				events[1].At = events[0].At.Add(-time.Hour)
				err = os.WriteFile(side, nil, 0600)
				if err == nil {
					for _, ev := range events {
						if err = appendAccountingJSON(side, ev); err != nil {
							break
						}
					}
				}
			case "invalid suffix":
				err = appendAccountingBytes(side, []byte("{\n"))
			}
			if err != nil {
				t.Fatal(err)
			}
			if records, err := readSubmissionHistory(side); err == nil || len(records) != 0 {
				t.Fatal("partial/corrupt history published")
			}
		})
	}
}

func TestCompletedSubmissionInspectionScopeAndPagination(t *testing.T) {
	e, _ := inspectionEngine(t)
	for i := 0; i < 22; i++ {
		r, err := e.beginSubmission(Action{Ticker: "A", IsBuy: true, Shares: 1}, 100)
		if err != nil {
			t.Fatal(err)
		}
		e.finishSubmission(r.RequestID, "A", "exchange-"+r.RequestID)
	}
	r, err := e.InspectSubmissionHistory(context.Background(), 0, "completed")
	if err != nil || r.TotalPending != 1 || r.TotalMatched != 22 || len(r.Items) != 20 || r.NextOffset == nil {
		t.Fatalf("bad page: %+v %v", r, err)
	}
	r, err = e.InspectSubmissionHistory(context.Background(), *r.NextOffset, "completed")
	if err != nil || len(r.Items) != 2 || r.Truncated {
		t.Fatal("bad final page")
	}
	if _, err = e.InspectSubmissionHistory(context.Background(), 0, "arbitrary"); err != errSubmissionInspectionScope {
		t.Fatal("invalid scope accepted")
	}
}
