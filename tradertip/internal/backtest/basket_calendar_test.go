package backtest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/risk"
	"tradertip/internal/sessioncalendar"
)

func calendarRecord(at time.Time, end time.Time) sessioncalendar.Record {
	h := sha256.Sum256([]byte("declared synthetic schedule"))
	return sessioncalendar.Record{Day: at.In(msk).Format("2006-01-02"), PublishedAt: at.Add(-2 * time.Hour), KnownAt: at.Add(-time.Hour),
		SourceURL: "https://example.test/synthetic-calendar", SourceSHA256: hex.EncodeToString(h[:]),
		Phases: []sessioncalendar.Phase{{From: at, Until: end, Mode: sessioncalendar.Continuous}, {From: end, Until: end.Add(10 * time.Minute), Mode: sessioncalendar.ClosingAuction}}}
}
func calendarFixture(t *testing.T, records ...sessioncalendar.Record) *sessioncalendar.Calendar {
	t.Helper()
	b, _ := json.Marshal(sessioncalendar.Document{Schema: sessioncalendar.Schema, Board: "TQBR", Records: records})
	c, e := sessioncalendar.Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	return c
}
func calendarParams(c *sessioncalendar.Calendar) BasketParams {
	return BasketParams{Initial: 10000, Intraday: true, EntryJournal: true, MinStopPct: .01, MaxPositions: 3, RequireSessionCalendar: true, SessionCalendar: c,
		Risk: risk.Config{PerTradeRisk: .0025, MaxPosShare: .05, MaxDailyLoss: .01, MaxDrawdown: .1}}
}

func TestBasketCalendarShortDayHandMoneyBeforeAuction(t *testing.T) {
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, msk)
	c := calendarFixture(t, calendarRecord(at, at.Add(50*time.Minute)))
	var cs []moex.Candle
	for i := 0; i < 65; i++ {
		price := 100.
		if i >= 45 {
			price = 110
		}
		cs = append(cs, entryCausalCandle(at.Add(time.Duration(i)*time.Minute), price, price))
	}
	p := calendarParams(c)
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, p)
	if r.Full.InputError != "" || len(r.Trades) != 1 || len(r.Positions) != 0 || math.Abs(r.Cash-10050) > 1e-9 {
		t.Fatal("short session hand result", r.Full.InputError, r.Cash, r.Trades)
	}
	if r.Trades[0].Financials.Shares != 5 || r.Trades[0].ExitTime != 45 || r.ExitExecution.OvernightCarryViolations != 0 {
		t.Fatal("did not exit before auction", r.Trades, r.ExitExecution)
	}
	if r.SessionCalendar == nil || r.SessionCalendar.LiveAuthorized || r.SessionCalendar.SourceIndependentlyAttested {
		t.Fatal("missing or overclaimed calendar")
	}
	b, _ := json.Marshal(map[string]interface{}{"Name": "short_day", "Parameters": p, "Cash": r.Cash, "Accounting": r.Accounting, "Entries": r.EntryEvents, "Exits": r.ExitEvents, "Calendar": r.SessionCalendar, "Trades": r.Trades, "Positions": r.Positions})
	t.Log("SC1_HAND=" + string(b))
}

func TestBasketCalendarConfiguredExitUsesMultipleWindows(t *testing.T) {
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, msk)
	p := liquidityRegressionParams(t, 0)
	p.Intraday, p.IntradayExitMin = true, 15
	p.Cost = execution.CostModel{CommissionPct: .001}
	p.SessionCalendar = calendarFixture(t, calendarRecord(at, at.Add(time.Hour)))
	var candles []moex.Candle
	for minute := 0; minute < 60; minute++ {
		candle := entryCausalCandle(at.Add(time.Duration(minute)*time.Minute), 100, 100)
		switch {
		case minute >= 55:
			candle.Volume = 10
		case minute >= 45:
			candle.Volume = 30
		}
		candles = append(candles, candle)
	}
	legacy := liquidityRun(t, entryOnceCausal{}, candles, p)
	if len(legacy.Positions) != 1 || legacy.Positions[0].Shares != 4 || len(legacy.ExitExecution.Pending) != 1 {
		t.Fatal("the last five windows must leave four shares open", legacy.Positions, legacy.ExitExecution)
	}

	p.IntradayCalendarMargins = true
	r := liquidityRun(t, entryOnceCausal{}, candles, p)
	fills := exitFilled(r)
	if len(fills) != 3 || len(r.Positions) != 0 || len(r.ExitExecution.Pending) != 0 || len(r.Trades) != 1 ||
		math.Abs(r.Cash-9998.2) > 1e-8 || math.Abs(r.Accounting.PaidCommission-1.8) > 1e-8 {
		t.Fatal("earlier exit did not reconcile", r.Cash, r.Accounting, r.Positions, fills)
	}
	for i, fill := range fills {
		if !fill.ExecutionBarBegin.Equal(candles[45+i].Begin) || fill.Shares != 3 ||
			!fill.AvailableAt.Equal(candles[45+i].Begin.Add(time.Minute)) || fill.Reason != "calendar_session_exit" {
			t.Fatal("wrong execution window", fill)
		}
	}
}

func TestBasketCalendarConfiguredProfitExitUsesPhaseEnd(t *testing.T) {
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, msk)
	p := calendarParams(calendarFixture(t, calendarRecord(at, at.Add(time.Hour))))
	p.IntradayProfitExitMin = 25
	var candles []moex.Candle
	for minute := 0; minute < 60; minute++ {
		price := 100.
		if minute == 35 {
			price = 101
		}
		candles = append(candles, entryCausalCandle(at.Add(time.Duration(minute)*time.Minute), price, price))
	}
	stocks := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: candles}}
	first := RunBasket(entryOnceCausal{}, stocks, p)
	p.IntradayCalendarMargins = true
	second := RunBasket(entryOnceCausal{}, stocks, p)
	if len(first.Trades) != 1 || first.Trades[0].ExitTime != 55 || first.Cash != 10000 ||
		len(second.Trades) != 1 || second.Trades[0].ExitTime != 35 || second.Cash != 10005 {
		t.Fatal("profit exit did not follow configured continuous-phase margin", first.Trades, second.Trades)
	}
}

func TestBasketCalendarProfitExitUsesNetAtExecutableTick(t *testing.T) {
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, msk)
	p := calendarParams(calendarFixture(t, calendarRecord(at, at.Add(time.Hour))))
	p.IntradayCalendarMargins, p.IntradayProfitExitMin, p.RequireMetadataCoverage = true, 25, true
	p.Cost = execution.Default()
	var candles []moex.Candle
	for minute := 0; minute < 60; minute++ {
		price := 100.
		switch minute {
		case 35:
			price = 102 // A sale rounded to 101 would lose both commissions.
		case 37:
			price = 103
		}
		candles = append(candles, entryCausalCandle(at.Add(time.Duration(minute)*time.Minute), price, price))
	}
	stock := tickStockFixture(t, "A", candles, "1")
	r := RunBasket(entryOnceCausal{}, []BasketStock{stock}, p)
	if r.Full.InputError != "" || len(r.Trades) != 1 || len(r.Positions) != 0 ||
		r.Trades[0].ExitTime != 37 || math.Abs(r.Cash-10003.594) > 1e-8 {
		t.Fatalf("expected four shares bought at 101 and sold at 102 with 0.406 ₽ fees: cash %.6f, trades %+v, error %q",
			r.Cash, r.Trades, r.Full.InputError)
	}
	fills := exitFilled(r)
	if len(fills) != 1 || fills[0].Reason != "scheduled_profit_open_exit" || fills[0].Price != 102 {
		t.Fatalf("profit exit did not use the rounded executable price: %+v", fills)
	}
}

func TestBasketCalendarConfiguredEntryRetainsMinimumAndPrecedesHardExit(t *testing.T) {
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, msk)
	close := at.Add(2 * time.Hour)
	p := calendarParams(calendarFixture(t, calendarRecord(at, close)))
	p.IntradayCalendarMargins = true
	for _, c := range []struct {
		entry, exit, lead int
	}{{15, 5, 30}, {45, 10, 45}, {30, 40, 40}} {
		p.IntradayEntryCutoffMin, p.IntradayExitMin = c.entry, c.exit
		cutoff := close.Add(-time.Duration(c.lead) * time.Minute)
		before := cutoff.Add(-time.Minute)
		if d := basketCalendarEntry(p, "A", before, cutoff, before); !d.Allowed {
			t.Fatalf("entry ended before cutoff with %+v: %+v", c, d)
		}
		if d := basketCalendarEntry(p, "A", cutoff, cutoff.Add(time.Minute), cutoff); d.Allowed || d.Reason != "calendar_entry_cutoff" {
			t.Fatalf("entry passed at cutoff with %+v: %+v", c, d)
		}
	}
}

func TestBasketCalendarMissingNextDayRetainsReductionUntilKnownSession(t *testing.T) {
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, msk)
	c := calendarFixture(t, calendarRecord(at, at.Add(50*time.Minute)), calendarRecord(at.AddDate(0, 0, 2), at.AddDate(0, 0, 2).Add(50*time.Minute)))
	var cs []moex.Candle
	for i := 0; i < 40; i++ {
		cs = append(cs, entryCausalCandle(at.Add(time.Duration(i)*time.Minute), 100, 100))
	}
	cs = append(cs, entryCausalCandle(at.AddDate(0, 0, 1), 105, 105))
	p := calendarParams(c)
	s := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}
	r := RunBasket(entryOnceCausal{}, s, p)
	if r.Full.InputError != "" || r.Cash != 9500 || len(r.Positions) != 1 || r.Positions[0].Shares != 5 || len(r.ExitExecution.Pending) != 1 || len(r.Trades) != 0 {
		t.Fatal("missing calendar erased position or invented a sale", r.Cash, r.Positions, r.ExitExecution)
	}
	cs = append(cs, entryCausalCandle(at.AddDate(0, 0, 2), 105, 105))
	s[0].Candles = cs
	recovered := RunBasket(entryOnceCausal{}, s, p)
	if recovered.Cash != 10025 || len(recovered.Positions) != 0 || len(recovered.ExitExecution.Pending) != 0 || len(recovered.Trades) != 1 {
		t.Fatal("pending reduction did not recover", recovered.Cash, recovered.ExitExecution)
	}
	b, _ := json.Marshal(map[string]interface{}{"Name": "unknown_and_recovery", "CashBefore": r.Cash, "PositionsBefore": r.Positions, "PendingBefore": r.ExitExecution.Pending,
		"CashAfter": recovered.Cash, "PositionsAfter": recovered.Positions, "Exits": recovered.ExitEvents})
	t.Log("SC1_HAND=" + string(b))
}

func TestBasketCalendarAuctionQuotesNeverCertifyContinuousFills(t *testing.T) {
	at := time.Date(2026, 11, 4, 10, 0, 0, 0, msk)
	c := calendarFixture(t, calendarRecord(at, at.Add(50*time.Minute)), calendarRecord(at.AddDate(0, 0, 1), at.AddDate(0, 0, 1).Add(50*time.Minute)))
	var cs []moex.Candle
	for i := 0; i < 40; i++ {
		cs = append(cs, entryCausalCandle(at.Add(time.Duration(i)*time.Minute), 100, 100))
	}
	cs = append(cs, entryCausalCandle(at.Add(50*time.Minute), 200, 200), entryCausalCandle(at.AddDate(0, 0, 1), 105, 105))
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, calendarParams(c))
	if r.Full.InputError != "" || r.Cash != 10025 || len(r.Trades) != 1 || r.Trades[0].ExitTime != 41 || r.SessionCalendar.Rejected["calendar_mode_unsupported"] == 0 {
		t.Fatal("auction price became a continuous sale", r.Cash, r.Trades, r.SessionCalendar)
	}
}

func calendarClockFixture(t *testing.T) (interface{}, []BasketStock, BasketParams, time.Time) {
	ind, stocks, p := sessionFixture(t)
	at := stocks[0].Candles[0].Begin
	fine := append([]moex.Candle(nil), stocks[0].ExecutionCandles...)
	fine[62].Volume = 2000
	for len(fine) < 110 {
		i := len(fine)
		c := entryCausalCandle(at.Add(time.Duration(i)*time.Minute), 101, 101)
		c.High, c.Low, c.Volume = 101.05, 100.95, 10000
		fine = append(fine, c)
	}
	stocks[0] = clockStock("A", fine)
	p.Intraday, p.MaxHoldBars, p.RequireSessionCalendar = true, 0, true
	p.SessionCalendar = calendarFixture(t, calendarRecord(at, at.Add(93*time.Minute)))
	return ind, stocks, p, at
}

func TestBasketCalendarPartialEntryCancelsAtCutoffAndClosesOnPhysicalClock(t *testing.T) {
	ind, stocks, p, at := calendarClockFixture(t)
	r := RunBasket(ind, stocks, p)
	if r.Full.InputError != "" || len(r.Clock.Orders) != 1 || len(r.Trades) != 1 {
		t.Fatal("calendar clock rejected", r.Full.InputError, r.EntryExecution)
	}
	o := r.Clock.Orders[0]
	if o.Submitted != 4 || o.Filled != 3 || o.Cancelled != 1 || o.Remaining != 0 || !o.ClosedAt.Equal(at.Add(63*time.Minute)) {
		t.Fatal("remaining risk was not cancelled at11:03", o)
	}
	if math.Abs(r.Cash-9999.094) > 1e-8 || math.Abs(r.Accounting.PaidCommission-.606) > 1e-12 || r.Trades[0].Financials.Shares != 3 {
		t.Fatal("partial calendar hand money", r.Cash, r.Accounting)
	}
	var exitAt time.Time
	for _, e := range r.ExitEvents {
		if e.Status == "filled" {
			exitAt = e.ExecutionBarBegin
		}
	}
	if !exitAt.Equal(at.Add(88*time.Minute)) || r.Clock.ReservedCashAtDataEnd != 0 || len(r.Positions) != 0 {
		t.Fatal("physical exit did not precede phase end11:33", exitAt, r.Clock)
	}
	b, _ := json.Marshal(map[string]interface{}{"Name": "partial_calendar_clock", "Parameters": p, "Cash": r.Cash, "Accounting": r.Accounting, "Clock": r.Clock, "Entries": r.EntryEvents, "Exits": r.ExitEvents, "Calendar": r.SessionCalendar})
	t.Log("SC1_HAND=" + string(b))
}

func TestBasketCalendarLateHaltBlocksFirstFillAndExcludesUnsupportedVolume(t *testing.T) {
	ind, stocks, p, at := calendarClockFixture(t)
	initial := calendarRecord(at, at.Add(93*time.Minute))
	update := initial
	update.KnownAt = at.Add(61 * time.Minute)
	update.Phases = []sessioncalendar.Phase{{From: at, Until: at.Add(time.Hour), Mode: sessioncalendar.Continuous},
		{From: at.Add(time.Hour), Until: at.Add(70 * time.Minute), Mode: sessioncalendar.Halt},
		{From: at.Add(70 * time.Minute), Until: at.Add(93 * time.Minute), Mode: sessioncalendar.Continuous}}
	p.SessionCalendar = calendarFixture(t, initial, update)
	r := RunBasket(ind, stocks, p)
	if r.Full.InputError != "" || r.Cash != p.Initial || r.EntryExecution.Filled != 0 || len(r.Trades) != 0 || len(r.Clock.Orders) != 1 {
		t.Fatal("halt window manufactured a fill", r.Full.InputError, r.Cash, r.Clock)
	}
	o := r.Clock.Orders[0]
	if o.Filled != 0 || o.Cancelled != o.Submitted || o.Remaining != 0 || r.Clock.ReservedCashAtDataEnd != 0 || !o.ClosedAt.Equal(at.Add(61*time.Minute)) {
		t.Fatal("halt reservation was not released at observation", o)
	}
	if r.SessionCalendar.UnsupportedVolumeWindows == 0 || r.SessionCalendar.Rejected["calendar_mode_unsupported"] == 0 {
		t.Fatal("halt was not observed", r.SessionCalendar)
	}
	for _, a := range r.LiquidityExecution.Attempts {
		if a.WindowBegin.Equal(at.Add(time.Hour)) && (a.Filled != 0 || a.WindowCapacity != 0) {
			t.Fatal("unsupported volume funded continuous execution", a)
		}
	}
	b, _ := json.Marshal(map[string]interface{}{"Name": "late_halt", "Cash": r.Cash, "Clock": r.Clock, "Entries": r.EntryEvents, "Calendar": r.SessionCalendar})
	t.Log("SC1_HAND=" + string(b))
}

func TestBasketCalendarRequiredSnapshotRejectsBeforeSimulation(t *testing.T) {
	p := calendarParams(nil)
	s := dataContractStocks()
	r := RunBasket(entryOnceCausal{}, s, p)
	if r.Full.InputError == "" || r.Dates != 0 || r.InputAudit.FailureCodes["session_calendar_required"] != 1 || r.Cash != p.Initial {
		t.Fatal("missing required calendar silently simulated", r.InputAudit)
	}
}

func TestBasketCalendarExplicitWeekendUsesDeclaredPhaseAndOwnerClock(t *testing.T) {
	at := time.Date(2026, 11, 7, 10, 0, 0, 0, msk)
	c := calendarFixture(t, calendarRecord(at, at.Add(time.Hour)))
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100), entryCausalCandle(at.Add(55*time.Minute), 100, 100)}
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: cs}}, calendarParams(c))
	if r.Full.InputError != "" || r.EntryExecution.Filled != 1 || len(r.Trades) != 1 || len(r.Positions) != 0 {
		t.Fatal("weekday heuristic overrode explicit Saturday schedule", r.Full.InputError, r.EntryExecution, r.ExitEvents)
	}
}

func TestBasketCalendarOpeningDelayUsesTheConfirmedInstrumentPhase(t *testing.T) {
	weekday := time.Date(2026, 11, 30, 7, 0, 0, 0, msk)
	weekend := time.Date(2026, 11, 28, 10, 30, 0, 0, msk)
	for _, tc := range []struct {
		name       string
		board      time.Time
		symbol     time.Time
		decisionAt time.Time
		admitted   bool
	}{
		{"before instrument delay", weekday, weekday.Add(6 * time.Minute), weekday.Add(10 * time.Minute), false},
		{"at instrument delay", weekday, weekday.Add(6 * time.Minute), weekday.Add(11 * time.Minute), true},
		{"main phase after 10:00", weekday.Add(130 * time.Minute), weekday.Add(130 * time.Minute), weekday.Add(180 * time.Minute), true},
		{"before weekend delay", weekend, weekend, weekend.Add(4 * time.Minute), false},
		{"at weekend delay", weekend, weekend, weekend.Add(5 * time.Minute), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			end := tc.symbol.Add(2 * time.Hour)
			board, symbol := calendarRecord(tc.board, end), calendarRecord(tc.symbol, end)
			symbol.Ticker = "A"
			p := calendarParams(calendarFixture(t, board, symbol))
			p.NoEntryFirstMin = 5
			candles := []moex.Candle{
				entryCausalCandle(tc.decisionAt.Add(-time.Minute), 100, 100),
				entryCausalCandle(tc.decisionAt, 100, 100),
				entryCausalCandle(end.Add(-5*time.Minute), 100, 100),
			}
			r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: candles}}, p)
			blockedFirstMinutes := r.Admission.Rejected["first_minutes"] == 1
			if r.Full.InputError != "" || (r.EntryExecution.Filled == 1) != tc.admitted ||
				blockedFirstMinutes != !tc.admitted {
				t.Fatalf("phase-based entry gate: fills=%d reasons=%+v input=%s", r.EntryExecution.Filled, r.Admission.Rejected, r.Full.InputError)
			}
		})
	}
}
