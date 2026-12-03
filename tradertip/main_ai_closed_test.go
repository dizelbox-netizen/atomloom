package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/candlevolume"
	"tradertip/internal/moex"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func pollOnce(ctx context.Context, src CandleSource, stocks []Stock, ai *aistrat.AIStrategy, interval, needBars int, clock func() time.Time) bool {
	return (aiCollector{raw: src}).poll(ctx, stocks, ai, interval, needBars, 1, clock)
}

type aiClosedSource struct {
	bars []moex.Candle
	err  error
}

func (s aiClosedSource) Candles(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
	return s.bars, s.err
}

func TestAICollectorDoesNotRecordFormingMinute(t *testing.T) {
	now := time.Now()
	last := now.Truncate(time.Minute)
	source := aiClosedSource{}
	for i := 350; i >= 0; i-- {
		source.bars = append(source.bars, moex.Candle{Begin: last.Add(-time.Duration(i) * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 100})
	}
	source.bars = append(source.bars, moex.Candle{Begin: last.Add(10 * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 100})
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	pollOnce(context.Background(), source, []Stock{{Ticker: "A"}}, ai, 1, 350, func() time.Time { return now })
	recs := ai.Recommendations()
	if len(recs) != 1 || recs[0].DataAvailableAt.After(recs[0].Time) || recs[0].Coverage.FormingOrFuture < 1 {
		t.Fatal("forming data reached current prediction", recs)
	}
}

func TestAICollectorScheduleUsesMoscowClock(t *testing.T) {
	policy, err := aistrat.DefaultConfig().Finalization.Normalized(5)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		at   string
		want string
	}{{"2026-11-03T20:09:59Z", "2026-11-02"}, {"2026-11-03T20:10:00Z", "2026-11-02"}, {"2026-11-03T21:00:00Z", "2026-11-03"}, {"2026-11-04T00:00:00+03:00", "2026-11-03"}} {
		at, err := time.Parse(time.RFC3339, tc.at)
		if err != nil {
			t.Fatal(err)
		}
		day, enabled := policy.TargetAt(at)
		if !enabled || day.Format("2006-01-02") != tc.want {
			t.Fatal("host timezone changed the research schedule", tc.at)
		}
	}
}

func TestAICollectorOutageReplacesCachedRecommendation(t *testing.T) {
	for _, failure := range []aiClosedSource{{err: errors.New("synthetic outage")}, {}} {
		cfg := aistrat.DefaultConfig()
		cfg.Storage.Path = t.TempDir()
		ai := aistrat.NewAIStrategy(cfg, nil)
		base := time.Date(2018, 1, 10, 10, 0, 0, 0, time.UTC)
		var bars []aistrat.Bar
		for i := 0; i < 350; i++ {
			bars = append(bars, aistrat.Bar{Time: base.Add(time.Duration(i) * time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 100})
		}
		old := ai.ProcessCandlesAt("A", bars, 1, base.Add(350*time.Minute))
		if old.DataAvailableAt.IsZero() {
			t.Fatal("fixture not observed")
		}
		pollOnce(context.Background(), failure, []Stock{{Ticker: "A"}}, ai, 1, 350, time.Now)
		r := ai.Recommendations()
		if len(r) != 1 || r[0].Action != "HOLD" || !strings.Contains(r[0].VetoReason, "Источник свечей недоступен") || !r[0].DataAvailableAt.IsZero() {
			t.Fatal("collector failure retained cached evidence", r)
		}
	}
}

type aiBoundarySource func(string, time.Time) []moex.Candle

func (s aiBoundarySource) Candles(_ context.Context, ticker string, _ int, _, through time.Time) ([]moex.Candle, error) {
	return s(ticker, through), nil
}

func TestAICollectorCutsEachRequestAtItsOwnCandleBoundary(t *testing.T) {
	boundary := time.Now().Truncate(5 * time.Minute).Add(-5 * time.Minute)
	clock := boundary.Add(-time.Second)
	var bars []moex.Candle
	for i := 350; i > 0; i-- {
		bars = append(bars, moex.Candle{
			Begin: boundary.Add(-time.Duration(i) * time.Minute),
			Open:  100, High: 101, Low: 99, Close: 100, Volume: 100,
		})
	}
	bars[len(bars)-1].Close = 101
	source := aiBoundarySource(func(ticker string, through time.Time) []moex.Candle {
		if ticker == "A" && !through.Equal(boundary.Add(-time.Second)) || ticker == "B" && !through.Equal(boundary.Add(time.Second)) {
			t.Fatalf("%s request used cutoff %s", ticker, through)
		}
		// The first response arrives after the last minute closes. It may
		// contain a row from the date-wide response that was forming at request.
		clock = boundary.Add(time.Second)
		return bars
	})
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	if !pollOnce(context.Background(), source, []Stock{{Ticker: "A"}, {Ticker: "B"}}, ai, 1, 350, func() time.Time { return clock }) {
		t.Fatal("collector did not record both windows")
	}
	a := ai.RecommendationByTicker("A")
	if a == nil || !a.DataAvailableAt.IsZero() || a.Coverage.FormingOrFuture != 1 || !a.Coverage.LatestAvailableAt.Equal(boundary.Add(-5*time.Minute)) {
		t.Fatalf("first response included a candle that was forming at its cutoff: %+v", a)
	}
	b := ai.RecommendationByTicker("B")
	if b == nil || !b.DataAvailableAt.Equal(boundary) || b.Price != 101 || !aistrat.RecommendationFreshAt(b, cfg, clock) {
		t.Fatalf("second request missed the newly closed candle: %+v", b)
	}
}

type aiNativeReceiptSource struct {
	aiClosedSource
	reads int
}

func (s *aiNativeReceiptSource) ReadBatch(_ context.Context, _ string, minutes int, _, through time.Time) (candlevolume.Batch, error) {
	s.reads++
	if minutes != 5 {
		return candlevolume.Batch{}, errors.New("expected exchange M5")
	}
	return candlevolume.Batch{
		Schema: "sandbox-candle-volume-batch-v1", Environment: "SANDBOX",
		ReceiptID: strings.Repeat("a", 64), CodeID: strings.Repeat("b", 64), PolicyID: strings.Repeat("c", 64),
		ObservedAt: through, Candles: s.bars,
	}, nil
}

func TestAICollectorUsesVerifiedNativeM5ForResearchWhenMinuteIsMissing(t *testing.T) {
	ai := staleAIProviderFixture(t)
	const ticker = "FESH"
	bindAISandboxForTest(t, ai, ticker)
	at := time.Now()
	end := at.Truncate(5 * time.Minute)
	var minuteBars, analysisBars []moex.Candle
	for i := 400; i > 0; i-- {
		if i > 2 {
			minuteBars = append(minuteBars, moex.Candle{Begin: end.Add(-time.Duration(i) * time.Minute),
				Open: 100, High: 101, Low: 99, Close: 100, Volume: 100, VolumeUnit: moex.VolumeShares})
		}
		if i%5 == 0 {
			analysisBars = append(analysisBars, moex.Candle{Begin: end.Add(-time.Duration(i) * time.Minute),
				Open: 100, High: 101, Low: 99, Close: 100, Volume: 500, VolumeUnit: moex.VolumeShares})
		}
	}
	analysisBars[len(analysisBars)-1].Close = 101
	native := &aiNativeReceiptSource{aiClosedSource: aiClosedSource{bars: analysisBars}}
	collector := aiCollector{raw: aiClosedSource{bars: minuteBars}, sandbox: native}
	clock := func() time.Time { return at }
	for i := 0; i < 2; i++ {
		if !collector.poll(context.Background(), []Stock{{Ticker: ticker}}, ai, 1, 400, 1, clock) {
			t.Fatal("minute recording did not complete")
		}
	}
	r, issue := classifierDisplayAt(ai.RecommendationByTicker(ticker), ai.Config(), at)
	if r == nil || r.Action != "BUY" || r.Price != 101 || !r.DataAvailableAt.Equal(end) ||
		r.SourceVolumeReceiptID != strings.Repeat("a", 64) || r.Coverage.SourceMinutes != 5 || native.reads != 1 {
		t.Fatalf("native research result or receipt unavailable: %+v, %s, reads %d", r, issue, native.reads)
	}
	rows := ai.DayBars(at, ticker)
	if len(rows) == 0 {
		t.Fatal("minute archive was not populated")
	}
	for _, row := range rows {
		if row.Bar.DurationMinutes != 1 {
			t.Fatal("native fallback entered the minute archive")
		}
	}
	for _, capture := range []bool{false, true} {
		if result := aiStrategySignal(ai, capture)(ticker); result.Fired || result.Signal != strategy.Hold {
			t.Fatal("native research result reached the trading provider", result)
		}
	}
	// A late minute row can reveal disagreement at the same closing time,
	// even though another minute is still missing in the interval.
	conflict := moex.Candle{Begin: end.Add(-time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 100, VolumeUnit: moex.VolumeShares}
	collector.raw = aiClosedSource{bars: append(append([]moex.Candle(nil), minuteBars...), conflict)}
	collector.poll(context.Background(), []Stock{{Ticker: ticker}}, ai, 1, 400, 1, clock)
	if r, issue := classifierDisplayAt(ai.RecommendationByTicker(ticker), ai.Config(), at); r != nil ||
		!strings.Contains(issue, "MOEX 100 ₽, Sandbox 101 ₽") || native.reads != 1 {
		t.Fatalf("late conflicting minute did not invalidate the cached calculation: %+v, %s", r, issue)
	}
	collector.poll(context.Background(), []Stock{{Ticker: ticker}}, ai, 1, 400, 1, clock)
	if r, issue := classifierDisplayAt(ai.RecommendationByTicker(ticker), ai.Config(), at); r != nil ||
		!strings.Contains(issue, "MOEX 100 ₽, Sandbox 101 ₽") || native.reads != 2 {
		t.Fatalf("two sources with differing closing prices produced a recommendation: %+v, %s", r, issue)
	}
	at = end.Add(5 * time.Minute)
	collector.poll(context.Background(), []Stock{{Ticker: ticker}}, ai, 1, 400, 1, clock)
	if r, _ := classifierDisplayAt(ai.RecommendationByTicker(ticker), ai.Config(), at); r != nil || native.reads != 3 {
		t.Fatal("expired research result was reused after changing analysis bars")
	}
}

func TestAICollectorUsesVerifiedNativeM5DuringMinuteOutage(t *testing.T) {
	ai := staleAIProviderFixture(t)
	const ticker = "FESH"
	bindAISandboxForTest(t, ai, ticker)
	at := scheduleTestDay(10, 7)
	closeAt := at.Truncate(5 * time.Minute)
	native := &aiNativeReceiptSource{}
	for i := 80; i > 0; i-- {
		native.bars = append(native.bars, moex.Candle{
			Begin: closeAt.Add(-time.Duration(i) * 5 * time.Minute),
			Open:  100, High: 101, Low: 99, Close: 100, Volume: 500, VolumeUnit: moex.VolumeShares,
		})
	}
	native.bars[len(native.bars)-1].Close = 101
	path := filepath.Join(t.TempDir(), "current.json")
	board := scheduleTestRecord("", scheduleTestDay(19, 0))
	symbol := scheduleTestRecord(ticker, scheduleTestDay(19, 0))
	scheduleTestPublish(t, path, scheduleTestDay(10, 6), scheduleTestDay(10, 16), board, symbol)
	schedule := newRuntimeSessionSchedule(path)
	schedule.refreshAt(at)

	collector := aiCollector{
		raw:     aiClosedSource{err: errors.New("minute feed failed")},
		sandbox: native,
		sandboxGate: &aiSandboxFallbackGate{
			schedule: schedule,
			lastRead: make(map[string]time.Time),
		},
	}
	poll := func(at time.Time) {
		t.Helper()
		if collector.poll(context.Background(), []Stock{{Ticker: ticker}}, ai, 1, 450, 1, func() time.Time { return at }) {
			t.Fatal("native research result was counted as successful minute collection")
		}
	}
	poll(at)
	collector.raw = aiClosedSource{}
	poll(at.Add(time.Second))
	r, issue := classifierDisplayAt(ai.RecommendationByTicker(ticker), ai.Config(), at.Add(time.Second))
	if r == nil || r.Action != "BUY" || r.Price != 101 || !r.DataAvailableAt.Equal(closeAt) ||
		r.SourceVolumeReceiptID != strings.Repeat("a", 64) || r.Coverage.SourceMinutes != 5 || native.reads != 1 {
		t.Fatalf("verified native result unavailable: %+v, %s, reads %d", r, issue, native.reads)
	}
	if rows := ai.DayBars(at, ticker); len(rows) != 0 {
		t.Fatal("native candles entered the missing minute archive")
	}
	for _, capture := range []bool{false, true} {
		if result := aiStrategySignal(ai, capture)(ticker); result.Fired || result.Signal != strategy.Hold {
			t.Fatal("native research result reached the trading provider", result)
		}
	}
	at = closeAt.Add(6 * time.Minute)
	poll(at)
	if r, issue := classifierDisplayAt(ai.RecommendationByTicker(ticker), ai.Config(), at); r != nil ||
		!strings.Contains(issue, "Источник свечей недоступен") || native.reads != 2 {
		t.Fatalf("expired native result remained available: %+v, %s, reads %d", r, issue, native.reads)
	}
}

func TestAICollectorBoundsFallbackToConfirmedClosedCandleSlots(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	board := scheduleTestRecord("", scheduleTestDay(19, 0))
	scheduleTestPublish(t, path, scheduleTestDay(9, 50), scheduleTestDay(10, 16), board)
	schedule := newRuntimeSessionSchedule(path)
	schedule.refreshAt(scheduleTestDay(9, 51))

	ai := staleAIProviderFixture(t)
	const ticker = "FESH"
	native := &aiNativeReceiptSource{}
	minute := moex.Candle{Begin: scheduleTestDay(9, 00), Open: 100, High: 101, Low: 99, Close: 100, Volume: 100, VolumeUnit: moex.VolumeShares}
	collector := aiCollector{
		raw:     aiClosedSource{bars: []moex.Candle{minute}},
		sandbox: native,
		sandboxGate: &aiSandboxFallbackGate{
			schedule: schedule,
			lastRead: make(map[string]time.Time),
		},
	}
	poll := func(at time.Time, wantReads int) {
		t.Helper()
		if !collector.poll(context.Background(), []Stock{{Ticker: ticker}}, ai, 1, 450, 1, func() time.Time { return at }) {
			t.Fatal("minute collection did not complete")
		}
		if native.reads != wantReads {
			t.Fatalf("reads at %s = %d, want %d", at, native.reads, wantReads)
		}
	}
	poll(scheduleTestDay(9, 59), 0)
	poll(scheduleTestDay(10, 6), 0)
	symbol := scheduleTestRecord(ticker, scheduleTestDay(19, 0))
	scheduleTestPublish(t, path, scheduleTestDay(10, 6), scheduleTestDay(10, 16), board, symbol)
	observed := scheduleTestDay(10, 6).Add(time.Second)
	schedule.refreshAt(observed)
	poll(observed, 1)
	poll(scheduleTestDay(10, 7), 1)
	poll(scheduleTestDay(10, 10).Add(59*time.Second), 1)
	poll(scheduleTestDay(10, 11), 2)
	poll(scheduleTestDay(10, 16), 2)
}

func TestAICollectorReusesTradingM5AndReservesSeparateReadsForMissingSymbols(t *testing.T) {
	ai := staleAIProviderFixture(t)
	const fromCycle, missing = "FESH", "BSPB"
	bindAISandboxForTest(t, ai, fromCycle, missing)
	closeAt := scheduleTestDay(10, 5)
	at := closeAt.Add(90 * time.Second)
	path := filepath.Join(t.TempDir(), "current.json")
	scheduleTestPublish(t, path, scheduleTestDay(10, 6), scheduleTestDay(10, 16),
		scheduleTestRecord("", scheduleTestDay(19, 0)),
		scheduleTestRecord(fromCycle, scheduleTestDay(19, 0)),
		scheduleTestRecord(missing, scheduleTestDay(19, 0)),
	)
	schedule := newRuntimeSessionSchedule(path)
	schedule.refreshAt(at)
	var bars []moex.Candle
	for i := 80; i > 0; i-- {
		bars = append(bars, moex.Candle{Begin: closeAt.Add(-time.Duration(i) * 5 * time.Minute),
			Open: 100, High: 101, Low: 99, Close: 101, Volume: 500, VolumeUnit: moex.VolumeShares})
	}
	native := &aiNativeReceiptSource{aiClosedSource: aiClosedSource{bars: append([]moex.Candle(nil), bars...)}}
	collector := aiCollector{raw: aiClosedSource{}, sandbox: native,
		sandboxGate: &aiSandboxFallbackGate{schedule: schedule, lastRead: make(map[string]time.Time)}}
	eng := &Engine{cfg: EngineConfig{StepMins: 5}}
	collector.reuseSandboxM5(eng, 1, 5)
	if eng.onSandboxRangeCandles == nil {
		t.Fatal("the trading cycle does not publish shared candles")
	}
	const analysis = 5
	receipt := strings.Repeat("b", 64)
	eng.onSandboxRangeCandles([]Quote{{Ticker: fromCycle, EntryMarket: &trades.EntryMarketData{
		IntervalMinutes: analysis, BarBegin: closeAt.Add(-5 * time.Minute), ObservedAt: at.Add(-time.Second), VolumeReceiptID: receipt,
	}}}, map[string][]moex.Candle{fromCycle: bars})
	bars[len(bars)-1].Close = 17 // The cycle no longer owns the shared copy.
	poll := func(ticker string) {
		t.Helper()
		if collector.pollTicker(context.Background(), ticker, ai, 1, analysis, 31*time.Hour+30*time.Minute, func() time.Time { return at }) {
			t.Fatal("missing minute data was reported as collected")
		}
	}
	poll(fromCycle)
	result, issue := classifierDisplayAt(ai.RecommendationByTicker(fromCycle), ai.Config(), at)
	if result == nil || result.Price != 101 || result.SourceVolumeReceiptID != receipt ||
		!result.DataAvailableAt.Equal(closeAt) || native.reads != 0 || collector.sandboxM5.reusedReads.Load() != 1 {
		t.Fatalf("trading-window publication unavailable: %+v, %q, requests=%d", result, issue, native.reads)
	}
	for _, capture := range []bool{false, true} {
		if provider := aiStrategySignal(ai, capture)(fromCycle); provider.Fired || provider.Signal != strategy.Hold {
			t.Fatal("shared research candle enabled execution", provider)
		}
	}
	collector.raw = aiClosedSource{bars: []moex.Candle{{
		Begin: closeAt.Add(-time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 100, VolumeUnit: moex.VolumeShares,
	}}}
	if !collector.pollTicker(context.Background(), fromCycle, ai, 1, analysis, 31*time.Hour+30*time.Minute, func() time.Time { return at }) {
		t.Fatal("late minute close was not recorded")
	}
	if r, issue := classifierDisplayAt(ai.RecommendationByTicker(fromCycle), ai.Config(), at); r != nil ||
		!strings.Contains(issue, "MOEX 100 ₽, Sandbox 101 ₽") {
		t.Fatalf("late close disagreed with the shared candle: %+v, %q", r, issue)
	}
	collector.raw = aiClosedSource{}
	poll(missing)
	if native.reads != 0 {
		t.Fatal("a missing symbol retried during the trading quote window")
	}
	at = closeAt.Add(trades.EntrySignalTTL)
	poll(missing)
	poll(missing)
	if native.reads != 1 || collector.sandboxM5.directReads.Load() != 1 {
		t.Fatalf("missing symbol required exactly one fallback read, got %d", native.reads)
	}
	at = closeAt.Add(5 * time.Minute)
	poll(fromCycle)
	if r, _ := classifierDisplayAt(ai.RecommendationByTicker(fromCycle), ai.Config(), at); r != nil || native.reads != 1 {
		t.Fatal("previous close was reused in the next interval")
	}
}

func TestAICollectorPublishesTradingM5WhileMinuteRequestIsBlocked(t *testing.T) {
	ai := staleAIProviderFixture(t)
	const ticker = "FESH"
	bindAISandboxForTest(t, ai, ticker)
	closeAt := scheduleTestDay(10, 5)
	at := closeAt.Add(90 * time.Second)
	clock := func() time.Time { return at }
	path := filepath.Join(t.TempDir(), "current.json")
	scheduleTestPublish(t, path, scheduleTestDay(10, 6), scheduleTestDay(10, 16),
		scheduleTestRecord("", scheduleTestDay(19, 0)), scheduleTestRecord(ticker, scheduleTestDay(19, 0)))
	schedule := newRuntimeSessionSchedule(path)
	schedule.refreshAt(at)

	var candles []moex.Candle
	for i := 80; i > 0; i-- {
		candles = append(candles, moex.Candle{Begin: closeAt.Add(-time.Duration(i) * 5 * time.Minute),
			Open: 100, High: 101, Low: 99, Close: 101, Volume: 500, VolumeUnit: moex.VolumeShares})
	}
	requestStarted, releaseMinute := make(chan struct{}), make(chan struct{})
	var release sync.Once
	defer release.Do(func() { close(releaseMinute) })
	source := aiBoundarySource(func(_ string, _ time.Time) []moex.Candle {
		close(requestStarted)
		<-releaseMinute
		return []moex.Candle{{Begin: closeAt.Add(-time.Minute), Open: 100, High: 101, Low: 99, Close: 100, Volume: 100, VolumeUnit: moex.VolumeShares}}
	})
	native := &aiNativeReceiptSource{}
	collector := aiCollector{raw: source, sandbox: native,
		sandboxGate: &aiSandboxFallbackGate{schedule: schedule, lastRead: make(map[string]time.Time)}}
	eng := &Engine{cfg: EngineConfig{StepMins: 5}}
	collector.reuseSandboxM5(eng, 1, 5)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	lookback := 31*time.Hour + 30*time.Minute
	stop := collector.startSharedM5(ctx, ai, 1, lookback, clock)
	defer stop()
	done := make(chan bool, 1)
	go func() { done <- collector.pollTicker(ctx, ticker, ai, 1, 5, lookback, clock) }()
	select {
	case <-requestStarted:
	case <-ctx.Done():
		t.Fatal("minute request did not start")
	}
	receipt := strings.Repeat("b", 64)
	eng.onSandboxRangeCandles([]Quote{{Ticker: ticker, EntryMarket: &trades.EntryMarketData{
		IntervalMinutes: 5, BarBegin: closeAt.Add(-5 * time.Minute), ObservedAt: at.Add(-time.Second), VolumeReceiptID: receipt,
	}}}, map[string][]moex.Candle{ticker: candles})
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		rec := ai.RecommendationByTicker(ticker)
		if aistrat.RecommendationFreshAt(rec, ai.Config(), at) {
			if rec.Price != 101 || rec.SourceVolumeReceiptID != receipt || !rec.DataAvailableAt.Equal(closeAt) {
				t.Fatalf("the event published unrelated data: %+v", rec)
			}
			break
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			t.Fatal("shared recommendation waited for the blocked minute request")
		}
	}
	if result := aiStrategySignal(ai, true)(ticker); result.Fired || result.Signal != strategy.Hold {
		t.Fatal("event-based publication supplied an execution signal", result)
	}
	release.Do(func() { close(releaseMinute) })
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("the minute source was not recorded")
		}
	case <-ctx.Done():
		t.Fatal("minute processing did not finish")
	}
	// A later read that no longer contains the conflicting minute must not
	// revive the recommendation from the same shared M5 receipt.
	collector.raw = aiClosedSource{}
	collector.pollTicker(ctx, ticker, ai, 1, 5, lookback, clock)
	if r, issue := classifierDisplayAt(ai.RecommendationByTicker(ticker), ai.Config(), at); r != nil ||
		!strings.Contains(issue, "MOEX 100 ₽, Sandbox 101 ₽") {
		t.Fatalf("the recorded minute conflict was lost: %+v, %q", r, issue)
	}
	if native.reads != 0 {
		t.Fatalf("event-based calculation made %d separate requests", native.reads)
	}
}

func TestGridMeasurementScopeDoesNotClaimIndependentValidation(t *testing.T) {
	st := (&gridJob{}).snapshot()
	if st.MeasurementScope != "legacy_observed_bar_execution_diagnostic" {
		t.Fatal("legacy execution scope not exposed")
	}
	job := &gridJob{st: gridState{MeasurementScope: gridResearchScope}}
	if job.snapshot().MeasurementScope != gridResearchScope {
		t.Fatal("current measurement scope overwritten by legacy fallback")
	}
}
