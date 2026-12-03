package sessioncalendar

import (
	"testing"
	"time"
)

func TestExecutionCalendarKeepsLateMarketFactsOutOfSignalKnowledge(t *testing.T) {
	r := calRecord("2024-02-13", 18, 40)
	late := r
	late.KnownAt = calTime(r.Day, 15, 26)
	late.Phases = []Phase{{calTime(r.Day, 10, 0), calTime(r.Day, 13, 58), Continuous},
		{calTime(r.Day, 13, 58), calTime(r.Day, 15, 45), Unknown},
		{calTime(r.Day, 15, 45), calTime(r.Day, 18, 40), Continuous}}
	c := calFixture(t, r, late)
	at := calTime(r.Day, 13, 58)
	before := c.WindowFor("SBER", at, at.Add(time.Minute), at)
	if !before.Allowed || !before.KnownAt.Equal(r.KnownAt) || before.Basis != "" {
		t.Fatal("future market fact leaked into causal admission", before)
	}
	physical := c.ExecutionWindowFor("SBER", at, at.Add(time.Minute))
	if physical.Allowed || physical.Mode != Unknown || physical.Basis != ExecutionBasis || !physical.KnownAt.Equal(late.KnownAt) {
		t.Fatal("partial halt-boundary candle certified an execution", physical)
	}
	after := c.WindowFor("SBER", at, at.Add(time.Minute), at)
	if before != after {
		t.Fatal("physical query changed causal knowledge")
	}
	resume := calTime(r.Day, 15, 45)
	if d := c.ExecutionWindowFor("SBER", resume, resume.Add(time.Minute)); !d.Allowed || d.Mode != Continuous {
		t.Fatal("declared resumed window unavailable", d)
	}
}

func TestExecutionCalendarIntersectsBoardAndInstrumentConstraints(t *testing.T) {
	r := calRecord("2024-02-13", 18, 40)
	specific := r
	specific.Ticker = "SBER"
	specific.KnownAt = calTime(r.Day, 17, 0)
	board := r
	board.KnownAt = calTime(r.Day, 16, 0)
	board.Phases = []Phase{{calTime(r.Day, 10, 0), calTime(r.Day, 13, 58), Continuous},
		{calTime(r.Day, 13, 58), calTime(r.Day, 18, 40), Halt}}
	c := calFixture(t, r, specific, board)
	at := calTime(r.Day, 14, 0)
	if d := c.ExecutionWindowFor("SBER", at, at.Add(time.Minute)); d.Allowed || d.Mode != Halt {
		t.Fatal("instrument reference reopened halted board", d)
	}
	specific.Phases = []Phase{{calTime(r.Day, 10, 0), calTime(r.Day, 18, 40), Halt}}
	c = calFixture(t, r, specific)
	if c.ExecutionWindowFor("SBER", at, at.Add(time.Minute)).Allowed || !c.ExecutionWindowFor("GAZP", at, at.Add(time.Minute)).Allowed {
		t.Fatal("instrument restriction scope lost")
	}
}

func TestExecutionCalendarRejectsUnsupportedUnknownAndCrossingWindows(t *testing.T) {
	r := calRecord("2024-11-07", 18, 40)
	r.Phases = []Phase{{calTime(r.Day, 12, 0), calTime(r.Day, 12, 10), OpeningAuction},
		{calTime(r.Day, 12, 10), calTime(r.Day, 18, 40), Continuous}}
	c := calFixture(t, r)
	for _, at := range []time.Time{calTime(r.Day, 11, 59), calTime(r.Day, 12, 9), calTime("2024-11-08", 12, 10), {}} {
		if c.ExecutionWindowFor("SBER", at, at.Add(time.Minute)).Allowed {
			t.Fatal("unsupported window allowed", at)
		}
	}
	at := calTime(r.Day, 18, 39)
	if !c.ExecutionWindowFor("SBER", at, at.Add(time.Minute)).Allowed || c.ExecutionWindowFor("SBER", at, at.Add(2*time.Minute)).Allowed {
		t.Fatal("half-open physical phase boundary lost")
	}
	var missing *Calendar
	if missing.ExecutionWindowFor("SBER", at, at.Add(time.Minute)).Allowed {
		t.Fatal("nil calendar authorized physical execution")
	}
}
