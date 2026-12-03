package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/risk"
)

func TestDayLossClockPreventsRollbackReset(t *testing.T) {
	e := &Engine{cfg: EngineConfig{MaxDailyLosers: 2}}
	day := time.Date(2026, 11, 18, 0, 0, 0, 0, risk.MSK)
	e.dayLosers, e.dayLosersDay = 2, day.Format("2006-01-02")
	if !e.dayLosersExceeded(day.Add(-time.Nanosecond)) {
		t.Error("clock rollback opened new entries")
	}
	if !e.dayLosersExceeded(day) || e.dayLosers != 2 {
		t.Error("rollback erased losses from the recorded day")
	}
	if e.dayLosersExceeded(day.AddDate(0, 0, 1)) {
		t.Error("genuine next day stayed blocked by the prior threshold")
	}
	if !e.dayLosersExceeded(day) {
		t.Error("checking the next day erased the recorded threshold")
	}
}

func TestDayLossClockAtFinalSubmissionAndReduction(t *testing.T) {
	b := &fakeBroker{}
	e := recoveryEngine(t, filepath.Join(t.TempDir(), "engine.json"), b, nil)
	e.cfg.MaxDailyLosers = 2
	e.dayLosers, e.dayLosersDay = 2, time.Now().In(risk.MSK).AddDate(0, 0, 1).Format("2006-01-02")
	err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}, nil)
	if err == nil || !strings.Contains(err.Error(), "daily losing-trade limit") || b.buys != 0 || e.entryAttempts != 0 {
		t.Errorf("entry passed a non-current loss counter: %v, calls=%d, attempts=%d", err, b.buys, e.entryAttempts)
	}
	e.ledger["B"] = &ledgerPos{qty: 2, opened: 2, avg: 100}
	if err := e.place(context.Background(), Action{Ticker: "B", Shares: 1, Price: 100}, nil); err != nil || b.sells != 1 {
		t.Fatalf("loss gate blocked an independently safe reduction: %v, calls=%d", err, b.sells)
	}
}

func TestDayLossClockKeepsLatestLossOnLateCloseAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.cfg.MaxDailyLosers, e.cfg.AfterLossCooldown = 1, time.Hour
	now := time.Now().In(risk.MSK)
	earlier := now.AddDate(0, 0, -1)
	for _, at := range []time.Time{now, earlier} {
		e.applyFill("A", true, 10, 100, 0, "entry", "", nil, at, false)
		e.applyFill("A", false, 10, 90, 0, "loss", "", nil, at, true)
	}

	r := recoveryEngine(t, path, &fakeBroker{}, nil)
	r.cfg.MaxDailyLosers = 1
	r.RestoreState()
	if r.dayLosers != 1 || r.dayLosersDay != now.Format("2006-01-02") || !r.dayLosersExceeded(now) {
		t.Error("late fill erased the saved threshold", r.dayLosers, r.dayLosersDay)
	}
	if r.ledger["A"] == nil || r.ledger["A"].qty != 0 || !r.lastLoss["A"].Equal(now) {
		t.Error("late fill lost the position reduction or rewound the latest loss")
	}
	if !strings.Contains(r.accountingIssues["*"], "losing-trade counter") {
		t.Errorf("late losing close has no preserved hold: %v", r.accountingIssues)
	}
}

func TestDayLossClockRejectsMalformedRetainedLossCounter(t *testing.T) {
	for _, state := range []engineStateJSON{{DayLosers: 1}, {DayLosers: 1, DayLosersDay: "2026-02-30"}, {DayLosers: -1, DayLosersDay: "2026-11-18"}} {
		path := filepath.Join(t.TempDir(), "engine.json")
		if err := SaveEngineState(path, state); err != nil {
			t.Fatal(err)
		}
		e := recoveryEngine(t, path, &fakeBroker{}, nil)
		e.cfg.MaxDailyLosers = 2
		e.RestoreState()
		if !strings.Contains(e.accountingIssues["*"], "daily losing-trade checkpoint") {
			t.Errorf("unusable counter failed to hold entries: count=%d date=%q holds=%v", state.DayLosers, state.DayLosersDay, e.accountingIssues)
		}
	}
}

func TestDayLossClockReadOnlyStatusUsesSameGate(t *testing.T) {
	d := statusFixture()
	e := d.eng
	e.cfg.MaxDailyLosers = 2
	now := time.Now().In(risk.MSK)
	for _, tc := range []struct {
		offset int
		code   string
	}{
		{1, "DAILY_LOSS_CLOCK_BEFORE_HISTORY"},
		{0, "DAILY_LOSING_TRADES_LIMIT"},
		{-1, ""},
	} {
		day := now.AddDate(0, 0, tc.offset).Format(time.DateOnly)
		e.dayLosersDay, e.dayLosers = day, 2
		view := d.executionStatus()
		found := ""
		for _, restriction := range view.Restrictions {
			if restriction.Scope == "*" && strings.HasPrefix(restriction.Code, "DAILY_LOS") {
				found = restriction.Code
			}
		}
		if found != tc.code || e.dayLosersExceeded(view.At) != (tc.code != "") ||
			e.dayLosersDay != day || e.dayLosers != 2 {
			t.Errorf("day offset %d: got restriction %q, expected %q", tc.offset, found, tc.code)
		}
	}
}
