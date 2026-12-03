package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"tradertip/internal/candlevolume"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

type sandboxSlowQuoteFixture struct{ sandboxQuoteWindowFixture }

func (s *sandboxSlowQuoteFixture) ReadBatch(ctx context.Context, ticker string, minutes int, from, to time.Time) (candlevolume.Batch, error) {
	if ticker == "SLOW" {
		<-ctx.Done()
		return candlevolume.Batch{}, ctx.Err()
	}
	return s.sandboxQuoteWindowFixture.ReadBatch(ctx, ticker, minutes, from, to)
}

func TestSandboxEntryQuoteBudgetRetainsTheReadySymbol(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	started := time.Now()
	entryUntil := started.Add(500 * time.Millisecond)
	observed := &sandboxSlowQuoteFixture{sandboxQuoteWindowFixture{
		at: started,
		candles: map[int][]moex.Candle{5: {
			{Begin: entryUntil.Add(-7 * time.Minute), Open: 100, High: 100, Low: 100, Close: 100, Volume: 100},
		}},
	}}
	src := &sandboxTradingCandles{intraday: observed}
	quoteCtx, done := engineQuoteContext(ctx, started, entryUntil)
	defer done()
	quotes, _ := fetchAllQuotesForWindow(quoteCtx, started, src, mandatoryChoiceIndicator{strategy.Buy},
		[]Stock{{Ticker: "SBER"}, {Ticker: "SLOW"}}, 5, 2, 0, 0, 0, 0, 0, 0, false, 0, false)
	if !errors.Is(quoteCtx.Err(), context.DeadlineExceeded) || ctx.Err() != nil || quotes[1].Error != context.DeadlineExceeded.Error() {
		t.Fatalf("slow quote did not stop independently: %+v", quotes[1])
	}
	if got := sourceQuotePriceIssue(quotes[1], time.Now(), true); got != entrySourceCandleReadDeadline {
		t.Fatalf("slow candle read published a generic price error: %q", got)
	}
	if q := quotes[0]; q.Raw != strategy.Buy || q.Price != 100 || q.EntryDataIssue != "" ||
		q.EntryMarket == nil || q.EntryMarket.ValidateFreshness(time.Now()) != nil {
		t.Fatalf("ready closed candle expired while collecting a different symbol: %+v", q)
	}
}

type quoteWindowRead struct {
	minutes int
	from    time.Time
}

type sandboxQuoteWindowFixture struct {
	at         time.Time
	candles    map[int][]moex.Candle
	reads      []quoteWindowRead
	earliestM5 time.Time
}

func (s *sandboxQuoteWindowFixture) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	return nil, fmt.Errorf("expected a recorded closed-candle read")
}

func (s *sandboxQuoteWindowFixture) ReadBatch(_ context.Context, _ string, minutes int, from, _ time.Time) (candlevolume.Batch, error) {
	s.reads = append(s.reads, quoteWindowRead{minutes: minutes, from: from})
	if minutes == 5 && !s.earliestM5.IsZero() && from.Before(s.earliestM5) {
		return candlevolume.Batch{}, &candlevolume.Error{Reason: "volume_causal_lot_period_unavailable"}
	}
	digit := "5"
	if minutes == 15 {
		digit = "f"
	}
	return candlevolume.Batch{
		Schema: "sandbox-candle-volume-batch-v1", Environment: "SANDBOX",
		ReceiptID: strings.Repeat(digit, 64), CodeID: strings.Repeat("c", 64), PolicyID: strings.Repeat("d", 64),
		ObservedAt: s.at, Candles: candlesStartingAt(s.candles[minutes], from),
	}, nil
}

func TestSandboxM5PlanReachesFridayAfterWeekend(t *testing.T) {
	friday := time.Date(2026, 11, 27, 0, 0, 0, 0, risk.MSK)
	monday := friday.AddDate(0, 0, 3)
	at := monday.Add(10*time.Hour + time.Minute)
	var bars []moex.Candle
	for i := 0; i < 20; i++ {
		begin := friday.Add(10*time.Hour + time.Duration(i)*5*time.Minute)
		bars = append(bars, moex.Candle{Begin: begin, Open: 100, High: 101, Low: 99, Close: 100, Volume: 100})
	}
	bars = append(bars, moex.Candle{Begin: at.Add(-6 * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 100})
	for _, tc := range []struct {
		name           string
		unavailableOld bool
	}{
		{name: "pre-weekend history supplies the plan"},
		{name: "unavailable older metadata preserves the current candle", unavailableOld: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := &sandboxQuoteWindowFixture{at: at, candles: map[int][]moex.Candle{5: bars}}
			if tc.unavailableOld {
				fixture.earliestM5 = at.AddDate(0, 0, -2)
			}
			src := &sandboxTradingCandles{intraday: fixture}
			quotes, contexts := fetchAllQuotesForWindow(context.Background(), at, src, mandatoryChoiceIndicator{strategy.Buy},
				[]Stock{{Ticker: "A"}}, 5, 1, 0, 0, 0, 0, 0, 0, false, 0, false)
			wantReads, wantBars := 1, len(bars)
			if tc.unavailableOld {
				wantReads, wantBars = 2, 1
			}
			if len(fixture.reads) != wantReads || !fixture.reads[0].from.Equal(friday) || len(contexts["A"]) != wantBars {
				t.Fatalf("wrong M5 history or retry: %+v, bars=%d", fixture.reads, len(contexts["A"]))
			}
			if q := quotes[0]; q.Price != 100 || q.EntryDataIssue != "" || q.EntryMarket == nil || !q.EntryMarket.BarBegin.Equal(bars[len(bars)-1].Begin) {
				t.Fatalf("previous-day history changed the observed candle: %+v", q)
			}
			plan := proactive.NewIsolated(proactive.DefaultCfg())
			engine := &Engine{cfg: EngineConfig{Proactive: plan}}
			engine.proactiveCycle(quotes, contexts, 5, at)
			if plan.NeedsPlan("A", monday.Format(time.DateOnly)) != tc.unavailableOld {
				t.Fatalf("wrong plan readiness after loading previous candles: %+v", plan.DebugPlans())
			}
		})
	}
}

func TestSandboxBreakoutSharesOneM5ReceiptAcrossDifferentWindows(t *testing.T) {
	closeAt := time.Date(2026, 11, 19, 7, 15, 0, 0, time.UTC)
	at := closeAt.Add(85 * time.Second)
	candle := func(begin time.Time, price float64) moex.Candle {
		return moex.Candle{Begin: begin, Open: price, High: price, Low: price, Close: price, Volume: 100}
	}
	old := candle(closeAt.AddDate(0, 0, -3).Add(time.Hour), 50)
	fresh := []moex.Candle{
		candle(closeAt.Add(-15*time.Minute), 100),
		candle(closeAt.Add(-10*time.Minute), 100),
		candle(closeAt.Add(-5*time.Minute), 100),
	}
	for _, tc := range []struct {
		name        string
		shortDays   int
		rejectWider bool
	}{
		{"short primary and longer breakout window", 1, false},
		{"longer primary and short breakout window", 4, false},
		{"unconfirmed older lots preserve primary price", 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			primaryFrom := historyFrom(at, 5, tc.shortDays)
			breakoutFrom := at.AddDate(0, 0, -3)
			batch := &sandboxQuoteWindowFixture{
				at: at, candles: map[int][]moex.Candle{
					5: append([]moex.Candle{old}, fresh...), 15: {candle(closeAt.Add(-15*time.Minute), 100)},
				},
			}
			if tc.rejectWider {
				batch.earliestM5 = primaryFrom
			}
			history := selectedHistorySource(func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
				return []moex.Candle{candle(time.Now().UTC().Truncate(24*time.Hour), 100)}, nil
			})
			source := &sandboxTradingCandles{intraday: batch, history: history}
			quotes, contexts := fetchAllQuotesForWindow(context.Background(), at, source, mandatoryChoiceIndicator{strategy.Buy},
				[]Stock{{Ticker: "A"}}, 5, tc.shortDays, 0, 0, 0, 0, 0, 0, true, 0, false)
			q := quotes[0]
			wantPrimary := candlesStartingAt(batch.candles[5], primaryFrom)
			if q.EntryMarket == nil || q.Price != 100 || q.PriceDataIssue != "" ||
				len(contexts["A"]) != len(wantPrimary) || !contexts["A"][0].Begin.Equal(wantPrimary[0].Begin) ||
				!q.EntryMarket.ObservedAt.Equal(at) {
				t.Fatalf("primary market window changed: %+v, %+v", q, contexts["A"])
			}
			from := primaryFrom
			if breakoutFrom.Before(from) {
				from = breakoutFrom
			}
			if !batch.reads[0].from.Equal(from) || batch.reads[0].minutes != 5 {
				t.Fatalf("first read did not cover both windows: %+v", batch.reads)
			}
			if tc.rejectWider {
				if len(batch.reads) != 3 || batch.reads[1].minutes != 5 || !batch.reads[1].from.Equal(primaryFrom) ||
					q.EntryDataIssue != "entry_dependency_read_failed" {
					t.Fatalf("missing auxiliary history did not fail independently: %+v, %+v", batch.reads, q)
				}
				return
			}
			if len(batch.reads) != 2 || batch.reads[1].minutes != 15 || !batch.reads[1].from.Equal(breakoutFrom) {
				t.Fatalf("expected one read each for M5 and M15: %+v", batch.reads)
			}
			deps := q.EntryMarket.Dependencies
			if q.EntryDataIssue != "" || len(deps) != 3 ||
				deps[1].IntervalMinutes != 15 || deps[1].VolumeReceiptID == q.EntryMarket.VolumeReceiptID ||
				deps[2].IntervalMinutes != 5 || deps[2].VolumeReceiptID != q.EntryMarket.VolumeReceiptID ||
				!deps[2].ObservedAt.Equal(q.EntryMarket.ObservedAt) {
				t.Fatalf("MTF provenance differs from the actual reads: %+v", q.EntryMarket)
			}
		})
	}
}

func TestSandboxBreakoutReadsM15OnlyWhenRetestIsPossible(t *testing.T) {
	at := time.Now().In(risk.MSK)
	midnight := behaviorMidnight(at)
	close15 := at.Truncate(15 * time.Minute)
	for _, tc := range []struct {
		name      string
		last      moex.Candle
		missing   bool
		dailyFail bool
		readsM15  bool
		want      strategy.Signal
		issue     string
	}{
		{name: "flat price holds without M15", last: moex.Candle{Open: 100, High: 100, Low: 100, Close: 100}, want: strategy.Hold},
		{name: "retest uses the confirmed breakout", last: moex.Candle{Open: 100, High: 102, Low: 99, Close: 102}, readsM15: true, want: strategy.Buy},
		{name: "retest with missing M15 fails closed", last: moex.Candle{Open: 100, High: 102, Low: 99, Close: 102}, missing: true,
			readsM15: true, want: strategy.Hold, issue: "entry_dependency_entry_data_missing"},
		{name: "unverified daily range cannot prove Hold", last: moex.Candle{Open: 100, High: 100, Low: 100, Close: 100}, dailyFail: true,
			readsM15: true, want: strategy.Hold, issue: "entry_dependency_read_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			last := tc.last
			last.Begin, last.Volume = at.Add(-5*time.Minute), 500
			fixture := &sandboxQuoteWindowFixture{at: at, candles: map[int][]moex.Candle{
				5: {{Begin: at.Add(-10 * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 500}, last},
			}}
			if !tc.missing {
				fixture.candles[15] = []moex.Candle{
					{Begin: close15.Add(-30 * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 1500},
					{Begin: close15.Add(-15 * time.Minute), Open: 101, High: 104, Low: 100, Close: 103, Volume: 1500},
				}
			}
			history := selectedHistorySource(func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
				if tc.dailyFail {
					return nil, errors.New("daily range unavailable")
				}
				return []moex.Candle{
					{Begin: midnight.AddDate(0, 0, -1), Open: 100, High: 101, Low: 95, Close: 100, Volume: 10000},
					{Begin: midnight, Open: 100, High: 103, Low: 97, Close: 101, Volume: 4000},
				}, nil
			})
			set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{"пробой-ретест": true}})
			quotes, _ := fetchAllQuotesForWindow(context.Background(), at, &sandboxTradingCandles{intraday: fixture, history: history}, set,
				[]Stock{{Ticker: "A"}}, 5, 2, 0, 0, 0, 0, 0, 0, true, 0, false)
			q := quotes[0]
			if readM15 := len(fixture.reads) == 2 && fixture.reads[1].minutes == 15; readM15 != tc.readsM15 {
				t.Fatalf("wrong M15 reads: %+v", fixture.reads)
			}
			if q.Price != last.Close || q.PriceDataIssue != "" || q.EntryDataIssue != tc.issue || q.Raw != tc.want {
				t.Fatalf("quote did not preserve the breakout result and input evidence: %+v", q)
			}
			if tc.issue == "" {
				deps := q.EntryMarket.Dependencies
				if len(deps) != len(fixture.reads)+1 || deps[len(deps)-1].VolumeReceiptID != q.EntryMarket.VolumeReceiptID {
					t.Fatalf("missing or invented timeframe evidence: %+v", deps)
				}
			}
		})
	}
}
