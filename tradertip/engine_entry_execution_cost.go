package main

import (
	"context"
	"fmt"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/filljournal"
)

type entryExecutionCostCoverage struct {
	FillJournalSHA256 string `json:"fillJournalSHA256"`
	Benchmark         string `json:"benchmark"`
	FillOrders        int    `json:"fillOrders"`
	OrdersWithCosts   int    `json:"ordersWithCosts"`
	LegacyFillRecords int    `json:"legacyFillRecords"`
}

type entryExecutionCosts struct {
	DecisionAt          *time.Time `json:"decisionAt,omitempty"`
	BookAt              time.Time  `json:"bookAt"`
	FinalCheckAt        time.Time  `json:"finalCheckAt"`
	FirstFillRecordedAt time.Time  `json:"firstFillRecordedAt"`
	LastFillRecordedAt  time.Time  `json:"lastFillRecordedAt"`
	FilledShares        int        `json:"filledShares"`
	SharesWithoutFill   int        `json:"sharesWithoutObservedFill"`
	DisplayedSideShares int64      `json:"displayedSideShares"`
	MeanFillPriceRub    float64    `json:"meanFillPriceRub"`
	SpreadRub           float64    `json:"spreadRub"`
	SlippageRub         float64    `json:"slippageRub"`
	CommissionRub       float64    `json:"commissionRub"`
	TotalRub            float64    `json:"totalRub"`
}

func (b *entryPreflightBinding) bindExecutionBenchmark(pair entryPreflightPair) {
	p, c := pair.Prepared, pair.Concluded
	b.request, b.preparedAt, b.finalCheckAt, b.response = p.Request, p.At, c.Checks[len(c.Checks)-1].At, c.Response
	quote := &p.Preflight.Quotes[0]
	b.PreflightBookIssue = quote.Quote.TopOfBookIssue(quote.Ticker, quote.CheckedAt)
	if quote.Quote.Book != nil {
		b.PreflightQuote = quote
	}
}

func (r *entryPreflightResult) attachExecutionCosts(raw []byte) error {
	fills, err := filljournal.Parse(context.Background(), raw)
	if err != nil {
		return err
	}
	coverage := &entryExecutionCostCoverage{FillJournalSHA256: fills.SourceSHA256, Benchmark: "native_preflight_top_of_book",
		FillOrders: len(fills.Orders), LegacyFillRecords: fills.LegacyRecords}
	orders := make(map[string]bool)
	for i := range r.Bindings {
		b := &r.Bindings[i]
		if b.Outcome != "adapter_returned_ok" || !b.SubmissionCompleted {
			b.ExecutionCostsIssue = "submission_not_confirmed"
			continue
		}
		if orders[b.BrokerOrderID] {
			return fmt.Errorf("broker order is bound to multiple preflight requests")
		}
		orders[b.BrokerOrderID] = true
		o, ok := fills.Orders[b.BrokerOrderID]
		if !ok {
			b.ExecutionCostsIssue = "fill_not_observed"
			continue
		}
		b.ExecutionCosts, b.ExecutionCostsIssue = b.measureExecutionCost(o)
		if b.ExecutionCosts != nil {
			coverage.OrdersWithCosts++
		}
	}
	r.FillCoverage = coverage
	return nil
}

func (b entryPreflightBinding) measureExecutionCost(o filljournal.OrderTotals) (*entryExecutionCosts, string) {
	if o.Ticker != b.request.Ticker || o.Buy != b.request.IsBuy || o.RequestedShares != b.request.Shares {
		return nil, "fill_identity_differs"
	}
	if !o.CoverageComplete || o.Overfilled || o.CumulativeShares < b.response.FilledShares {
		return nil, "fill_history_incomplete_or_conflicting"
	}
	if !o.FeesConfirmed || o.HasFeeAdjustments {
		return nil, "fill_commission_unconfirmed"
	}
	if o.EarliestRecordedAt.Before(b.finalCheckAt) {
		return nil, "fill_recorded_before_final_check"
	}
	if o.CumulativeShares == b.response.FilledShares {
		ack := submittedObservation(b.response)
		if !sameFillAmount(o.CumulativeNotional, float64(ack.FilledShares)*ack.Price) ||
			ack.Commission != nil && !sameFillAmount(o.CumulativeCommission, *ack.Commission) {
			return nil, "fill_price_or_fee_differs_from_acknowledgment"
		}
	}
	price := o.CumulativeNotional / float64(o.CumulativeShares)
	if !b.request.AllowsPrice(price) {
		return nil, "fill_price_outside_order_limit"
	}
	if b.PreflightQuote == nil {
		return nil, "order_book_not_captured"
	}
	q := b.PreflightQuote.Quote
	if issue := q.TopOfBookIssue(o.Ticker, b.finalCheckAt); issue != "" {
		return nil, issue
	}
	sideShares := q.Book.AskLots * int64(q.Book.LotSize)
	if !o.Buy {
		sideShares = q.Book.BidLots * int64(q.Book.LotSize)
	}
	spread, slippage := execution.BookCosts(q.Bid, q.Ask, price, float64(o.CumulativeShares), o.Buy)
	costs := &entryExecutionCosts{BookAt: q.At, FinalCheckAt: b.finalCheckAt, FirstFillRecordedAt: o.EarliestRecordedAt, LastFillRecordedAt: o.LastRecordedAt,
		FilledShares: o.CumulativeShares, SharesWithoutFill: o.RequestedShares - o.CumulativeShares, DisplayedSideShares: sideShares,
		MeanFillPriceRub: price, SpreadRub: spread, SlippageRub: slippage,
		CommissionRub: o.CumulativeCommission}
	costs.TotalRub = costs.SpreadRub + costs.SlippageRub + costs.CommissionRub
	if !fillNumber(costs.SpreadRub) || !fillNumber(costs.SlippageRub) || !fillNumber(costs.TotalRub) {
		return nil, "execution_cost_outside_numeric_range"
	}
	if d := o.EntryDecision; d != nil && !d.At.After(b.preparedAt) {
		costs.DecisionAt = &d.At
	}
	return costs, ""
}
