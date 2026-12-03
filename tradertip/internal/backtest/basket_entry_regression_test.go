package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

type entryOnceCausal struct{}

func (entryOnceCausal) Signal(prices []float64) (strategy.Signal, string) {
	if len(prices) == 1 && prices[0] == 100 {
		return strategy.Buy, "one observed close"
	}
	return strategy.Hold, ""
}

func entryCausalParams() BasketParams {
	return BasketParams{Initial: 10000, MinStopPct: .01,
		Risk: risk.Config{PerTradeRisk: .01, MaxPosShare: .1}}
}

func entryCausalCandle(at time.Time, open, close float64) moex.Candle {
	return moex.Candle{Begin: at, Open: open, Close: close,
		High: math.Max(open, close), Low: math.Min(open, close), Volume: 100000}
}

func TestBasketEntryRegressionCannotFillAtSignalClose(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100),
		entryCausalCandle(at.Add(time.Minute), 150, 150),
		entryCausalCandle(at.Add(2*time.Minute), 150, 150)}
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, Candles: cs}}, entryCausalParams())
	// The first executable price is 150, then it stays 150. There is no profit.
	if math.Abs(r.Full.Capital-10000) > 1e-8 {
		t.Fatalf("signal close supplied impossible gap profit: capital=%v", r.Full.Capital)
	}
}

func TestBasketEntryRegressionOtherTickerCannotExecuteCandidate(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	stocks := []BasketStock{
		{Ticker: "A", Lot: 1, Candles: []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(2*time.Minute), 120, 120)}},
		{Ticker: "B", Lot: 1, Candles: []moex.Candle{entryCausalCandle(at.Add(time.Minute), 300, 300)}},
	}
	r := RunBasket(entryOnceCausal{}, stocks, entryCausalParams())
	if math.Abs(r.Full.Capital-10000) > 1e-8 {
		t.Fatalf("another ticker's timestamp filled A at its old price: capital=%v", r.Full.Capital)
	}
}

func TestBasketEntryRegressionMissingOpenCannotFallBackToOldClose(t *testing.T) {
	at := time.Date(2026, 1, 12, 10, 0, 0, 0, msk)
	cs := []moex.Candle{entryCausalCandle(at, 100, 100),
		{Begin: at.Add(time.Minute), High: 100, Low: 100, Close: 100, Volume: 100000}}
	p := entryCausalParams()
	p.Cost = execution.CostModel{CommissionPct: .001}
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, Candles: cs}}, p)
	if math.Abs(r.Full.Capital-10000) > 1e-8 {
		t.Fatalf("missing open caused a fabricated fill and fee: capital=%v", r.Full.Capital)
	}
}

func TestBasketIntradayEntryUsesOnlyFreshSignalAfterDataGap(t *testing.T) {
	start := time.Date(2026, 1, 12, 10, 15, 0, 0, msk)
	for _, tc := range []struct {
		name      string
		interval  int
		gap       time.Duration
		intra     bool
		wantEntry bool
	}{
		{"on time M5", 5, 0, true, true},
		{"at the M1 freshness boundary", 1, 2 * time.Minute, true, true},
		{"missing M5 expired the entry", 5, 5 * time.Minute, true, false},
		{"swing waits for its next observed open", 5, 5 * time.Minute, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			step := time.Duration(tc.interval) * time.Minute
			requestAt := start.Add(step + tc.gap)
			stock := BasketStock{Ticker: "A", Lot: 1, IntervalMinutes: tc.interval, Candles: []moex.Candle{
				entryCausalCandle(start, 100, 100),
				entryCausalCandle(requestAt, 100, 103),
			}}
			p := entryCausalParams()
			p.EntryJournal, p.Intraday = true, tc.intra
			p.Cost = execution.CostModel{CommissionPct: .001, SpreadPct: .002, SlippagePct: .001}
			r := RunBasket(entryOnceCausal{}, []BasketStock{stock}, p)
			if r.Full.InputError != "" || r.EntryExecution.Candidates != 1 || len(r.EntryEvents) != 1 {
				t.Fatalf("signal did not reach the simulator: %+v, %s", r.EntryExecution, r.Full.InputError)
			}
			entry := r.EntryEvents[0]
			if !entry.ExecutionBarBegin.Equal(requestAt) {
				t.Fatalf("entry audit lost the actual candidate open: %+v", entry)
			}
			if tc.wantEntry {
				if entry.Reason != "filled" || r.EntryExecution.Filled != 1 || r.Cash >= p.Initial ||
					len(r.Positions) != 1 || r.Accounting.PaidCommission <= 0 {
					t.Fatalf("eligible signal did not reach the priced fill: %+v, cash=%.2f", entry, r.Cash)
				}
			} else if entry.Reason != "intraday_signal_stale" || r.EntryExecution.Filled != 0 ||
				r.Cash != p.Initial || r.Full.Capital != p.Initial || r.Accounting.PaidCommission != 0 || len(r.Positions) != 0 {
				t.Fatalf("stale signal affected the portfolio: %+v, cash=%.2f equity=%.2f", entry, r.Cash, r.Full.Capital)
			}
		})
	}
	t.Run("explicit execution delay", func(t *testing.T) {
		fine := clockTape(20)
		p := clockParams()
		p.Intraday, p.Liquidity.ExtraSignalDelayBars = true, 1
		r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{clockStock("A", fine)}, p)
		if r.Full.InputError != "" || r.Clock == nil || len(r.Clock.Orders) != 1 || r.EntryExecution.Filled != 1 ||
			!r.Clock.Orders[0].RequestAt.Equal(fine[10].Begin) {
			t.Fatalf("the configured research delay did not preserve the entry: %+v, clock=%+v", r.EntryExecution, r.Clock)
		}
	})
}
