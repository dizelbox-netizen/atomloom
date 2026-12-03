package main

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/portfoliorelease"
	"tradertip/internal/reconciliation"
)

type fixtureEntryReceiptReader struct {
	docs  map[string]broker.EvidenceDocument
	calls []string
	fail  string
}

func (r *fixtureEntryReceiptReader) ReadSandboxEntryReceipt(_ context.Context, exchange, request string) (broker.EvidenceDocument, bool, error) {
	r.calls = append(r.calls, exchange+":"+request)
	doc, ok := r.docs[exchange]
	if exchange == r.fail {
		return doc, false, errors.New("broker unavailable")
	}
	return doc, ok, nil
}

func TestCollectEntryOrdersUsesBoundSubmissionHistory(t *testing.T) {
	end := time.Now().Truncate(time.Second).Add(-time.Hour)
	start := end.Add(-2 * time.Hour)
	at := start.Add(time.Minute)
	ledger := reconciliation.Export{Account: "fixture",
		Opening: reconciliation.Snapshot{At: start}, Closing: reconciliation.Snapshot{At: end},
		Operations: []reconciliation.Operation{{ID: "fill", At: at.Add(time.Second), Kind: "BUY",
			OrderID: "funded", Instrument: "A", Quantity: 10}},
	}
	row := func(id, exchange string, at time.Time) submissionHistoryRecord {
		return submissionHistoryRecord{
			Intent: submissionEvent{ID: id, At: at, BrokerBound: true,
				AccountSHA256: portfoliorelease.PortfolioAccountID(ledger.Account), Request: &broker.OrderRequest{IsBuy: true}},
			Completion: &submissionEvent{At: at, BrokerOrderID: exchange},
		}
	}
	cancelled, filled := row("a", "cancelled", at), row("b", "funded", at)
	rejected, neverSent := row("c", "rejected", at), row("d", "", at)
	before, after := row("e", "previous", start.Add(-time.Hour)), row("f", "next", end)
	sell := row("s", "sell", at)
	sell.Intent.Request.IsBuy = false
	docs := map[string]broker.EvidenceDocument{
		"cancelled": portfolioFixtureEntryOrder(ledger.Account, "cancelled", "A", at, end, 1, 0),
		"funded":    portfolioFixtureEntryOrder(ledger.Account, "funded", "A", at, end, 1, 1),
	}
	reader := &fixtureEntryReceiptReader{docs: docs}
	history := []submissionHistoryRecord{before, cancelled, filled, rejected, neverSent, sell, after}
	raw, err := captureEntryOrders(context.Background(), reader, ledger, history)
	var result []broker.EvidenceDocument
	if err != nil || json.Unmarshal(raw, &result) != nil || len(result) != 2 ||
		!reflect.DeepEqual(reader.calls, []string{"cancelled:a", "funded:b", "rejected:c"}) {
		t.Fatalf("bad archived inventory: %v, %v", err, reader.calls)
	}
	for _, tc := range []struct {
		name    string
		failed  string
		history []submissionHistoryRecord
	}{
		{name: "cannot silently omit failed broker request", history: history, failed: "cancelled"},
		{name: "financial fill missing from journal", history: []submissionHistoryRecord{cancelled}},
		{name: "duplicate exchange id", history: []submissionHistoryRecord{filled, row("g", "funded", at)}},
		{name: "different account", history: []submissionHistoryRecord{{Intent: submissionEvent{
			At: at, Request: &broker.OrderRequest{IsBuy: true}, BrokerBound: true, AccountSHA256: "other"}, Completion: filled.Completion}}},
		{name: "unresolved request", history: []submissionHistoryRecord{{Intent: filled.Intent}, cancelled}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &fixtureEntryReceiptReader{docs: docs, fail: tc.failed}
			if raw, err := captureEntryOrders(context.Background(), r, ledger, tc.history); err == nil || raw != nil {
				t.Fatal("captured an incomplete archive", err)
			}
		})
	}
}
