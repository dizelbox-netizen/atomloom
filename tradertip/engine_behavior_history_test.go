package main

import (
	"context"
	"errors"
	"math"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/moex"
)

type behaviorHistoryFake struct {
	mu    sync.Mutex
	calls int
	fn    func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error)
}

func (f *behaviorHistoryFake) Candles(ctx context.Context, ticker string, interval int, from, till time.Time) ([]moex.Candle, error) {
	f.mu.Lock()
	f.calls++
	fn := f.fn
	f.mu.Unlock()
	return fn(ctx, ticker, interval, from, till)
}

func (f *behaviorHistoryFake) count() int { f.mu.Lock(); defer f.mu.Unlock(); return f.calls }

func historyFixture(at time.Time, n int) []moex.Candle {
	bars := behaviorFixtureBars(at, n+1, 100)
	return append([]moex.Candle(nil), bars[:n]...)
}

func historySource(at time.Time, n int) *behaviorHistoryFake {
	return &behaviorHistoryFake{fn: func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
		return historyFixture(at, n), nil
	}}
}

func waitHistory(t *testing.T, h *behaviorHistoryLoader) {
	t.Helper()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		h.mu.Lock()
		active := h.running
		h.mu.Unlock()
		if !active {
			return
		}
		select {
		case <-deadline.C:
			t.Fatal("history worker did not terminate")
		case <-tick.C:
		}
	}
}

func historyLoaderAt(at time.Time) (*behaviorHistoryLoader, *atomic.Value) {
	clock := &atomic.Value{}
	clock.Store(at)
	return &behaviorHistoryLoader{clock: func() time.Time { return clock.Load().(time.Time) }}, clock
}

func TestBehaviorHistoryRequestBoundsAndManualContext(t *testing.T) {
	at := behNow()
	src := historySource(at, 20)
	src.fn = func(_ context.Context, ticker string, interval int, from, till time.Time) ([]moex.Candle, error) {
		if ticker != "SBER" || interval != 1440 || !from.Equal(behaviorMidnight(at).AddDate(0, 0, -180)) || !till.Equal(behaviorMidnight(at).Add(-time.Nanosecond)) {
			t.Errorf("incorrect daily request: %s %d %s %s", ticker, interval, from, till)
		}
		bars := historyFixture(at, 20)
		bars[0].Close, bars[0].High = 120, 121
		return bars, nil
	}
	h, _ := historyLoaderAt(at)
	h.snapshot(context.Background(), src, 1, []string{"SBER"}, at)
	waitHistory(t, h)
	r := h.snapshot(context.Background(), src, 1, []string{"SBER"}, at).records["SBER"]
	primary := []moex.Candle{{Begin: at.Add(-5 * time.Minute), Open: 102, High: 109, Low: 101, Close: 108, Volume: 100}}
	ctx, days, end, id, issue := behaviorContextWithHistory(r, primary, at, 5)
	if issue != "" || days != 21 || math.Abs(ctx.GapPct-2) > 1e-10 || ctx.Streak != 1 || math.Abs(ctx.DDPct-10) > 1e-10 || !end.Equal(at) || id == "" {
		t.Fatalf("manual expected gap=2%%, streak=1, DD=10%%, 21 dates: %+v %d %s %s", ctx, days, end, issue)
	}
	if r.info.CompletenessVerified || r.info.Source == "" || r.info.InputsID == "" || !r.days[0].FirstBegin.Equal(historyFixture(at, 20)[0].Begin) {
		t.Fatal("source provenance or original daily timestamp lost")
	}
	if !r.days[19].LastEnd.Equal(behaviorMidnight(at)) {
		t.Fatal("daily boundary replaced by primary interval")
	}
}

func TestBehaviorHistoryProductionPathLoadsShortPrimary(t *testing.T) {
	at := behNow()
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	sb := behaviorFixturePassport(at)
	sb.Drawdowns = []behavior.DDStat{{Bucket: 1, N: 100, Stable: true, Up5: .2}}
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": sb})
	e.behHistory.clock = func() time.Time { return at }
	src := historySource(at, 20)
	primary := map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 1, 90)}
	e.behaviorUpdateFromSource(context.Background(), src, primary, at, 5)
	if r := e.behaviorRuntimeAt(at)[0]; r.Status != "CONTEXT_BLOCKED" || r.Issue != "behavior_history_pending" {
		t.Fatalf("cold cache: %+v", r)
	}
	waitHistory(t, &e.behHistory)
	e.behaviorUpdateFromSource(context.Background(), src, primary, at.Add(time.Second), 5)
	r := e.behaviorRuntimeAt(at.Add(time.Second))[0]
	if r.Status != "CONTEXT_READY" || r.Days != 21 || r.Evidence == nil || !r.Evidence.VetoLong || r.History.Rows != 20 {
		t.Fatalf("history not connected: %+v", r)
	}
	r.History.Rows = 999
	if e.behaviorRuntimeAt(at.Add(time.Second))[0].History.Rows != 20 {
		t.Fatal("API reader can mutate stored history info")
	}
	// Current research observations do not replace independent broker release.
	if err := e.checkEntryRelease(time.Now(), Action{Ticker: "SBER", IsBuy: true, Shares: 1}); err == nil {
		t.Fatal("daily history granted a broker entry")
	}
}

func TestBehaviorHistoryDataValidation(t *testing.T) {
	at := behNow()
	tests := []struct {
		name string
		edit func([]moex.Candle) []moex.Candle
		want string
	}{
		{"nan", func(b []moex.Candle) []moex.Candle { b[0].Close = math.NaN(); return b }, "behavior_history_ohlcv_invalid"},
		{"bounds", func(b []moex.Candle) []moex.Candle { b[0].High = 1; return b }, "behavior_history_ohlcv_invalid"},
		{"volume", func(b []moex.Candle) []moex.Candle { b[0].Volume = -1; return b }, "behavior_history_ohlcv_invalid"},
		{"duplicate_day", func(b []moex.Candle) []moex.Candle { b[1].Begin = b[0].Begin.Add(time.Hour); return b }, "behavior_history_days_unordered"},
		{"unordered", func(b []moex.Candle) []moex.Candle { b[0], b[1] = b[1], b[0]; return b }, "behavior_history_days_unordered"},
		{"missing_time", func(b []moex.Candle) []moex.Candle { b[0].Begin = time.Time{}; return b }, "behavior_history_bar_time_invalid"},
		{"future", func(b []moex.Candle) []moex.Candle { b[1].Begin = at.AddDate(0, 0, 1); return b }, "behavior_history_bar_outside_request"},
		{"outside_window", func(b []moex.Candle) []moex.Candle { b[0].Begin = at.AddDate(0, 0, -181); return b }, "behavior_history_bar_outside_request"},
		{"zero_volume", func(b []moex.Candle) []moex.Candle { b[0].Volume = 0; b[1].Volume = 0; return b }, "behavior_history_empty"},
		{"empty", func([]moex.Candle) []moex.Candle { return nil }, "behavior_history_empty"},
		{"oversized", func(b []moex.Candle) []moex.Candle { return make([]moex.Candle, 182) }, "behavior_history_response_oversized"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := &behaviorHistoryFake{fn: func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
				return tt.edit(historyFixture(at, 2)), nil
			}}
			r := fetchBehaviorHistory(context.Background(), src, "fake", "SBER", at)
			if r.info.Issue != tt.want {
				t.Fatalf("%s != %s", r.info.Issue, tt.want)
			}
		})
	}
}

func TestBehaviorHistoryCurrentDailyCloseIgnored(t *testing.T) {
	at := behNow()
	base := fetchBehaviorHistory(context.Background(), historySource(at, 2), "fake", "SBER", at)
	src := &behaviorHistoryFake{fn: func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
		return append(historyFixture(at, 2), moex.Candle{Begin: at, Close: math.NaN()}), nil
	}}
	withCurrent := fetchBehaviorHistory(context.Background(), src, "fake", "SBER", at)
	if withCurrent.info.Issue != "" || withCurrent.info.InputsID != base.info.InputsID || !reflect.DeepEqual(withCurrent.days, base.days) {
		t.Fatal("unknown daily suffix changed the past")
	}
}

func TestBehaviorHistoryCacheRefreshAndFailedRetry(t *testing.T) {
	at := behNow()
	h, clock := historyLoaderAt(at)
	src := historySource(at, 20)
	load := func(now time.Time) behaviorHistoryResult {
		return h.snapshot(context.Background(), src, 1, []string{"SBER"}, now).records["SBER"]
	}
	load(at)
	waitHistory(t, h)
	first := load(at)
	if first.info.Issue != "" {
		t.Fatal(first.info.Issue)
	}
	if again := load(at.Add(time.Minute)); again.info.InputsID != first.info.InputsID || src.count() != 1 {
		t.Fatal("same-day cache ignored")
	}
	src.mu.Lock()
	src.fn = func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
		return nil, errors.New("must not leak response contents")
	}
	src.mu.Unlock()
	next := at.Add(behaviorHistoryTTL + time.Second)
	clock.Store(next)
	if r := load(next); r.info.Issue != "behavior_history_pending" || len(r.days) != 0 {
		t.Fatal("expired data reused while loading")
	}
	waitHistory(t, h)
	r := load(next)
	if r.info.Issue != "behavior_history_fetch_failed" || len(r.days) != 0 || r.info.InputsID != "" {
		t.Fatal("failed refresh kept old data")
	}
	load(next.Add(time.Second))
	if src.count() != 2 {
		t.Fatal("retry storm")
	}
	src.mu.Lock()
	src.fn = historySource(at, 20).fn
	src.mu.Unlock()
	clock.Store(next.Add(behaviorHistoryRetry))
	load(next.Add(behaviorHistoryRetry))
	waitHistory(t, h)
	if r = load(next.Add(behaviorHistoryRetry)); r.info.Issue != "" || r.info.InputsID != first.info.InputsID {
		t.Fatal("failed request suppressed recovery")
	}
}

func TestBehaviorHistoryRefreshKeepsUnexpiredReceipt(t *testing.T) {
	at := behNow()
	h, clock := historyLoaderAt(at)
	src := historySource(at, 20)
	load := func(now time.Time) behaviorHistoryResult {
		clock.Store(now)
		return h.snapshot(context.Background(), src, 1, []string{"SBER"}, now).records["SBER"]
	}
	load(at)
	waitHistory(t, h)
	first := load(at)
	if first.info.Issue != "" || first.info.InputsID == "" {
		t.Fatalf("initial receipt unavailable: %+v", first.info)
	}

	started, fail := make(chan struct{}), make(chan struct{})
	src.mu.Lock()
	src.fn = func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
		close(started)
		<-fail
		return nil, errors.New("temporary transport failure")
	}
	src.mu.Unlock()
	refreshAt := first.info.ValidUntil.Add(-behaviorHistoryRefreshLead)
	pending := load(refreshAt)
	close(fail)
	waitHistory(t, h)
	select {
	case <-started:
	default:
		t.Fatal("refresh failed to start before expiry")
	}
	if pending.info != first.info || len(pending.days) != len(first.days) {
		t.Fatalf("in-flight refresh replaced the valid receipt: %+v", pending.info)
	}
	if failed := load(refreshAt.Add(time.Second)); failed.info != first.info || src.count() != 2 {
		t.Fatalf("failed refresh extended or dropped the valid receipt: %+v", failed.info)
	}

	src.mu.Lock()
	src.fn = historySource(at, 20).fn
	src.mu.Unlock()
	retryAt := refreshAt.Add(behaviorHistoryRetry)
	load(retryAt)
	waitHistory(t, h)
	next := load(retryAt)
	if next.info.Issue != "" || !next.info.ObservedAt.Equal(retryAt) ||
		!next.info.ValidUntil.Equal(retryAt.Add(behaviorHistoryTTL)) || next.info.InputsID != first.info.InputsID {
		t.Fatalf("successful refresh did not replace the receipt: %+v", next.info)
	}
}

func TestBehaviorHistoryCacheKeysAndFutureReceipt(t *testing.T) {
	at := behNow()
	for _, key := range []string{"day", "source", "generation"} {
		t.Run(key, func(t *testing.T) {
			h, clock := historyLoaderAt(at)
			src := historySource(at, 20)
			h.snapshot(context.Background(), src, 1, []string{"SBER"}, at)
			waitHistory(t, h)
			when, generation, source := at, uint64(1), src
			switch key {
			case "day":
				when = at.AddDate(0, 0, 1)
			case "source":
				source = historySource(at, 2)
			case "generation":
				generation = 2
			}
			clock.Store(when)
			r := h.snapshot(context.Background(), source, generation, []string{"SBER"}, when).records["SBER"]
			if r.info.Issue != "behavior_history_pending" || len(r.days) != 0 {
				t.Fatal("cache crossed identity boundary")
			}
			waitHistory(t, h)
		})
	}
	h, clock := historyLoaderAt(at.Add(time.Second))
	src := historySource(at, 2)
	h.snapshot(context.Background(), src, 1, []string{"SBER"}, at)
	waitHistory(t, h)
	if r := h.snapshot(context.Background(), src, 1, []string{"SBER"}, at).records["SBER"]; r.info.Issue != "behavior_history_observation_in_future" {
		t.Fatal("receipt backdated")
	}
	clock.Store(at)
}

func TestBehaviorHistoryInvalidatedWorkerCannotPublish(t *testing.T) {
	at := behNow()
	h, _ := historyLoaderAt(at)
	started, finish := make(chan struct{}), make(chan struct{})
	src := &behaviorHistoryFake{fn: func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
		close(started)
		<-finish
		return historyFixture(at, 20), nil
	}}
	h.snapshot(context.Background(), src, 1, []string{"SBER"}, at)
	<-started
	other := historySource(at, 2)
	r := h.snapshot(context.Background(), other, 2, []string{"SBER"}, at).records["SBER"]
	if r.info.Issue != "behavior_history_pending" {
		t.Fatal("old source visible")
	}
	close(finish)
	waitHistory(t, h)
	h.mu.Lock()
	_, present := h.records["SBER"]
	h.mu.Unlock()
	if present {
		t.Fatal("invalidated worker published")
	}
	h.snapshot(context.Background(), other, 2, []string{"SBER"}, at)
	waitHistory(t, h)
	if r = h.snapshot(context.Background(), other, 2, []string{"SBER"}, at).records["SBER"]; r.info.Rows != 2 {
		t.Fatal("replacement worker not scheduled")
	}
}

func TestBehaviorHistoryBatchBudgetAndFairness(t *testing.T) {
	at := behNow()
	h, _ := historyLoaderAt(at)
	src := historySource(at, 2)
	started := make(chan string, 6)
	src.fn = func(_ context.Context, ticker string, _ int, _, _ time.Time) ([]moex.Candle, error) {
		started <- ticker
		return historyFixture(at, 2), nil
	}
	tickers := []string{"Z", "D", "C", "B", "A", "Y"}
	h.snapshot(context.Background(), src, 1, tickers, at)
	for _, ticker := range []string{"A", "B", "C", "D"} {
		if first := <-started; first != ticker {
			t.Fatalf("expected %s, got %s", ticker, first)
		}
	}
	time.Sleep(behaviorHistoryWindow)
	waitHistory(t, h)
	if src.count() != 6 {
		t.Fatal("unattempted tickers starved")
	}
	snapshot := h.snapshot(context.Background(), src, 1, tickers, at)
	snapshot.records["A"].days[0].Close = 1
	if again := h.snapshot(context.Background(), src, 1, tickers, at); again.records["A"].days[0].Close != 100 {
		t.Fatal("caller can mutate cache")
	}
}

func TestBehaviorHistorySlowSourceDoesNotBlockExecutionLocks(t *testing.T) {
	at := behNow()
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": behaviorFixturePassport(at)})
	e.behHistory.clock = func() time.Time { return at }
	started := make(chan struct{})
	src := &behaviorHistoryFake{fn: func(ctx context.Context, _ string, _ int, _, _ time.Time) ([]moex.Candle, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.behaviorUpdateFromSource(ctx, src, nil, at, 5)
	<-started
	done := make(chan struct{})
	go func() { e.orderMu.Lock(); e.mu.Lock(); e.mu.Unlock(); e.orderMu.Unlock(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("source holds execution locks")
	}
	cancel()
	waitHistory(t, &e.behHistory)
	if r := e.behHistory.snapshot(context.Background(), src, e.behConfigGeneration, []string{"SBER"}, at).records["SBER"]; r.info.Issue != "behavior_history_cancelled" {
		t.Fatalf("cancellation did not block: %+v", r.info)
	}
}

func TestBehaviorHistoryReceiptDayMismatchAndSourcePanic(t *testing.T) {
	at := behNow()
	h, _ := historyLoaderAt(at.AddDate(0, 0, 1))
	src := historySource(at, 2)
	h.snapshot(context.Background(), src, 1, []string{"SBER"}, at)
	waitHistory(t, h)
	if r := h.snapshot(context.Background(), src, 1, []string{"SBER"}, at.Add(time.Second)).records["SBER"]; r.info.Issue != "behavior_history_observation_in_future" || len(r.days) != 0 {
		t.Fatal("next-day receipt usable")
	}
	src.fn = func(context.Context, string, int, time.Time, time.Time) ([]moex.Candle, error) {
		panic("private response")
	}
	r := fetchBehaviorHistory(context.Background(), src, "fake", "SBER", at)
	if r.info.Issue != "behavior_history_source_panicked" || strings.Contains(r.info.Issue, "private") {
		t.Fatal("source panic escaped")
	}
}

func TestBehaviorHistoryMissingCoverageAndPrimaryCausality(t *testing.T) {
	at := behNow()
	h, _ := historyLoaderAt(at)
	src := historySource(at, 20)
	h.snapshot(context.Background(), src, 1, []string{"SBER"}, at)
	waitHistory(t, h)
	r := h.snapshot(context.Background(), src, 1, []string{"SBER"}, at).records["SBER"]
	primary := behaviorFixtureBars(at, 1, 100)
	ctx, days, end, id, issue := behaviorContextWithHistory(r, primary, at, 5)
	if issue != "" {
		t.Fatal(issue)
	}
	forming := moex.Candle{Begin: at.Add(-time.Minute), Open: 100, High: 101, Low: 1, Close: 2, Volume: 100}
	ctx2, days2, end2, id2, issue := behaviorContextWithHistory(r, append(primary, forming), at, 5)
	if issue != "" || ctx != ctx2 || days != days2 || !end.Equal(end2) || id != id2 {
		t.Fatal("forming prefix affected context")
	}
	if _, _, _, _, issue = behaviorContextWithHistory(r, nil, at, 5); issue != "behavior_current_day_closed_bar_missing" {
		t.Fatal("missing current session misidentified with valid daily history", issue)
	}
	if _, _, _, _, issue = behaviorContextWithHistory(r, primary, at, 1440); issue != "behavior_intraday_interval_required" {
		t.Fatal("daily close treated as intraday")
	}
	r.info.InputsID = ""
	if _, _, _, _, issue = behaviorContextWithHistory(r, primary, at, 5); issue == "" {
		t.Fatal("unversioned history admitted")
	}
}

func TestBehaviorHistoryInvalidIdentityClockAndCancelledStart(t *testing.T) {
	at := behNow()
	src := historySource(at, 2)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		ctx  context.Context
		src  CandleSource
		at   time.Time
		want string
	}{
		{context.Background(), nil, at, "behavior_history_source_identity_unknown"},
		{context.Background(), (*behaviorHistoryFake)(nil), at, "behavior_history_source_identity_unknown"},
		{context.Background(), src, time.Time{}, "behavior_clock_invalid"},
		{ctx, src, at, "behavior_history_cancelled"},
	} {
		h, _ := historyLoaderAt(at)
		r := h.snapshot(tc.ctx, tc.src, 1, []string{"SBER"}, tc.at).records["SBER"]
		if r.info.Issue != tc.want || src.count() != 0 {
			t.Fatalf("invalid request admitted: %+v", r.info)
		}
	}
}

func TestBehaviorHistoryEvidenceCannotOutliveHistory(t *testing.T) {
	at := behNow()
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": behaviorFixturePassport(at)})
	h, _ := historyLoaderAt(at)
	src := historySource(at, 20)
	h.snapshot(context.Background(), src, 1, []string{"SBER"}, at)
	waitHistory(t, h)
	r := h.snapshot(context.Background(), src, 1, []string{"SBER"}, at).records["SBER"]
	r.info.ValidUntil = at.Add(time.Minute)
	batch := behaviorHistoryBatch{generation: e.behConfigGeneration, records: map[string]behaviorHistoryResult{"SBER": r}}
	primary := map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 1, 100)}
	e.behaviorUpdateWithHistory(primary, at, 5, &batch)
	first := e.behaviorRuntimeAt(at)[0].Evidence
	if first == nil || !first.ValidUntil.Equal(r.info.ValidUntil) {
		t.Fatal("context outlives daily inputs")
	}
	e.behaviorUpdateWithHistory(primary, at.Add(time.Second), 5, &batch)
	second := e.behaviorRuntimeAt(at.Add(time.Second))[0].Evidence
	if second == nil || first.StateID != second.StateID || first.ID == second.ID {
		t.Fatal("reading time changed consumed input identity")
	}
	if r := e.behaviorRuntimeAt(at.Add(time.Minute))[0]; r.Status != "CONTEXT_BLOCKED" || r.Evidence != nil {
		t.Fatal("expired history kept a ready context")
	}
}

func TestBehaviorHistoryInsufficientNativeDaysRemainBlocked(t *testing.T) {
	at := behNow()
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	sb := behaviorFixturePassport(at)
	sb.Drawdowns = []behavior.DDStat{{Bucket: 1, N: 100, Stable: true, Up5: .2}}
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": sb})
	e.behHistory.clock = func() time.Time { return at }
	src := historySource(at, 2)
	primary := map[string][]moex.Candle{"SBER": behaviorFixtureBars(at, 1, 90)}
	e.behaviorUpdateFromSource(context.Background(), src, primary, at, 5)
	waitHistory(t, &e.behHistory)
	e.behaviorUpdateFromSource(context.Background(), src, primary, at, 5)
	r := e.behaviorRuntimeAt(at)[0]
	if r.Status != "CONTEXT_BLOCKED" || r.Issue != "behavior_coverage_insufficient" || r.Days != 3 || r.RequiredDays != 21 || r.Evidence != nil {
		t.Fatalf("short native history authorized context: %+v", r)
	}
}

func TestBehaviorHistoryOldConfigurationBatchCannotPublish(t *testing.T) {
	at := behNow()
	e, _ := behaviorReadyEngine(t, at)
	batch := behaviorHistoryBatch{generation: e.behConfigGeneration}
	e.SetBehavior(e.cfg.Behavior)
	e.behaviorUpdateWithHistory(nil, at, 5, &batch)
	r := e.behaviorRuntimeAt(at)[0]
	if r.Issue != "behavior_context_missing" || r.Evidence != nil {
		t.Fatal("old generation replaced new configuration")
	}
}

func TestBehaviorHistoryConcurrentSnapshots(t *testing.T) {
	at := behNow()
	h, _ := historyLoaderAt(at)
	src := historySource(at, 20)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 40; j++ {
				h.snapshot(context.Background(), src, 1, []string{"SBER"}, at)
			}
		}()
	}
	wg.Wait()
	waitHistory(t, h)
	if src.count() != 1 {
		t.Fatalf("concurrent snapshots caused duplicate fetches: %d", src.count())
	}
}

func TestBehaviorHistoryDisabledOrInvalidPassportDoesNotFetch(t *testing.T) {
	at := behNow()
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	src := historySource(at, 20)
	e.behaviorUpdateFromSource(context.Background(), src, nil, at, 5)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": nil})
	e.behaviorUpdateFromSource(context.Background(), src, nil, at, 5)
	if src.count() != 0 {
		t.Fatal("unusable passport initiated I/O")
	}
	if r := e.behaviorRuntimeAt(at)[0]; r.Issue != "behavior_passport_missing" {
		t.Fatal("invalid passport hidden by loader")
	}
}
