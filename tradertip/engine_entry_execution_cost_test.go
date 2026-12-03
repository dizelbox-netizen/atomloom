package main

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/filljournal"
)

func entryCostFixture(buy bool) (entryPreflightResult, []filljournal.Record) {
	check := time.Date(2026, 11, 19, 10, 0, 0, 0, time.UTC)
	request := broker.OrderRequest{Ticker: "A", IsBuy: buy, Shares: 4, Limit: 95}
	price := 98.0
	if buy {
		request.Limit, price = 104, 102
	}
	binding := entryPreflightBinding{Outcome: "adapter_returned_ok", SubmissionCompleted: true, BrokerOrderID: "exchange-A", request: request,
		preparedAt: check.Add(-time.Second), finalCheckAt: check, response: &broker.Order{ID: "exchange-A", Ticker: "A", IsBuy: buy, Shares: 4},
		PreflightQuote: &entryQuoteObservation{Ticker: "A", CheckedAt: check.Add(-2 * time.Second), Quote: broker.Quote{
			Bid: 99, Ask: 101, At: check.Add(-3 * time.Second), Book: &broker.TopOfBook{Ticker: "A", FIGI: "figi-A", Depth: 1,
				BidLevels: 1, AskLevels: 1, BidLots: 4, AskLots: 1, LotSize: 2, RequestedAt: check.Add(-4 * time.Second), ReceivedAt: check.Add(-2 * time.Second)},
		}}}
	var records []filljournal.Record
	var shares int
	var notional, commission float64
	for i, qty := range []int{1, 2} {
		price := price + float64(i)
		fee := float64(qty) * .25
		shares += qty
		notional += float64(qty) * price
		commission += fee
		records = append(records, filljournal.Record{Version: 1, Ticker: "A", Buy: buy, Shares: qty, At: check.Add(time.Duration(i+1) * time.Second),
			Price: price, Fee: fee, FeeSource: "broker", Order: &filljournal.OrderEvidence{OrderID: "exchange-A", Ticker: "A", Buy: buy,
				RequestedShares: 4, CumulativeShares: shares, CumulativeNotional: notional, CumulativeCommission: commission}})
	}
	return entryPreflightResult{Bindings: []entryPreflightBinding{binding}}, records
}

func entryCostFillBytes(t *testing.T, records []filljournal.Record) []byte {
	t.Helper()
	var raw bytes.Buffer
	enc := json.NewEncoder(&raw)
	for _, r := range records {
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	return raw.Bytes()
}

func TestEntryExecutionCostsPartialFillsUseObservedSideAndCommission(t *testing.T) {
	for _, test := range []struct {
		name      string
		buy       bool
		displayed int64
		slippage  float64
	}{{"buy", true, 2, 5}, {"sell", false, 8, 1}} {
		t.Run(test.name, func(t *testing.T) {
			r, rows := entryCostFixture(test.buy)
			if err := r.attachExecutionCosts(entryCostFillBytes(t, rows)); err != nil {
				t.Fatal(err)
			}
			b := r.Bindings[0]
			c := b.ExecutionCosts
			if c == nil || b.ExecutionCostsIssue != "" || r.FillCoverage.OrdersWithCosts != 1 || c.FilledShares != 3 || c.SharesWithoutFill != 1 ||
				c.DisplayedSideShares != test.displayed || c.SpreadRub != 3 || !sameFillAmount(c.SlippageRub, test.slippage) || c.CommissionRub != .75 ||
				!sameFillAmount(c.TotalRub, 3+test.slippage+.75) || !c.FirstFillRecordedAt.Equal(rows[0].At) || !c.LastFillRecordedAt.Equal(rows[1].At) {
				t.Fatalf("unexpected cost for partial %s: %+v, issue %q", test.name, c, b.ExecutionCostsIssue)
			}
		})
	}
}

func TestEntryExecutionCostsKeepUnavailableEvidenceOutOfCost(t *testing.T) {
	for _, test := range []struct {
		issue string
		edit  func(*entryPreflightBinding, []filljournal.Record) []filljournal.Record
	}{
		{"fill_not_observed", func(_ *entryPreflightBinding, _ []filljournal.Record) []filljournal.Record { return nil }},
		{"order_book_stale", func(b *entryPreflightBinding, rows []filljournal.Record) []filljournal.Record {
			b.PreflightQuote.Quote.At = b.finalCheckAt.Add(-16 * time.Second)
			return rows
		}},
		{"fill_recorded_before_final_check", func(b *entryPreflightBinding, rows []filljournal.Record) []filljournal.Record {
			rows[0].At = b.finalCheckAt.Add(-time.Nanosecond)
			return rows
		}},
		{"fill_price_or_fee_differs_from_acknowledgment", func(b *entryPreflightBinding, rows []filljournal.Record) []filljournal.Record {
			b.response.FilledShares, b.response.Price = 3, 103
			return rows
		}},
		{"fill_commission_unconfirmed", func(_ *entryPreflightBinding, rows []filljournal.Record) []filljournal.Record {
			rows[1].FeeSource = "estimated"
			return rows
		}},
	} {
		t.Run(test.issue, func(t *testing.T) {
			r, rows := entryCostFixture(true)
			rows = test.edit(&r.Bindings[0], rows)
			if err := r.attachExecutionCosts(entryCostFillBytes(t, rows)); err != nil {
				t.Fatal(err)
			}
			if b := r.Bindings[0]; b.ExecutionCosts != nil || b.ExecutionCostsIssue != test.issue || r.FillCoverage.OrdersWithCosts != 0 {
				t.Fatalf("invalid output for unavailable evidence: %+v", b)
			}
		})
	}
}
