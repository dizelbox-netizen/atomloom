package portfoliorelease

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"tradertip/internal/reconciliation"
	"tradertip/internal/risk"
)

func evaluationFixture() PortfolioEvaluation {
	start := time.Date(2026, time.January, 31, 10, 0, 0, 0, risk.MSK)
	buy := start.Add(time.Minute)
	intraday := start.Add(12 * time.Hour)
	sell := start.AddDate(0, 0, 1).Add(time.Minute)
	close := start.Add(48 * time.Hour)
	data := strings.Repeat("b", 64)
	return PortfolioEvaluation{Schema: priceOnlyPortfolioEvaluationSchema, DefinitionSHA256: strings.Repeat("a", 64), DataSHA256: data,
		Ledger: reconciliation.Export{Version: 1, Account: "synthetic", Currency: "RUB", FeeConvention: "SEPARATE", CoverageComplete: true, FeesFinal: true,
			SourceSHA256: []string{data},
			Opening:      reconciliation.Snapshot{At: start, Cash: "10000", Positions: map[string]int64{}},
			Closing:      reconciliation.Snapshot{At: close, Cash: "10042", Positions: map[string]int64{}},
			Operations: []reconciliation.Operation{
				{ID: "b", At: buy, Kind: "BUY", OrderID: "1", Instrument: "A", Quantity: 10, Price: "100", CashDelta: "-1000"},
				{ID: "bf", At: buy, Kind: "FEE", OrderID: "1", CashDelta: "-1"},
				{ID: "s", At: sell, Kind: "SELL", OrderID: "2", Instrument: "A", Quantity: 10, Price: "104.5", CashDelta: "1045"},
				{ID: "sf", At: sell, Kind: "FEE", OrderID: "2", CashDelta: "-2"},
			},
			LocalOrders: []reconciliation.LocalOrder{
				{OrderID: "1", Instrument: "A", Side: "BUY", Quantity: 10, Notional: "1000", Fee: "1"},
				{OrderID: "2", Instrument: "A", Side: "SELL", Quantity: 10, Notional: "1045", Fee: "2"},
			}},
		Equity: []PortfolioEquityMark{
			{At: start, Equity: 10000},
			{At: buy.UTC(), Equity: 10100, Prices: map[string]reconciliation.InstrumentMark{"A": {At: buy, Price: "110.1"}}},
			{At: intraday, Equity: 9900, Prices: map[string]reconciliation.InstrumentMark{"A": {At: intraday, Price: "90.1"}}},
			{At: sell.UTC(), Equity: 10042}, {At: close, Equity: 10042},
		},
		FillReferences: map[string]FillReference{
			"b": {At: buy.Add(-time.Second), Instrument: "A", Bid: 99.5, Ask: 99.75},
			"s": {At: sell.Add(-time.Second), Instrument: "A", Bid: 104.75, Ask: 105},
		},
	}
}

func TestPortfolioEvaluationRecomputesEquityAndCosts(t *testing.T) {
	data, err := json.Marshal(evaluationFixture())
	if err != nil {
		t.Fatal(err)
	}
	p, err := MeasurePortfolioEvaluation(data)
	if err != nil {
		t.Fatal(err)
	}
	if p.ValuationBasis != "cash_and_position_prices" || p.InitialEquity != 10000 || p.FinalEquity != 10042 || p.NetPnL != 42 || p.Return != .0042 ||
		p.Commission != 3 || p.Spread != 2.5 || p.Slippage != 5 || p.TradingCosts != 10.5 || p.Fills != 2 ||
		math.Abs(p.MaxDrawdown-200.0/10100) > 1e-12 || math.Abs(p.AnnualizedReturn-(math.Pow(1.0042, 365.25/2)-1)) > 1e-12 ||
		p.WorstDay != (PortfolioPeriod{"2026-01-31", -100}) || p.WorstMonth != (PortfolioPeriod{"2026-01", -100}) {
		t.Fatalf("unexpected independently calculated performance: %+v", p)
	}
}

func TestPortfolioEvaluationRefusesIncompleteEvidence(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*PortfolioEvaluation)
	}{
		{"mismatched opening mark", func(e *PortfolioEvaluation) { e.Equity[0].Equity++ }},
		{"mismatched closing mark", func(e *PortfolioEvaluation) { e.Equity[len(e.Equity)-1].Equity-- }},
		{"unseen fee at close", func(e *PortfolioEvaluation) { e.Ledger.Operations[3].At = e.Ledger.Operations[2].At.Add(time.Second) }},
		{"reversed marks", func(e *PortfolioEvaluation) { e.Equity[1], e.Equity[2] = e.Equity[2], e.Equity[1] }},
		{"duplicate marks", func(e *PortfolioEvaluation) { e.Equity[2].At = e.Equity[1].At }},
		{"inflated equity with a position", func(e *PortfolioEvaluation) { e.Equity[2].Equity += 20 }},
		{"ignores fee at mark time", func(e *PortfolioEvaluation) { e.Equity[1].Equity++ }},
		{"wrong value before opening position", func(e *PortfolioEvaluation) {
			e.Equity = slices.Insert(e.Equity, 1, PortfolioEquityMark{At: e.Ledger.Opening.At.Add(time.Second), Equity: 9999})
		}},
		{"missing open position price", func(e *PortfolioEvaluation) { e.Equity[2].Prices = nil }},
		{"price for another position", func(e *PortfolioEvaluation) {
			e.Equity[2].Prices = map[string]reconciliation.InstrumentMark{"B": e.Equity[2].Prices["A"]}
		}},
		{"future position price", func(e *PortfolioEvaluation) {
			e.Equity[2].Prices["A"] = reconciliation.InstrumentMark{At: e.Equity[2].At.Add(time.Second), Price: "90.1"}
		}},
		{"lost fill benchmark", func(e *PortfolioEvaluation) { delete(e.FillReferences, "s") }},
		{"quote for another instrument", func(e *PortfolioEvaluation) {
			r := e.FillReferences["b"]
			r.Instrument = "B"
			e.FillReferences["b"] = r
		}},
		{"future quote", func(e *PortfolioEvaluation) {
			r := e.FillReferences["b"]
			r.At = e.Ledger.Operations[0].At.Add(time.Second)
			e.FillReferences["b"] = r
		}},
		{"cash mismatch", func(e *PortfolioEvaluation) { e.Ledger.Closing.Cash = "11042" }},
		{"missing fee confirmation", func(e *PortfolioEvaluation) { e.Ledger.FeesFinal = false }},
		{"missing local comparison", func(e *PortfolioEvaluation) { e.Ledger.LocalOrders = nil }},
		{"profit from funding", func(e *PortfolioEvaluation) {
			e.Ledger.Operations = append(e.Ledger.Operations, reconciliation.Operation{ID: "top-up", At: e.Equity[3].At, Kind: "DEPOSIT", CashDelta: "1000"})
			e.Ledger.Closing.Cash = "11042"
			e.Equity[3].Equity, e.Equity[4].Equity = 11042, 11042
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := evaluationFixture()
			test.edit(&e)
			data, err := json.Marshal(e)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := MeasurePortfolioEvaluation(data); err == nil {
				t.Fatal("inconsistent report accepted")
			}
		})
	}
}

func TestPortfolioEquityAfterPartialSale(t *testing.T) {
	e := evaluationFixture()
	partial := e.Ledger.Operations[2]
	partial.ID, partial.At, partial.Quantity, partial.CashDelta = "partial", partial.At.Add(-time.Hour), 4, "418"
	e.Ledger.Operations[2].Quantity, e.Ledger.Operations[2].CashDelta = 6, "627"
	e.Ledger.Operations = append(e.Ledger.Operations, partial)
	e.FillReferences[partial.ID] = FillReference{At: partial.At, Instrument: "A", Bid: 104.75, Ask: 105}
	e.Equity = slices.Insert(e.Equity, 3, PortfolioEquityMark{At: partial.At, Equity: 10023,
		Prices: map[string]reconciliation.InstrumentMark{"A": {At: partial.At, Price: "101"}}})
	p, err := e.measure(e.Ledger.Account)
	if err != nil || p.NetPnL != 42 || p.TradingCosts != 10.5 || p.Fills != 3 {
		t.Fatalf("cash plus six remaining shares did not reconcile: %+v, %v", p, err)
	}
}

func TestPortfolioLegacyEvaluationOnlyReportsClaimedMarks(t *testing.T) {
	e := evaluationFixture()
	e.Schema = legacyPortfolioEvaluationSchema
	for i := range e.Equity {
		e.Equity[i].Prices = nil
	}
	raw, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	p, err := MeasurePortfolioEvaluation(raw)
	if err != nil || p.ValuationBasis != "reported_equity" || p.NetPnL != 42 {
		t.Fatalf("legacy report should still open for analysis: %+v, %v", p, err)
	}
	if _, err := e.verify(PortfolioReview{}, e.Ledger.Account); err == nil || !strings.Contains(err.Error(), "ценами открытых позиций") {
		t.Fatal("legacy report reached the release gate", err)
	}
}

func TestPortfolioBookGapCountsOnlyTimeWithOpenShares(t *testing.T) {
	start := time.Date(2026, 1, 12, 10, 0, 0, 0, time.UTC)
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	ops := []reconciliation.Operation{
		{Instrument: "A", Kind: "BUY", At: at(2), Quantity: 10},
		{Instrument: "B", Kind: "BUY", At: at(3), Quantity: 5},
		{Instrument: "A", Kind: "SELL", At: at(9), Quantity: 4},
		{Instrument: "B", Kind: "SELL", At: at(8), Quantity: 5},
		{Instrument: "A", Kind: "SELL", At: at(30), Quantity: 6},
		{Instrument: "A", Kind: "BUY", At: at(100), Quantity: 10},
		{Instrument: "A", Kind: "SELL", At: at(105), Quantity: 10},
	}
	books := []marketBook{
		{figi: "A", received: at(1), at: at(-9)},
		{figi: "B", received: at(3), at: at(-10)},
		{figi: "B", received: at(4), at: at(-10)},
		{figi: "B", received: at(8), at: at(8)},
		{figi: "A", received: at(12), at: at(12)},
		{figi: "A", received: at(100), at: at(100)},
	}
	coverage, err := checkHeldMarketMarks(books, marketBookIndex{}, ops, map[time.Time]bool{
		at(3): true, at(4): true, at(12): true, at(100): true,
	})
	// A is unpriced from 6 to 12 and 27 to 30. B is unpriced from 5 to 8.
	// A's partial sale keeps the clock and reopening starts a new holding.
	if err != nil || coverage.longestGap != 18*time.Second || coverage.unpricedSeconds != 12 {
		t.Fatalf("expected 18 seconds between receipts and 12 unpriced position-seconds, got %+v (%v)", coverage, err)
	}
}
