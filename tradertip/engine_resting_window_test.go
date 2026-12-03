package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/intraday"
	"tradertip/internal/strategy"
)

func TestWorkingEntryConfiguredWindow(t *testing.T) {
	e := configuredWindowEngine(EngineConfig{NoEntryFirstMin: 5, LastEntryMinute: 1080})
	for _, status := range []string{statusWorking, statusPartial} {
		t.Run(status, func(t *testing.T) {
			p := PendingOrder{Ticker: "B", IsBuy: true, Shares: 5, OrderID: "fixture", Status: status}
			if status == statusPartial {
				p.Filled = 2
			}
			for _, tc := range []struct {
				at      time.Time
				expired bool
			}{
				{scheduleTestDay(10, 5).Add(-time.Nanosecond), true}, {scheduleTestDay(10, 5), false},
				{scheduleTestDay(18, 0).Add(-time.Nanosecond), false}, {scheduleTestDay(18, 0).UTC(), true},
			} {
				if got := e.workingEntryCancellationReasonLocked(&p, tc.at, nil) != ""; got != tc.expired {
					t.Errorf("remaining entry at %s expired=%t, want %t", tc.at, got, tc.expired)
				}
			}
			e.ledger["B"] = &ledgerPos{qty: -5}
			if e.workingEntryCancellationReasonLocked(&p, scheduleTestDay(18, 0), nil) != "" {
				t.Fatal("buy-to-cover expired")
			}
			delete(e.ledger, "B")
		})
	}
}

func TestIntradayRestingLimitTransport(t *testing.T) {
	at := scheduleTestDay(18, 30)
	e := configuredWindowEngine(EngineConfig{})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	for _, tc := range []struct {
		name  string
		limit float64
		held  int
		deny  bool
	}{
		{"limit entry", 100, 0, true}, {"market entry", 0, 0, false}, {"limit cover", 100, -2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := Action{Ticker: "B", Shares: 1, Price: 100, IsBuy: true}
			parent, stop := context.WithDeadline(context.Background(), at.Add(time.Second))
			defer stop()
			before := at.Add(-time.Nanosecond)
			child, cancel, err := e.submissionContextAt(parent, a, tc.limit, tc.held, nil, before, before)
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			got, _ := child.Deadline()
			want, _ := parent.Deadline()
			if tc.deny {
				want = at
			}
			if !got.Equal(want) {
				t.Errorf("deadline %v, want %v", got, want)
			}
			_, cleanup, err := e.submissionContextAt(parent, a, tc.limit, tc.held, nil, before, at)
			if cleanup != nil {
				cleanup()
			}
			if (err != nil) != tc.deny || err != nil && !strings.Contains(err.Error(), "18:30") {
				t.Errorf("at cutoff: %v", err)
			}
		})
	}
}

func TestIntradayRestingLimitDisplay(t *testing.T) {
	e := configuredWindowEngine(EngineConfig{})
	e.SetIntraday(intraday.New(intraday.DefaultConfig()))
	at := scheduleTestDay(18, 30)
	q := Quote{Ticker: "B", Signal: strategy.Buy, Price: 100, BuyLimit: 100}
	if info := tradeStatusObserved(e, true, cycleObservation{}, at); !strings.Contains(info, "18:30") {
		t.Fatal(info)
	}
	_, gates := prepEntryReason(&q, 10000, e, at, trendBreadth{}, nil, true, nil)
	for _, g := range gates {
		if g.Name == "лимитный вход" && strings.Contains(g.Detail, "18:30") {
			return
		}
	}
	t.Fatal("preparation missing limit deadline", gates)
}

func TestReviewedEveningSessionAllowsRestingEntriesUntilRobotCutoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.json")
	board := scheduleTestRecord("", scheduleTestDay(23, 50))
	board.Phases[0].From = scheduleTestDay(19, 1)
	instrument := board
	instrument.Ticker = "B"
	scheduleTestPublish(t, path, scheduleTestDay(19, 3), scheduleTestDay(23, 50), board, instrument)
	for _, lead := range []time.Duration{30 * time.Minute, 20 * time.Minute} {
		t.Run(lead.String(), func(t *testing.T) {
			cfg := intraday.DefaultConfig()
			cfg.EntryCutoff = lead
			cutoff := intraday.DefaultCloseMinutes - int(lead/time.Minute)
			e := configuredWindowEngine(EngineConfig{LastEntryMinute: cutoff})
			e.SetIntraday(intraday.New(cfg))
			e.sessionSchedule = newRuntimeSessionSchedule(path)
			e.sessionSchedule.refreshAt(scheduleTestDay(19, 4))
			entry := &PendingOrder{Ticker: "B", IsBuy: true, Shares: 5, OrderID: "fixture", Status: statusWorking}
			end := scheduleTestDay(cutoff/60, cutoff%60)
			for _, tc := range []struct {
				at    time.Time
				allow bool
			}{
				{scheduleTestDay(18, 59), false},
				{scheduleTestDay(19, 5), true},
				{scheduleTestDay(22, 20), lead == 20*time.Minute},
				{end.Add(-time.Nanosecond), true},
				{end, false},
			} {
				err := e.checkEntryTimeWithClock("B", true, func() time.Time { return tc.at })
				if (err == nil) != tc.allow || (e.workingEntryCancellationReasonLocked(entry, tc.at, nil) == "") != tc.allow {
					t.Errorf("%s allow=%v, error=%v", tc.at, tc.allow, err)
				}
			}
			if err := e.checkEntryTimeWithClock("C", true, func() time.Time { return scheduleTestDay(19, 5) }); err == nil {
				t.Fatal("unverified instrument admitted")
			}
			if w := e.sessionDecision("B", scheduleTestDay(22, 25)); !w.ProfitExit || w.HardExit || w.EntryAllowed {
				t.Fatal(w)
			}
			if w := e.sessionDecision("B", scheduleTestDay(22, 40)); !w.ProfitExit || !w.HardExit || w.EntryAllowed {
				t.Fatal(w)
			}
			before := end.Add(-time.Second)
			parent, stop := context.WithDeadline(context.Background(), end.Add(time.Second))
			defer stop()
			child, cancel, err := e.submissionContextAt(parent, Action{Ticker: "B", Shares: 1, Price: 100, IsBuy: true}, 100, 0, nil, before, before)
			if err != nil {
				t.Fatal(err)
			}
			defer cancel()
			if deadline, ok := child.Deadline(); !ok || !deadline.Equal(end) {
				t.Fatalf("submission deadline %v, want %v", deadline, end)
			}
		})
	}
}

func TestWorkingEntryWindowReconcilesLatePartialFill(t *testing.T) {
	fee := .5
	b := &urgentExitBroker{final: map[string]broker.OrderState{"bx-entry": {FilledShares: 5, Price: 100, Commission: &fee}}}
	e := recoveryEngine(t, "", b, nil)
	e.cfg.LastEntryMinute = 1080
	e.ledger["A"] = &ledgerPos{qty: 2, opened: 2, avg: 100, commission: .2}
	addWorking(e, "entry", "A", true, 7, 100)
	addWorking(e, "protect", "A", false, 2, 110)
	p := e.pending[0]
	p.Status, p.Filled, p.FilledNotional, p.FilledCommission, p.FeeSource = statusPartial, 2, 200, .2, "broker"
	e.pending[1].Protect = true
	at := scheduleTestDay(18, 0)
	for i := 0; i < 2; i++ {
		changed, err := e.expireWorking(context.Background(), at)
		if err != nil || changed != (i == 0) {
			t.Fatal(changed, err)
		}
	}
	l := e.ledger["A"]
	if b.cancels != 1 || !b.canceled["bx-entry"] || len(e.pending) != 1 || !e.pending[0].Protect || l.qty != 5 || l.avg != 100 || l.commission != .5 {
		t.Fatalf("cancels=%d qty=%d avg=%v commission=%v pending=%d", b.cancels, l.qty, l.avg, l.commission, len(e.pending))
	}
}

func TestWorkingEntryFromInterruptedCandleReconcilesLatePartialFill(t *testing.T) {
	fee := .5
	b := &urgentExitBroker{final: map[string]broker.OrderState{"bx-entry": {FilledShares: 5, Price: 100, Commission: &fee}}}
	e := recoveryEngine(t, "", b, nil)
	path := filepath.Join(t.TempDir(), "current.json")
	end := scheduleTestDay(19, 0)
	board := scheduleTestRecord("", end)
	board.Phases[0].From = scheduleTestDay(14, 1)
	instrument := board
	instrument.Ticker = "SBER"
	scheduleTestPublish(t, path, scheduleTestDay(14, 2), end, board, instrument)
	e.sessionSchedule = newRuntimeSessionSchedule(path)
	e.sessionSchedule.refreshAt(scheduleTestDay(14, 3))

	const ticker = "SBER"
	at := scheduleTestDay(14, 6)
	action := sandboxConfirmationAction(t, at.Add(-time.Second), sandboxConfirmationQuote(at.Add(-time.Second), scheduleTestDay(14, 0)))
	e.ledger[ticker] = &ledgerPos{qty: 2, opened: 2, avg: 100, commission: .2}
	addWorking(e, "entry", ticker, true, 7, 100)
	addWorking(e, "protect", ticker, false, 2, 110)
	p := e.pending[0]
	p.Status, p.Filled, p.FilledNotional, p.FilledCommission, p.FeeSource = statusPartial, 2, 200, .2, "broker"
	p.EntryDecision = action.EntryDecision
	e.pending[1].Protect = true

	for i := 0; i < 2; i++ {
		changed, err := e.expireWorking(context.Background(), at)
		if err != nil || changed != (i == 0) {
			t.Fatal(changed, err)
		}
	}
	l := e.ledger[ticker]
	if b.cancels != 1 || !b.canceled["bx-entry"] || len(e.pending) != 1 || !e.pending[0].Protect ||
		l.qty != 5 || l.avg != 100 || l.commission != fee {
		t.Fatalf("cancels=%d qty=%d avg=%v commission=%v pending=%d", b.cancels, l.qty, l.avg, l.commission, len(e.pending))
	}
}
