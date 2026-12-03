package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/intraday"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/researchstore"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
	"tradertip/internal/sessionfeed"
	"tradertip/internal/strategy"
	"tradertip/internal/trades"
)

func scheduleTestDay(h, m int) time.Time { return time.Date(2030, 11, 5, h, m, 0, 0, risk.MSK) }
func scheduleTestRecord(ticker string, end time.Time) sessioncalendar.Record {
	known := scheduleTestDay(8, 0)
	return sessioncalendar.Record{Day: "2030-11-05", Ticker: ticker, KnownAt: known, PublishedAt: known,
		SourceURL: "https://www.moex.com/synthetic-test-only", SourceSHA256: researchstore.Hash([]byte("synthetic TQBR notice")),
		Phases: []sessioncalendar.Phase{{From: scheduleTestDay(10, 0), Until: end, Mode: sessioncalendar.Continuous}}}
}

func TestRuntimeScheduleORBUsesAbsoluteDeadlinesAndEarlierExchangeMargins(t *testing.T) {
	session := intraday.New(intraday.Config{Enabled: true, EntryCutoff: 365 * time.Minute,
		ProfitExitBefore: 345 * time.Minute, ExitBefore: 345 * time.Minute})
	entryWindow := EngineConfig{NoEntryFirstMin: 60, LastEntryMinute: 1000}
	for _, tt := range []struct {
		name                     string
		end, entry, profit, hard time.Time
	}{
		{"ordinary session", scheduleTestDay(18, 55), scheduleTestDay(16, 40), scheduleTestDay(17, 0), scheduleTestDay(17, 0)},
		{"shortened session", scheduleTestDay(14, 0), scheduleTestDay(13, 30), scheduleTestDay(13, 40), scheduleTestDay(13, 55)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "schedule.json")
			known := scheduleTestDay(9, 0)
			scheduleTestPublish(t, path, known, tt.end, scheduleTestRecord("", tt.end), scheduleTestRecord("SBER", tt.end))
			schedule := newRuntimeSessionSchedule(path)
			schedule.orbAbsoluteClock = true
			schedule.refreshAt(known)
			signal := trades.EntryMarketData{BarBegin: scheduleTestDay(12, 29), IntervalMinutes: 1,
				VolumeReceiptID: researchstore.Hash([]byte("synthetic closed minutes"))}
			signal.ObservedAt = signal.BarBegin.Add(time.Minute + time.Second)
			if !schedule.openingRangePhaseAllowed("SBER", &signal, signal.ObservedAt) {
				t.Fatal("a closed M5 in the confirmed phase was refused")
			}
			signal.BarBegin = signal.BarBegin.Add(time.Minute)
			signal.ObservedAt = signal.ObservedAt.Add(time.Minute)
			if schedule.openingRangePhaseAllowed("SBER", &signal, signal.ObservedAt) {
				t.Fatal("an M1 inside a still-forming M5 was accepted")
			}
			at := tt.entry.Add(-time.Second)
			venue := schedule.decision(session, "SBER", at)
			if !venue.EntryAllowed || venue.configuredWindowReason(entryWindow, at) != "" ||
				!venue.effectiveEntryDeadline(entryWindow, at).Equal(tt.entry) || venue.HardExit || venue.ProfitExit {
				t.Fatalf("unexpected timing just before the cutoff: %+v", venue)
			}
			venue = schedule.decision(session, "SBER", tt.entry)
			if venue.EntryAllowed && venue.configuredWindowReason(entryWindow, tt.entry) == "" {
				t.Fatal("entry accepted at its exclusive cutoff")
			}
			if schedule.decision(session, "SBER", tt.profit.Add(-time.Nanosecond)).ProfitExit ||
				!schedule.decision(session, "SBER", tt.profit).ProfitExit ||
				schedule.decision(session, "SBER", tt.hard.Add(-time.Nanosecond)).HardExit ||
				!schedule.decision(session, "SBER", tt.hard).HardExit {
				t.Fatal("exit boundaries differ from the registered clock and exchange limits")
			}
		})
	}
}
func scheduleTestPublish(t *testing.T, path string, at, until time.Time, records ...sessioncalendar.Record) []byte {
	t.Helper()
	raw, err := json.Marshal(sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR", Records: records})
	if err != nil {
		t.Fatal(err)
	}
	cal, err := sessioncalendar.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := json.Marshal(sessionfeed.Publication{Schema: sessionfeed.Schema, ObservedAt: at, ValidUntil: until, CalendarID: cal.ID(), Calendar: raw})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range records {
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), r.SourceSHA256+".source"), []byte("synthetic TQBR notice"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, pub, 0600); err != nil {
		t.Fatal(err)
	}
	return pub
}

func TestReviewedSandboxOpensOnConfirmedPhase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	board := scheduleTestRecord("", scheduleTestDay(18, 55))
	board.KnownAt, board.PublishedAt = scheduleTestDay(6, 55), scheduleTestDay(6, 55)
	board.Phases[0].From = scheduleTestDay(9, 10)
	board.Phases = append([]sessioncalendar.Phase{{From: scheduleTestDay(7, 0), Until: scheduleTestDay(9, 0), Mode: sessioncalendar.Continuous}}, board.Phases...)
	symbol := board
	symbol.Ticker = "A"
	later := symbol
	later.Ticker = "B"
	later.Phases = append([]sessioncalendar.Phase(nil), symbol.Phases...)
	later.Phases[0].From = scheduleTestDay(7, 6)
	scheduleTestPublish(t, path, scheduleTestDay(7, 1), scheduleTestDay(14, 0), board, symbol, later)
	engine := configuredWindowEngine(EngineConfig{NoEntryFirstMin: 5, LastEntryMinute: 22*60 + 25})
	engine.SetIntraday(intraday.New(intraday.DefaultConfig()))
	engine.sessionSchedule = newRuntimeSessionSchedule(path)
	engine.sessionSchedule.refreshAt(scheduleTestDay(7, 2))
	if w := engine.sessionDecision("A", scheduleTestDay(7, 10)); w.EntryAllowed || w.ReviewedOpen != nil {
		t.Fatal("legacy profile opened early", w)
	}
	engine.sessionSchedule.reviewedSessionHours = true
	dash := &dashboard{eng: engine, br: engine.br}
	for _, scenario := range []struct {
		name          string
		at            time.Time
		market, entry bool
		profit, hard  bool
		opening       string
	}{
		{"before publication", scheduleTestDay(7, 1), false, false, false, true, ""},
		{"opening delay", scheduleTestDay(7, 4), true, false, false, false, "07:00"},
		{"first entry", scheduleTestDay(7, 5), true, true, false, false, "07:00"},
		{"entry cutoff", scheduleTestDay(8, 30), true, false, false, false, "07:00"},
		{"profit exit", scheduleTestDay(8, 40), true, false, true, false, "07:00"},
		{"forced exit", scheduleTestDay(8, 55), true, false, true, true, "07:00"},
		{"phase break", scheduleTestDay(9, 0), false, false, false, true, ""},
		{"main opening delay", scheduleTestDay(9, 14), true, false, false, false, "09:10"},
		{"main entry", scheduleTestDay(9, 15), true, true, false, false, "09:10"},
		{"no artificial 10:00 pause", scheduleTestDay(10, 0), true, true, false, false, "09:10"},
		{"publication expired before phase ends", scheduleTestDay(14, 0), true, false, false, false, ""},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			w := engine.sessionDecision("A", scenario.at)
			status := dash.executionStatusAt(scenario.at)
			if engine.tradingMarketOpen(scenario.at) != scenario.market || w.ProfitExit != scenario.profit || w.HardExit != scenario.hard ||
				(engine.checkEntryTime("A", scenario.at) == nil) != scenario.entry || status.EntryWindow.Open != scenario.entry ||
				status.EntryWindow.Opening != scenario.opening {
				t.Fatalf("venue %+v, entry window %+v", w, status.EntryWindow)
			}
		})
	}
	at := scheduleTestDay(7, 11).Add(25 * time.Second)
	if engine.maintainClosedMarket(context.Background(), nil, nil, at) {
		t.Fatal("background loop skipped confirmed morning)")
	}
	if until := engine.sandboxEntryQuoteUntil(at, candleCycleTiming(&sandboxTradingCandles{})); !until.Equal(scheduleTestDay(7, 12)) {
		t.Fatalf("morning M5 deadline = %v", until)
	}
	if err := engine.checkEntryTime("UNKNOWN", at); err == nil {
		t.Fatal("implicitly admitted a symbol without an instrument record")
	}
	if engine.checkEntryTime("B", scheduleTestDay(7, 10)) == nil || engine.checkEntryTime("B", scheduleTestDay(7, 11)) != nil {
		t.Fatal("instrument opening delay must use its later phase start")
	}
	engine.cfg.LastEntryMinute = 7*60 + 10
	if engine.checkEntryTime("A", at) == nil {
		t.Fatal("reviewed phase bypassed the configured cutoff")
	}
	engine.cfg.LastEntryMinute = 22*60 + 25
	engine.rk = risk.New(risk.Config{Blackouts: []string{"2030-11-05"}})
	clock := engine.sessionDecision("A", at)
	result, observation := engine.rk.CanEnterObservedWithSession(at, clock.ReviewedOpen != nil)
	if result.Allow || risk.VerifyEntryObservation(observation) != nil || engine.checkEntryTime("A", at) == nil {
		t.Fatal("reviewed opening bypassed blackout or could not be replayed", observation)
	}
}

func TestReviewedSandboxCalendarOwnsMiddayEntryWindow(t *testing.T) {
	const ticker = "A"
	path := filepath.Join(t.TempDir(), "current.json")
	board := scheduleTestRecord("", scheduleTestDay(19, 0))
	symbol := scheduleTestRecord(ticker, scheduleTestDay(19, 0))
	scheduleTestPublish(t, path, scheduleTestDay(9, 0), scheduleTestDay(23, 50), board, symbol)

	engine := configuredWindowEngine(EngineConfig{})
	engine.SetIntraday(intraday.New(intraday.DefaultConfig()))
	engine.sessionSchedule = newRuntimeSessionSchedule(path)
	engine.sessionSchedule.reviewedSessionHours = true
	engine.sessionSchedule.refreshAt(scheduleTestDay(9, 15))
	settings, err := loadStartupProactiveSettings(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	plan := proactive.New(settings.SessionConfig(engine.sessionSchedule.reviewedSessionHours))
	legacy := proactive.New(settings.SessionConfig(false))
	at := scheduleTestDay(14, 0)
	date := at.Format(time.DateOnly)
	if err := engine.checkEntryTime(ticker, at); err != nil {
		t.Fatal("continuous phase should pass the calendar check", err)
	}
	if _, reason, _, _ := legacy.Filter(ticker, date, at, 100, 1, 0); reason != "окно запрещено: дневной аукцион/обед" {
		t.Fatalf("legacy plan should retain its configured window, got %q", reason)
	}
	if _, reason, _, _ := plan.Filter(ticker, date, at, 100, 1, 0); reason != "бумага вне плана дня" {
		t.Fatalf("plan should reach its usual candidate checks, got %q", reason)
	}

	board.Phases = []sessioncalendar.Phase{
		{From: scheduleTestDay(10, 0), Until: scheduleTestDay(13, 55), Mode: sessioncalendar.Continuous},
		{From: scheduleTestDay(13, 55), Until: scheduleTestDay(14, 10), Mode: sessioncalendar.Break},
		{From: scheduleTestDay(14, 10), Until: scheduleTestDay(19, 0), Mode: sessioncalendar.Continuous},
	}
	scheduleTestPublish(t, path, scheduleTestDay(9, 30), scheduleTestDay(23, 50), board, symbol)
	engine.sessionSchedule.refreshAt(scheduleTestDay(9, 45))
	if err := engine.checkEntryTime(ticker, at); err == nil {
		t.Fatal("entry crossed the published exchange break")
	}
	dash := &dashboard{eng: engine, br: engine.br, marketGate: true}
	if dash.marketOpenAt(at) || !engine.maintainClosedMarket(context.Background(), nil, nil, at) {
		t.Fatal("published exchange break was shown or scheduled as open")
	}
	engine.ledger[ticker] = &ledgerPos{qty: 10}
	if engine.maintainClosedMarket(context.Background(), nil, nil, at) {
		t.Fatal("exchange break suspended supervision of an open position")
	}
	delete(engine.ledger, ticker)

	resumed := scheduleTestDay(14, 10)
	if err := engine.checkEntryTime(ticker, resumed); err != nil {
		t.Fatal("entry failed after trading resumed", err)
	}
	if !dash.marketOpenAt(resumed) || engine.maintainClosedMarket(context.Background(), nil, nil, resumed) {
		t.Fatal("continuous trading did not resume in the dashboard or the engine")
	}
}

func TestPausedSandboxPollReloadsRevisedMiddayCalendar(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	start, resume, end := scheduleTestDay(10, 0), scheduleTestDay(14, 10), scheduleTestDay(19, 0)
	breakAt, at := scheduleTestDay(13, 55), scheduleTestDay(14, 0)
	board := scheduleTestRecord("", end)
	board.Phases = []sessioncalendar.Phase{
		{From: start, Until: breakAt, Mode: sessioncalendar.Continuous},
		{From: breakAt, Until: resume, Mode: sessioncalendar.Break},
		{From: resume, Until: end, Mode: sessioncalendar.Continuous},
	}
	symbol := board
	symbol.Ticker = "A"
	scheduleTestPublish(t, path, scheduleTestDay(13, 30), scheduleTestDay(23, 50), board, symbol)
	engine := configuredWindowEngine(EngineConfig{})
	engine.SetIntraday(intraday.New(intraday.DefaultConfig()))
	engine.sessionSchedule = newRuntimeSessionSchedule(path)
	engine.sessionSchedule.reviewedSessionHours = true
	engine.sessionSchedule.refreshAt(scheduleTestDay(13, 45))
	clock := func() time.Time { return at }
	poll := func() bool {
		return engine.maintainClosedMarket(context.Background(), nil, nil, engine.refreshTradeScheduleBeforePoll(clock))
	}
	if !risk.MarketOpen(at) || !poll() || engine.checkEntryTime("A", at) == nil {
		t.Fatal("fixture must be paused by the exchange break inside regular hours")
	}
	board.Phases[1].Until = scheduleTestDay(13, 59)
	board.Phases[2].From = board.Phases[1].Until
	scheduleTestPublish(t, path, scheduleTestDay(13, 58), scheduleTestDay(23, 50), board, symbol)
	if poll() || !engine.tradingMarketOpen(at) || engine.checkEntryTime("A", at) != nil {
		t.Fatal("paused poll did not resume after the exchange reopened the board and instrument")
	}
}

func TestPausedTradePollWakesAtTheNextConfirmedContinuousPhase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	open, pause, resume, close := scheduleTestDay(10, 0), scheduleTestDay(13, 55), scheduleTestDay(14, 10), scheduleTestDay(19, 0)
	board := scheduleTestRecord("", close)
	board.Phases = []sessioncalendar.Phase{
		{From: open, Until: pause, Mode: sessioncalendar.Continuous},
		{From: pause, Until: resume, Mode: sessioncalendar.Break},
		{From: resume, Until: close, Mode: sessioncalendar.Continuous},
	}
	scheduleTestPublish(t, path, scheduleTestDay(9, 0), close, board)
	clock := resume.Add(-15 * time.Second)
	engine := configuredWindowEngine(EngineConfig{})
	schedule := newRuntimeSessionSchedule(path)
	schedule.reviewedSessionHours = true
	schedule.refreshAt(open.Add(-time.Minute))
	engine.sessionSchedule = schedule
	if !engine.maintainClosedMarket(context.Background(), nil, nil, clock) {
		t.Fatal("fixture should be in a published break")
	}
	deadline := clock.Add(time.Minute)
	if got := schedule.nextClosedMarketPoll(clock, deadline); !got.Equal(resume) {
		t.Fatalf("waiting until %s past the scheduled reopening %s", got, resume)
	}
	if engine.maintainClosedMarket(context.Background(), nil, nil, resume) {
		t.Fatal("market cycle did not resume at the published boundary")
	}
	if got := schedule.nextClosedMarketPoll(open.Add(-time.Second), open.Add(time.Minute)); !got.Equal(open) {
		t.Fatalf("opening cycle delayed until %s", got)
	}
	if first := clock.Add(5 * time.Second); !schedule.nextClosedMarketPoll(clock, first).Equal(first) {
		t.Fatal("scheduled reopening delayed an earlier routine poll")
	}
	schedule.ValidUntil = resume
	if got := schedule.nextClosedMarketPoll(clock, deadline); !got.Equal(resume) {
		t.Fatal("expiry at the boundary delayed the next calendar read", got)
	}
	expiry := resume.Add(-5 * time.Second)
	schedule.ValidUntil = expiry
	if got := schedule.nextClosedMarketPoll(clock, deadline); !got.Equal(expiry) {
		t.Fatal("an earlier expiry delayed the next calendar read", got)
	}
	missing := newRuntimeSessionSchedule("")
	missing.reviewedSessionHours = true
	if got := missing.nextClosedMarketPoll(clock, deadline); !got.Equal(deadline) {
		t.Fatal("missing schedule changed the usual poll", got)
	}
}

func TestPreopenPollWakesForPreparationAndReloadsAtPublicationExpiry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	observed, open, close := scheduleTestDay(6, 30), scheduleTestDay(7, 0), scheduleTestDay(9, 0)
	board := scheduleTestRecord("", close)
	board.KnownAt, board.PublishedAt = observed, observed
	board.Phases[0].From = open
	scheduleTestPublish(t, path, observed, open, board)
	e := configuredWindowEngine(EngineConfig{NoEntryFirstMin: 5, LastEntryMinute: 22 * 60})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.reviewedSessionHours = true
	e.sessionSchedule.refreshAt(observed)
	schedule := e.sessionSchedule
	for _, want := range []time.Time{open.Add(-behaviorHistoryRefreshLead), open} {
		at := want.Add(-20 * time.Second)
		if next := schedule.nextClosedMarketPoll(at, at.Add(time.Minute)); !next.Equal(want) {
			t.Errorf("poll at %s, want %s", next, want)
		}
	}
	clock := func() time.Time { return open }
	e.refreshTradeScheduleBeforePoll(clock)
	if e.tradingMarketOpen(open) || e.checkEntryTime("A", open) == nil {
		t.Fatal("the expired board-only publication permitted trading")
	}
	resumed := open.Add(6 * time.Second)
	symbol := board
	symbol.Ticker = "A"
	scheduleTestPublish(t, path, resumed, close, board, symbol)
	clock = func() time.Time { return resumed }
	e.refreshTradeScheduleBeforePoll(clock)
	if !e.tradingMarketOpen(resumed) || e.checkEntryTime("A", resumed) == nil ||
		e.checkEntryTime("A", open.Add(5*time.Minute)) != nil {
		t.Fatal("fresh publication did not open the market with the configured opening delay")
	}
}

func TestReviewedSandboxUsesConfirmedWeekendSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	day := func(hour, minute int) time.Time { return scheduleTestDay(hour, minute).AddDate(0, 0, 4) }
	observed, opening, closing := day(10, 1), day(10, 0), day(19, 0)
	board := scheduleTestRecord("", closing)
	board.Day = opening.Format(time.DateOnly)
	board.KnownAt, board.PublishedAt = observed, observed
	board.Phases[0].From = opening
	symbol := board
	symbol.Ticker = "A"
	scheduleTestPublish(t, path, observed, closing, board, symbol)

	engine := configuredWindowEngine(EngineConfig{NoEntryFirstMin: 5, LastEntryMinute: 22*60 + 25})
	engine.SetIntraday(intraday.New(intraday.DefaultConfig()))
	engine.sessionSchedule = newRuntimeSessionSchedule(path)
	engine.sessionSchedule.refreshAt(day(10, 2))
	if w := engine.sessionDecision("A", day(10, 10)); w.EntryAllowed || w.marketOpen(day(10, 10)) {
		t.Fatal("regular profile entered on a weekend", w)
	}
	engine.sessionSchedule.reviewedSessionHours = true
	dash := &dashboard{eng: engine, br: engine.br, marketGate: true}
	for _, tc := range []struct {
		at                     time.Time
		open, buy, profit, end bool
	}{
		{day(9, 59), false, false, false, true},
		{day(10, 1), false, false, false, true},
		{day(10, 4), true, false, false, false},
		{day(10, 5), true, true, false, false},
		{day(18, 30), true, false, false, false},
		{day(18, 40), true, false, true, false},
		{day(18, 55), true, false, true, true},
		{closing, false, false, false, true},
	} {
		w := engine.sessionDecision("A", tc.at)
		api := dash.executionStatusFor(tc.at, "A")
		if dash.marketOpenAt(tc.at) != tc.open || (engine.checkEntryTime("A", tc.at) == nil) != tc.buy ||
			api.EntryWindow.Open != tc.buy || w.ProfitExit != tc.profit || w.HardExit != tc.end {
			t.Fatalf("weekend schedule at %s: clock %+v, API %+v", tc.at, w, api.EntryWindow)
		}
	}
	at := day(10, 6).Add(25 * time.Second)
	if engine.maintainClosedMarket(context.Background(), nil, nil, at) ||
		!engine.sandboxEntryQuoteUntil(at, candleCycleTiming(&sandboxTradingCandles{})).Equal(day(10, 7)) {
		t.Fatal("the scheduled M5 cycle did not start for a verified weekend")
	}
	if engine.checkEntryTime("UNKNOWN", at) == nil {
		t.Fatal("weekend board publication admitted a symbol without instrument evidence")
	}
	engine.rk = risk.New(risk.Config{Blackouts: []string{board.Day}})
	if engine.checkEntryTime("A", at) == nil {
		t.Fatal("verified weekend bypassed the risk blackout")
	}
}

func TestSandboxEntryCandleMustBelongToCurrentContinuousPhase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	end := scheduleTestDay(19, 0)
	board := scheduleTestRecord("", end)
	board.Phases = []sessioncalendar.Phase{
		{From: scheduleTestDay(10, 0), Until: scheduleTestDay(14, 0), Mode: sessioncalendar.Continuous},
		{From: scheduleTestDay(14, 1), Until: end, Mode: sessioncalendar.Continuous},
	}
	instrument := board
	instrument.Ticker = "SBER"
	instrument.Phases = append([]sessioncalendar.Phase(nil), board.Phases...)
	instrument.Phases[1].From = scheduleTestDay(14, 6)
	early := board
	early.Ticker = "FESH"
	scheduleTestPublish(t, path, scheduleTestDay(13, 30), end, board, instrument, early)
	e := newExecutionTestEngine(EngineConfig{}, &decisionSandboxBroker{}, nil, nil, execution.CostModel{}, false)
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(scheduleTestDay(13, 31))

	for _, tc := range []struct {
		name      string
		ticker    string
		begin, at time.Time
		interval  int
		want      bool
	}{
		{"board interval crosses opening", "SBER", scheduleTestDay(14, 0), scheduleTestDay(14, 6), 5, false},
		{"instrument opens later than board", "SBER", scheduleTestDay(14, 5), scheduleTestDay(14, 11), 5, false},
		{"complete instrument candle", "SBER", scheduleTestDay(14, 10), scheduleTestDay(14, 16), 5, true},
		{"fresh close from previous phase", "FESH", scheduleTestDay(13, 55), scheduleTestDay(14, 1).Add(30 * time.Second), 5, false},
		{"minute before instrument reopening", "SBER", scheduleTestDay(14, 5), scheduleTestDay(14, 6).Add(12 * time.Second), 1, false},
		{"complete minute after instrument reopening", "SBER", scheduleTestDay(14, 6), scheduleTestDay(14, 7).Add(12 * time.Second), 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !e.sessionDecision(tc.ticker, tc.at).EntryAllowed {
				t.Fatal("fixture must have open trading at the time of admission")
			}
			quote := sandboxConfirmationQuote(tc.at, tc.begin)
			quote.Ticker = tc.ticker
			quote.EntryMarket.IntervalMinutes = tc.interval
			action := sandboxConfirmationAction(t, tc.at, quote)
			wantErr := errEntryCandleOutsideConfirmedSession
			if tc.want {
				wantErr = nil
			}
			if err := e.checkEntryFreshness(action, tc.at); !errors.Is(err, wantErr) {
				t.Errorf("entry with candle from %s: got %v, want %v", tc.begin, err, wantErr)
			}
			if err := e.checkSubmissionSafety(action, nil, tc.at); !errors.Is(err, wantErr) {
				t.Errorf("submission with candle from %s: got %v, want %v", tc.begin, err, wantErr)
			}
			if _, ok := e.sandboxExecBars(tc.at, []Quote{quote}, "", nil, nil)[tc.ticker]; ok != tc.want {
				t.Errorf("confirmation accepted candle=%t, want %t", ok, tc.want)
			}
			working := &PendingOrder{
				Ticker: tc.ticker, IsBuy: true, OrderID: "broker-order", Shares: 5, Filled: 2,
				Status: statusPartial, EntryDecision: action.EntryDecision,
			}
			if reason := e.workingEntryCancellationReasonLocked(working, tc.at, nil); tc.want && reason != "" ||
				!tc.want && reason != "снята: "+errEntryCandleOutsideConfirmedSession.Error() {
				t.Errorf("unexpected cancellation reason for unfilled shares: %q", reason)
			}
			working.Cover = true
			if reason := e.workingEntryCancellationReasonLocked(working, tc.at, nil); reason != "" {
				t.Errorf("buy-to-cover removed by entry candle check: %q", reason)
			}
		})
	}
}

func TestRuntimeScheduleEntryExitAndConfiguredWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	board := scheduleTestRecord("", scheduleTestDay(23, 45))
	specific := scheduleTestRecord("A", scheduleTestDay(13, 40))
	regular := board
	regular.Ticker = "B"
	scheduleTestPublish(t, path, scheduleTestDay(9, 0), scheduleTestDay(23, 59), board, specific, regular)
	e := configuredWindowEngine(EngineConfig{})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(scheduleTestDay(13, 0))
	for _, tc := range []struct {
		name, ticker        string
		at                  time.Time
		entry, profit, hard bool
	}{
		{"last instant", "A", scheduleTestDay(13, 10).Add(-time.Nanosecond), true, false, false},
		{"cutoff inclusive", "A", scheduleTestDay(13, 10), false, false, false},
		{"profit window", "A", scheduleTestDay(13, 20), false, true, false},
		{"hard window", "A", scheduleTestDay(13, 36), false, true, true},
		{"other instrument", "B", scheduleTestDay(13, 36), true, false, false},
		{"unverified instrument", "C", scheduleTestDay(13, 36), false, false, false},
		{"post close", "A", scheduleTestDay(13, 40), false, false, true},
		{"configured cutoff", "B", scheduleTestDay(22, 15), false, false, false},
		{"configured hard exit", "B", scheduleTestDay(22, 40), false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := e.sessionDecision(tc.ticker, tc.at.UTC())
			if w.EntryAllowed != tc.entry || w.HardExit != tc.hard || w.ProfitExit != tc.profit || w.RecordID == "" || (e.checkEntryTime(tc.ticker, tc.at) == nil) != tc.entry {
				t.Fatal(w)
			}
		})
	}
	if v := e.sessionDecision("A", scheduleTestDay(12, 59)); v.EntryAllowed || v.HardExit || v.Reason != "calendar_not_yet_received" {
		t.Fatal(v)
	}
	e.cfg.LastEntryMinute = 13 * 60
	if err := e.checkEntryTime("B", scheduleTestDay(13, 0)); err == nil {
		t.Fatal("extended configured last entry")
	}
	e.ledger["A"] = &ledgerPos{qty: 10, avg: 100, opened: 10}
	e.ledger["B"] = &ledgerPos{qty: 5, avg: 100, opened: 5}
	out := e.mandatoryScheduledExits(scheduleTestDay(13, 36), map[string]int{"A": 10, "B": 5}, nil, []Action{{Ticker: "A", Shares: 3}})
	if len(out) != 1 || !out[0].EODExit || out[0].Ticker != "A" || out[0].Shares != 10 {
		t.Fatal(out)
	}
}

func TestSandboxAI2ObservesClosedCandlesInsideVerifiedPhases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	board := scheduleTestRecord("", scheduleTestDay(14, 0))
	specific := scheduleTestRecord("A", scheduleTestDay(13, 40))
	scheduleTestPublish(t, path, scheduleTestDay(9, 0), scheduleTestDay(14, 5), board, specific)
	s := newRuntimeSessionSchedule(path)
	s.refreshAt(scheduleTestDay(13, 0))
	for _, tc := range []struct {
		ticker       string
		through, now time.Time
		allowed      bool
	}{
		{"A", scheduleTestDay(13, 30), scheduleTestDay(13, 41), true},
		{"A", scheduleTestDay(13, 45), scheduleTestDay(13, 47), false},
		{"A", scheduleTestDay(13, 30), scheduleTestDay(13, 29), false},
		{"A", scheduleTestDay(12, 45), scheduleTestDay(12, 47), false},
		{"A", scheduleTestDay(13, 30), scheduleTestDay(14, 5), false},
		{"B", scheduleTestDay(13, 30), scheduleTestDay(13, 32), false},
	} {
		if got := sandboxAI2Observation(s, tc.ticker, tc.through, tc.now).Allowed; got != tc.allowed {
			t.Errorf("%s through %s at %s: got %t, want %t", tc.ticker, tc.through, tc.now, got, tc.allowed)
		}
	}
}

func TestRuntimeSchedulePublicationRefusalsAndRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	s := newRuntimeSessionSchedule(path)
	day := scheduleTestDay(12, 0)
	board := scheduleTestRecord("", scheduleTestDay(13, 40))
	good := scheduleTestPublish(t, path, day, day.Add(time.Hour), board)
	now := day.Add(time.Minute)
	session := intraday.New(intraday.DefaultConfig())
	expect := func(reason string) {
		t.Helper()
		s.refreshAt(now)
		w := s.decision(session, "", now)
		if w.Reason != reason || w.EntryAllowed != (reason == "") {
			t.Fatal(reason, w)
		}
	}
	expect("")
	if w := s.decision(session, "A", day.Add(time.Hour)); w.EntryAllowed || w.Reason != "calendar_expired" {
		t.Fatal(w)
	}
	scheduleTestPublish(t, path, day, day.Add(time.Hour), scheduleTestRecord("", scheduleTestDay(18, 0)))
	expect("calendar_conflict")
	if err := os.WriteFile(path, good, 0600); err != nil {
		t.Fatal(err)
	}
	expect("calendar_conflict")
	scheduleTestPublish(t, path, now, day.Add(time.Hour), board)
	expect("")
	if err := os.WriteFile(path, good, 0600); err != nil {
		t.Fatal(err)
	}
	expect("calendar_rollback")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	expect("calendar_unavailable")
	if w := s.decision(session, "A", scheduleTestDay(13, 36)); !w.HardExit || w.EntryAllowed {
		t.Fatal(w)
	}
	scheduleTestPublish(t, path, now.Add(time.Hour), now.Add(2*time.Hour), board)
	expect("calendar_invalid_publication")
	scheduleTestPublish(t, path, now, now.Add(time.Hour), board)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), board.SourceSHA256+".source"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	fresh := newRuntimeSessionSchedule(path)
	fresh.refreshAt(now)
	if got := fresh.decision(session, "A", now); got.Reason != "calendar_unverified_source" {
		t.Fatal(got)
	}
	board.SourceURL = "https://moex.com.example.test/source"
	scheduleTestPublish(t, path, now, now.Add(time.Hour), board)
	expect("calendar_unverified_source")
	board = scheduleTestRecord("A", scheduleTestDay(18, 0))
	scheduleTestPublish(t, path, now.Add(time.Second), now.Add(time.Hour), board)
	now = now.Add(time.Second)
	expect("calendar_day_unknown")
}

type scheduleExitBroker struct {
	exitContinuationBroker
	closed    bool
	checks    int
	readQuote func(context.Context) error
}

func (*scheduleExitBroker) Live() bool { return false }

func (*scheduleExitBroker) CachedInstrumentMetadata(string) (broker.InstrumentMetadata, bool) {
	return broker.InstrumentMetadata{Lot: 1, Tick: .01, KnownAt: scheduleTestDay(8, 0), Source: "synthetic"}, true
}

func (b *scheduleExitBroker) QuoteContext(ctx context.Context, ticker string) (broker.Quote, error) {
	if b.readQuote != nil {
		return broker.Quote{}, b.readQuote(ctx)
	}
	return b.Quote(ticker)
}

func (b *scheduleExitBroker) TradingAvailableContext(_ context.Context, _ string, market bool) error {
	b.checks++
	if !market || b.closed {
		return errors.New("trading halted")
	}
	return nil
}
func TestRuntimeScheduleLateHaltPendingAndRestoredExit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "schedule.json")
	state := filepath.Join(dir, "state.json")
	now := scheduleTestDay(13, 36)
	board := scheduleTestRecord("", scheduleTestDay(18, 45))
	instrument := board
	instrument.Ticker = "A"
	scheduleTestPublish(t, path, now.Add(-time.Hour), now.Add(time.Hour), board, instrument)
	b := &scheduleExitBroker{closed: true}
	e := recoveryEngine(t, state, b, nil)
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(now)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	e.prevPrice["A"] = 100
	addWorking(e, "increase", "A", true, 4, 99)
	addWorking(e, "cover", "A", false, 10, 101)
	if e.sessionDecision("A", now).HardExit || e.workingEntryCancellationReasonLocked(e.pending[0], now, nil) != "" {
		t.Fatal("premature halt")
	}
	halt := scheduleTestRecord("A", scheduleTestDay(18, 45))
	halt.KnownAt, halt.PublishedAt = now, now
	halt.Phases = []sessioncalendar.Phase{{From: now, Until: scheduleTestDay(18, 45), Mode: sessioncalendar.Halt}}
	scheduleTestPublish(t, path, now, now.Add(time.Hour), board, halt)
	e.sessionSchedule.refreshAt(now)
	if w := e.sessionDecision("A", now); w.EntryAllowed || !w.HardExit || w.Reason != "calendar_mode_unsupported" {
		t.Fatal(w)
	}
	if e.workingEntryCancellationReasonLocked(e.pending[0], now, nil) == "" || e.workingEntryCancellationReasonLocked(e.pending[1], now, nil) != "" {
		t.Fatal("incorrect remaining exposure expiry")
	}
	b.final = map[string]broker.OrderState{"bx-increase": {FilledShares: 2, Price: 100}, "bx-cover": {FilledShares: 3, Price: 101}}
	e.expireWorking(context.Background(), now)
	if b.cancels != 1 || e.ledger["A"].qty != 12 || len(e.pending) != 1 {
		t.Fatal("unreconciled late buy", b.cancels, e.ledger["A"].qty)
	}
	actions := e.mandatoryScheduledExits(now, map[string]int{"A": 12}, nil, nil)
	if len(actions) != 1 || actions[0].Shares != 12 {
		t.Fatal(actions)
	}
	if err := e.placeAutomatic(context.Background(), actions[0]); !errors.Is(err, errReductionVenueUnavailable) {
		t.Fatal(err)
	}
	if b.checks != 1 || b.cancels != 1 || b.sells != 0 || len(e.pending) != 1 || e.pending[0].Status != statusWorking {
		t.Fatal("halt destroyed protection")
	}
	restored := recoveryEngine(t, state, b, nil)
	restored.RestoreState()
	restored.SetIntraday(e.Intraday())
	restored.sessionSchedule = newRuntimeSessionSchedule(path)
	restored.sessionSchedule.refreshAt(scheduleTestDay(19, 0))
	exit := restored.exitContinuationActions(nil, map[string]int{"A": 12})
	if len(exit) != 1 || restored.ExitContinuations()[0].Suspended || !restored.sessionDecision("A", scheduleTestDay(19, 0)).HardExit {
		t.Fatal("post-close restart lost closure", exit)
	}
	b.closed = false
	if err := restored.placeAutomatic(context.Background(), exit[0]); err != nil {
		t.Fatal(err)
	}
	if b.sells != 1 || b.cancels != 2 || b.submitted[0].Shares != 9 || restored.ledger["A"].qty != 9 {
		t.Fatal("incorrect replacement after partial fill", b.submitted)
	}
}

type exitCycleCandleSource struct {
	read func(context.Context) error
}

func (s exitCycleCandleSource) Candles(ctx context.Context, _ string, _ int, _, _ time.Time) ([]moex.Candle, error) {
	return nil, s.read(ctx)
}

func TestHardSessionExitSupersedesPlannedActions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		qty     int
		action  Action
		stopped bool
	}{
		{"sale awaiting confirmation", 10, Action{Shares: 10, Price: 101, Reason: "сигнал продажи"}, false},
		{"market buy awaiting confirmation", -10, Action{Shares: 10, IsBuy: true, Cover: true, Reason: "закрытие шорта по сигналу покупки"}, false},
		{"planned partial take", 10, Action{Shares: 3, Price: 105, Protect: true}, false},
		{"full market stop", 10, Action{Shares: 10, Reason: "стоп-лосс"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &scheduleExitBroker{}
			b.balance = 10000
			b.positions = []broker.Position{{Ticker: "A", Qty: tc.qty, AvgPrice: 100}}
			e, state := continuationFixture(t, &b.exitContinuationBroker)
			e.br = b
			e.cfg.ExecConfirm, e.cfg.ExecHold = 3, time.Minute
			e.SetIntraday(intraday.New(intraday.DefaultConfig()))
			at := scheduleTestDay(13, 36)
			e.ledger["A"].qty, e.ledger["A"].entryTime = tc.qty, at.Add(-time.Hour)
			path := filepath.Join(filepath.Dir(state), "schedule.json")
			scheduleTestPublish(t, path, scheduleTestDay(9, 0), scheduleTestDay(18, 0),
				scheduleTestRecord("", scheduleTestDay(18, 0)), scheduleTestRecord("A", scheduleTestDay(13, 40)))
			e.sessionSchedule = newRuntimeSessionSchedule(path)
			e.sessionSchedule.refreshAt(at)
			if !e.sessionDecision("A", at).HardExit || e.sessionDecision("", at).HardExit {
				t.Fatal("only the instrument should be in its mandatory exit window")
			}
			position := map[string]int{"A": tc.qty}
			tc.action.Ticker = "A"
			plans := e.mandatoryScheduledExits(at, position, nil, []Action{tc.action})
			plans = e.applyExecObservation(at, position, plans, nil, nil, false)
			if len(plans) != 1 || !plans[0].EODExit || plans[0].Price != 0 || plans[0].Shares != 10 ||
				plans[0].IsBuy != (tc.qty < 0) || plans[0].Cover != (tc.qty < 0) || (plans[0].Reason == tc.action.Reason) != tc.stopped {
				t.Fatalf("expected a single mandatory order on the observed side: %+v", plans)
			}
			if err := e.placeAutomatic(context.Background(), plans[0]); err != nil {
				t.Fatal(err)
			}
			intents := e.ExitContinuations()
			if len(b.submitted) != 1 || b.submitted[0].Shares != 10 || b.submitted[0].Price != 0 ||
				len(e.PendingOrders()) != 0 || len(intents) != 1 || intents[0].Remaining != 10 {
				t.Fatalf("strategy sale prevented the full closing action: orders=%+v proposals=%+v intents=%+v",
					b.submitted, e.PendingOrders(), intents)
			}
		})
	}
}

func TestHardSessionExitSchedulesNextCycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schedule.json")
	known := scheduleTestDay(9, 0)
	scheduleTestPublish(t, path, known, scheduleTestDay(19, 0), scheduleTestRecord("", scheduleTestDay(18, 0)),
		scheduleTestRecord("A", scheduleTestDay(13, 40)), scheduleTestRecord("B", scheduleTestDay(18, 0)))
	e := configuredWindowEngine(EngineConfig{})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(known.Add(time.Second))
	e.ledger["A"] = &ledgerPos{qty: 10}
	e.ledger["B"] = &ledgerPos{qty: -5}
	cutoff := scheduleTestDay(13, 35)
	refresh := time.Minute
	for _, tc := range []struct {
		name         string
		started, now time.Time
		want         time.Time
	}{
		{"before instrument cutoff", cutoff.Add(-40 * time.Second), cutoff.Add(-20 * time.Second), cutoff},
		{"cutoff crossed during quote read", cutoff.Add(-40 * time.Second), cutoff.Add(time.Second), cutoff},
		{"phase ended during a long cycle", cutoff.Add(-40 * time.Second), scheduleTestDay(13, 41), cutoff},
		{"already tried at cutoff", cutoff, cutoff.Add(time.Second), cutoff.Add(time.Second + refresh)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if next := e.nextTradeCycleAt(nil, refresh, tc.started, tc.now); !next.Equal(tc.want) {
				t.Fatalf("next cycle at %s, want %s", next, tc.want)
			}
		})
	}
	started, now := cutoff.Add(-40*time.Second), cutoff.Add(-20*time.Second)
	cfg := intraday.DefaultConfig()
	cfg.HoldOvernight = []string{"A"}
	e.SetIntraday(intraday.New(cfg))
	if next := e.nextTradeCycleAt(nil, refresh, started, now); !next.Equal(now.Add(refresh)) {
		t.Fatalf("overnight holding advanced the cycle: %s", next)
	}
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.exitContinuations = map[string]exitContinuation{"A": {Ticker: "A", Remaining: 10}}
	if next := e.nextTradeCycleAt(nil, refresh, started, now); !next.Equal(now.Add(refresh)) {
		t.Fatalf("existing exit obligation must keep its normal polling cadence: %s", next)
	}
}

func TestHardSessionExitSchedulesConfiguredCutoff(t *testing.T) {
	e := configuredWindowEngine(EngineConfig{})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.ledger["A"] = &ledgerPos{qty: 10}
	cutoff := scheduleTestDay(22, 40)
	if next := e.nextTradeCycleAt(nil, time.Minute, cutoff.Add(-40*time.Second), cutoff.Add(-20*time.Second)); !next.Equal(cutoff) {
		t.Fatalf("next cycle at %s, want configured exit at %s", next, cutoff)
	}
}

func TestHardSessionExitSchedulesReviewedMorningCutoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schedule.json")
	known := scheduleTestDay(7, 1)
	board := scheduleTestRecord("", scheduleTestDay(9, 0))
	board.KnownAt, board.PublishedAt = known, known
	board.Phases[0].From = scheduleTestDay(7, 0)
	instrument := board
	instrument.Ticker = "A"
	scheduleTestPublish(t, path, known, scheduleTestDay(9, 0), board, instrument)
	e := configuredWindowEngine(EngineConfig{})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.reviewedSessionHours = true
	e.sessionSchedule.refreshAt(known.Add(time.Second))
	e.ledger["A"] = &ledgerPos{qty: -5}
	cutoff := scheduleTestDay(8, 55)
	started := cutoff.Add(-40 * time.Second)
	for _, now := range []time.Time{cutoff.Add(-20 * time.Second), cutoff.Add(time.Second)} {
		if next := e.nextTradeCycleAt(nil, time.Minute, started, now); !next.Equal(cutoff) {
			t.Fatalf("next cycle at %s, want reviewed exit at %s", next, cutoff)
		}
	}
}

func TestHardSessionExitSchedulesRevisedCutoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schedule.json")
	known := scheduleTestDay(9, 0)
	board := scheduleTestRecord("", scheduleTestDay(18, 0))
	instrument := scheduleTestRecord("A", scheduleTestDay(13, 40))
	scheduleTestPublish(t, path, known, scheduleTestDay(18, 0), board, instrument)
	e := configuredWindowEngine(EngineConfig{})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(known.Add(time.Second))
	e.ledger["A"] = &ledgerPos{qty: 10}
	cutoff := scheduleTestDay(13, 35)
	started, now := cutoff.Add(-40*time.Second), cutoff.Add(-20*time.Second)
	if next := e.nextTradeCycleAt(nil, time.Minute, started, now); !next.Equal(cutoff) {
		t.Fatalf("next cycle at %s, want original exit at %s", next, cutoff)
	}
	instrument.Phases[0].Until = scheduleTestDay(14, 10)
	instrument.KnownAt, instrument.PublishedAt = now, now
	scheduleTestPublish(t, path, now, scheduleTestDay(18, 0), board, instrument)
	e.sessionSchedule.refreshAt(now)
	if next := e.nextTradeCycleAt(nil, time.Minute, started, now); !next.Equal(now.Add(time.Minute)) {
		t.Fatalf("revised phase retained obsolete exit at %s", next)
	}
	revised := scheduleTestDay(14, 5)
	if next := e.nextTradeCycleAt(nil, time.Minute, revised.Add(-40*time.Second), revised.Add(-20*time.Second)); !next.Equal(revised) {
		t.Fatalf("next cycle at %s, want revised exit at %s", next, revised)
	}
}

func TestRuntimeScheduleCycleExitSurvivesCandleTimeoutAndRestart(t *testing.T) {
	b := &scheduleExitBroker{}
	b.positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
	b.balance = 10000
	b.immediate = &broker.Order{Status: statusCanceled, FilledShares: 3, Price: 100}
	e, state := continuationFixture(t, &b.exitContinuationBroker)
	e.br = b
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	path := filepath.Join(filepath.Dir(state), "schedule.json")
	now := scheduleTestDay(17, 55)
	board, instrument := scheduleTestRecord("", scheduleTestDay(18, 0)), scheduleTestRecord("A", scheduleTestDay(18, 0))
	scheduleTestPublish(t, path, scheduleTestDay(10, 0), scheduleTestDay(18, 0), board, instrument)
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	var bookBudget time.Duration
	b.readQuote = func(ctx context.Context) error {
		deadline, _ := ctx.Deadline()
		bookBudget = time.Until(deadline)
		return context.DeadlineExceeded
	}

	run := func(e *Engine, expectedSells int, waitForTimeout bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var readBudget time.Duration
		source := exitCycleCandleSource{read: func(priceCtx context.Context) error {
			deadline, _ := priceCtx.Deadline()
			readBudget = time.Until(deadline)
			if waitForTimeout && readBudget <= mandatoryExitPriceReadBudget {
				<-priceCtx.Done()
				return priceCtx.Err()
			}
			return context.DeadlineExceeded
		}}
		e.cycleWithDecisionClock(ctx, source, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "A"}}, 5, 2, 0, 0, func() time.Time { return now })
		status, _ := e.cycleStatusSnapshot()
		if readBudget <= 0 || readBudget > mandatoryExitPriceReadBudget ||
			bookBudget <= 0 || bookBudget > mandatoryExitPriceReadBudget || waitForTimeout && !status.QuoteDeadlineReached ||
			status.State != "completed" || b.sells != expectedSells || b.buys != 0 {
			t.Fatalf("candles budget=%v book budget=%v status=%+v sales=%d (want %d) buys=%d", readBudget, bookBudget, status, b.sells, expectedSells, b.buys)
		}
	}

	run(e, 1, true)
	initial := e.ExitContinuations()
	if len(initial) != 1 || initial[0].Remaining != 7 || initial[0].Suspended {
		t.Fatalf("partial cancellation lost its remaining exit: %+v", initial)
	}
	restored := recoveryEngine(t, state, b, nil)
	restored.RestoreState()
	restored.SetIntraday(e.Intraday())
	restored.sessionSchedule = newRuntimeSessionSchedule(path)
	if err := configureDecisionAudit(restored, filepath.Join(filepath.Dir(state), "audit"), decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restored.closeDecisionAudit() })
	// The saved obligation still applies in the next trading window.
	now = scheduleTestDay(11, 0)
	b.positions[0].Qty = 7
	run(restored, 2, true)
	if b.submitted[1].Shares != 7 {
		t.Fatalf("replacement used the original size: %+v", b.submitted)
	}
	pending := restored.Orders()
	if len(pending) != 1 || pending[0].ExitIntentID != initial[0].ID ||
		pending[0].CycleID == "" || pending[0].DecisionActionID != pending[0].CycleID+"/execution/0" {
		t.Fatalf("replacement lost the restored exit identity or decision origin: %+v", pending)
	}
	run(restored, 2, false)
}

func TestRuntimeScheduleRecoversMissedExitAtNextSession(t *testing.T) {
	b := &scheduleExitBroker{closed: true}
	b.positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
	b.balance = 10000
	e, state := continuationFixture(t, &b.exitContinuationBroker)
	now := scheduleTestDay(11, 0)
	e.ledger["A"].entryTime = now.AddDate(0, 0, -1).UTC()
	e.saveState() // The old process never observed the exit window.
	path := filepath.Join(filepath.Dir(state), "schedule.json")
	board := scheduleTestRecord("", scheduleTestDay(18, 0))
	instrument := scheduleTestRecord("A", scheduleTestDay(18, 0))
	scheduleTestPublish(t, path, scheduleTestDay(10, 0), scheduleTestDay(18, 0), board, instrument)

	start := func() *Engine {
		t.Helper()
		r := recoveryEngine(t, state, b, nil)
		r.RestoreState()
		r.SetIntraday(intraday.New(intraday.DefaultConfig()))
		r.SetManual(true)
		r.sessionSchedule = newRuntimeSessionSchedule(path)
		r.sessionSchedule.refreshAt(now)
		if window := r.sessionDecision("A", now); !window.EntryAllowed || window.HardExit || window.ProfitExit {
			t.Fatalf("test must resume in the ordinary entry window: %+v", window)
		}
		return r
	}
	run := func(r *Engine) {
		t.Helper()
		var readBudget time.Duration
		source := exitCycleCandleSource{read: func(ctx context.Context) error {
			deadline, _ := ctx.Deadline()
			readBudget = time.Until(deadline)
			return context.DeadlineExceeded
		}}
		r.cycleWithDecisionClock(context.Background(), source, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "A"}}, 5, 2, 0, 0, func() time.Time { return now })
		if status := r.CycleObservation(); status.State != "completed" || readBudget <= 0 || readBudget > mandatoryExitPriceReadBudget {
			t.Fatalf("missed exit did not get the urgent cycle budget: %+v, candle deadline %v", status, readBudget)
		}
	}

	r := start()
	run(r)
	intents := r.ExitContinuations()
	if len(intents) != 1 || intents[0].Remaining != 10 || intents[0].Suspended || b.checks != 1 || b.sells != 0 {
		t.Fatalf("unavailable venue did not retain the missed exit: %+v, checks %d, sales %d", intents, b.checks, b.sells)
	}
	intentID := intents[0].ID
	b.closed = false
	b.immediate = &broker.Order{Status: statusCanceled, FilledShares: 3, Price: 100}
	run(r)
	intents = r.ExitContinuations()
	if len(intents) != 1 || intents[0].ID != intentID || intents[0].Remaining != 7 || b.sells != 1 {
		t.Fatalf("partial execution lost the exit balance: %+v, sales %d", intents, b.sells)
	}
	b.positions[0].Qty = 7
	r = start()
	run(r)
	run(r)
	orders := r.Orders()
	if len(b.submitted) != 2 || b.submitted[0].Shares != 10 || b.submitted[1].Shares != 7 ||
		b.submitted[0].Price != 0 || b.submitted[1].Price != 0 || len(orders) != 1 || orders[0].ExitIntentID != intentID ||
		b.buys != 0 || len(r.PendingOrders()) != 0 {
		t.Fatalf("recovery overrode the residual or duplicated a working order: broker=%+v orders=%+v", b.submitted, orders)
	}
}

func TestRuntimeScheduleCycleExitRequiresConfirmedPosition(t *testing.T) {
	b := &scheduleExitBroker{}
	b.positions = []broker.Position{{Ticker: "A", Qty: 12, AvgPrice: 100}}
	b.balance = 10000
	e, _ := continuationFixture(t, &b.exitContinuationBroker)
	e.br = b
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	source := exitCycleCandleSource{read: func(context.Context) error { return context.DeadlineExceeded }}
	e.cycleWithDecisionClock(context.Background(), source, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "A"}}, 5, 2, 0, 0,
		func() time.Time { return scheduleTestDay(23, 59) })
	status, _ := e.cycleStatusSnapshot()
	if b.checks != 0 || b.cancels != 0 || b.sells != 0 || len(e.ExitContinuations()) != 0 ||
		e.heldShares("A") != 10 || status.State != "blocked" || status.Stage != "account" {
		t.Fatalf("unconfirmed account advanced the exit: %+v, broker=%+v", status, b)
	}
}

func TestRuntimeScheduleCycleHaltRetainsExistingProtection(t *testing.T) {
	b := &scheduleExitBroker{closed: true}
	b.positions = []broker.Position{{Ticker: "A", Qty: 10, AvgPrice: 100}}
	b.balance = 10000
	e, _ := continuationFixture(t, &b.exitContinuationBroker)
	e.br = b
	e.cfg.ProtectTake, e.cfg.ProtectPct = true, .015
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	addWorking(e, "protect", "A", false, 10, 101.5)
	protection := e.pending[0]
	protection.Protect = true
	source := exitCycleCandleSource{read: func(context.Context) error { return context.DeadlineExceeded }}
	e.cycleWithDecisionClock(context.Background(), source, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "A"}}, 5, 2, 0, 0,
		func() time.Time { return scheduleTestDay(23, 59) })
	exits := e.ExitContinuations()
	if b.checks != 1 || b.cancels != 0 || b.sells != 0 || protection.Status != statusWorking ||
		len(exits) != 1 || exits[0].Suspended || exits[0].Remaining != 10 {
		t.Fatalf("halt changed the protection or suspended retry: checks=%d cancellations=%d sales=%d protection=%s exits=%+v",
			b.checks, b.cancels, b.sells, protection.Status, exits)
	}
	_, report := e.cycleStatusSnapshot()
	if report == nil || len(report.Symbols) != 1 || len(report.Symbols[0].Execution) != 1 || report.Symbols[0].Execution[0].Outcome != "reduce_venue_unavailable" {
		t.Fatalf("cycle report lost the cause of the delay: %+v", report)
	}
}

func TestRuntimeScheduleAuditReceiptAndTransportDeadline(t *testing.T) {
	now := scheduleTestDay(13, 9).Add(59 * time.Second)
	end := scheduleTestDay(13, 40)
	path := filepath.Join(t.TempDir(), "schedule.json")
	pubEnd := now.Add(670 * time.Millisecond)
	scheduleTestPublish(t, path, now.Add(-time.Minute), pubEnd, scheduleTestRecord("", end), scheduleTestRecord("A", end), scheduleTestRecord("SBER", end))
	e := configuredWindowEngine(EngineConfig{})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(now)
	parent, stop := context.WithDeadline(context.Background(), now.Add(10*time.Second))
	defer stop()
	child, cancel, err := e.submissionContextAt(parent, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, 100, 0, nil, now, now)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if d, _ := child.Deadline(); !d.Equal(pubEnd) {
		t.Fatal(d)
	}
	j, logPath := testDecisionJournal(t)
	env := decisionTestCapture(t, decisionTestArguments(), decisionDependencies{}, nil)
	c := &decisionCycleAudit{journal: j, id: j.cycleID()}
	if err = j.write(decisionAuditRecord{Cycle: c.id, Stage: "decision", ActionIndex: -1, Envelope: env}); err != nil {
		t.Fatal(err)
	}
	act := env.Output.Actions[0]
	c.stage("after_rebalance", []Action{act})
	c.executionCandidates(e, now, []Action{act}, nil)
	w := e.sessionDecision(act.Ticker, pubEnd)
	c.sessionRefused(0, act, w)
	c.end()
	if err = j.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	records, err := readDecisionAudit(bytes.NewReader(raw), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	if !records[3].SessionClocks[act.Ticker].EntryAllowed || records[4].SessionClocks[act.Ticker].Reason != "calendar_expired" || records[4].SessionClocks[act.Ticker].RecordID == "" {
		t.Fatal(records[4])
	}
}

// Only the fake cancellation can disclose the two additional shares. The
// first account read sees ten, the second must see twelve before EOD planning.
type changingSessionAccount struct {
	scheduleExitBroker
	accountReads     int
	afterAccountRead func()
}

func (b *changingSessionAccount) Positions() ([]broker.Position, error) {
	b.accountReads++
	if b.afterAccountRead != nil {
		f := b.afterAccountRead
		b.afterAccountRead = nil
		f()
	}
	qty := 10
	if b.canceled["bx-increase"] {
		qty += 2
	}
	return []broker.Position{{Ticker: "A", Qty: qty, AvgPrice: 100}}, nil
}
func TestRuntimeScheduleWholeCycleReconcilesExpiryBeforePlanning(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "schedule.json")
	now := scheduleTestDay(13, 36)
	board := scheduleTestRecord("", scheduleTestDay(18, 45))
	instrument := board
	instrument.Ticker = "A"
	scheduleTestPublish(t, path, now.Add(-time.Hour), scheduleTestDay(19, 0), board, instrument)
	b := &changingSessionAccount{}
	b.balance = 10000
	b.final = map[string]broker.OrderState{"bx-increase": {FilledShares: 2, Price: 100}}
	b.afterAccountRead = func() {
		scheduleTestPublish(t, path, now, now.Add(time.Hour), scheduleTestRecord("", scheduleTestDay(13, 40)))
	}
	e := recoveryEngine(t, filepath.Join(dir, "state.json"), b, nil)
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.SetManual(true)
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	e.prevPrice["A"] = 100
	addWorking(e, "increase", "A", true, 4, 99)
	audit := filepath.Join(dir, "audit")
	if err := configureDecisionAudit(e, audit, decisionParametersCode(), 8<<20); err != nil {
		t.Fatal(err)
	}
	e.cycleWithDecisionClock(context.Background(), &exitContinuationSource{price: 100}, strategy.NewSet(strategy.SetConfig{}), []Stock{{Ticker: "A"}}, 5, 2, 0, 0, func() time.Time { return now })
	if b.accountReads < 2 || b.cancels != 1 || b.buys != 0 || len(b.submitted) != 1 || b.submitted[0].Shares != 12 || b.submitted[0].Price != 0 || len(e.PendingOrders()) != 0 {
		t.Fatalf("cycle missed revised schedule or stale inventory: reads=%d cancels=%d orders=%+v status=%+v", b.accountReads, b.cancels, b.submitted, e.CycleObservation())
	}
	if err := e.closeDecisionAudit(); err != nil {
		t.Fatal(err)
	}
	opening, err := os.ReadFile(filepath.Join(audit, "opening.json"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := os.ReadFile(filepath.Join(audit, "parameter-profiles.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var profile decisionParameterAuditRecord
	var inputs cycleInputsObservation
	var boundary runtimeOpeningEvidence
	if json.Unmarshal(bytes.TrimSpace(profiles), &profile) != nil ||
		json.Unmarshal([]byte(profile.CycleObservation), &inputs) != nil || inputs.Account == nil ||
		json.Unmarshal(opening, &boundary) != nil {
		t.Fatal("missing native decision or opening account observation")
	}
	if len(inputs.Account.Snapshot.Positions) != 1 || inputs.Account.Snapshot.Positions[0].Qty != 12 ||
		inputs.Account.OpeningID != researchstore.Hash(opening) || boundary.AccountObservationID != openingAccountID(*inputs.Account) {
		t.Fatal("opening did not bind the twelve shares used by the first decision")
	}
}

type scheduleGuardBroker struct {
	*snapshotBroker
	beforeGuard    func()
	calls, effects int
}

var _ broker.ContextOrderBroker = (*scheduleGuardBroker)(nil)

func (b *scheduleGuardBroker) SubmitOrder(broker.OrderRequest) (*broker.Order, error) {
	return nil, errors.New("legacy submission called instead of contextual guard")
}

func (b *scheduleGuardBroker) SubmitOrderContext(ctx context.Context, r broker.OrderRequest) (*broker.Order, error) {
	b.calls++
	b.beforeGuard()
	if err := broker.CheckSubmissionGuard(ctx, r); err != nil {
		return nil, err
	}
	b.effects++
	return &broker.Order{ID: "unexpected", Ticker: r.Ticker, IsBuy: r.IsBuy, Price: r.Limit, Shares: r.Shares, Status: broker.StatusWorking}, nil
}
func TestRuntimeScheduleGuardRechecksPublicationAfterDurableIntent(t *testing.T) {
	for _, reason := range []string{"calendar_mode_unsupported", "calendar_transport_exceeds_window", "calendar_unverified_source"} {
		t.Run(reason, func(t *testing.T) {
			dir := t.TempDir()
			state, path := filepath.Join(dir, "state.json"), filepath.Join(dir, "schedule.json")
			now := time.Now().In(risk.MSK)
			day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, risk.MSK)
			r := scheduleTestRecord("", day.AddDate(0, 0, 1))
			r.Day = day.Format("2006-01-02")
			r.Phases[0].From = day
			r.KnownAt, r.PublishedAt = now.Add(-time.Minute), now.Add(-time.Minute)
			instrument := r
			instrument.Ticker = "A"
			scheduleTestPublish(t, path, r.KnownAt, now.Add(time.Hour), r, instrument)
			b := &scheduleGuardBroker{snapshotBroker: validSnapshotBroker()}
			e := recoveryEngine(t, state, b, nil)
			e.sessionSchedule = newRuntimeSessionSchedule(path)
			e.sessionSchedule.refresh()
			b.beforeGuard = func() {
				if rows := readSubmissionEvents(t, state); len(rows) != 1 || rows[0].Request == nil {
					t.Fatal("guard must follow durable intent")
				}
				if reason == "calendar_unverified_source" {
					if err := os.Remove(filepath.Join(dir, r.SourceSHA256+".source")); err != nil {
						t.Fatal(err)
					}
					return
				}
				at := time.Now()
				expiry := at.Add(time.Hour)
				if reason == "calendar_mode_unsupported" {
					r.Phases[0].Mode = sessioncalendar.Halt
				} else {
					expiry = at.Add(2 * time.Second)
				}
				r.KnownAt, r.PublishedAt = at, at
				instrument := r
				instrument.Ticker = "A"
				scheduleTestPublish(t, path, at, expiry, r, instrument)
			}
			err := e.place(context.Background(), freshnessAction(t, Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, time.Now()), nil)
			var refusal *sessionEntryRefusal
			var unsent *broker.UnsentSubmissionError
			if !errors.As(err, &unsent) || !errors.As(err, &refusal) || refusal.clock.Reason != reason || b.calls != 1 || b.effects != 0 || e.uncertainTickers["A"] {
				t.Fatal(b.calls, b.effects, err)
			}
			pending, err := readPendingSubmissions(state + ".submissions.jsonl")
			if err != nil || len(pending) != 0 || e.entryCountSnapshot() != 0 || e.entryAttempts != 1 {
				t.Fatal("unsent request misclassified", err)
			}
		})
	}
}

// This optional local benchmark accepts an archived public schedule and its
// adjacent source attachments. The checkpoint lives only in b.TempDir().
func BenchmarkRuntimeScheduleRefreshArchivedWatchlist(b *testing.B) {
	path := os.Getenv("TRADERTIP_BENCH_ARCHIVED_SCHEDULE")
	if path == "" {
		b.Skip("archived public schedule path required")
	}
	raw, err := researchstore.ReadFile(path, 2<<20)
	if err != nil {
		b.Fatal(err)
	}
	var pub sessionfeed.Publication
	if err := json.Unmarshal(raw, &pub); err != nil {
		b.Fatal(err)
	}
	s := openAccountSessionSchedule(path, b.TempDir())
	now := pub.ObservedAt.Add(time.Minute)
	s.refreshAt(now)
	if v := s.decision(nil, "SBER", now); !v.EntryAllowed {
		b.Fatal("fixture did not admit the benchmark instrument", v)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.refreshAt(now)
		if s.issue != "" {
			b.Fatal(s.issue)
		}
	}
}
