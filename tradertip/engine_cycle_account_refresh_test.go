//go:build go1.25

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"tradertip/internal/broker"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func TestSandboxCycleReportsRiskRefusalWithFreshConfirmationCandle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		closeAt, end := scheduleTestDay(11, 30), scheduleTestDay(18, 55)
		start := closeAt.Add(sandboxClosedM5StartDelay)
		time.Sleep(time.Until(start))
		bar := closeAt.Add(-5 * time.Minute)
		source := &sandboxTradingCandles{intraday: &sandboxQuoteWindowFixture{at: start,
			candles: map[int][]moex.Candle{5: {{Begin: bar, Open: 100, High: 100, Low: 100, Close: 100, Volume: 100}}}}}
		path := filepath.Join(t.TempDir(), "calendar.json")
		scheduleTestPublish(t, path, scheduleTestDay(11, 20), end, scheduleTestRecord("", end), scheduleTestRecord("A", end))
		b := &cycleAccountRetryBroker{snapshotBroker: validSnapshotBroker()}
		e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
		e.sessionSchedule = newRuntimeSessionSchedule(path)
		e.sessionSchedule.reviewedSessionHours = true
		e.cfg.ExecConfirm, e.cfg.ExecHold = 2, time.Second
		e.cfg.MaxShare = .1
		riskConfig := risk.DefaultConfig()
		riskConfig.Blackouts = []string{start.Format(time.DateOnly)}
		e.rk = risk.New(riskConfig)
		e.Cycle(context.Background(), source, mandatoryChoiceIndicator{strategy.Buy}, []Stock{{Ticker: "A"}}, 5, 2, 0, 0)

		w := httptest.NewRecorder()
		(&dashboard{eng: e, br: b}).apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
		var response ordersResp
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Decision == nil || len(response.Decision.Symbols) != 1 {
			t.Fatalf("missing cycle decision in order response: %s", w.Body)
		}
		row := response.Decision.Symbols[0]
		if row.InputsIssue != "" || len(row.MarketBars) != 1 || !row.MarketBars[0].BarBegin.Equal(bar) || len(row.StrategyActions) != 1 ||
			len(row.Execution) != 1 || row.Execution[0].Outcome != confirmationRiskDenied || len(row.Awaiting) != 0 {
			t.Fatalf("strategy decision or risk refusal lost: %+v", row)
		}
		if b.buys+b.sells+b.cancels != 0 || len(e.PendingOrders()) != 0 {
			t.Fatal("risk refusal reached the broker or created a pending order")
		}
	})
}

func TestSandboxCycleReschedulesTransientAccountFailureBeforeCandleExpiry(t *testing.T) {
	temporary := status.Error(codes.Unavailable, "account endpoint temporarily unavailable")
	for _, tc := range []struct {
		name       string
		interval   int
		failures   []error
		retry      bool
		skipped    bool
		retryFails bool
	}{
		{name: "M5 temporary outage", interval: 5, failures: []error{temporary, temporary}, retry: true},
		{name: "M1 temporary outage", interval: 1, failures: []error{temporary, temporary}, retry: true},
		{name: "M5 stale snapshot", interval: 5, failures: []error{broker.ErrAccountSnapshotStale, broker.ErrAccountSnapshotStale}, retry: true},
		{name: "account access denied", interval: 5, failures: []error{status.Error(codes.PermissionDenied, "account access denied")}},
		{name: "M5 skipped a confirmation candle", interval: 5, failures: []error{temporary, temporary}, retry: true, skipped: true},
		{name: "M5 second cycle fails", interval: 5, failures: []error{temporary, temporary}, retry: true, retryFails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				closeAt, end := scheduleTestDay(11, 30), scheduleTestDay(18, 55)
				batch := &sandboxQuoteWindowFixture{candles: map[int][]moex.Candle{
					tc.interval: {{Begin: closeAt.Add(-time.Duration(tc.interval) * time.Minute), Open: 100, High: 100, Low: 100, Close: 100, Volume: 100}},
				}}
				src := &sandboxTradingCandles{intraday: batch, interval: tc.interval}
				timing := candleCycleTiming(src)
				started := closeAt.Add(timing.start)
				time.Sleep(time.Until(started))
				batch.at = started
				path := filepath.Join(t.TempDir(), "calendar.json")
				scheduleTestPublish(t, path, scheduleTestDay(11, 20), end, scheduleTestRecord("", end), scheduleTestRecord("A", end))
				b := &cycleAccountRetryBroker{snapshotBroker: validSnapshotBroker(), responses: tc.failures}
				e := dailyRiskBudgetEngine(t, filepath.Join(t.TempDir(), "engine.json"), b)
				e.sessionSchedule = newRuntimeSessionSchedule(path)
				e.sessionSchedule.reviewedSessionHours = true
				e.sessionSchedule.refreshAt(started)
				e.cfg.ExecConfirm, e.cfg.ExecHold = 2, time.Second
				previous := closeAt.Add(-2 * timing.step)
				if tc.skipped {
					previous = previous.Add(-timing.step)
				}
				previousAt := previous.Add(timing.step + time.Second)
				previousQuote := sandboxConfirmationQuote(previousAt, previous)
				previousQuote.Ticker = "A"
				previousQuote.EntryMarket.IntervalMinutes = tc.interval
				// Start with one confirmed candle in the same continuous phase.
				phase := e.sessionDecision("A", started)
				e.applyExecObservation(previousAt, nil, []Action{sandboxConfirmationAction(t, previousAt, previousQuote)},
					map[string]sandboxExecBar{"A": {begin: previous, observedAt: previousQuote.EntryMarket.ObservedAt,
						phaseUntil: phase.PhaseUntil, step: timing.step, receiptID: previousQuote.EntryMarket.VolumeReceiptID}}, nil, false)
				if e.obs["A|enterLong"] == nil {
					t.Fatal("fixture did not start a confirmation series")
				}
				cycle := func() {
					e.cycleWithDecisionClock(context.Background(), src, mandatoryChoiceIndicator{strategy.Buy},
						[]Stock{{Ticker: "A"}}, tc.interval, 2, 0, 0, time.Now)
				}
				cycle()
				obs := e.CycleObservation()
				if obs.State != "blocked" || obs.Stage != "account" || obs.BuySignals != 1 || len(b.deadlines) != len(tc.failures) {
					t.Fatalf("fixture did not fail after a closed signal candle: %+v, reads=%d", obs, len(b.deadlines))
				}
				kept := e.obs["A|enterLong"]
				if tc.retry && !tc.skipped {
					if kept == nil || kept.streak != 1 || !kept.lastBar.Equal(previous) {
						t.Fatalf("same-candle retry lost the prior confirmation: %+v", kept)
					}
				} else if kept != nil {
					t.Fatalf("unrecoverable confirmation stayed active: %+v", kept)
				}
				const refresh = time.Minute
				busy := e.busyTrading() || e.requiresReconciliation()
				delay := tradeCycleDelay(src, refresh, started, time.Now(), busy, e.tradingMarketOpen(time.Now()), obs)
				if !tc.retry {
					if delay != refresh {
						t.Fatalf("permanent failure changed the polling interval to %s", delay)
					}
					return
				}
				retryAt := closeAt.Add(timing.retry)
				if !time.Now().Add(delay).Equal(retryAt) {
					t.Fatalf("next cycle in %s, want %s before candle expiry", delay, time.Until(retryAt))
				}
				expiry := closeAt.Add(timing.usable)
				if tradeCycleDelay(src, refresh, started, expiry, false, true, obs) != tradeCycleDelay(src, refresh, started, expiry, false, true, cycleObservation{}) {
					t.Fatal("expired candle still schedules a retry")
				}
				retried := obs
				retried.StartedAt = retryAt
				if tradeCycleDelay(src, refresh, retryAt, retryAt, false, true, retried) != tradeCycleDelay(src, refresh, retryAt, retryAt, false, true, cycleObservation{}) {
					t.Fatal("retrying cycle can schedule another retry")
				}
				time.Sleep(delay)
				batch.at = time.Now()
				if tc.retryFails {
					b.responses = append(b.responses, temporary, temporary)
				}
				cycle()
				obs = e.CycleObservation()
				if tc.retryFails {
					if obs.State != "blocked" || obs.Stage != "account" || len(e.obs) != 0 || b.buys+b.sells+b.cancels != 0 {
						t.Fatalf("repeat failure kept the confirmation or reached the broker: %+v", obs)
					}
					return
				}
				if obs.State != "completed" || obs.BuySignals != 1 || len(b.deadlines) != len(tc.failures)+1 ||
					!e.cfg.Proactive.HasSessionValuation(started.Format(time.DateOnly)) {
					t.Fatalf("fresh signal did not reach risk after broker recovery: %+v, reads=%d", obs, len(b.deadlines))
				}
				if b.buys+b.sells+b.cancels != 0 {
					t.Fatal("account recovery bypassed trading admission")
				}
			})
		})
	}
}

type lateCycleSnapshotBroker struct{ *cycleAccountRetryBroker }

func (b *lateCycleSnapshotBroker) AccountSnapshotContext(ctx context.Context) (broker.AccountSnapshot, error) {
	snapshot, err := b.cycleAccountRetryBroker.AccountSnapshotContext(ctx)
	if len(b.deadlines) == 1 {
		time.Sleep(broker.AccountSnapshotTTL + time.Second)
	}
	return snapshot, err
}

func TestSandboxCycleRetriesAnAccountSnapshotThatExpiresDuringTheRead(t *testing.T) {
	for _, tc := range []struct {
		name        string
		startOffset time.Duration
		state       string
		reads       int
	}{
		{"fresh M5 remains", sandboxClosedM5StartDelay, "completed", 2},
		{"M5 expired", trades.EntrySignalTTL - broker.AccountSnapshotTTL, "blocked", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				closeAt, end := scheduleTestDay(11, 30), scheduleTestDay(18, 55)
				start := closeAt.Add(tc.startOffset)
				time.Sleep(time.Until(start))
				source := &sandboxTradingCandles{intraday: &sandboxQuoteWindowFixture{at: start,
					candles: map[int][]moex.Candle{5: {{Begin: closeAt.Add(-5 * time.Minute), Open: 100, High: 100, Low: 100, Close: 100, Volume: 100}}}}}
				path := filepath.Join(t.TempDir(), "calendar.json")
				scheduleTestPublish(t, path, scheduleTestDay(11, 20), end, scheduleTestRecord("", end), scheduleTestRecord("A", end))
				b := &lateCycleSnapshotBroker{&cycleAccountRetryBroker{snapshotBroker: validSnapshotBroker()}}
				e := dailyRiskBudgetEngine(t, filepath.Join(t.TempDir(), "engine.json"), b)
				e.sessionSchedule = newRuntimeSessionSchedule(path)
				e.sessionSchedule.reviewedSessionHours = true
				e.sessionSchedule.refreshAt(start)
				e.cycleWithDecisionClock(context.Background(), source, mandatoryChoiceIndicator{strategy.Buy},
					[]Stock{{Ticker: "A"}}, 5, 2, 0, 0, time.Now)
				obs := e.CycleObservation()
				if obs.State != tc.state || obs.BuySignals != 1 || obs.AccountElapsedMS != 16000 || len(b.deadlines) != tc.reads {
					t.Fatalf("unexpected expired broker observation: %+v, reads=%d", obs, len(b.deadlines))
				}
				if tc.reads == 2 && (b.deadlines[1].After(closeAt.Add(trades.EntrySignalTTL)) ||
					!b.deadlines[1].Equal(b.deadlines[0])) {
					t.Fatalf("retry exceeded the original candle or account budget: %v", b.deadlines)
				}
				if b.buys+b.sells+b.cancels != 0 {
					t.Fatal("stale-account recovery bypassed admission")
				}
			})
		})
	}
}

func TestCycleRefreshesAnAccountSnapshotThatExpiresBeforeRiskCheckpoint(t *testing.T) {
	temporary := status.Error(codes.Unavailable, "account refresh unavailable")
	for _, tc := range []struct {
		name          string
		pause         time.Duration
		refreshErrors []error
		reads         int
		dayStart      float64
		sandbox       bool
		expiresM5     bool
	}{
		{name: "fresh snapshot", pause: broker.AccountSnapshotTTL, reads: 1, dayStart: 10000},
		{name: "stale snapshot replaced", pause: broker.AccountSnapshotTTL + time.Second, reads: 2, dayStart: 9900},
		{name: "cannot reconcile again", pause: broker.AccountSnapshotTTL + time.Second, reads: 2,
			refreshErrors: []error{temporary}},
		{name: "refresh cannot revive an expired M5", pause: broker.AccountSnapshotTTL + time.Second,
			reads: 2, dayStart: 9900, sandbox: true, expiresM5: true},
		{name: "temporary refresh failure recovers before M5 expiry", pause: broker.AccountSnapshotTTL + time.Second,
			reads: 3, dayStart: 9900, sandbox: true, refreshErrors: []error{temporary, nil}},
		{name: "second failure blocks the cycle", pause: broker.AccountSnapshotTTL + time.Second,
			reads: 3, sandbox: true, refreshErrors: []error{temporary, temporary}},
		{name: "expired M5 cannot grant a retry", pause: broker.AccountSnapshotTTL + time.Second,
			reads: 2, sandbox: true, expiresM5: true, refreshErrors: []error{temporary}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				closeAt, end := scheduleTestDay(11, 30), scheduleTestDay(18, 55)
				start := closeAt
				if tc.sandbox {
					start = closeAt.Add(sandboxClosedM5StartDelay)
				}
				if tc.expiresM5 {
					start = closeAt.Add(trades.EntrySignalTTL - broker.AccountSnapshotTTL)
				}
				time.Sleep(time.Until(start))
				path := filepath.Join(t.TempDir(), "calendar.json")
				scheduleTestPublish(t, path, scheduleTestDay(11, 20), end, scheduleTestRecord("", end), scheduleTestRecord("A", end))
				b := &cycleAccountRetryBroker{snapshotBroker: validSnapshotBroker(), responses: append([]error{nil}, tc.refreshErrors...)}
				e := dailyRiskBudgetEngine(t, filepath.Join(t.TempDir(), "engine.json"), b)
				e.sessionSchedule = newRuntimeSessionSchedule(path)
				e.sessionSchedule.reviewedSessionHours = true
				e.sessionSchedule.refreshAt(start)
				if !e.tradingMarketOpen(start) {
					t.Fatal("fixture has no open trading phase")
				}
				var candleReads atomic.Int32
				var source CandleSource = &portfolioRestingSource{check: func() { candleReads.Add(1) }}
				readCount := func() int { return int(candleReads.Load()) }
				var indicator interface{} = strategy.NewSet(strategy.SetConfig{})
				if tc.sandbox {
					batch := &sandboxQuoteWindowFixture{at: start, candles: map[int][]moex.Candle{
						5: {{Begin: closeAt.Add(-5 * time.Minute), Open: 100, High: 100, Low: 100, Close: 100, Volume: 100}},
					}}
					source = &sandboxTradingCandles{intraday: batch}
					readCount = func() int { return len(batch.reads) }
					indicator = mandatoryChoiceIndicator{strategy.Buy}
				}
				var firstReadCount, initialSignals int
				paused := false
				decisionClock := func() time.Time {
					if !paused && len(b.deadlines) == 1 {
						paused = true
						firstReadCount, initialSignals = readCount(), e.CycleObservation().BuySignals
						time.Sleep(tc.pause)
						b.snapshot.Equity, b.snapshot.Cash, b.snapshot.AvailableCash = 9900, 9900, 9900
					}
					return time.Now()
				}
				e.cycleWithDecisionClock(context.Background(), source, indicator,
					[]Stock{{Ticker: "A"}}, 5, 2, 0, 0, decisionClock)
				if !paused || firstReadCount == 0 || readCount() != firstReadCount || len(b.deadlines) != tc.reads {
					t.Fatalf("unexpected observations: quotes=%d (initial %d), account=%d, want %d",
						readCount(), firstReadCount, len(b.deadlines), tc.reads)
				}
				if tc.reads == 3 && !b.deadlines[2].Equal(closeAt.Add(trades.EntrySignalTTL)) {
					t.Fatalf("retry deadline is %s, want M5 expiry", b.deadlines[2])
				}
				if got := e.RiskState().DayStart; got != tc.dayStart {
					t.Fatalf("day start = %.2f, want %.2f", got, tc.dayStart)
				}
				refreshFailed := len(tc.refreshErrors) > 0 && tc.refreshErrors[len(tc.refreshErrors)-1] != nil
				if obs := e.CycleObservation(); refreshFailed {
					if obs.State != "blocked" || obs.Stage != "account_refresh" ||
						!strings.Contains(cycleObservationText(obs), "повторная сверка счёта перед расчётом риска") {
						t.Fatal("refresh failure did not block the cycle", obs)
					}
				} else if obs.State != "completed" || !e.cfg.Proactive.HasSessionValuation(start.Format(time.DateOnly)) {
					t.Fatal("available equity did not reach risk and proactive budget", obs)
				} else if tc.expiresM5 && (initialSignals != 1 || obs.ExpiredAfterReadM5 != 1 || obs.BuySignals != 0 || obs.PlacementAttempts != 0) {
					t.Fatalf("account refresh changed the candle's expiry: initial signals=%d, cycle=%+v", initialSignals, obs)
				}
				if b.buys+b.sells+b.cancels != 0 {
					t.Fatal("the account refresh produced a broker order")
				}
			})
		})
	}
}
