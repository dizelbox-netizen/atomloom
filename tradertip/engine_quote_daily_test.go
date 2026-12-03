//go:build go1.25

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"tradertip/internal/candlevolume"
	"tradertip/internal/datacenter"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/sessionstrategy"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

type sandboxDailyQuoteFixture struct {
	at      time.Time
	candles []moex.Candle
}

func (*sandboxDailyQuoteFixture) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	return nil, fmt.Errorf("fixture expects the recorded M5 source")
}

func (s *sandboxDailyQuoteFixture) ReadBatch(ctx context.Context, _ string, minutes int, _, _ time.Time) (candlevolume.Batch, error) {
	if err := ctx.Err(); err != nil {
		return candlevolume.Batch{}, err
	}
	if minutes != 5 {
		return candlevolume.Batch{}, fmt.Errorf("flat M5 fixture needs no secondary broker candle")
	}
	return candlevolume.Batch{Schema: "sandbox-candle-volume-batch-v1", Environment: "SANDBOX",
		ReceiptID: strings.Repeat("5", 64), CodeID: strings.Repeat("c", 64), PolicyID: strings.Repeat("d", 64),
		ObservedAt: s.at, Candles: s.candles}, nil
}

func TestTradeWaitResumesORBWindowAfterHostSleep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Date(2026, 11, 29, 16, 41, 0, 0, risk.MSK)
		wake := time.Date(2026, 11, 30, 10, 34, 18, 0, risk.MSK)
		epoch := time.Now()
		var offset atomic.Int64
		clock := func() time.Time { return start.Add(time.Since(epoch) + time.Duration(offset.Load())) }
		feed := &sandboxORBFeed{config: sessionstrategy.DefaultOpeningRangeConfig()}
		until := feed.nextObservation(clock())
		if until.Before(start.Add(17*time.Hour)) || !until.Before(wake) {
			t.Fatalf("fixture should wait overnight: %s", until)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan bool, 1)
		go func() { done <- waitTradeWallDeadline(ctx, until, clock) }()

		time.Sleep(3 * time.Second)
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("woke up before the next session")
		default:
		}
		offset.Add(int64(wake.Sub(clock())))
		select {
		case ready := <-done:
			if !ready || !feed.nextObservation(clock()).Equal(wake.Truncate(time.Minute).Add(orbRetryDelay)) {
				t.Fatal("wait did not resume on the current ORB minute")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("wait continued toward its pre-sleep timer after the session opened")
		}
	})
}

func TestTradeWaitChecksClockAgainAndHonorsCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		epoch := time.Now()
		var offset atomic.Int64
		clock := func() time.Time { return time.Now().Add(time.Duration(offset.Load())) }
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan bool, 1)
		go func() { done <- waitTradeWallDeadline(ctx, epoch.Add(4*time.Second), clock) }()
		time.Sleep(time.Second)
		synctest.Wait()
		offset.Store(int64(-time.Minute))
		time.Sleep(4 * time.Second)
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("wait fired before the wall-clock deadline after a correction")
		default:
		}
		cancel()
		if <-done || waitTradeWallDeadline(ctx, clock().Add(-time.Minute), clock) {
			t.Fatal("cancelled waits reported a due deadline")
		}
	})
}

func TestSandboxDailyQuotePrefetchKeepsReceiptsFreshUntilEntryDeadline(t *testing.T) {
	closeAt := time.Date(2026, 11, 27, 10, 5, 0, 0, time.UTC)
	for _, tc := range []struct {
		delay, prefetchOffset time.Duration
	}{
		{45 * time.Second, 0},
		{60 * time.Second, 0},
		{85 * time.Second, 25 * time.Second},
	} {
		got := sandboxDailyQuotePrefetchAt(closeAt.Add(tc.delay), sandboxConfirmationInterval)
		if want := closeAt.Add(tc.prefetchOffset); !got.Equal(want) {
			t.Errorf("%s cycle prefetch starts at %s, want %s", tc.delay, got, want)
		}
	}
}

func TestSandboxDailyQuotesPrepareFullWatchlistWithinScheduledWindow(t *testing.T) {
	t.Run("first cycle", func(t *testing.T) { checkScheduledDailyQuotes(t, sandboxClosedM5StartDelay) })
	t.Run("retry", func(t *testing.T) { checkScheduledDailyQuotes(t, sandboxClosedM5RetryDelay) })
}

func checkScheduledDailyQuotes(t *testing.T, delay time.Duration) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		closeAt := behaviorMidnight(time.Now()).Add(10*time.Hour + 5*time.Minute)
		start := closeAt.Add(delay)
		entryUntil := closeAt.Add(trades.EntrySignalTTL)
		time.Sleep(time.Until(start.Add(-2 * time.Minute)))
		last := start.Truncate(5 * time.Minute).Add(-5 * time.Minute)
		daily := behaviorMidnight(start)
		fixture := &sandboxDailyQuoteFixture{
			at: start,
			candles: []moex.Candle{
				{Begin: last.Add(-5 * time.Minute), Open: 100, High: 100, Low: 100, Close: 100, Volume: 500},
				{Begin: last, Open: 100, High: 100, Low: 100, Close: 100, Volume: 500},
			},
		}
		const limit = 10
		var requests atomic.Int64
		transport := behaviorCheckpointTransport(func(r *http.Request) (*http.Response, error) {
			requests.Add(1)
			if r.URL.Query().Get("interval") != "24" {
				return nil, fmt.Errorf("fixture expects native daily request")
			}
			rows := [][]any{}
			if r.URL.Query().Get("start") == "0" {
				for _, day := range []time.Time{daily.AddDate(0, 0, -1), daily} {
					if day.Format(time.DateOnly) < r.URL.Query().Get("from") {
						continue
					}
					rows = append(rows, []any{100, 100, 101, 99, 1000, day.Format("2006-01-02 15:04:05")})
				}
			}
			raw, err := json.Marshal(map[string]any{"candles": map[string]any{
				"columns": []string{"open", "close", "high", "low", "volume", "begin"}, "data": rows,
			}})
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, err
		})
		client, err := moex.NewUsingHTTPClient(&http.Client{Timeout: 20 * time.Second, Transport: transport}, datacenter.RetryOpts{}, limit)
		if err != nil {
			t.Fatal(err)
		}
		client.EnableRuntimeCandleHistory()
		stocks := make([]Stock, 112)
		for i := range stocks {
			stocks[i] = Stock{Ticker: fmt.Sprintf("T%03d", i)}
		}
		source := &sandboxTradingCandles{intraday: fixture, history: client}
		prepared := waitForTradeCycle(context.Background(), source, stocks, start, 5, 0, true)
		if !time.Now().Equal(start) || len(prepared.observations) != len(stocks) || requests.Load() != 2*int64(len(stocks)) {
			t.Fatalf("at %s: %d prepared, %d pages", time.Now(), len(prepared.observations), requests.Load())
		}
		cycle, cancel, err := engineCycleContext(context.WithValue(context.Background(), sandboxDailyQuoteKey{}, prepared))
		if err != nil {
			t.Fatal(err)
		}
		defer cancel()
		ctx, stop := engineQuoteContext(cycle, start, entryUntil)
		defer stop()
		set := strategy.NewSet(strategy.SetConfig{Enabled: map[string]bool{"пробой-ретест": true}})
		quotes, _ := fetchAllQuotes(ctx, source, set, stocks, 5, 2, 0, 0, 0, 0, 0, 0, true, 0, false)
		for _, q := range quotes {
			if q.Price != 100 || q.Error != "" || q.PriceDataIssue != "" || q.EntryDataIssue != "" || q.EntryMarket == nil {
				t.Fatalf("expected a ready quote: %+v", q)
			}
			if err := q.EntryMarket.ValidateFreshness(entryUntil); err != nil {
				t.Fatalf("%s not usable through the entry window: %v", q.Ticker, err)
			}
			deps := q.EntryMarket.Dependencies
			original := prepared.observations[q.Ticker].ObservedAt
			if len(deps) != 2 || deps[0].IntervalMinutes != 1440 || !deps[0].BarBegin.Equal(daily) ||
				!deps[0].ObservedAt.Equal(original) || !original.Before(start) || deps[1].IntervalMinutes != 5 {
				t.Fatalf("%s lost its original receipt: %v", q.Ticker, deps)
			}
		}
		if !time.Now().Equal(start) || ctx.Err() != nil || requests.Load() != 2*int64(len(stocks)) {
			t.Fatalf("quote stage performed additional daily reads: %s %v %d", time.Now(), ctx.Err(), requests.Load())
		}
		from := dailyQuoteHistoryStart(start, false, true)
		old := prepared.observations[stocks[0].Ticker].ObservedAt
		for name, input := range map[string]struct{ from, at time.Time }{
			"expired":      {from, old.Add(trades.EntrySignalTTL + time.Nanosecond)},
			"future":       {from, old.Add(-time.Nanosecond)},
			"other date":   {from, start.AddDate(0, 0, 1)},
			"other window": {from.AddDate(0, 0, -1), start},
		} {
			if _, ok := prepared.observation(ctx, stocks[0].Ticker, 1440, input.from, input.at); ok {
				t.Errorf("%s: unexpectedly reused a daily observation", name)
			}
		}
	})
}
