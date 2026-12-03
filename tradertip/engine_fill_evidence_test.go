package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
)

func evidenceRecord(id string, shares, cumulative int, price, notional, fee, cumulativeFee float64) fillJournalRecord {
	return fillJournalRecord{Version: 1, Ticker: "A", Buy: true, Shares: shares, Price: price, Fee: fee, FeeSource: "broker", At: time.Now().UTC(),
		Order: &orderFillEvidence{OrderID: id, Ticker: "A", Buy: true, RequestedShares: 10, CumulativeShares: cumulative,
			CumulativeNotional: notional, CumulativeCommission: cumulativeFee}}
}

func writeEvidence(t *testing.T, path string, records ...fillJournalRecord) {
	t.Helper()
	for _, r := range records {
		if err := appendAccountingJSON(path, r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFillAttributionSeparatesOrdersOnSameStock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fills.jsonl")
	a := evidenceRecord("a", 4, 4, 100, 400, 1, 1)
	b := evidenceRecord("b", 4, 4, 100, 400, 1, 1)
	c := evidenceRecord("a", 6, 10, 110, 1060, 2, 3)
	writeEvidence(t, path, a, b, c)
	r, err := readOrderFillJournal(context.Background(), path)
	if err != nil || len(r.Orders) != 2 || r.Orders["a"].CumulativeNotional != 1060 || r.Orders["b"].CumulativeShares != 4 {
		t.Fatalf("orders conflated: %+v, %v", r, err)
	}
	if got := r.Orders["a"]; !got.CoverageComplete || !got.FeesConfirmed || got.RecordedDeltas != 2 || got.CumulativeCommission != 3 {
		t.Fatalf("partial-fill totals lost: %+v", got)
	}
}

func TestFillAttributionCapturesWatermarkByValue(t *testing.T) {
	p := &PendingOrder{OrderID: "a", Ticker: "A", IsBuy: true, Shares: 10, Filled: 4, FilledNotional: 400, FilledCommission: 1}
	copy := orderFillEvidenceLocked(p)
	p.Filled, p.FilledNotional, p.OrderID = 10, 1060, "b"
	if copy.OrderID != "a" || copy.CumulativeShares != 4 || copy.CumulativeNotional != 400 {
		t.Fatal("evidence aliases a mutable pending order")
	}
}

func TestFillAttributionMissingPrefixRemainsUnknown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fills.jsonl")
	legacy := evidenceRecord("a", 4, 4, 100, 400, 1, 1)
	legacy.Version, legacy.Order = 0, nil
	writeEvidence(t, path, legacy, evidenceRecord("a", 6, 10, 110, 1060, 2, 3))
	r, err := readOrderFillJournal(context.Background(), path)
	if err != nil || r.LegacyRecords != 1 || r.Orders["a"].CoverageComplete {
		t.Fatalf("invented provenance for legacy fills: %+v %v", r, err)
	}
}

func TestFillAttributionRejectsCorruptSequencesWithoutPartialResults(t *testing.T) {
	for _, kind := range []string{"duplicate", "missing delta", "notional", "commission", "identity", "side", "requested", "version", "empty ID", "ticker", "unknown fee"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "fills.jsonl")
			a := evidenceRecord("a", 4, 4, 100, 400, 1, 1)
			b := evidenceRecord("a", 6, 10, 110, 1060, 2, 3)
			switch kind {
			case "duplicate":
				b = a
			case "missing delta":
				b.Shares = 5
			case "notional":
				b.Order.CumulativeNotional++
			case "commission":
				b.Order.CumulativeCommission++
			case "identity":
				b.Ticker, b.Order.Ticker = "B", "B"
			case "side":
				b.Buy, b.Order.Buy = false, false
			case "requested":
				b.Order.RequestedShares++
			case "version":
				b.Version = 2
			case "empty ID":
				b.Order.OrderID = ""
			case "ticker":
				b.Order.Ticker = "B"
			case "unknown fee":
				b.FeeSource = "some estimate"
			}
			writeEvidence(t, path, a, b)
			r, err := readOrderFillJournal(context.Background(), path)
			if err == nil || r.Available || len(r.Orders) != 0 {
				t.Fatalf("published partial/corrupt evidence: %+v %v", r, err)
			}
		})
	}
}

func TestFillAttributionRejectsTruncatedAndUnsupportedJSON(t *testing.T) {
	raw, err := json.Marshal(evidenceRecord("a", 4, 4, 100, 400, 1, 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{string(raw), string(raw) + "\n{", "null\n", "{}\n", string(raw[:len(raw)-1]) + `,"unexpected":true}` + "\n"} {
		path := filepath.Join(t.TempDir(), "fills.jsonl")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readOrderFillJournal(context.Background(), path); err == nil {
			t.Fatal("accepted incomplete or unsupported journal")
		}
	}
}

func TestFillAttributionFeeCorrectionDoesNotCertifyEarlierEstimate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fills.jsonl")
	a := evidenceRecord("a", 4, 4, 100, 400, 1, 1)
	a.FeeSource = "estimated"
	b := evidenceRecord("a", 6, 10, 110, 1060, -1, 0)
	writeEvidence(t, path, a, b)
	r, err := readOrderFillJournal(context.Background(), path)
	if err != nil || r.Orders["a"].CumulativeCommission != 0 || r.Orders["a"].FeesConfirmed {
		t.Fatalf("estimated old fill became confirmed: %+v %v", r, err)
	}
}

func TestFillAttributionPreservesOverfillAsDisputedEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fills.jsonl")
	r := evidenceRecord("a", 11, 11, 100, 1100, 1, 1)
	writeEvidence(t, path, r)
	got, err := readOrderFillJournal(context.Background(), path)
	if err != nil || !got.Orders["a"].Overfilled || got.Orders["a"].CumulativeShares != 11 {
		t.Fatalf("actual overfill was lost: %+v %v", got, err)
	}
}

func TestFillAttributionRejectsInvalidMoney(t *testing.T) {
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1} {
		r := evidenceRecord("a", 4, 4, 100, 400, 1, 1)
		r.Order.CumulativeNotional = bad
		if r.validate() == nil {
			t.Fatalf("invalid watermark accepted: %v", bad)
		}
	}
}

func TestFillAttributionFailureHoldsAccountButRecordsActualPosition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.fillMu.Lock()
	e.applyFillRecordedSerial("A", true, 4, 100, 1, "test", "", nil, time.Now(), false, "broker", &orderFillEvidence{})
	e.fillMu.Unlock()
	if e.ledger["A"].qty != 4 || e.accountingIssues["A"] == "" {
		t.Fatal("journal error erased broker fact or failed to hold account")
	}
	if _, err := os.Stat(path + ".fills.jsonl"); !os.IsNotExist(err) {
		t.Fatal("invalid attribution was persisted as valid evidence")
	}
}

func TestFillAttributionImmediatePartialRefreshAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &partialThenFullBroker{}
	e := recoveryEngine(t, path, b, nil)
	if err := e.place(context.Background(), Action{Ticker: "SBER", IsBuy: true, Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	id := e.pending[0].OrderID
	r := recoveryEngine(t, path, b, nil)
	r.RestoreState()
	r.refreshWorking(context.Background())
	r.refreshWorking(context.Background())
	journal, err := readOrderFillJournal(context.Background(), path+".fills.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	fills := journal.Orders[id]
	if len(journal.Orders) != 1 || fills.RecordedDeltas != 2 || fills.CumulativeShares != 10 || !fills.CoverageComplete || r.ledger["SBER"].qty != 10 {
		t.Fatalf("lost/duplicated immediate or refreshed provenance: %+v", journal)
	}
}

func TestFillAttributionFinalCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	b := &cancelStateBroker{state: &broker.OrderState{Status: "отменена", FilledShares: 3, Price: 100}}
	e := recoveryEngine(t, path, b, nil)
	addWorking(e, "pending", "A", true, 10, 100)
	id := e.pending[0].OrderID
	if _, err := e.CancelTicker("A"); err != nil {
		t.Fatal(err)
	}
	r, err := readOrderFillJournal(context.Background(), path+".fills.jsonl")
	if err != nil || r.Orders[id].CumulativeShares != 3 || r.Orders[id].RecordedDeltas != 1 {
		t.Fatalf("final cancellation fill not attributed: %+v %v", r, err)
	}
}

func TestFillAttributionComparisonDoesNotHideDifferences(t *testing.T) {
	for _, tc := range []struct{ kind, want string }{
		{"match", "quantities_prices_fees_match_snapshot"}, {"identity", "local_identity_mismatch"},
		{"prefix", "incomplete_or_disputed_local_history"}, {"broker ahead", "broker_ahead_of_local_snapshot"},
		{"local ahead", "local_ahead_of_broker_observation"}, {"price", "notional_mismatch"},
		{"missing fee", "broker_fee_unavailable"}, {"estimate", "local_fees_unverified"}, {"fee", "commission_mismatch"},
	} {
		r := evidenceRecord("a", 4, 4, 100, 400, 1, 1)
		local := localOrderFills{orderFillEvidence: *r.Order, CoverageComplete: true, FeesConfirmed: true}
		fee := 1.
		o := broker.Order{ID: "a", Ticker: "A", IsBuy: true, Shares: 10, FilledShares: 4, FilledPrice: 100, Commission: &fee}
		switch tc.kind {
		case "identity":
			o.ID = "b"
		case "prefix":
			local.CoverageComplete = false
		case "broker ahead":
			o.FilledShares++
		case "local ahead":
			o.FilledShares--
		case "price":
			o.FilledPrice++
		case "missing fee":
			o.Commission = nil
		case "estimate":
			local.FeesConfirmed = false
		case "fee":
			fee = 2
		}
		if got := compareOrderFills(local, o); got != tc.want {
			t.Fatalf("%s: got %s want %s", tc.kind, got, tc.want)
		}
	}
}

func TestFillAttributionInspectionIsReadOnlyAndCannotClearHold(t *testing.T) {
	e, b := inspectionEngine(t)
	pending, err := readPendingSubmissions(e.statePath + ".submissions.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	r := evidenceRecord("exchange-"+pending[0].ID, 5, 5, 100, 500, 1, 1)
	r.Order.RequestedShares = 5
	writeEvidence(t, e.statePath+".fills.jsonl", r)
	before := inspectionFiles(t, e.statePath)
	b.lookup = func(request broker.OrderRequest) (broker.SubmissionObservation, error) {
		if !e.fillMu.TryLock() {
			t.Fatal("network read holds fill lock")
		}
		e.fillMu.Unlock()
		o := inspectionObservation(request)
		fee := 1.
		o.Order.Commission = &fee
		return o, nil
	}
	for i := 0; i < 2; i++ {
		report, err := e.InspectSubmissions(context.Background(), 0)
		if err != nil || report.Items[0].Comparison != "quantities_prices_fees_match_snapshot" || !report.RequiresReconciliation || report.LocalCapturedAt.IsZero() {
			t.Fatalf("bad comparison report: %+v %v", report, err)
		}
	}
	if !reflect.DeepEqual(before, inspectionFiles(t, e.statePath)) || len(e.ledger) != 0 || !e.uncertainTickers["A"] || b.buys+b.sells+b.cancels != 0 {
		t.Fatal("comparison changed trading state")
	}
}

func TestFillAttributionInspectionNeverGuessesLegacyOrder(t *testing.T) {
	e, _ := inspectionEngine(t)
	r := evidenceRecord("a", 5, 5, 100, 500, 1, 1)
	r.Version, r.Order = 0, nil
	writeEvidence(t, e.statePath+".fills.jsonl", r)
	report, err := e.InspectSubmissions(context.Background(), 0)
	if err != nil || report.LegacyFillRecords != 1 || report.Items[0].LocalFills != nil || report.Items[0].Comparison != "legacy_fills_unattributed" {
		t.Fatalf("legacy ticker match treated as provenance: %+v %v", report, err)
	}
}

func TestFillAttributionInspectionRejectsCorruptionAndBusyFill(t *testing.T) {
	e, b := inspectionEngine(t)
	e.fillMu.Lock()
	_, err := e.InspectSubmissions(context.Background(), 0)
	e.fillMu.Unlock()
	if !errors.Is(err, errSubmissionInspectionBusy) || !e.orderMu.TryLock() {
		t.Fatal("busy fill leaked lock or did not block the snapshot")
	}
	e.orderMu.Unlock()
	if err := os.WriteFile(e.statePath+".fills.jsonl", []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := e.InspectSubmissions(context.Background(), 0)
	if err == nil || len(report.Items) != 0 || b.reads != 0 {
		t.Fatal("corrupt evidence published or broker called")
	}
}

func TestFillAttributionReaderHonorsCancellationAndSizeLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fills.jsonl")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readOrderFillJournal(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatal("ignored cancellation")
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate((64 << 20) + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := readOrderFillJournal(context.Background(), path); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatal("unbounded diagnostic read", err)
	}
}
