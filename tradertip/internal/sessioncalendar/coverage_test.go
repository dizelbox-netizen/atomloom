package sessioncalendar

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func clockWindow(day string, hour, minute int) ObservationWindow {
	at := calTime(day, hour, minute)
	return ObservationWindow{at, at.Add(time.Minute), at.Add(time.Minute)}
}

func coverageBytes(t *testing.T, windows ...ObservationWindow) []byte {
	t.Helper()
	raw, err := json.Marshal(ObservationWindows{WindowsSchema, "A", windows})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCoverageHandComputedPhasesAndMissingDay(t *testing.T) {
	// Saturday is explicitly declared: no weekday heuristic is permitted.
	c := calFixture(t, calRecord("2026-11-07", 13, 40))
	raw := coverageBytes(t, clockWindow("2026-11-07", 9, 49), clockWindow("2026-11-07", 9, 50),
		clockWindow("2026-11-07", 10, 0), clockWindow("2026-11-07", 13, 39),
		clockWindow("2026-11-07", 13, 40), clockWindow("2026-11-08", 10, 0))
	r, err := AuditCoverage(c, raw)
	if err != nil || r.Windows != 6 || r.DeclaredContinuousAtBegin != 2 || r.DeclaredContinuousAvailable != 2 ||
		r.RevokedByAvailability != 0 || r.SupportedOnlyAtAvailability != 0 || len(r.Days) != 2 ||
		r.Days[0].Windows != 5 || r.Days[0].DeclaredContinuousAtBegin != 2 || r.Days[1].Windows != 1 ||
		r.Days[1].DeclaredContinuousAtBegin != 0 || r.WindowsSHA256 != digest(raw) || r.CalendarID != c.ID() {
		t.Fatalf("unexpected manual totals: %+v, %v", r, err)
	}
	for _, clock := range []string{"from", "availableAt"} {
		want := map[string]int{"calendar_closed": 1, "calendar_mode_unsupported": 2, "calendar_day_unknown": 1, "continuous": 2}
		got := map[string]int{}
		for _, outcome := range r.Outcomes {
			if outcome.Clock == clock {
				got[outcome.Reason] += outcome.Count
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatal(clock, got)
		}
	}
	if r.Status != "DECLARATION_COVERAGE_ONLY" || r.SourceIndependentlyAttested || r.HistoricalCompleteness || r.ExecutionAuthorized || r.ValidatedOOS || r.LiveApproved {
		t.Fatal("coverage became historical/financial authority", r)
	}
	second, err := AuditCoverage(c, raw)
	if err != nil || !reflect.DeepEqual(r, second) {
		t.Fatal("non-deterministic coverage")
	}
}

func TestCoverageKeepsBeginningAndLateKnowledgeSeparate(t *testing.T) {
	r := calRecord("2026-11-02", 18, 40)
	late := r
	late.KnownAt = calTime(r.Day, 11, 1)
	late.Phases = []Phase{{calTime(r.Day, 10, 0), calTime(r.Day, 11, 0), Continuous},
		{calTime(r.Day, 11, 0), calTime(r.Day, 11, 10), Halt}, {calTime(r.Day, 11, 10), calTime(r.Day, 18, 40), Continuous}}
	w := clockWindow(r.Day, 11, 0)
	before, err := AuditCoverage(calFixture(t, r), coverageBytes(t, w))
	if err != nil {
		t.Fatal(err)
	}
	after, err := AuditCoverage(calFixture(t, r, late), coverageBytes(t, w))
	if err != nil || before.DeclaredContinuousAtBegin != 1 || after.DeclaredContinuousAtBegin != 1 ||
		before.DeclaredContinuousAvailable != 1 || after.DeclaredContinuousAvailable != 0 || after.RevokedByAvailability != 1 {
		t.Fatal("future revision leaked into beginning or late halt ignored", before, after, err)
	}
	// Conversely, a calendar first known on completion cannot support admission
	// at the beginning, even though the closed observation can use it.
	r.KnownAt = calTime(r.Day, 11, 1)
	got, err := AuditCoverage(calFixture(t, r), coverageBytes(t, w))
	if err != nil || got.DeclaredContinuousAtBegin != 0 || got.DeclaredContinuousAvailable != 1 || got.SupportedOnlyAtAvailability != 1 {
		t.Fatal("late publication backfilled earlier knowledge", got, err)
	}
}

func TestCoverageBoardHaltAndWholeWindowBoundary(t *testing.T) {
	r := calRecord("2026-11-02", 18, 40)
	board := r
	board.Phases = []Phase{{calTime(r.Day, 10, 0), calTime(r.Day, 12, 0), Continuous}, {calTime(r.Day, 12, 0), calTime(r.Day, 18, 40), Halt}}
	r.Ticker = "A"
	w := clockWindow(r.Day, 11, 59)
	w.Until, w.AvailableAt = w.Until.Add(time.Minute), w.AvailableAt.Add(time.Minute)
	got, err := AuditCoverage(calFixture(t, board, r), coverageBytes(t, w, clockWindow(r.Day, 12, 1)))
	if err != nil || got.DeclaredContinuousAtBegin != 0 || got.DeclaredContinuousAvailable != 0 {
		t.Fatal("stale instrument declaration reopened halted board", got, err)
	}
	for _, row := range got.Outcomes {
		if row.Reason != "calendar_window_crosses_phase" && row.Reason != "calendar_mode_unsupported" {
			t.Fatal(row)
		}
	}
}

func TestCoverageRejectsAmbiguousInputsWithoutPartialReport(t *testing.T) {
	r := calRecord("2026-11-02", 18, 40)
	c := calFixture(t, r)
	w := clockWindow(r.Day, 11, 0)
	valid := coverageBytes(t, w)
	invalid := [][]byte{nil, []byte(`null`), []byte(`{}`), []byte(`{"schema":"session-observation-windows-v1","ticker":"A","windows":[]}`),
		bytes.Replace(valid, []byte(`"ticker":"A"`), []byte(`"ticker":"A","ticker":"B"`), 1),
		bytes.Replace(valid, []byte(`"ticker":"A"`), []byte(`"ticker":"A","executionAuthorized":true`), 1),
		append(append([]byte{}, valid...), valid...), coverageBytes(t, w, w)}
	for _, edit := range []func(*ObservationWindow){
		func(w *ObservationWindow) { w.AvailableAt = w.From },
		func(w *ObservationWindow) { w.Until = w.From },
		func(w *ObservationWindow) { w.From = time.Time{} },
		func(w *ObservationWindow) { w.From = w.From.Add(time.Second) },
		func(w *ObservationWindow) { w.Until = w.Until.Add(time.Nanosecond) },
		func(w *ObservationWindow) { w.Until = w.From.Add(25 * time.Hour); w.AvailableAt = w.Until },
	} {
		copyWindow := w
		edit(&copyWindow)
		invalid = append(invalid, coverageBytes(t, copyWindow))
	}
	for i, raw := range invalid {
		if got, err := AuditCoverage(c, raw); err == nil || !reflect.DeepEqual(got, CoverageReport{}) {
			t.Fatal("invalid input returned partial coverage", i, got, err)
		}
	}
	if _, err := AuditCoverage(nil, valid); err == nil {
		t.Fatal("nil calendar accepted")
	}
}
