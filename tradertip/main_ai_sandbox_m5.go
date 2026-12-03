package main

import (
	"context"
	"log"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/moex"
	"tradertip/internal/trades"
)

type aiSandboxM5Windows struct {
	mu          sync.RWMutex
	windows     map[string]m5RangeInput
	minuteState map[string]*aiMinuteReconciliation
	ready       chan struct{}
	reusedReads atomic.Uint64
	directReads atomic.Uint64
}

type aiMinuteReconciliation struct {
	mu          sync.Mutex
	closeAt     time.Time
	minuteClose *aistrat.Bar
	invalid     bool
}

func (s *aiSandboxM5Windows) reconciliation(ticker string) *aiMinuteReconciliation {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.minuteState[ticker]
	if state == nil {
		state = &aiMinuteReconciliation{}
		s.minuteState[ticker] = state
	}
	return state
}

func (s *aiMinuteReconciliation) remember(raw aistrat.CandleWindow, closed []aistrat.Bar, invalid bool) {
	closeAt := raw.At.Truncate(sandboxConfirmationInterval)
	if !s.closeAt.Equal(closeAt) {
		s.closeAt, s.minuteClose = closeAt, nil
	}
	s.invalid = invalid
	begin := closeAt.Add(-time.Duration(raw.Minutes) * time.Minute)
	i, ok := slices.BinarySearchFunc(closed, begin, func(b aistrat.Bar, at time.Time) int {
		return b.Time.Compare(at)
	})
	if ok {
		matched := closed[i]
		s.minuteClose = &matched
	}
}

// The trading cycle already paid for these closed exchange candles. Record
// their original receipt in memory before activating ordinary research work.
func (s *aiSandboxM5Windows) capture(quotes []Quote, candles map[string][]moex.Candle) {
	next := make(map[string]m5RangeInput, len(quotes))
	for _, quote := range quotes {
		market := quote.EntryMarket
		bars := candles[quote.Ticker]
		if market == nil || market.IntervalMinutes != 5 || !decisionValidHash(market.VolumeReceiptID) ||
			len(bars) == 0 || !bars[len(bars)-1].Begin.Equal(market.BarBegin) ||
			market.BarBegin.IsZero() || market.BarBegin.Add(sandboxConfirmationInterval).After(market.ObservedAt) ||
			!market.ObservedAt.Before(market.BarBegin.Add(2*sandboxConfirmationInterval)) {
			continue
		}
		next[quote.Ticker] = m5RangeInput{
			ticker: quote.Ticker, receipt: market.VolumeReceiptID,
			lastBegin: market.BarBegin, observedAt: market.ObservedAt, bars: slices.Clone(bars),
		}
	}
	s.mu.Lock()
	s.windows = next
	s.mu.Unlock()
	select {
	case s.ready <- struct{}{}:
	default:
	}
}

func (s *aiSandboxM5Windows) read(ticker string, closeAt, at time.Time, lookback time.Duration) aistrat.CandleWindow {
	s.mu.RLock()
	window, ok := s.windows[ticker]
	s.mu.RUnlock()
	if !ok || window.observedAt.After(at) || !window.lastBegin.Add(sandboxConfirmationInterval).Equal(closeAt) {
		return aistrat.CandleWindow{}
	}
	bars := candlesStartingAt(window.bars, at.Add(-lookback))
	if len(bars) == 0 || moex.ShareVolumeIssue(bars) != "" {
		return aistrat.CandleWindow{}
	}
	s.reusedReads.Add(1)
	// Through is the proven candle boundary. At is when the AI consumer
	// evaluates it, and the original broker receipt retains its own clock.
	return aistrat.CandleWindow{Bars: aiWindowBars(bars), Minutes: 5, Through: closeAt, At: at, ReceiptID: window.receipt}
}

func (s *aiCollector) reuseSandboxM5(eng *Engine, rawMinutes, analysisMinutes int) {
	if eng == nil || eng.cfg.StepMins != 5 || s.sandbox == nil || s.sandboxGate == nil ||
		s.sandboxGate.schedule == nil || rawMinutes >= analysisMinutes || analysisMinutes != 5 {
		return
	}
	s.sandboxM5 = &aiSandboxM5Windows{minuteState: make(map[string]*aiMinuteReconciliation), ready: make(chan struct{}, 1)}
	eng.onSandboxRangeCandles = s.sandboxM5.capture
}

func (s aiCollector) startSharedM5(parent context.Context, ai *aistrat.AIStrategy, rawMinutes int, lookback time.Duration, clock func() time.Time) func() {
	if s.sandboxM5 == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
				return
			case <-s.sandboxM5.ready:
				s.publishSharedM5(ctx, ai, rawMinutes, lookback, clock)
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (s aiCollector) publishSharedM5(ctx context.Context, ai *aistrat.AIStrategy, rawMinutes int, lookback time.Duration, clock func() time.Time) {
	s.sandboxM5.mu.RLock()
	tickers := make([]string, 0, len(s.sandboxM5.windows))
	for ticker := range s.sandboxM5.windows {
		tickers = append(tickers, ticker)
	}
	s.sandboxM5.mu.RUnlock()
	slices.Sort(tickers)
	cfg := ai.Config()
	published := 0
	for _, ticker := range tickers {
		if ctx.Err() != nil {
			return
		}
		state := s.sandboxM5.reconciliation(ticker)
		if !state.mu.TryLock() {
			// The minute worker also reads the shared window before it commits.
			continue
		}
		at := clock()
		var known *aistrat.Bar
		blocked := false
		if state.closeAt.Equal(at.Truncate(sandboxConfirmationInterval)) {
			known, blocked = state.minuteClose, state.invalid
		}
		if !blocked && !aistrat.RecommendationFreshAt(ai.RecommendationByTicker(ticker), cfg, at) {
			window, _ := s.readSandboxM5(ticker, at, lookback)
			if len(window.Bars) != 0 {
				rec := ai.ProcessSharedNativeResearch(ticker, window, known, rawMinutes)
				if aistrat.RecommendationFreshAt(rec, cfg, at) {
					published++
				}
			}
		}
		state.mu.Unlock()
	}
	if published > 0 {
		log.Printf("[ai-strategy] рекомендации после получения торговых M5: %d", published)
	}
}

func (s aiCollector) readSandboxM5(ticker string, at time.Time, lookback time.Duration) (aistrat.CandleWindow, bool) {
	closeAt := at.Truncate(sandboxConfirmationInterval)
	if at.Before(closeAt.Add(sandboxClosedM5StartDelay)) ||
		!s.sandboxGate.schedule.closedObservation(ticker, closeAt, at, sandboxConfirmationInterval).Allowed {
		return aistrat.CandleWindow{}, false
	}
	window := s.sandboxM5.read(ticker, closeAt, at, lookback)
	// Let the engine complete and retry its quote collection before asking
	// the broker for a separate research window for a missing symbol.
	return window, len(window.Bars) == 0 && !at.Before(closeAt.Add(trades.EntrySignalTTL))
}
