package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"tradertip/internal/behavior"
	"tradertip/internal/broker"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

type volumeWarmupFixture struct {
	CandleSource
	from, until time.Time
	attempts    int
}

func (f *volumeWarmupFixture) PrepareMetadata(ctx context.Context, from, until time.Time) error {
	f.from, f.until = from, until
	f.attempts++
	if _, bounded := ctx.Deadline(); !bounded {
		panic("the lot prefetch requires a bounded call")
	}
	if f.attempts == 1 {
		return errors.New("not published yet")
	}
	return nil
}

func TestSandboxMetadataWarmupKeepsTheOpeningWindowPrepared(t *testing.T) {
	ctx := context.Background()
	open := time.Date(2026, 11, 20, 10, 0, 0, 0, risk.MSK)
	early := open.Add(-5 * time.Hour)
	feed := &volumeWarmupFixture{}
	source := &sandboxTradingCandles{intraday: feed}
	var warmup sandboxMetadataWarmup
	var schedule *runtimeSessionSchedule
	prepare := func(at time.Time, daysBack int) {
		warmup.prepare(ctx, source, at, 5, daysBack, true, schedule.behaviorPreparationWindow(at))
	}
	prepare(early, 2)
	if warmup.ready || feed.attempts != 1 || !feed.from.Equal(early.AddDate(0, 0, -3)) || !feed.until.Equal(early) {
		t.Fatal("first idle pass did not prepare the full M5 and M15 opening window", feed)
	}
	prepare(early.Add(time.Minute), 2)
	if feed.attempts != 1 {
		t.Fatal("an unavailable file was polled again overnight")
	}
	preopen := open.Add(-behaviorHistoryRefreshLead)
	prepare(preopen, 2)
	prepare(preopen.Add(time.Minute), 2)
	if !warmup.ready || feed.attempts != 2 || !feed.from.Equal(preopen.AddDate(0, 0, -3)) {
		t.Fatal("unavailable metadata was not reloaded exactly once before the session", feed)
	}
	prepare(early.AddDate(0, 0, 1), 2)
	if feed.attempts != 2 {
		t.Fatal("weekend prefetch performed a read")
	}
	monday := early.AddDate(0, 0, 3)
	prepare(monday, 6)
	if feed.attempts != 3 || !feed.from.Equal(monday.AddDate(0, 0, -6)) {
		t.Fatal("new session reused old readiness or shortened the configured window", feed)
	}
}

func TestClosedMarketPrefetchesDailyBehaviorWithoutAStartupOrder(t *testing.T) {
	ctx := context.Background()
	open := time.Date(2026, 11, 20, 10, 0, 0, 0, risk.MSK)
	warmup := open.Add(-behaviorHistoryRefreshLead)
	e := recoveryEngine(t, "", validSnapshotBroker(), nil)
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": behaviorFixturePassport(open)})
	e.behHistory.clock = func() time.Time { return warmup }
	stocks := []Stock{{Ticker: "SBER"}}
	src := &behaviorHistoryFake{fn: func(_ context.Context, ticker string, step int, from, until time.Time) ([]moex.Candle, error) {
		if ticker != "SBER" || step != 1440 || !from.Equal(behaviorMidnight(open).AddDate(0, 0, -180)) ||
			!until.Equal(behaviorMidnight(open).Add(-time.Nanosecond)) {
			t.Errorf("pre-session read did not use completed daily history: %s %d %s %s", ticker, step, from, until)
		}
		return historyFixture(warmup, 20), nil
	}}
	for _, at := range []time.Time{warmup.Add(-time.Second), warmup.AddDate(0, 0, 1)} {
		if !e.maintainClosedMarket(ctx, src, stocks, at) {
			t.Fatal("quiet closed market started a full cycle")
		}
		e.behHistory.mu.Lock()
		started := e.behHistory.running
		e.behHistory.mu.Unlock()
		if started || src.count() != 0 {
			t.Fatal("daily history started before the pre-session window")
		}
	}
	if !e.maintainClosedMarket(ctx, src, stocks, warmup) {
		t.Fatal("daily prefetch ran the full trading cycle")
	}
	waitHistory(t, &e.behHistory)
	if src.count() != 1 || len(e.Orders()) != 0 || e.CycleObservation().State != "not_started" {
		t.Fatal("pre-session work did not remain a single read")
	}
	r := e.behaviorRuntimeAt(warmup)[0]
	if r.PreparedHistory == nil || r.PreparedHistory.Issue != "" || r.PreparedHistory.Rows != 20 ||
		r.Status != "CONTEXT_BLOCKED" || r.Evidence != nil || r.History != nil {
		t.Fatalf("pre-session receipt did not stay separate from the trading decision: %+v", r)
	}
	r.PreparedHistory.Rows = 0
	if again := e.behaviorRuntimeAt(warmup)[0].PreparedHistory; again.Rows != 20 || src.count() != 1 {
		t.Fatal("the dashboard read changed the history or triggered a request")
	}
	firstClose := open.Add(5 * time.Minute)
	if e.maintainClosedMarket(ctx, src, stocks, firstClose) {
		t.Fatal("pre-session work prevented the normal market cycle")
	}
	if err := e.updateCycleBehavior(ctx, ctx, src, stocks, nil, firstClose, 5); err != nil {
		t.Fatal(err)
	}
	if r := e.behaviorRuntimeAt(firstClose)[0]; r.Issue != "behavior_current_day_closed_bar_missing" || r.Evidence != nil {
		t.Fatalf("daily prefetch replaced the current session candle: %+v", r)
	}
	candles := map[string][]moex.Candle{"SBER": behaviorFixtureBars(firstClose, 1, 100)}
	if err := e.updateCycleBehavior(ctx, ctx, src, stocks, candles, firstClose, 5); err != nil {
		t.Fatal(err)
	}
	r = e.behaviorRuntimeAt(firstClose)[0]
	if r.Status != "CONTEXT_READY" || r.Evidence == nil || r.History.Rows != 20 ||
		!r.History.RequestedAt.Equal(warmup) || src.count() != 1 || r.PreparedHistory != nil {
		t.Fatalf("first closed M5 could not reuse prefetched evidence: %+v", r)
	}
	e.SetBehavior(map[string]*behavior.StockBehavior{"SBER": behaviorFixturePassport(open)})
	if r := e.behaviorRuntimeAt(warmup)[0]; r.PreparedHistory != nil {
		t.Fatal("dashboard reused a receipt from the previous configuration")
	}
}

func TestClosedMarketReconcilesAnInterruptedAcceptedCancellation(t *testing.T) {
	path, b, _ := interruptedCheckpointedSubmission(t, statusCanceled, 0)
	e := recoveryEngine(t, path, b, nil)
	e.RestoreState()
	if e.busyTrading() || !e.requiresReconciliation() {
		t.Fatal("fixture did not restore a flat account with an unresolved acknowledgement")
	}
	at := time.Date(2026, 11, 20, 1, 0, 0, 0, risk.MSK)
	for i := 0; i < 2; i++ {
		if !e.maintainClosedMarket(context.Background(), nil, nil, at) {
			t.Fatal("a flat account with an accepted cancellation entered the full cycle")
		}
	}
	events := readSubmissionEvents(t, path)
	if e.requiresReconciliation() || e.busyTrading() || len(events) != 2 || !events[1].Done ||
		events[1].BrokerOrderID != b.order.ID || b.lookups != 1 || len(b.requests) != 1 ||
		b.buys+b.sells+b.cancels != 0 || e.entryCountSnapshot() != 1 {
		t.Fatalf("night maintenance lost or repeated an order: events=%+v lookups=%d requests=%d", events, b.lookups, len(b.requests))
	}
}

type preopenBudgetBroker struct {
	*snapshotBroker
	reads   int
	account string
}

func (b *preopenBudgetBroker) AccountSnapshot() (broker.AccountSnapshot, error) {
	b.reads++
	return b.snapshotBroker.AccountSnapshot()
}

func (b *preopenBudgetBroker) SelectedAccountID() string { return b.account }

func TestPreopenBudgetKeepsDayAccountingAcrossRestart(t *testing.T) {
	b := &preopenBudgetBroker{snapshotBroker: validSnapshotBroker(), account: "selected"}
	now := b.snapshot.RetrievedAt.In(risk.MSK)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, risk.MSK)
	warmup := midnight.Add(10*time.Hour - behaviorHistoryRefreshLead)
	previous := risk.State{Day: midnight.AddDate(0, 0, -1), DayStart: 9000}
	budget := proactive.BudgetState{Version: 1, Date: now.Format(time.DateOnly), Entries: 1, PnL: -3}
	path := filepath.Join(t.TempDir(), "state.json")
	if err := SaveEngineState(path, engineStateJSON{RiskState: &previous, ProactiveBudget: &budget}); err != nil {
		t.Fatal(err)
	}
	e := dailyRiskBudgetEngine(t, path, b)
	e.RestoreState()
	if state, reason := e.cfg.Proactive.BudgetStatus(); state != budget || reason == "" {
		t.Fatalf("expected today’s counters without a valuation: %+v %q", state, reason)
	}
	ctx := context.Background()
	if !e.maintainClosedMarket(ctx, nil, nil, warmup.Add(-time.Second)) || b.reads != 0 {
		t.Fatal("idle night poll read an already reconciled account")
	}
	if e.sessionSchedule.behaviorPreparationWindow(warmup) {
		if !e.maintainClosedMarket(ctx, nil, nil, warmup) {
			t.Fatal("pre-opening preparation started a full cycle")
		}
	} else if err := e.preparePreopenBudget(ctx, warmup); err != nil {
		t.Fatal(err)
	}
	if err := e.preparePreopenBudget(ctx, warmup); err != nil {
		t.Fatal(err)
	}
	if b.reads != 1 || b.buys+b.sells+b.cancels != 0 || e.CycleObservation().State != "not_started" {
		t.Fatalf("preparation must read once and send no orders: reads=%d cycle=%+v", b.reads, e.CycleObservation())
	}
	restored := dailyRiskBudgetEngine(t, path, b)
	restored.RestoreState()
	if state, reason := restored.cfg.Proactive.BudgetStatus(); state != budget || reason != "" {
		t.Fatalf("pre-opening basis did not survive restart: %+v %q", state, reason)
	}
	if state := restored.RiskState(); state.Day.In(risk.MSK).Format(time.DateOnly) != budget.Date || state.DayStart != 10000 {
		t.Fatalf("unexpected risk basis from the selected account: %+v", state)
	}
}

func TestPreopenBudgetRequiresReconciledFlatAccount(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prepare func(*preopenBudgetBroker)
	}{
		{"broker error", func(b *preopenBudgetBroker) { b.snapshotErr = errors.New("temporarily unavailable") }},
		{"old snapshot", func(b *preopenBudgetBroker) { b.snapshot.RetrievedAt = time.Now().Add(-time.Minute) }},
		{"other account", func(b *preopenBudgetBroker) {
			b.snapshot.AccountID = "different"
			b.snapshot.Positions = []broker.Position{{Ticker: "SBER", Qty: 1, AvgPrice: 100}}
		}},
		{"unexplained valuation", func(b *preopenBudgetBroker) { b.snapshot.Equity++ }},
		{"cash reserve", func(b *preopenBudgetBroker) { b.snapshot.BlockedCash, b.snapshot.AvailableCash = 1, 9999 }},
		{"external order", func(b *preopenBudgetBroker) { b.working = []broker.Order{{ID: "external"}} }},
		{"external position", func(b *preopenBudgetBroker) {
			b.snapshot.Positions = []broker.Position{{Ticker: "SBER", Qty: 1, AvgPrice: 100}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &preopenBudgetBroker{snapshotBroker: validSnapshotBroker(), account: "selected"}
			e := dailyRiskBudgetEngine(t, "", b)
			at := b.snapshot.RetrievedAt
			day := at.In(risk.MSK).Format(time.DateOnly)
			if err := e.cfg.Proactive.RestoreBudget(nil, day); err != nil {
				t.Fatal(err)
			}
			tc.prepare(b)
			_ = e.preparePreopenBudget(context.Background(), at)
			if state := e.RiskState(); !state.Day.IsZero() || state.DayStart != 0 {
				t.Fatalf("unconfirmed account initialized the risk basis: %+v", state)
			}
			if tc.name == "other account" && e.busyTrading() {
				t.Fatal("reconciliation imported a holding from a different account")
			}
			if allowed, _ := e.cfg.Proactive.EntryBudgetAllowed(); allowed || b.buys+b.sells+b.cancels != 0 {
				t.Fatal("unconfirmed pre-opening valuation authorized a trade")
			}
		})
	}
}

func TestPreopenBudgetDoesNotClearUnknownDayHistory(t *testing.T) {
	b := validSnapshotBroker()
	e := dailyRiskBudgetEngine(t, "", b)
	at := b.snapshot.RetrievedAt
	if err := e.cfg.Proactive.RestoreBudget(nil, at.In(risk.MSK).Format(time.DateOnly)); err != nil {
		t.Fatal(err)
	}
	if err := e.preparePreopenBudget(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	if state, reason := e.cfg.Proactive.BudgetStatus(); e.RiskState().DayStart != 10000 || !state.Unknown || reason == "" {
		t.Fatalf("cash snapshot must not confirm the day's order history: %+v %q", state, reason)
	}
}

func TestTradeCycleWaitsForSandboxClosedM5WithinRegularCadence(t *testing.T) {
	closeAt := time.Date(2026, 11, 19, 20, 10, 0, 0, risk.MSK)
	refresh := time.Minute
	mixed := &sandboxTradingCandles{}
	for _, tc := range []struct {
		name              string
		start, now, delay time.Duration
		busy              bool
	}{
		{"wait for the candle when flat", 2 * time.Second, 14 * time.Second, 46 * time.Second, false},
		{"protective polling before target", 2 * time.Second, 14 * time.Second, 46 * time.Second, true},
		{"advance the next cycle to the target", 30 * time.Second, 45 * time.Second, 15 * time.Second, true},
		{"cycle crossed the target", 55 * time.Second, 75 * time.Second, 0, true},
		{"cycle started at the target", 60 * time.Second, 75 * time.Second, refresh, true},
		{"no catch-up after expiry", 80 * time.Second, 2 * time.Minute, refresh, false},
		{"advance to the next candle target", 5 * time.Minute, 5*time.Minute + 40*time.Second, 20 * time.Second, false},
		{"keep polling after trading hours", 3 * time.Hour, 3*time.Hour + 40*time.Second, refresh, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := nextTradeCycleDelay(mixed, refresh, closeAt.Add(tc.start), closeAt.Add(tc.now), tc.busy); got != tc.delay {
				t.Fatalf("delay %s, want %s", got, tc.delay)
			}
		})
	}
	if got := nextTradeCycleDelay(nil, refresh, closeAt.Add(80*time.Second), closeAt.Add(97*time.Second), false); got != refresh {
		t.Fatalf("ordinary source delay %s, want %s", got, refresh)
	}
}

func TestTradeCycleSchedulesSandboxMinutesAndOnePublicationRetry(t *testing.T) {
	closeAt := scheduleTestDay(11, 1)
	src := &sandboxTradingCandles{interval: 1}
	base := cycleObservation{State: "completed", ClosedSandboxCandles: true, Quotes: 3, StartedAt: closeAt.Add(12 * time.Second)}
	for _, tc := range []struct {
		start, now, delay time.Duration
		missing           int
	}{
		{2 * time.Second, 7 * time.Second, 5 * time.Second, 0},
		{12 * time.Second, 18 * time.Second, 20 * time.Second, 2},
		{38 * time.Second, 41 * time.Second, 31 * time.Second, 2},
		{12 * time.Second, 18 * time.Second, 54 * time.Second, 0},
	} {
		observed := base
		observed.StartedAt = closeAt.Add(tc.start)
		observed.InvalidPrices = tc.missing
		delay := tradeCycleDelay(src, time.Minute, observed.StartedAt, closeAt.Add(tc.now), false, true, observed)
		if delay != tc.delay {
			t.Fatalf("after %s with %d missing, delay %s instead of %s", tc.now, tc.missing, delay, tc.delay)
		}
	}
}

func TestTradeCycleRetriesUnsentORBOnlyInsideOriginalMinute(t *testing.T) {
	closeAt := scheduleTestDay(11, 1)
	start, now := closeAt.Add(12*time.Second), closeAt.Add(20*time.Second)
	minute := &sandboxTradingCandles{interval: 1}
	const refresh = time.Minute
	for _, tc := range []struct {
		name                string
		source              CandleSource
		started, at, expiry time.Time
		busy, open          bool
		accepted            int
		want                bool
	}{
		{"flat on same candle", minute, start, now, closeAt.Add(time.Minute), false, true, 0, true},
		{"no original proof", minute, start, now, time.Time{}, false, true, 0, false},
		{"stale observation", minute, start, now, closeAt, false, true, 0, false},
		{"following minute closed", minute, start, closeAt.Add(time.Minute), closeAt.Add(time.Minute), false, true, 0, false},
		{"second cycle", minute, closeAt.Add(38 * time.Second), closeAt.Add(40 * time.Second), closeAt.Add(time.Minute), false, true, 0, false},
		{"working order or recovery", minute, start, now, closeAt.Add(time.Minute), true, true, 0, false},
		{"market paused", minute, start, now, closeAt.Add(time.Minute), false, false, 0, false},
		{"placement succeeded", minute, start, now, closeAt.Add(time.Minute), false, true, 1, false},
		{"different interval", &sandboxTradingCandles{interval: 5}, start, now, closeAt.Add(time.Minute), false, true, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obs := cycleObservation{State: "completed", StartedAt: tc.started, ClosedSandboxCandles: true,
				orbRetryUntil: tc.expiry, Decisions: 1, PlacementAttempts: 1, PlacementOK: tc.accepted}
			got := tradeCycleDelay(tc.source, refresh, tc.started, tc.at, tc.busy, tc.open, obs)
			obs.orbRetryUntil = time.Time{}
			want := tradeCycleDelay(tc.source, refresh, tc.started, tc.at, tc.busy, tc.open, obs)
			if tc.want {
				want = closeAt.Add(orbRetryDelay).Sub(tc.at)
			}
			if got != want {
				t.Fatalf("delay %s, want %s", got, want)
			}
		})
	}
}

func TestTradeCycleRetriesEarlySandboxReadOnceWhenMostPricesAreMissing(t *testing.T) {
	closeAt := time.Date(2026, 11, 21, 13, 20, 0, 0, risk.MSK)
	const refresh = time.Minute
	src := &sandboxTradingCandles{}
	for _, tc := range []struct {
		name         string
		started, now time.Duration
		missing      int
		busy         bool
		decisions    int
		older        bool
		want         time.Duration
	}{
		{"early pass missing most prices", 60 * time.Second, 72 * time.Second, 70, false, 0, false, 13 * time.Second},
		{"slow early pass finished after retry point", 60 * time.Second, 94 * time.Second, 70, false, 0, false, 0},
		{"exactly half missing", 60 * time.Second, 72 * time.Second, 56, false, 0, false, refresh},
		{"healthy early pass", 60 * time.Second, 72 * time.Second, 15, false, 0, false, refresh},
		{"exposure uses normal cadence", 60 * time.Second, 72 * time.Second, 70, true, 0, false, refresh},
		{"previous cycle does not trigger retry", 60 * time.Second, 72 * time.Second, 70, false, 0, true, refresh},
		{"earlier strategy action prevents retry", 60 * time.Second, 72 * time.Second, 70, false, 1, false, refresh},
		{"retry does not repeat", 85 * time.Second, 96 * time.Second, 70, false, 0, false, refresh},
		{"expired close cannot retry", 60 * time.Second, 120 * time.Second, 70, false, 0, false, refresh},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started, now := closeAt.Add(tc.started), closeAt.Add(tc.now)
			obs := cycleObservation{State: "completed", ClosedSandboxCandles: true,
				StartedAt: started.Add(time.Millisecond), Quotes: 112, InvalidPrices: tc.missing, Decisions: tc.decisions}
			if tc.older {
				obs.StartedAt = started.Add(-sandboxConfirmationInterval)
			}
			if got := tradeCycleDelay(src, refresh, started, now, tc.busy, true, obs); got != tc.want {
				t.Fatalf("next cycle in %s, want %s", got, tc.want)
			}
		})
	}
}

type cycleAccountRetryBroker struct {
	*snapshotBroker
	responses []error
	deadlines []time.Time
}

func (b *cycleAccountRetryBroker) AccountSnapshotContext(ctx context.Context) (broker.AccountSnapshot, error) {
	i := len(b.deadlines)
	deadline, _ := ctx.Deadline()
	b.deadlines = append(b.deadlines, deadline)
	if i < len(b.responses) && b.responses[i] != nil {
		return broker.AccountSnapshot{}, b.responses[i]
	}
	snapshot := b.snapshot
	snapshot.RetrievedAt = time.Now()
	return snapshot, nil
}

func TestSandboxCycleRetriesTransientAccountReadWithinFreshM5(t *testing.T) {
	temporary := status.Error(codes.Unavailable, "account endpoint temporarily unavailable")
	for _, tc := range []struct {
		name      string
		window    time.Duration
		responses []error
		configure func(*Engine)
		reads     int
		wantError bool
	}{
		{name: "confirmed on retry", window: 5 * time.Second, responses: []error{temporary}, reads: 2},
		{name: "stale snapshot replaced", window: 5 * time.Second, responses: []error{broker.ErrAccountSnapshotStale}, reads: 2},
		{name: "stale snapshot after M5 expiry", window: -time.Second, responses: []error{broker.ErrAccountSnapshotStale}, reads: 1, wantError: true},
		{name: "still unavailable", window: 5 * time.Second, responses: []error{temporary, temporary}, reads: 2, wantError: true},
		{name: "M5 expired", window: -time.Second, responses: []error{temporary}, reads: 1, wantError: true},
		{name: "no eligible Sandbox M5", responses: []error{temporary}, reads: 1, wantError: true},
		{name: "access denied", window: 5 * time.Second, responses: []error{status.Error(codes.PermissionDenied, "account access denied")}, reads: 1, wantError: true},
		{name: "position under management", window: 5 * time.Second, responses: []error{temporary}, reads: 1, wantError: true,
			configure: func(e *Engine) { e.ledger["A"] = &ledgerPos{qty: 2} }},
		{name: "unresolved execution", window: 5 * time.Second, responses: []error{temporary}, reads: 1, wantError: true,
			configure: func(e *Engine) { e.uncertainTickers = map[string]bool{"A": true} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &cycleAccountRetryBroker{snapshotBroker: validSnapshotBroker(), responses: tc.responses}
			e := recoveryEngine(t, "", b, nil)
			if tc.configure != nil {
				tc.configure(e)
			}
			var until time.Time
			if tc.window != 0 {
				until = time.Now().Add(tc.window)
			}
			snapshot, err := e.readCycleAccount(context.Background(), nil, time.Now, until)
			if (err != nil) != tc.wantError || len(b.deadlines) != tc.reads {
				t.Fatalf("account reads=%d, want %d, error=%v", len(b.deadlines), tc.reads, err)
			}
			if tc.reads == 2 && !b.deadlines[1].Equal(until) {
				t.Fatalf("retry deadline %s, want %s", b.deadlines[1], until)
			}
			if !tc.wantError && (snapshot.AccountID != "selected" || snapshot.AvailableCash != 10000) {
				t.Fatalf("did not recover a validated account snapshot: %+v", snapshot)
			}
			if b.buys+b.sells+b.cancels != 0 {
				t.Fatal("account retry sent or cancelled an order")
			}
		})
	}
}

func TestSandboxCandleGapKeepsAccountPollingAndLastDecisions(t *testing.T) {
	closeAt := time.Date(2026, 11, 20, 11, 25, 0, 0, risk.MSK)
	expiry := closeAt.Add(trades.EntrySignalTTL)
	next := closeAt.Add(sandboxConfirmationInterval + sandboxClosedM5StartDelay)
	src := &sandboxTradingCandles{}
	br := &preopenBudgetBroker{snapshotBroker: validSnapshotBroker(), account: "selected"}
	e := recoveryEngine(t, "", br, nil)
	previous := e.beginCycleObservation()
	quotes := []Quote{{Ticker: "A", Price: 100, Raw: strategy.Buy}}
	at := closeAt.Add(sandboxClosedM5StartDelay)
	previous.decisions = newCycleDecisionBuilder(quotes, at)
	previous.quotes(quotes, at, false)
	previous.finish("completed", "finished")
	completed, last := e.cycleStatusSnapshot()
	ctx := context.Background()
	maintain := func(source CandleSource, at time.Time) bool {
		return e.maintainSandboxCandleGap(ctx, source, func() time.Time { return at }, false)
	}
	if maintain(src, expiry.Add(-time.Nanosecond)) || maintain(src, next) || maintain(nil, expiry) || br.reads != 0 {
		t.Fatal("maintenance replaced the normal cycle during a possible entry window")
	}
	if !maintain(src, expiry) || br.reads != 1 || len(e.Orders()) != 0 {
		t.Fatal("expired entry window did not keep just the scheduled account read")
	}
	s, report := e.cycleStatusSnapshot()
	if s.State != "waiting" || s.Stage != "closed_m5" || s.Quotes != 0 || !s.nextClosedCheckAt.Equal(next) ||
		report != last || report.Observation == nil || *report.Observation != completed || completed.BuySignals != 1 ||
		!strings.Contains(cycleObservationText(s), "11:31:00 МСК") {
		t.Fatalf("wrong waiting status or lost decisions: %+v %+v", s, report)
	}
	br.snapshotErr = errors.New("account read failed")
	if !maintain(src, expiry.Add(time.Minute)) || e.CycleObservation().State != "blocked" {
		t.Fatal("unavailable account reported as reconciled")
	}
	br.snapshotErr = nil
	br.snapshot.Positions = []broker.Position{{Ticker: "SBER", Qty: 1, AvgPrice: 100}}
	if maintain(src, expiry.Add(time.Minute)) || br.reads != 3 || !e.busyTrading() {
		t.Fatal("discovered position did not resume the full cycle")
	}
	if maintain(src, expiry.Add(time.Minute)) || br.reads != 3 {
		t.Fatal("a known position did not go directly to the full cycle")
	}
}

func TestLateSandboxStartupWaitsForFreshM5ButProtectsExposure(t *testing.T) {
	closeAt := time.Date(2026, 11, 26, 11, 25, 0, 0, risk.MSK)
	lastRetry := closeAt.Add(sandboxClosedM5RetryDelay)
	lateStartup := closeAt.Add(115 * time.Second)
	source := &sandboxTradingCandles{}
	ctx := context.Background()
	br := &preopenBudgetBroker{snapshotBroker: validSnapshotBroker(), account: "selected"}
	e := recoveryEngine(t, "", br, nil)
	maintain := func(at time.Time, starting bool) bool {
		return e.maintainSandboxCandleGap(ctx, source, func() time.Time { return at }, starting)
	}
	if maintain(lastRetry, true) || maintain(lateStartup, false) || br.reads != 0 {
		t.Fatal("maintenance replaced a scheduled startup or a warm cycle")
	}
	if !maintain(lateStartup, true) || br.reads != 1 {
		t.Fatal("late startup should poll the account before reading a new M5")
	}
	got := e.CycleObservation()
	if got.State != "waiting" || got.Stage != "closed_m5" || got.Quotes != 0 ||
		!got.nextClosedCheckAt.Equal(closeAt.Add(sandboxConfirmationInterval+sandboxClosedM5StartDelay)) {
		t.Fatalf("wrong startup observation: %+v", got)
	}
	br.snapshot.Positions = []broker.Position{{Ticker: "ROSN", Qty: 1, AvgPrice: 100}}
	if maintain(lateStartup, true) || br.reads != 2 || !e.busyTrading() {
		t.Fatal("exposure discovered during startup must resume the full cycle")
	}
	if maintain(lateStartup, true) || br.reads != 2 {
		t.Fatal("known exposure must go straight to the full cycle")
	}
}

func TestSandboxCandleGapPreparesDailyBudgetFromReconciledCash(t *testing.T) {
	for _, externalOrder := range []bool{false, true} {
		name := "flat account"
		if externalOrder {
			name = "external working order"
		}
		t.Run(name, func(t *testing.T) {
			b := &preopenBudgetBroker{snapshotBroker: validSnapshotBroker(), account: "selected"}
			if externalOrder {
				b.working = []broker.Order{{ID: "external"}}
			}
			day := behaviorMidnight(b.snapshot.RetrievedAt)
			open := day.Add(10 * time.Hour)
			at := open.Add(30*time.Minute + trades.EntrySignalTTL)
			record := scheduleTestRecord("", day.Add(18*time.Hour))
			record.Day, record.KnownAt, record.PublishedAt = day.Format(time.DateOnly), open, open
			record.Phases[0].From = open
			root := t.TempDir()
			schedulePath := filepath.Join(root, "current.json")
			scheduleTestPublish(t, schedulePath, open, day.Add(18*time.Hour), record)
			statePath := filepath.Join(root, "engine.json")
			e := dailyRiskBudgetEngine(t, statePath, b)
			e.sessionSchedule = newRuntimeSessionSchedule(schedulePath)
			e.sessionSchedule.reviewedSessionHours = true
			e.sessionSchedule.refreshAt(open.Add(time.Minute))
			date := day.Format(time.DateOnly)
			e.cfg.Proactive.SetSessionBudget(date, .005, 0)
			e.cfg.Proactive.RecordAdmission(date, "A", nil, false)
			e.cfg.Proactive.ObserveCash(date, -4)
			before := e.cfg.Proactive.BudgetState()
			if !e.maintainSandboxCandleGap(context.Background(), &sandboxTradingCandles{}, func() time.Time { return at }, false) {
				t.Fatal("account preparation started a full cycle")
			}
			state, reason := e.cfg.Proactive.BudgetStatus()
			wantBasis := 10000.0
			wantState := "waiting"
			if externalOrder {
				wantBasis = 0
				wantState = "blocked"
			}
			if state != before || (reason != "") != externalOrder || e.RiskState().DayStart != wantBasis || e.CycleObservation().State != wantState {
				t.Fatalf("unexpected daily budget after the gap: %+v %q, risk state %+v, cycle %+v", state, reason, e.RiskState(), e.CycleObservation())
			}
			if b.reads != 1 || b.buys+b.sells+b.cancels != 0 {
				t.Fatal("gap preparation must read the account once and send no orders")
			}
			if !externalOrder {
				restored := dailyRiskBudgetEngine(t, statePath, b)
				restored.RestoreState()
				if state, reason := restored.cfg.Proactive.BudgetStatus(); state != before || reason != "" {
					t.Fatalf("restoring the gap checkpoint lost the day's budget: %+v %q", state, reason)
				}
			}
		})
	}
}

func TestSandboxCandleGapDoesNotFallBackOnCycleLockContention(t *testing.T) {
	expired := time.Date(2026, 11, 20, 11, 29, 55, 0, risk.MSK)
	src := &sandboxTradingCandles{}
	br := &preopenBudgetBroker{snapshotBroker: validSnapshotBroker(), account: "selected"}
	e := recoveryEngine(t, "", br, nil)
	e.cycleMu.Lock()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	maintained := e.maintainSandboxCandleGap(ctx, src, func() time.Time { return expired }, false)
	e.cycleMu.Unlock()
	if !maintained || ctx.Err() == nil || br.reads != 0 || e.CycleObservation().State != "not_started" {
		t.Fatal("contention or cancellation triggered a quote pass or modified the active observation")
	}
	current := expired
	clock := func() time.Time {
		at := current
		current = expired.Truncate(sandboxConfirmationInterval).Add(sandboxConfirmationInterval + sandboxClosedM5StartDelay)
		return at
	}
	if e.maintainSandboxCandleGap(context.Background(), src, clock, false) || br.reads != 0 {
		t.Fatal("the fresh window was skipped after waiting for the cycle lock")
	}
}

func TestSandboxEntryQuoteBudgetReservesTimeBeforeTheClosedM5Expires(t *testing.T) {
	closeAt := time.Date(2026, 11, 20, 10, 5, 0, 0, risk.MSK)
	started := closeAt.Add(sandboxClosedM5StartDelay)
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	wantUntil := closeAt.Add(2 * time.Minute)
	if got := e.sandboxEntryQuoteUntil(started, candleCycleTiming(&sandboxTradingCandles{})); !got.Equal(wantUntil) {
		t.Fatalf("entry quote window ends at %s, want %s", got, wantUntil)
	}
	for _, at := range []time.Time{started.Add(-time.Nanosecond), wantUntil, started.Add(14 * time.Hour)} {
		if got := e.sandboxEntryQuoteUntil(at, candleCycleTiming(&sandboxTradingCandles{})); !got.IsZero() {
			t.Fatalf("ordinary cycle at %s unexpectedly received an entry deadline", at)
		}
	}
	for _, tc := range []struct {
		name  string
		cycle time.Duration
		want  time.Duration
	}{
		{"regular cycle", 255 * time.Second, 30 * time.Second},
		{"shorter caller deadline", 20 * time.Second, 10 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithDeadline(context.Background(), started.Add(tc.cycle))
			defer stop()
			quotes, done := engineQuoteContext(ctx, started, wantUntil)
			defer done()
			if actual, _ := quotes.Deadline(); !actual.Equal(started.Add(tc.want)) {
				t.Fatalf("quote deadline %s, want %s", actual, started.Add(tc.want))
			}
		})
	}
	for _, tc := range []struct {
		name    string
		prepare func(*Engine)
	}{
		{"open position", func(e *Engine) { e.ledger["SBER"] = &ledgerPos{qty: 10, avg: 100} }},
		{"working order", func(e *Engine) { addWorking(e, "work", "SBER", true, 10, 100) }},
		{"needs reconciliation", func(e *Engine) { e.accountingIssues = map[string]string{"*": "unconfirmed"} }},
		{"calendar unavailable", func(e *Engine) { e.sessionSchedule = newRuntimeSessionSchedule("") }},
		{"configured window closed", func(e *Engine) { e.cfg.LastEntryMinute = 10 * 60 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := recoveryEngine(t, "", &fakeBroker{}, nil)
			tc.prepare(e)
			if got := e.sandboxEntryQuoteUntil(started, candleCycleTiming(&sandboxTradingCandles{})); !got.IsZero() {
				t.Fatalf("unexpected time limit on ordinary quote collection: %s", got)
			}
		})
	}
}
