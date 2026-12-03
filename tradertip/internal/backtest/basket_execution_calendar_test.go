package backtest

import (
	"math"
	"testing"
	"time"

	"tradertip/internal/execution"
	"tradertip/internal/moex"
	"tradertip/internal/sessioncalendar"
)

func executionCalendarFixture(t *testing.T, at time.Time, halt, resume time.Time) *sessioncalendar.Calendar {
	t.Helper()
	r := calendarRecord(at, h24TestDayEnd(at))
	late := r
	late.KnownAt = resume.Add(-time.Minute)
	late.Phases = []sessioncalendar.Phase{{From: at, Until: halt, Mode: sessioncalendar.Continuous},
		{From: halt, Until: resume, Mode: sessioncalendar.Unknown},
		{From: resume, Until: h24TestDayEnd(at), Mode: sessioncalendar.Continuous}}
	return calendarFixture(t, r, late)
}

func h24TestDayEnd(at time.Time) time.Time {
	x := at.In(msk)
	return time.Date(x.Year(), x.Month(), x.Day(), 18, 40, 0, 0, msk)
}

func TestBasketIntradayEntryRechecksSignalPhaseAfterLateNotice(t *testing.T) {
	start := time.Date(2026, 11, 4, 13, 59, 0, 0, msk)
	closeAt := start.Add(time.Minute)
	resume := closeAt.Add(time.Minute)
	end := h24TestDayEnd(start)
	old := calendarRecord(start.Add(-time.Hour), end)
	revised := old
	revised.KnownAt = resume
	revised.Phases = []sessioncalendar.Phase{
		{From: old.Phases[0].From, Until: closeAt, Mode: sessioncalendar.Continuous},
		{From: closeAt, Until: resume, Mode: sessioncalendar.Halt},
		{From: resume, Until: end, Mode: sessioncalendar.Continuous},
	}
	stocks := []BasketStock{{Ticker: "A", Lot: 1, IntervalMinutes: 1, Candles: []moex.Candle{
		entryCausalCandle(start, 100, 100), entryCausalCandle(resume, 100, 105),
	}}}
	for _, tc := range []struct {
		name    string
		records []sessioncalendar.Record
		reason  string
	}{
		{"same phase", []sessioncalendar.Record{old}, "filled"},
		{"notice known before submission", []sessioncalendar.Record{old, revised}, "calendar_signal_phase_changed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := calendarParams(calendarFixture(t, tc.records...))
			p.Cost = execution.CostModel{CommissionPct: .001}
			r := RunBasket(entryOnceCausal{}, stocks, p)
			if r.Full.InputError != "" || r.EntryExecution.Candidates != 1 || len(r.EntryEvents) != 1 ||
				r.EntryEvents[0].Reason != tc.reason || !r.EntryEvents[0].ExecutionBarBegin.Equal(resume) {
				t.Fatalf("wrong submission decision after calendar notice: %+v, %s", r.EntryEvents, r.Full.InputError)
			}
			if tc.reason != "filled" && (r.Cash != p.Initial || r.Full.Capital != p.Initial || r.Accounting.PaidCommission != 0) {
				t.Fatalf("previous-phase signal consumed capital: cash %.4f, account %+v", r.Cash, r.Accounting)
			}
		})
	}
}

func TestBasketIntradayWorkingEntryCannotFillRemainderAfterPhaseChange(t *testing.T) {
	fine := clockTape(20)
	for i := 5; i < 10; i++ {
		fine[i].Volume = 0
	}
	fine[5].Volume = 30
	start, halt, resume := fine[0].Begin, fine[10].Begin, fine[15].Begin
	end := h24TestDayEnd(start)
	old := calendarRecord(start, end)
	revised := old
	revised.KnownAt = resume
	revised.Phases = []sessioncalendar.Phase{
		{From: start, Until: halt, Mode: sessioncalendar.Continuous},
		{From: halt, Until: resume, Mode: sessioncalendar.Halt},
		{From: resume, Until: end, Mode: sessioncalendar.Continuous},
	}
	p := clockParams()
	p.Intraday, p.RequireSessionCalendar = true, true
	p.SessionCalendar = calendarFixture(t, old, revised)
	p.Liquidity.EntryTTLMinutes = 15
	p.Cost = execution.CostModel{CommissionPct: .001}
	stock := clockStock("A", append(fine[:10:10], fine[15:]...))
	r := RunBasket(&clockControl{Buy: map[int]bool{1: true}}, []BasketStock{stock}, p)
	if r.Full.InputError != "" || r.Clock == nil || len(r.Clock.Orders) != 1 {
		t.Fatalf("working order did not reach execution: %s, %+v", r.Full.InputError, r.Clock)
	}
	order := r.Clock.Orders[0]
	if order.Status != "CANCELLED" || order.Reason != "calendar_signal_phase_changed" ||
		!order.ClosedAt.Equal(resume) || order.Submitted != 9 || order.Filled != 3 || order.Cancelled != 6 || order.Remaining != 0 ||
		len(r.Positions) != 1 || r.Positions[0].Shares != 3 || r.Clock.ReservedCashAtDataEnd != 0 {
		t.Fatalf("working remainder carried the signal to the new phase: order %+v, positions %+v", order, r.Positions)
	}
	if math.Abs(r.Cash-9699.7) > 1e-8 || math.Abs(r.Full.Capital-9999.7) > 1e-8 ||
		math.Abs(r.Accounting.PaidCommission-.3) > 1e-8 || math.Abs(r.Accounting.ReconciliationResidual) > 1e-8 {
		t.Fatalf("partial fill and cancellation did not reconcile: cash %.4f, capital %.4f, account %+v", r.Cash, r.Full.Capital, r.Accounting)
	}
}

func TestBasketExecutionCalendarRejectsHaltBoundaryBarBeforePublicNotice(t *testing.T) {
	at := time.Date(2024, 2, 13, 13, 57, 0, 0, msk)
	halt, resume := at.Add(time.Minute), at.Add(108*time.Minute)
	c := executionCalendarFixture(t, at, halt, resume)
	if !c.WindowFor("SBER", halt, halt.Add(time.Minute), halt).Allowed {
		t.Fatal("fixture stopped testing late information")
	}
	p := calendarParams(c)
	r := RunBasket(entryOnceCausal{}, []BasketStock{{Ticker: "SBER", Lot: 1, IntervalMinutes: 1,
		Candles: []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(halt, 100, 100)}}}, p)
	if r.Full.InputError != "" || r.Cash != p.Initial || len(r.Positions) != 0 || r.EntryExecution.Filled != 0 {
		t.Fatal("H24_NONCONTINUOUS_PHYSICAL_FILL", r.Full.InputError, r.Cash, r.Positions, r.EntryEvents)
	}
}

func TestBasketExecutionCalendarRetainsReductionAcrossLateReportedHalt(t *testing.T) {
	at := time.Date(2024, 2, 13, 13, 56, 0, 0, msk)
	halt, resume := at.Add(2*time.Minute), at.Add(109*time.Minute)
	c := executionCalendarFixture(t, at, halt, resume)
	p := calendarParams(c)
	p.MaxHoldBars = 1
	cs := []moex.Candle{entryCausalCandle(at, 100, 100), entryCausalCandle(at.Add(time.Minute), 100, 100), entryCausalCandle(halt, 200, 200)}
	stocks := []BasketStock{{Ticker: "SBER", Lot: 1, IntervalMinutes: 1, Candles: cs}}
	before := RunBasket(entryOnceCausal{}, stocks, p)
	if before.Full.InputError != "" || before.Cash != 9500 || len(before.Positions) != 1 || before.Positions[0].Shares != 5 || len(before.ExitExecution.Pending) != 1 {
		t.Fatal("physical halt erased residual or sold at partial source print", before.Full.InputError, before.Cash, before.Positions, before.ExitExecution)
	}
	stocks[0].Candles = append(cs, entryCausalCandle(resume, 110, 110), entryCausalCandle(resume.Add(time.Minute), 110, 110))
	after := RunBasket(entryOnceCausal{}, stocks, p)
	if after.Full.InputError != "" || after.Cash != 10050 || len(after.Positions) != 0 || len(after.ExitExecution.Pending) != 0 || len(after.Trades) != 1 {
		t.Fatal("resumed hand result failed", after.Full.InputError, after.Cash, after.Positions, after.ExitExecution)
	}
}

func TestBasketExecutionCalendarExcludesLateReportedHaltVolume(t *testing.T) {
	ind, stocks, p, at := calendarClockFixture(t)
	r := calendarRecord(at, at.Add(93*time.Minute))
	late := r
	late.KnownAt = at.Add(100 * time.Minute)
	late.Phases = []sessioncalendar.Phase{{From: at, Until: at.Add(time.Hour), Mode: sessioncalendar.Continuous},
		{From: at.Add(time.Hour), Until: at.Add(70 * time.Minute), Mode: sessioncalendar.Halt},
		{From: at.Add(70 * time.Minute), Until: at.Add(93 * time.Minute), Mode: sessioncalendar.Continuous}}
	p.SessionCalendar = calendarFixture(t, r, late)
	result := RunBasket(ind, stocks, p)
	if result.Full.InputError != "" || result.Cash != p.Initial || result.EntryExecution.Filled != 0 || result.SessionCalendar.UnsupportedVolumeWindows == 0 || result.Clock.ReservedCashAtDataEnd != 0 {
		t.Fatal("late reported halt volume funded a partial execution", result.Full.InputError, result.Cash, result.EntryEvents, result.SessionCalendar, result.Clock)
	}
	excludedHaltWindows := 0
	for _, event := range result.SessionCalendar.Events {
		if event.Action == "execution_volume_excluded" && !event.Begin.Before(at.Add(time.Hour)) && !event.Until.After(at.Add(70*time.Minute)) {
			if event.Decision.Basis != sessioncalendar.ExecutionBasis || !event.Decision.KnownAt.Equal(late.KnownAt) {
				t.Fatal("excluded volume lost its retrospective evidence", event)
			}
			excludedHaltWindows++
		}
	}
	if excludedHaltWindows != 10 {
		t.Fatal("halt volume was confused with unrelated closing-auction windows", excludedHaltWindows)
	}
}
