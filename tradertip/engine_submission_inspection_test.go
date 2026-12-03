package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/broker"
)

type inspectingBroker struct {
	identityBroker
	account string
	reads   int
	lookup  func(broker.OrderRequest) (broker.SubmissionObservation, error)
}

func (b *inspectingBroker) SelectedAccountID() string {
	if b.account != "" {
		return b.account
	}
	return "selected"
}

func (b *inspectingBroker) LookupSubmission(_ context.Context, r broker.OrderRequest) (broker.SubmissionObservation, error) {
	b.reads++
	if b.lookup != nil {
		return b.lookup(r)
	}
	return inspectionObservation(r), nil
}

func inspectionObservation(r broker.OrderRequest) broker.SubmissionObservation {
	return broker.SubmissionObservation{RequestID: r.RequestID, AccountID: "selected", RetrievedAt: time.Now(), Order: broker.Order{ID: "exchange-" + r.RequestID, Ticker: r.Ticker, IsBuy: r.IsBuy, Shares: r.Shares, FilledShares: r.Shares, Price: r.Limit, FilledPrice: 100, Status: broker.StatusFilled}}
}

func inspectionEngine(t *testing.T) (*Engine, *inspectingBroker) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &inspectingBroker{identityBroker: identityBroker{t: t, path: path}}
	e := recoveryEngine(t, path, b, nil)
	if _, err := e.beginSubmission(Action{Ticker: "A", IsBuy: true, Shares: 5}, 100); err != nil {
		t.Fatal(err)
	}
	e.restoreSubmissions()
	return e, b
}

func inspectionFiles(t *testing.T, path string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(path), entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[entry.Name()] = string(data)
	}
	return out
}

func TestSubmissionInspectionCannotApplyFillsOrClearHolds(t *testing.T) {
	e, b := inspectionEngine(t)
	before := inspectionFiles(t, e.statePath)
	b.lookup = func(r broker.OrderRequest) (broker.SubmissionObservation, error) {
		if !e.orderMu.TryLock() {
			t.Fatal("broker read holds the execution lock")
		}
		e.orderMu.Unlock()
		return inspectionObservation(r), nil
	}
	for i := 0; i < 2; i++ {
		report, err := e.InspectSubmissions(context.Background(), 0)
		if err != nil || len(report.Items) != 1 || report.Items[0].Status != "observed_requires_review" || !report.ReadOnly || !report.RequiresReconciliation {
			t.Fatalf("bad report: %+v %v", report, err)
		}
	}
	if len(e.ledger) != 0 || len(e.pending) != 0 || len(b.requests) != 0 || b.buys+b.sells+b.cancels != 0 || !e.uncertainTickers["A"] {
		t.Fatal("inspection mutated execution state")
	}
	if !reflect.DeepEqual(before, inspectionFiles(t, e.statePath)) {
		t.Fatal("inspection rewrote journal or holds")
	}
	if e.checkAccountingOrder(Action{Ticker: "A", IsBuy: true, Shares: 5}) == nil {
		t.Fatal("observation authorised resumption")
	}
}

func TestSubmissionInspectionReportsUnresolvedFailures(t *testing.T) {
	for _, tc := range []struct{ name, status string }{
		{"not found", "not_found_unresolved"}, {"mismatch", "identity_mismatch"}, {"different account", "identity_mismatch"}, {"stale", "lookup_failed"}, {"offline", "lookup_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, b := inspectionEngine(t)
			b.lookup = func(r broker.OrderRequest) (broker.SubmissionObservation, error) {
				o := inspectionObservation(r)
				switch tc.name {
				case "not found":
					return o, broker.ErrSubmissionNotLocated
				case "mismatch":
					o.Order.Ticker = "B"
				case "different account":
					o.AccountID = "other"
				case "stale":
					o.RetrievedAt = time.Now().Add(-time.Minute)
				case "offline":
					return o, errors.New("private transport details")
				}
				return o, nil
			}
			report, err := e.InspectSubmissions(context.Background(), 0)
			if err != nil || report.Items[0].Status != tc.status || report.Items[0].Observation != nil || !report.RequiresReconciliation || !e.uncertainTickers["A"] {
				t.Fatalf("unresolved failure became evidence: %+v %v", report, err)
			}
		})
	}
}

func TestSubmissionInspectionChecksOriginalAccountBeforeBrokerRead(t *testing.T) {
	for _, tc := range []struct{ recorded, want string }{
		{"old-account", "submission_account_mismatch"},
		{"", "submission_account_unverified"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			e, b := inspectionEngine(t)
			rows := readSubmissionEvents(t, e.statePath)
			rows[0].AccountSHA256 = ""
			if tc.recorded != "" {
				rows[0].AccountSHA256 = adaptiveSourceHash([]byte(tc.recorded))
			}
			path := e.statePath + ".submissions.jsonl"
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := appendAccountingJSON(path, rows[0]); err != nil {
				t.Fatal(err)
			}
			before := inspectionFiles(t, e.statePath)
			report, err := e.InspectSubmissions(context.Background(), 0)
			if err != nil || len(report.Items) != 1 || report.Items[0].Status != tc.want || report.Items[0].Observation != nil || !report.RequiresReconciliation || b.reads != 0 {
				t.Fatalf("account mismatch went to broker: %+v, %v (reads=%d)", report, err, b.reads)
			}
			if !reflect.DeepEqual(before, inspectionFiles(t, e.statePath)) {
				t.Fatal("account mismatch rewrote the local journal")
			}
		})
	}
}

func TestSubmissionInspectionSkipsLegacyAndCompletedIntents(t *testing.T) {
	e, b := inspectionEngine(t)
	pending, err := readPendingSubmissions(e.statePath + ".submissions.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	e.finishSubmission(pending[0].ID, "A", "exchange")
	legacy := submissionEvent{ID: "submission-legacy", Ticker: "B", At: time.Now()}
	if err := appendAccountingJSON(e.statePath+".submissions.jsonl", legacy); err != nil {
		t.Fatal(err)
	}
	report, err := e.InspectSubmissions(context.Background(), 0)
	if err != nil || report.TotalPending != 1 || report.Items[0].Status != "legacy_without_broker_id" || b.reads != 0 {
		t.Fatalf("guessed a broker ID for old records: %+v %v", report, err)
	}
}

func TestSubmissionInspectionBoundsWorkAndReportsTruncation(t *testing.T) {
	e, b := inspectionEngine(t)
	for i := 0; i < maxSubmissionLookups; i++ {
		if _, err := e.beginSubmission(Action{Ticker: "A", IsBuy: true, Shares: 5}, 100); err != nil {
			t.Fatal(err)
		}
	}
	report, err := e.InspectSubmissions(context.Background(), 0)
	if err != nil || report.TotalPending != maxSubmissionLookups+1 || !report.Truncated || len(report.Items) != maxSubmissionLookups || b.reads != maxSubmissionLookups {
		t.Fatalf("unbounded or misleading report: %+v %v", report, err)
	}
	if report.NextOffset == nil || *report.NextOffset != maxSubmissionLookups {
		t.Fatal("missing continuation offset")
	}
	page, err := e.InspectSubmissions(context.Background(), *report.NextOffset)
	if err != nil || page.Truncated || page.NextOffset != nil || len(page.Items) != 1 || b.reads != maxSubmissionLookups+1 {
		t.Fatalf("remainder unreachable: %+v %v", page, err)
	}
	if report.Items[0].IntentID == page.Items[0].IntentID {
		t.Fatal("repeated first page")
	}
}

func TestSubmissionInspectionRejectsBusyCorruptAndCanceledReads(t *testing.T) {
	e, b := inspectionEngine(t)
	e.orderMu.Lock()
	_, err := e.InspectSubmissions(context.Background(), 0)
	e.orderMu.Unlock()
	if !errors.Is(err, errSubmissionInspectionBusy) {
		t.Fatalf("busy execution not respected: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.InspectSubmissions(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation")
	}
	if err := appendAccountingJSON(e.statePath+".submissions.jsonl", map[string]string{"bad": "event"}); err != nil {
		t.Fatal(err)
	}
	if report, err := e.InspectSubmissions(context.Background(), 0); err == nil || len(report.Items) != 0 || b.reads != 0 {
		t.Fatalf("partial corrupt evidence returned: %+v %v", report, err)
	}
}

func TestSubmissionInspectionDoesNotPublishEvidenceAfterCancellation(t *testing.T) {
	e, b := inspectionEngine(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b.lookup = func(r broker.OrderRequest) (broker.SubmissionObservation, error) {
		cancel()
		return inspectionObservation(r), nil
	}
	report, err := e.InspectSubmissions(ctx, 0)
	if err != nil || report.Items[0].Observation != nil || report.Items[0].Status != "not_checked_timeout" {
		t.Fatalf("expired evidence published: %+v %v", report, err)
	}
}
