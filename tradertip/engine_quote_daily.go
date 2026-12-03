package main

import (
	"context"
	"sync"
	"time"

	"tradertip/internal/moex"
	"tradertip/internal/trades"
)

// Allow up to one minute at the existing MOEX rate for paginated daily reads.
const sandboxDailyQuoteLead = time.Minute

const tradeWallClockCheck = 2 * time.Second

type sandboxDailyQuoteBatch struct {
	fromDay, throughDay time.Time
	observations        map[string]moex.CandleObservation
}

type sandboxDailyQuoteKey struct{}

func sandboxDailyQuotePrefetchAt(cycleAt time.Time, step time.Duration) time.Time {
	// The signal and its observations have the same lifetime. A receipt read
	// before the close can therefore expire before the signal does.
	closeAt := cycleAt.Truncate(step)
	prefetchAt := cycleAt.Add(-sandboxDailyQuoteLead)
	if prefetchAt.Before(closeAt) {
		return closeAt
	}
	return prefetchAt
}

func dailyQuoteHistoryStart(at time.Time, useHTF, useMTF bool) time.Time {
	if useHTF {
		return at.AddDate(0, 0, -400)
	}
	if useMTF {
		return at.AddDate(0, 0, -6)
	}
	return time.Time{}
}

func (batch sandboxDailyQuoteBatch) observation(ctx context.Context, ticker string, minutes int, from, at time.Time) (moex.CandleObservation, bool) {
	if minutes != 1440 || len(batch.observations) == 0 || ctx.Err() != nil ||
		!batch.fromDay.Equal(behaviorMidnight(from)) || !batch.throughDay.Equal(behaviorMidnight(at)) {
		return moex.CandleObservation{}, false
	}
	obs, found := batch.observations[ticker]
	age := at.Sub(obs.ObservedAt)
	return obs, found && age >= 0 && age <= trades.EntrySignalTTL
}

// The prepared snapshot belongs to a single upcoming cycle. Other readers
// continue to use the original source, and a missing observation reads normally.
func waitForTradeCycle(ctx context.Context, src CandleSource, stocks []Stock, next time.Time, interval, htfBars int, useMTF bool) sandboxDailyQuoteBatch {
	var daily sandboxDailyQuoteBatch
	timing := candleCycleTiming(src)
	if timing.step != 0 && timing.step == sandboxSignalStep(interval) {
		offset := next.Sub(next.Truncate(timing.step))
		sandbox := src.(*sandboxTradingCandles)
		from := dailyQuoteHistoryStart(next, htfBars > 0, useMTF && breakoutWindow(next))
		if client, ok := sandbox.history.(*moex.Client); ok && client != nil && !from.IsZero() && (offset == timing.start || offset == timing.retry) &&
			waitTradeUntil(ctx, sandboxDailyQuotePrefetchAt(next, timing.step)) && time.Now().Before(next) {
			prepare, cancel := context.WithDeadline(ctx, next)
			daily = prepareSandboxDailyQuotes(prepare, client, stocks, from, next)
			cancel()
		}
	}
	waitTradeUntil(ctx, next)
	return daily
}

func waitTradeUntil(ctx context.Context, until time.Time) bool {
	return waitTradeWallDeadline(ctx, until, time.Now)
}

func waitTradeWallDeadline(ctx context.Context, until time.Time, clock func() time.Time) bool {
	// Trade and observation windows follow exchange time. A host can spend
	// hours asleep without advancing the monotonic clock used by a Go timer.
	until = until.Round(0)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
		}
		remaining := until.Sub(clock().Round(0))
		if remaining <= 0 {
			return ctx.Err() == nil
		}
		if remaining > tradeWallClockCheck {
			remaining = tradeWallClockCheck
		}
		timer.Reset(remaining)
	}
}

func prepareSandboxDailyQuotes(ctx context.Context, client *moex.Client, stocks []Stock, from, through time.Time) sandboxDailyQuoteBatch {
	batch := sandboxDailyQuoteBatch{fromDay: behaviorMidnight(from), throughDay: behaviorMidnight(through),
		observations: make(map[string]moex.CandleObservation, len(stocks))}
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, stock := range stocks {
		wg.Add(1)
		go func(ticker string) {
			defer wg.Done()
			obs, err := client.ObservedCandles(ctx, ticker, 1440, from, through, 0)
			if err != nil {
				return
			}
			if _, issue := entryMarketFromCandles(obs.Candles, 1440, obs.ObservedAt); issue != "" {
				return
			}
			mu.Lock()
			batch.observations[ticker] = obs
			mu.Unlock()
		}(stock.Ticker)
	}
	wg.Wait()
	return batch
}
