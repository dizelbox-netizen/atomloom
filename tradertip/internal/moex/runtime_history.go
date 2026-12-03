package moex

import (
	"context"
	"errors"
	"slices"
	"sort"
	"sync"
	"time"
)

const (
	runtimeClosedHistoryTTL = 15 * time.Minute
	runtimeHistoryMaxRanges = 1024
	runtimeHistoryMaxBars   = 500000
)

type candleDateRange struct {
	Ticker, First, Last string
	Interval            int
}

type runtimeCandleLoad struct {
	done          chan struct{}
	bars          []Candle
	err           error
	ownerCanceled bool
}

type retainedCandles struct {
	bars      []Candle
	expiresAt time.Time
}

type CandleObservation struct {
	Candles    []Candle
	ObservedAt time.Time
	Reused     bool
}

var ErrCandleResponseRegressed = errors.New("MOEX returned an older candle window")

type retainedObservation struct {
	CandleObservation
	nativeTail time.Time
}

type runtimeCandleHistory struct {
	mu              sync.Mutex
	closed          map[candleDateRange]retainedCandles
	pending         map[candleDateRange]*runtimeCandleLoad
	bars            int
	observations    map[candleDateRange]retainedObservation
	observationDay  string
	observationBars int
}

type priorityCandleReadKey struct{}

// WithPriorityCandleReads gives a bounded decision input priority over ordinary
// reads on a runtime client. Both still consume the same MOEX rate budget.
func WithPriorityCandleReads(ctx context.Context) context.Context {
	return context.WithValue(ctx, priorityCandleReadKey{}, true)
}

// EnableRuntimeCandleHistory must be called before sharing the client.
// Closed civil dates can be reused. The current date is always obtained from
// a network read, with concurrent identical reads sharing the same response.
func (c *Client) EnableRuntimeCandleHistory() {
	c.runtimeHistory = &runtimeCandleHistory{
		closed:       make(map[candleDateRange]retainedCandles),
		pending:      make(map[candleDateRange]*runtimeCandleLoad),
		observations: make(map[candleDateRange]retainedObservation),
	}
}

func (h *runtimeCandleHistory) observe(key candleDateRange, tail time.Time, current CandleObservation, maxAge time.Duration) (CandleObservation, error) {
	if tail.After(current.ObservedAt) {
		return CandleObservation{}, errors.New("MOEX candle begins after its observation")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if key.Last < h.observationDay {
		return CandleObservation{}, ErrCandleResponseRegressed
	}
	if h.observationDay != key.Last {
		clear(h.observations)
		h.observationDay, h.observationBars = key.Last, 0
	}
	previous, found := h.observations[key]
	if found && tail.Before(previous.nativeTail) {
		age := current.ObservedAt.Sub(previous.ObservedAt)
		barUntil := previous.Candles[len(previous.Candles)-1].Begin.Add(time.Duration(key.Interval)*time.Minute + maxAge)
		if age < 0 || age > maxAge || current.ObservedAt.After(barUntil) {
			return CandleObservation{}, ErrCandleResponseRegressed
		}
		return CandleObservation{Candles: slices.Clone(previous.Candles), ObservedAt: previous.ObservedAt, Reused: true}, nil
	}
	if len(current.Candles) == 0 || len(current.Candles) > runtimeHistoryMaxBars ||
		tail.In(moscowLoc).Format(time.DateOnly) != key.Last ||
		found && tail.Equal(previous.nativeTail) && current.ObservedAt.Before(previous.ObservedAt) {
		return current, nil
	}
	delete(h.observations, key)
	h.observationBars -= len(previous.Candles)
	for len(h.observations) >= runtimeHistoryMaxRanges || h.observationBars+len(current.Candles) > runtimeHistoryMaxBars {
		var oldest candleDateRange
		var at time.Time
		for k, entry := range h.observations {
			if at.IsZero() || entry.ObservedAt.Before(at) {
				oldest, at = k, entry.ObservedAt
			}
		}
		h.observationBars -= len(h.observations[oldest].Candles)
		delete(h.observations, oldest)
	}
	h.observations[key] = retainedObservation{
		CandleObservation: CandleObservation{Candles: slices.Clone(current.Candles), ObservedAt: current.ObservedAt},
		nativeTail:        tail,
	}
	h.observationBars += len(current.Candles)
	return current, nil
}

func (c *Client) fetchRuntimeInterval(ctx context.Context, ticker string, interval int, from, till, now time.Time) ([]Candle, error) {
	today := now.In(moscowLoc)
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, moscowLoc)
	if c.runtimeHistory == nil || candleWork(ctx) != nil || !sameMoscowDate(till, today) {
		return c.fetchInterval(ctx, ticker, interval, from, till)
	}
	h := c.runtimeHistory
	day := today.Format(time.DateOnly)
	first := from.In(moscowLoc).Format(time.DateOnly)
	todayKey := candleDateRange{ticker, day, day, interval}
	readToday := func() ([]Candle, error) {
		return c.fetchInterval(ctx, ticker, interval, today, till)
	}
	if first == day {
		return h.load(ctx, todayKey, readToday)
	}
	closedKey := candleDateRange{ticker, first, today.AddDate(0, 0, -1).Format(time.DateOnly), interval}
	return h.load(ctx, candleDateRange{ticker, first, day, interval}, func() ([]Candle, error) {
		if closed, ok := h.closedRange(closedKey); ok {
			current, err := h.load(ctx, todayKey, readToday)
			if err != nil {
				return nil, err
			}
			return append(closed, current...), nil
		}
		// Populate the cache from the normal paginated request on a cold read.
		// Splitting the first request would add extra pages to the opening cycle.
		bars, err := c.fetchInterval(ctx, ticker, interval, from, till)
		if err == nil && ctx.Err() == nil {
			end := sort.Search(len(bars), func(i int) bool { return !bars[i].Begin.Before(today) })
			h.retain(closedKey, bars[:end], time.Now())
		}
		return bars, err
	})
}

func sameMoscowDate(a, b time.Time) bool {
	return a.In(moscowLoc).Format(time.DateOnly) == b.In(moscowLoc).Format(time.DateOnly)
}

func (h *runtimeCandleHistory) closedRange(key candleDateRange) ([]Candle, bool) {
	h.mu.Lock()
	entry, ok := h.closed[key]
	h.mu.Unlock()
	if !ok || !time.Now().Before(entry.expiresAt) {
		return nil, false
	}
	return slices.Clone(entry.bars), true
}

func (h *runtimeCandleHistory) load(ctx context.Context, key candleDateRange, read func() ([]Candle, error)) ([]Candle, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		h.mu.Lock()
		if call := h.pending[key]; call != nil {
			h.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-call.done:
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if call.ownerCanceled {
					continue
				}
				return slices.Clone(call.bars), call.err
			}
		}
		call := &runtimeCandleLoad{done: make(chan struct{})}
		h.pending[key] = call
		h.mu.Unlock()

		call.bars, call.err = read()
		if err := ctx.Err(); err != nil {
			call.bars, call.err, call.ownerCanceled = nil, err, true
		}
		h.mu.Lock()
		delete(h.pending, key)
		close(call.done)
		h.mu.Unlock()
		return slices.Clone(call.bars), call.err
	}
}

func (h *runtimeCandleHistory) retain(key candleDateRange, bars []Candle, now time.Time) {
	if len(bars) > runtimeHistoryMaxBars {
		return
	}
	bars = slices.Clone(bars)
	h.mu.Lock()
	defer h.mu.Unlock()
	for old, entry := range h.closed {
		if old == key || !now.Before(entry.expiresAt) {
			delete(h.closed, old)
			h.bars -= len(entry.bars)
		}
	}
	for len(h.closed) >= runtimeHistoryMaxRanges || h.bars+len(bars) > runtimeHistoryMaxBars {
		var oldest candleDateRange
		var expiry time.Time
		for k, entry := range h.closed {
			if expiry.IsZero() || entry.expiresAt.Before(expiry) {
				oldest, expiry = k, entry.expiresAt
			}
		}
		h.bars -= len(h.closed[oldest].bars)
		delete(h.closed, oldest)
	}
	h.closed[key] = retainedCandles{bars: bars, expiresAt: now.Add(runtimeClosedHistoryTTL)}
	h.bars += len(bars)
}
