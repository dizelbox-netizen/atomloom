//go:build go1.25

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"tradertip/internal/behavior"
	"tradertip/internal/datacenter"
	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

func TestClosedMarketCanPrimeTheWatchlistBeforeItsFirstClosedM5(t *testing.T) {
	t.Run("regular session", func(t *testing.T) { testWatchlistHistoryBeforeOpening(t, false) })
	t.Run("verified early Sandbox session", func(t *testing.T) { testWatchlistHistoryBeforeOpening(t, true) })
}

func TestWeekendPublicationPrimesWatchlistWithoutOpeningTrading(t *testing.T) {
	for _, hour := range []int{10, 12} {
		t.Run(fmt.Sprintf("%02d:00", hour), func(t *testing.T) {
			testWeekendPublicationPrimesWatchlist(t, hour)
		})
	}
}

func TestWeekdayBudgetPreparationFollowsPublishedOpening(t *testing.T) {
	for _, tc := range []struct {
		name   string
		open   time.Duration
		closed bool
	}{
		{name: "early opening", open: 6*time.Hour + 40*time.Minute},
		{name: "later opening", open: 9*time.Hour + 10*time.Minute},
		{name: "opening after ordinary hours begin", open: 11*time.Hour + 10*time.Minute},
		{name: "explicit closure", open: 11*time.Hour + 10*time.Minute, closed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				day := behaviorMidnight(time.Now())
				for day.Weekday() != time.Monday {
					day = day.AddDate(0, 0, 1)
				}
				open := day.Add(tc.open)
				warmup := open.Add(-behaviorHistoryRefreshLead)
				observed := day.Add(6 * time.Hour)
				path := filepath.Join(t.TempDir(), "current.json")
				record := scheduleTestRecord("", day.Add(18*time.Hour))
				record.Day, record.KnownAt, record.PublishedAt = day.Format(time.DateOnly), observed, observed
				record.Phases[0].From = open
				if tc.closed {
					record.Phases = nil
				}
				scheduleTestPublish(t, path, observed, open, record)
				account := &preopenBudgetBroker{snapshotBroker: validSnapshotBroker(), account: "selected"}
				statePath := filepath.Join(t.TempDir(), "engine.json")
				e := dailyRiskBudgetEngine(t, statePath, account)
				e.SetIntraday(intraday.New(intraday.DefaultConfig()))
				e.sessionSchedule = newRuntimeSessionSchedule(path)
				e.sessionSchedule.reviewedSessionHours = true
				e.sessionSchedule.refreshAt(observed)
				before := warmup.Add(-time.Second)
				time.Sleep(time.Until(before))
				if !e.maintainClosedMarket(context.Background(), nil, nil, before) || account.reads != 0 {
					t.Fatal("prepared the account before the published window")
				}
				time.Sleep(time.Until(warmup))
				account.snapshot.RetrievedAt = time.Now()
				if !e.maintainClosedMarket(context.Background(), nil, nil, time.Now()) ||
					e.CycleObservation().State != "not_started" || account.buys+account.sells+account.cancels != 0 {
					t.Fatal("preparation entered the trading loop")
				}
				if tc.closed {
					if !e.sessionSchedule.plannedBehaviorOpen(warmup).IsZero() || account.reads != 0 ||
						!e.RiskState().Day.IsZero() {
						t.Fatal("read or established a risk basis on an explicitly closed weekday")
					}
					return
				}
				if !e.sessionSchedule.plannedBehaviorOpen(warmup).Equal(open) || account.reads != 1 {
					t.Fatalf("published opening did not govern preparation: %v, reads=%d",
						e.sessionSchedule.plannedBehaviorOpen(warmup), account.reads)
				}
				restored := dailyRiskBudgetEngine(t, statePath, account)
				restored.RestoreState()
				if state := restored.RiskState(); !state.Day.Equal(day) || state.DayStart != 10000 {
					t.Fatalf("did not restore the prepared same-day basis: %+v", state)
				}
			})
		})
	}
}

func testWeekendPublicationPrimesWatchlist(t *testing.T, hour int) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		open := behaviorMidnight(time.Now()).Add(time.Duration(hour) * time.Hour)
		for open.Weekday() != time.Sunday {
			open = open.AddDate(0, 0, 1)
		}
		path := filepath.Join(t.TempDir(), "current.json")
		observed := open.Add(-45 * time.Minute)
		board := scheduleTestRecord("", open.Add(9*time.Hour))
		board.Day, board.KnownAt, board.PublishedAt = open.Format(time.DateOnly), observed, observed
		board.Phases[0].From = open
		scheduleTestPublish(t, path, observed, open, board)
		warmup := open.Add(-behaviorHistoryRefreshLead)
		time.Sleep(time.Until(warmup))
		account := &preopenBudgetBroker{snapshotBroker: validSnapshotBroker(), account: "selected"}
		e := dailyRiskBudgetEngine(t, filepath.Join(t.TempDir(), "engine.json"), account)
		e.SetIntraday(intraday.New(intraday.DefaultConfig()))
		e.sessionSchedule = newRuntimeSessionSchedule(path)
		e.sessionSchedule.reviewedSessionHours = true
		e.sessionSchedule.refreshAt(observed)
		if e.sessionSchedule.behaviorPreparationWindow(warmup.Add(-time.Nanosecond)) ||
			!e.sessionSchedule.behaviorPreparationWindow(warmup) ||
			!e.sessionSchedule.behaviorPreparationWindow(open.Add(-time.Nanosecond)) ||
			e.sessionSchedule.behaviorPreparationWindow(open) ||
			!e.sessionSchedule.plannedBehaviorOpen(warmup).Equal(open) {
			t.Fatal("weekend warmup did not respect the planned opening and publication expiry")
		}
		stocks := make([]Stock, 112)
		passports := make(map[string]*behavior.StockBehavior, len(stocks))
		primary := make(map[string][]moex.Candle, len(stocks))
		firstClose := open.Add(5 * time.Minute)
		for i := range stocks {
			ticker := fmt.Sprintf("T%03d", i)
			stocks[i] = Stock{Ticker: ticker}
			passport := behaviorFixturePassport(open)
			passport.Ticker = ticker
			passports[ticker] = passport
			primary[ticker] = behaviorFixtureBars(firstClose, 1, 100)
		}
		e.SetBehavior(passports)
		src := historySource(warmup, 20)
		ctx := context.Background()
		if !e.maintainClosedMarket(ctx, src, stocks, time.Now()) {
			t.Fatal("the advance publication opened the trading loop")
		}
		if state := e.RiskState(); state.DayStart != 10000 || !state.Day.Equal(behaviorMidnight(open)) || account.reads != 1 {
			t.Fatalf("preparation did not verify a same-day capital basis: %+v, reads=%d", state, account.reads)
		}
		if _, reason := e.cfg.Proactive.BudgetStatus(); reason != "" {
			t.Fatalf("verified capital did not reach the proactive budget: %s", reason)
		}
		time.Sleep(time.Until(firstClose))
		synctest.Wait()
		if e.tradingMarketOpen(firstClose) || e.checkEntryTime(stocks[0].Ticker, firstClose) == nil ||
			e.CycleObservation().State != "not_started" {
			t.Fatal("the expired advance publication authorized trading")
		}
		if err := e.updateCycleBehavior(ctx, ctx, src, stocks, primary, firstClose, 5); err != nil {
			t.Fatal(err)
		}
		ready := 0
		for _, row := range e.behaviorRuntimeAt(firstClose) {
			if row.Status == "CONTEXT_READY" && row.History != nil && row.History.RequestedAt.Before(open) {
				ready++
			}
		}
		if ready != len(stocks) || src.count() != len(stocks) || len(e.Orders()) != 0 {
			t.Fatalf("first closed M5 used %d of %d prepared histories, requests=%d", ready, len(stocks), src.count())
		}
	})
}

func testWatchlistHistoryBeforeOpening(t *testing.T, early bool) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now().In(risk.MSK)
		openHour := 10
		e := recoveryEngine(t, "", validSnapshotBroker(), nil)
		if early {
			openHour = 7
			e.sessionSchedule = newRuntimeSessionSchedule("")
			e.sessionSchedule.reviewedSessionHours = true
		}
		open := behaviorMidnight(now).AddDate(0, 0, 2).Add(time.Duration(openHour) * time.Hour)
		if open.Weekday() != time.Monday {
			t.Fatalf("expected the synthetic Monday, got %s", open)
		}
		warmup := open.Add(-behaviorHistoryRefreshLead)
		time.Sleep(warmup.Sub(now))
		stocks := make([]Stock, 112)
		passports := make(map[string]*behavior.StockBehavior, len(stocks))
		firstClose := open.Add(5 * time.Minute)
		primary := make(map[string][]moex.Candle, len(stocks))
		for i := range stocks {
			ticker := fmt.Sprintf("T%03d", i)
			stocks[i] = Stock{Ticker: ticker}
			passport := behaviorFixturePassport(open)
			passport.Ticker = ticker
			passports[ticker] = passport
			primary[ticker] = behaviorFixtureBars(firstClose, 1, 100)
		}
		e.SetBehavior(passports)
		src := historySource(warmup, 20)
		ctx := context.Background()
		if !e.maintainClosedMarket(ctx, src, stocks, time.Now()) {
			t.Fatal("warmup entered the trading cycle")
		}
		time.Sleep(firstClose.Sub(time.Now()))
		synctest.Wait()
		if err := e.updateCycleBehavior(ctx, ctx, src, stocks, primary, time.Now(), 5); err != nil {
			t.Fatal(err)
		}
		ready := 0
		for _, r := range e.behaviorRuntimeAt(firstClose) {
			if r.Status == "CONTEXT_READY" && r.History != nil && r.History.RequestedAt.Before(open) {
				ready++
			}
		}
		if ready != len(stocks) || src.count() != len(stocks) || len(e.Orders()) != 0 {
			t.Fatalf("first M5 used %d warm histories of %d, requests=%d", ready, len(stocks), src.count())
		}
		if early && (e.checkEntryTime(stocks[0].Ticker, firstClose) == nil ||
			!e.sessionSchedule.behaviorPreparationWindow(open.Add(2*time.Hour)) ||
			e.sessionSchedule.behaviorPreparationWindow(warmup.Add(-time.Nanosecond)) ||
			e.sessionSchedule.behaviorPreparationWindow(warmup.AddDate(0, 0, -1))) {
			t.Fatal("early warmup must respect weekday and start bounds, and grant no trading admission")
		}
		t.Logf("first closed M5 reused %d pre-session histories", ready)
	})
}

// The market-data clock advances without sleeping or making network requests.
func TestBehaviorHistoryWideQueueBetweenTradingCycles(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at := time.Now()
		h := &behaviorHistoryLoader{}
		tickers := make([]string, 112)
		for i := range tickers {
			tickers[i] = fmt.Sprintf("T%03d", i)
		}
		var starts []time.Time
		src := &behaviorHistoryFake{fn: func(ctx context.Context, ticker string, _ int, _, _ time.Time) ([]moex.Candle, error) {
			starts = append(starts, time.Now())
			if ticker == "T001" {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return historyFixture(at, 2), nil
		}}
		h.snapshot(context.Background(), src, 1, tickers, at)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if len(starts) != len(tickers) || h.running {
			t.Fatalf("one admission fetched %d of %d before cache expiry", len(starts), len(tickers))
		}
		for i, started := range starts {
			if i >= 4 && started.Sub(starts[i-4]) < 15*time.Second {
				t.Fatal("more than four requests in a 15-second window")
			}
		}
		for _, ticker := range tickers {
			r := h.records[ticker]
			if ticker == "T001" {
				if r.info.Issue != "behavior_history_timeout" || len(r.days) != 0 {
					t.Fatalf("timed-out source returned usable history: %+v", r.info)
				}
				continue
			}
			if len(r.days) != 2 || r.info.Issue != "" || !r.info.ValidUntil.After(time.Now()) {
				t.Fatalf("invalid history for %s: %+v", ticker, r.info)
			}
		}
		t.Logf("112 symbols, 111 usable daily histories, one timeout, last request at +%s", starts[len(starts)-1].Sub(at))
	})
}

type behaviorMOEXTransport func(*http.Request) (*http.Response, error)

func (f behaviorMOEXTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBehaviorHistoryReadyUnderTradingAndDashboardLoad(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(8 * time.Hour) // middle of the synthetic Moscow session
		at := time.Now()
		today := behaviorMidnight(at)
		yesterday := today.AddDate(0, 0, -1).Format(time.DateOnly)
		var requests, daily atomic.Int64
		transport := behaviorMOEXTransport(func(r *http.Request) (*http.Response, error) {
			requests.Add(1)
			query := r.URL.Query()
			rows := [][]any{}
			add := func(begin time.Time) {
				rows = append(rows, []any{100, 100, 101, 99, 1000, begin.In(mskZone).Format("2006-01-02 15:04:05")})
			}
			switch query.Get("interval") {
			case "24":
				if query.Get("till") != yesterday {
					return nil, fmt.Errorf("behavior request included the current date")
				}
				daily.Add(1)
				time.Sleep(250 * time.Millisecond)
				if query.Get("start") == "0" {
					for d := 20; d > 0; d-- {
						add(today.AddDate(0, 0, -d))
					}
				}
			case "1":
				time.Sleep(25 * time.Millisecond)
				spansDates := query.Get("from") != query.Get("till")
				if spansDates && query.Get("start") == "0" {
					add(today.Add(-6 * time.Hour))
				}
				if (spansDates && query.Get("start") == "1") || (!spansDates && query.Get("start") == "0") {
					end := time.Now().Truncate(time.Minute)
					for i := 45; i > 0; i-- {
						add(end.Add(-time.Duration(i) * time.Minute))
					}
				}
			default:
				return nil, fmt.Errorf("unexpected fixture interval %q", query.Get("interval"))
			}
			payload, err := json.Marshal(map[string]any{"candles": map[string]any{
				"columns": []string{"open", "close", "high", "low", "volume", "begin"}, "data": rows,
			}})
			if err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(payload)), Request: r}, nil
		})
		const rps = 10
		src, err := moex.NewUsingHTTPClient(&http.Client{Timeout: 20 * time.Second, Transport: transport}, datacenter.RetryOpts{}, rps)
		if err != nil {
			t.Fatal(err)
		}
		src.EnableRuntimeCandleHistory()
		stocks := make([]Stock, 112)
		passports := make(map[string]*behavior.StockBehavior, len(stocks))
		for i := range stocks {
			ticker := fmt.Sprintf("T%03d", i)
			stocks[i] = Stock{Ticker: ticker}
			passport := behaviorFixturePassport(at)
			passport.Ticker = ticker
			passports[ticker] = passport
		}
		b := &workflowTestBroker{cash: 10000}
		e := recoveryEngine(t, "", b, nil)
		e.SetBehavior(passports)
		ind := mandatoryChoiceIndicator{strategy.Hold}
		d := &dashboard{eng: e, client: src, ind: ind, stocks: stocks, interval: 5, history: 2,
			refresh: time.Minute, pf: &Portfolio{Deposit: 10000}}
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		go d.refreshLoop(ctx)
		ready, first := 0, 0
		for cycle := 0; time.Since(at) < 10*time.Minute; cycle++ {
			e.Cycle(ctx, src, ind, stocks, 5, 2, 0, 0)
			if got := e.CycleObservation(); got.State != "completed" || got.QuoteDeadlineReached || got.InvalidPrices != 0 {
				t.Fatalf("market workload did not complete cycle %d: %+v", cycle, got)
			}
			ready = 0
			for _, record := range e.behaviorRuntimeAt(time.Now()) {
				if record.Status == "CONTEXT_READY" {
					ready++
				}
			}
			if cycle == 0 {
				first = ready
			}
			if ready == len(stocks) {
				break
			}
			time.Sleep(time.Minute)
		}
		elapsed := time.Since(at)
		t.Logf("first cycle ready=%d, final ready=%d, elapsed=%s, MOEX requests=%d, daily requests=%d", first, ready, elapsed, requests.Load(), daily.Load())
		if first == 0 || ready != len(stocks) || daily.Load() != int64(len(stocks)*2) || b.requests != 0 {
			t.Fatal("daily context did not warm up during bounded trading cycles")
		}
		if requests.Load() > rps+int64(elapsed.Seconds()*rps) {
			t.Fatal("market readers exceeded their shared MOEX rate budget")
		}

		// Keep both readers active through two expiries of the original receipt.
		for time.Since(at) < 65*time.Minute {
			time.Sleep(time.Minute)
			e.Cycle(ctx, src, ind, stocks, 5, 2, 0, 0)
			if got := e.CycleObservation(); got.State != "completed" || got.QuoteDeadlineReached || got.InvalidPrices != 0 {
				t.Fatalf("market workload interrupted at +%s: %+v", time.Since(at), got)
			}
			ready = 0
			for _, record := range e.behaviorRuntimeAt(time.Now()) {
				if record.Status == "CONTEXT_READY" {
					ready++
				}
			}
			if ready != len(stocks) {
				t.Fatalf("context dropped at +%s: ready=%d of %d", time.Since(at), ready, len(stocks))
			}
		}
		elapsed = time.Since(at)
		t.Logf("refresh sustained ready=%d, elapsed=%s, MOEX requests=%d, daily requests=%d", ready, elapsed, requests.Load(), daily.Load())
		if daily.Load() < int64(len(stocks)*2*3) || b.requests != 0 || requests.Load() > rps+int64(elapsed.Seconds()*rps) {
			t.Fatal("refresh did not repeat within the existing request budget")
		}
	})
}

func TestBehaviorHistoryPendingQueueRespectsWatchlistAndShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at := time.Now()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var requested []string
		src := &behaviorHistoryFake{fn: func(_ context.Context, ticker string, _ int, _, _ time.Time) ([]moex.Candle, error) {
			requested = append(requested, ticker)
			return historyFixture(at, 2), nil
		}}
		h := &behaviorHistoryLoader{}
		h.snapshot(ctx, src, 1, []string{"A", "B", "C", "D", "E", "F"}, at)
		synctest.Wait()
		if len(requested) != 4 {
			t.Fatalf("initial burst %v", requested)
		}
		h.snapshot(ctx, src, 1, []string{"F"}, time.Now())
		time.Sleep(16 * time.Second)
		synctest.Wait()
		if !slices.Equal(requested, []string{"A", "B", "C", "D", "F"}) {
			t.Fatalf("removed or duplicate request: %v", requested)
		}
		h.snapshot(ctx, src, 1, []string{"G", "H", "I", "J", "K", "L"}, time.Now())
		synctest.Wait()
		n := len(requested)
		if n != 8 {
			t.Fatalf("previous worker's burst budget was lost: %v", requested)
		}
		cancel()
		time.Sleep(time.Minute)
		synctest.Wait()
		if h.running || len(requested) != n {
			t.Fatalf("queue continued after owner cancellation: %v", requested)
		}
	})
}
