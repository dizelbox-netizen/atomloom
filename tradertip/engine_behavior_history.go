package main

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
)

// These are I/O budgets, not trading parameters. A single sequential worker
// never waits under an execution lock. A source ignoring cancellation can stall
// this worker, but cannot spawn more workers or hold up protective exits.
const (
	behaviorHistoryLookback  = 180
	behaviorHistoryBatchSize = 4
	behaviorHistoryWindow    = 15 * time.Second
	behaviorHistoryTimeout   = 3 * time.Second
	behaviorHistoryRetry     = time.Minute
	behaviorHistoryTTL       = 30 * time.Minute
	// A full 112-symbol refresh can take eight minutes at the existing rate.
	behaviorHistoryRefreshLead = 12 * time.Minute
	behaviorDailyPolicy        = behavior.DailyContextPolicy
)

type behaviorHistoryInfo struct {
	Source               string    `json:"source"`
	MarketDay            string    `json:"marketDay"`
	Issue                string    `json:"issue,omitempty"`
	RequestedAt          time.Time `json:"requestedAt"`
	ObservedAt           time.Time `json:"observedAt"`
	ValidUntil           time.Time `json:"validUntil"`
	Rows                 int       `json:"rows"`
	InputsID             string    `json:"inputsId,omitempty"`
	CompletenessVerified bool      `json:"completenessVerified"`
}

type behaviorHistoryResult struct {
	bars    []moex.Candle
	info    behaviorHistoryInfo
	days    []behaviorDayInput
	retryAt time.Time
}

func (r behaviorHistoryResult) at(at time.Time) behaviorHistoryResult {
	switch {
	case r.info.ObservedAt.After(at):
		r.info.Issue, r.days = "behavior_history_observation_in_future", nil
	case r.info.Issue == "" && !at.Before(r.info.ValidUntil):
		r.info.Issue, r.days = "behavior_history_expired", nil
	}
	return r
}

type behaviorHistoryBatch struct {
	generation uint64
	records    map[string]behaviorHistoryResult
}

type behaviorHistoryLoader struct {
	mu         sync.Mutex
	source     CandleSource // instance identity only; never serialize adapter contents
	day        string
	generation uint64
	revision   uint64
	running    bool
	cancel     context.CancelFunc
	wanted     map[string]bool
	records    map[string]behaviorHistoryResult
	checkpoint *behaviorHistoryCheckpoint
	clock      func() time.Time // test clock; nil uses the actual receipt time
	// Only the single load worker accesses these monotonic request-start times.
	// Keep them across jobs so repeated snapshots cannot reset the rate budget.
	starts   [behaviorHistoryBatchSize]time.Time
	nextSlot int
}

func behaviorMidnight(at time.Time) time.Time {
	t := at.In(risk.MSK)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, risk.MSK)
}

func (e *Engine) prefetchBehaviorHistory(ctx context.Context, src CandleSource, stocks []Stock, at time.Time) {
	generation, tickers := e.behaviorHistoryWatchlist(stocks, at)
	e.behHistory.observe(ctx, src, generation, tickers, at, false)
}

func (e *Engine) behaviorUpdateFromSource(ctx context.Context, src CandleSource, candles map[string][]moex.Candle, at time.Time, interval int) error {
	return e.updateCycleBehavior(ctx, ctx, src, nil, candles, at, interval)
}

// The caller owns bounded daily-history reads across ticks. The current tick
// still owns the synchronous decision and may never publish after cancellation.
func (e *Engine) updateCycleBehavior(ctx, owner context.Context, src CandleSource, stocks []Stock, candles map[string][]moex.Candle, at time.Time, interval int) error {
	if ctx == nil {
		return fmt.Errorf("operation context required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	generation, tickers := e.behaviorHistoryWatchlist(stocks, at)
	history := e.behHistory.snapshot(owner, src, generation, tickers, at)
	return e.behaviorUpdateWithHistoryContext(ctx, candles, at, interval, &history)
}

func (e *Engine) behaviorHistoryWatchlist(stocks []Stock, at time.Time) (uint64, []string) {
	e.mu.Lock()
	generation := e.behConfigGeneration
	passports := e.cfg.Behavior
	e.mu.Unlock()
	watchlist := make(map[string]bool, len(stocks))
	for _, stock := range stocks {
		watchlist[stock.Ticker] = true
	}
	tickers := make([]string, 0, len(passports))
	for ticker, passport := range passports {
		if stocks != nil && !watchlist[ticker] {
			continue
		}
		if behaviorTickerPattern.MatchString(ticker) && passport.ValidateAt(ticker, at) == nil {
			tickers = append(tickers, ticker)
		}
	}
	return generation, tickers
}

// snapshot is nonblocking with respect to the data source. Cache identity binds
// the MSK day, source instance and configuration generation. Old worker results
// cannot publish into a replacement cache. All returned collections are copies.
func (h *behaviorHistoryLoader) snapshot(ctx context.Context, src CandleSource, generation uint64, tickers []string, at time.Time) behaviorHistoryBatch {
	return h.observe(ctx, src, generation, tickers, at, true)
}

// preparation reports the loader's progress without starting a market data read.
func (h *behaviorHistoryLoader) preparation(generation uint64, at time.Time) map[string]behaviorHistoryInfo {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.generation != generation || h.day != at.In(risk.MSK).Format(time.DateOnly) {
		return nil
	}
	info := make(map[string]behaviorHistoryInfo, len(h.wanted))
	for ticker := range h.wanted {
		info[ticker] = h.resultAt(ticker, at).info
	}
	return info
}

// Caller holds mu. Missing records are normal while a batch is starting.
func (h *behaviorHistoryLoader) resultAt(ticker string, at time.Time) behaviorHistoryResult {
	r, ok := h.records[ticker]
	if !ok {
		r.info = behaviorHistoryInfo{MarketDay: h.day, Issue: "behavior_history_pending"}
	}
	return r.at(at)
}

func (h *behaviorHistoryLoader) observe(ctx context.Context, src CandleSource, generation uint64, tickers []string, at time.Time, collect bool) behaviorHistoryBatch {
	out := behaviorHistoryBatch{generation: generation}
	if collect {
		out.records = make(map[string]behaviorHistoryResult, len(tickers))
	}
	v := reflect.ValueOf(src)
	issue := ""
	if at.IsZero() {
		issue = "behavior_clock_invalid"
	} else if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() {
		// Existing adapters are immutable pointers; unknown instance identity is
		// not a license to reuse another source's observations.
		issue = "behavior_history_source_identity_unknown"
	} else if ctx == nil || ctx.Err() != nil {
		issue = "behavior_history_cancelled"
	}
	if issue != "" {
		if collect {
			for _, ticker := range tickers {
				out.records[ticker] = behaviorHistoryResult{info: behaviorHistoryInfo{Issue: issue}}
			}
		}
		return out
	}
	sourceKind := v.Type().String()
	day := at.In(risk.MSK).Format("2006-01-02")
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.source != src || h.day != day || h.generation != generation {
		if h.cancel != nil {
			h.cancel()
		}
		h.source, h.day, h.generation = src, day, generation
		h.revision++
		h.records = make(map[string]behaviorHistoryResult)
	}
	var due []string
	h.wanted = make(map[string]bool, len(tickers))
	for _, ticker := range tickers {
		if h.wanted[ticker] {
			continue
		}
		h.wanted[ticker] = true
		r, ok := h.records[ticker]
		if !h.running && (!ok || !at.Before(r.retryAt)) {
			due = append(due, ticker)
		}
	}
	// Unattempted symbols first, then oldest attempts. Persistent failures do
	// not starve the remainder of a large watchlist.
	sort.Slice(due, func(i, j int) bool {
		a, b := h.records[due[i]].info.RequestedAt, h.records[due[j]].info.RequestedAt
		if a.Equal(b) {
			return due[i] < due[j]
		}
		return a.Before(b)
	})
	if len(due) > 0 {
		for _, ticker := range due {
			if r := h.records[ticker]; r.info.Issue != "" || !at.Before(r.info.ValidUntil) {
				h.records[ticker] = behaviorHistoryResult{info: behaviorHistoryInfo{Source: sourceKind, MarketDay: day, Issue: "behavior_history_pending"}}
			}
		}
		jobCtx, cancel := context.WithCancel(ctx)
		h.running, h.cancel = true, cancel
		go h.load(jobCtx, cancel, src, sourceKind, h.revision, due, at)
	}
	if !collect {
		return out
	}
	for _, ticker := range tickers {
		r := h.resultAt(ticker, at)
		if r.info.Source == "" {
			r.info.Source = sourceKind
		}
		r.days = append([]behaviorDayInput(nil), r.days...)
		r.bars = append([]moex.Candle(nil), r.bars...)
		out.records[ticker] = r
	}
	return out
}

func (h *behaviorHistoryLoader) load(ctx context.Context, cancel context.CancelFunc, src CandleSource, kind string, revision uint64, tickers []string, at time.Time) {
	defer cancel()
	defer func() {
		h.mu.Lock()
		h.running, h.cancel = false, nil
		h.mu.Unlock()
	}()
	for _, ticker := range tickers {
		if delay := time.Until(h.starts[h.nextSlot].Add(behaviorHistoryWindow)); delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
		if ctx.Err() != nil {
			return
		}
		h.mu.Lock()
		wanted := h.revision == revision && h.wanted[ticker]
		checkpoint := h.checkpoint
		h.mu.Unlock()
		if !wanted {
			continue
		}
		// Retire an older disk receipt before requesting its replacement. A
		// restart between an invalid response and its publication must refetch.
		path := checkpoint.beginRefresh(src, ticker)
		h.starts[h.nextSlot] = time.Now()
		h.nextSlot = (h.nextSlot + 1) % len(h.starts)
		requested := h.observationTime()
		requestCtx, done := context.WithTimeout(ctx, behaviorHistoryTimeout)
		r := fetchBehaviorHistory(moex.WithPriorityCandleReads(requestCtx), src, kind, ticker, at)
		err := requestCtx.Err()
		done()
		observed := h.observationTime()
		r.info.RequestedAt = requested.UTC()
		r.info.ObservedAt = observed.UTC()
		if ctx.Err() != nil {
			r.info.Issue = "behavior_history_cancelled"
		} else if err == context.DeadlineExceeded {
			r.info.Issue = "behavior_history_timeout"
		} else if observed.Before(requested) || observed.Before(at) || behaviorMidnight(observed) != behaviorMidnight(at) {
			r.info.Issue = "behavior_history_receipt_day_mismatch"
		}
		if r.info.Issue != "" {
			r.days, r.info.InputsID, r.info.Rows = nil, "", 0
			r.bars = nil
			retryBase := observed
			if retryBase.Before(at) {
				retryBase = at
			}
			r.retryAt = retryBase.Add(behaviorHistoryRetry)
		} else {
			r.info.ValidUntil = behaviorHistoryExpiry(observed).UTC()
			r.retryAt = observed.Add(behaviorHistoryTTL - behaviorHistoryRefreshLead)
		}
		h.mu.Lock()
		if h.revision != revision {
			h.mu.Unlock()
			return
		}
		wanted = h.wanted[ticker]
		if wanted {
			previous := h.records[ticker]
			// A failed transport refresh leaves the previous receipt's expiry intact.
			if (r.info.Issue == "behavior_history_timeout" || r.info.Issue == "behavior_history_fetch_failed") &&
				previous.info.Issue == "" && !observed.Before(previous.info.ObservedAt) && observed.Before(previous.info.ValidUntil) {
				previous.retryAt = r.retryAt
				r = previous
			}
			h.records[ticker] = r
		}
		h.mu.Unlock()
		if wanted && r.info.Issue == "" {
			checkpoint.save(path, ticker, r)
		}
		if ctx.Err() != nil || behaviorMidnight(observed) != behaviorMidnight(at) {
			return
		}
	}
}

func (h *behaviorHistoryLoader) observationTime() time.Time {
	if h.clock != nil {
		return h.clock()
	}
	return time.Now()
}

func behaviorHistoryExpiry(observed time.Time) time.Time {
	until := observed.Add(behaviorHistoryTTL)
	if midnight := behaviorMidnight(observed).AddDate(0, 0, 1); midnight.Before(until) {
		return midnight
	}
	return until
}

// Only daily bars dated before today's MSK boundary are admitted. The original
// Begin is preserved, with the following midnight as a conservative availability
// boundary. This does not attest session completeness or an exchange close.
func fetchBehaviorHistory(ctx context.Context, src CandleSource, kind, ticker string, at time.Time) (r behaviorHistoryResult) {
	r.info = newBehaviorHistoryInfo(kind, at)
	defer func() {
		if recover() != nil {
			r.info.Issue = "behavior_history_source_panicked"
		}
	}()
	start := behaviorMidnight(at)
	from, till := start.AddDate(0, 0, -behaviorHistoryLookback), start.Add(-time.Nanosecond)
	bars, err := src.Candles(ctx, ticker, 1440, from, till)
	if err != nil {
		r.info.Issue = "behavior_history_fetch_failed"
		return r
	}
	return validateBehaviorHistoryBars(kind, bars, at)
}

func newBehaviorHistoryInfo(kind string, at time.Time) behaviorHistoryInfo {
	return behaviorHistoryInfo{Source: kind, MarketDay: at.In(risk.MSK).Format(time.DateOnly), RequestedAt: at.UTC()}
}

func validateBehaviorHistoryBars(kind string, bars []moex.Candle, at time.Time) (r behaviorHistoryResult) {
	r.info = newBehaviorHistoryInfo(kind, at)
	start := behaviorMidnight(at)
	from := start.AddDate(0, 0, -behaviorHistoryLookback)
	if len(bars) > behaviorHistoryLookback+1 {
		r.info.Issue = "behavior_history_response_oversized"
		return r
	}
	var previous time.Time
	accepted := make([]moex.Candle, 0, len(bars))
	for _, b := range bars {
		if b.Begin.IsZero() {
			r.info.Issue = "behavior_history_bar_time_invalid"
			return r
		}
		day := behaviorMidnight(b.Begin)
		if day.After(start) || day.Before(from) {
			r.info.Issue = "behavior_history_bar_outside_request"
			return r
		}
		if day.Equal(start) {
			continue
		} // current daily close is not known
		if !previous.IsZero() && !day.After(previous) {
			r.info.Issue = "behavior_history_days_unordered"
			return r
		}
		previous = day
		if validateBehaviorBar(behavior.Bar{Date: b.Begin, Open: b.Open, High: b.High, Low: b.Low, Close: b.Close, Volume: b.Volume}) != nil {
			r.info.Issue = "behavior_history_ohlcv_invalid"
			return r
		}
		if b.Volume == 0 {
			continue
		}
		b.Begin = b.Begin.UTC()
		accepted = append(accepted, b)
		r.days = append(r.days, behaviorDayInput{Day: day.Format("2006-01-02"), Open: b.Open, Close: b.Close, FirstBegin: b.Begin, LastEnd: day.AddDate(0, 0, 1).UTC(), Bars: 1})
	}
	if len(r.days) == 0 {
		r.info.Issue = "behavior_history_empty"
		return r
	}
	r.info.Rows = len(r.days)
	r.bars = append([]moex.Candle(nil), accepted...)
	inputsID, err := behaviorHash(struct {
		Source, Policy string
		Interval       int
		Bars           []moex.Candle
	}{kind, behaviorDailyPolicy, 1440, accepted})
	if err != nil {
		r.info.Issue = "behavior_history_inputs_unrecordable"
	}
	r.info.InputsID = inputsID
	return r
}

func behaviorContextWithHistory(h behaviorHistoryResult, primary []moex.Candle, at time.Time, interval int) (ctx behavior.DayCtx, days int, end time.Time, id string, issue string) {
	issue = h.info.Issue
	if issue == "" && (h.info.InputsID == "" || h.info.ObservedAt.After(at) || !at.Before(h.info.ValidUntil) || h.info.MarketDay != at.In(risk.MSK).Format("2006-01-02")) {
		issue = "behavior_history_expired_or_mismatched"
	}
	if issue != "" {
		return
	}
	if interval >= 1440 {
		issue = "behavior_intraday_interval_required"
		return
	}
	// Daily bars remain daily bars. Only today's primary prefix is appended;
	// older primary fragments do not replace a native daily close.
	today := behaviorMidnight(at)
	var current []moex.Candle
	for _, b := range primary {
		if b.Begin.IsZero() || !b.Begin.Before(today) {
			current = append(current, b)
		}
	}
	intraday, problem := collectBehaviorDays(current, at, interval)
	if problem != "" {
		issue = problem
		return
	}
	if len(intraday) == 0 {
		issue = "behavior_current_day_closed_bar_missing"
		return
	}
	joined := append(append([]behaviorDayInput(nil), h.days...), intraday...)
	return summarizeBehaviorDays(joined, at, interval, h.info.InputsID)
}
