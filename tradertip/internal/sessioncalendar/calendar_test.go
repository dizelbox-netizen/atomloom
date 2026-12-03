package sessioncalendar

import (
	"encoding/json"
	"reflect"
	"sync"
	"testing"
	"time"
)

func calTime(day string, h, m int) time.Time {
	d, _ := time.ParseInLocation("2006-01-02", day, msk)
	return d.Add(time.Duration(h*60+m) * time.Minute)
}
func calRecord(day string, endH, endM int) Record {
	return Record{Day: day, KnownAt: calTime(day, 0, 0).Add(-time.Hour), PublishedAt: calTime(day, 0, 0).Add(-2 * time.Hour),
		SourceURL: "https://example.test/declared-synthetic-calendar", SourceSHA256: digest([]byte("synthetic calendar fixture")),
		Phases: []Phase{{calTime(day, 9, 50), calTime(day, 10, 0), OpeningAuction},
			{calTime(day, 10, 0), calTime(day, endH, endM), Continuous}, {calTime(day, endH, endM), calTime(day, endH, endM).Add(10 * time.Minute), ClosingAuction}}}
}
func calFixture(t *testing.T, rs ...Record) *Calendar {
	t.Helper()
	raw, e := json.Marshal(Document{Schema, "TQBR", rs})
	if e != nil {
		t.Fatal(e)
	}
	c, e := Parse(raw)
	if e != nil {
		t.Fatal(e)
	}
	return c
}

func TestDeclaredContinuousForIntersectsBothTradingPhases(t *testing.T) {
	const day = "2026-12-03"
	at := func(hour, minute int) time.Time { return calTime(day, hour, minute) }
	board := calRecord(day, 18, 55)
	board.Phases = append(board.Phases, Phase{at(19, 5), at(23, 50), Continuous})
	instrument := calRecord(day, 18, 55)
	instrument.Ticker = "SBER"
	instrument.Phases = append(instrument.Phases, Phase{at(19, 10), at(23, 40), Continuous})
	calendar := calFixture(t, board, instrument)
	phases := calendar.DeclaredContinuousFor("SBER", at(23, 39), at(12, 0))
	if len(phases) != 2 || !phases[1].From.Equal(at(19, 10)) || !phases[1].Until.Equal(at(23, 40)) {
		t.Fatalf("unexpected chart periods: %+v", phases)
	}
	if decision := calendar.WindowFor("SBER", at(19, 10), at(19, 15), at(12, 0)); decision.Allowed {
		t.Fatalf("a planned evening interval was allowed as an execution window: %+v", decision)
	}
}

func TestCalendarHalfOpenPhasesAndBuffers(t *testing.T) {
	c := calFixture(t, calRecord("2022-03-30", 13, 40))
	for _, tc := range []struct {
		h, m, duration int
		ok             bool
		reason         string
	}{
		{9, 49, 1, false, "calendar_closed"}, {9, 50, 1, false, "calendar_mode_unsupported"},
		{10, 0, 1, true, ""}, {13, 39, 1, true, ""}, {13, 39, 2, false, "calendar_window_crosses_phase"},
		{13, 40, 1, false, "calendar_mode_unsupported"}, {13, 50, 1, false, "calendar_closed"},
	} {
		begin := calTime("2022-03-30", tc.h, tc.m)
		d := c.Window(begin, begin.Add(time.Duration(tc.duration)*time.Minute), begin)
		if d.Allowed != tc.ok || d.Reason != tc.reason {
			t.Fatal(tc, d)
		}
	}
	before := calTime("2022-03-30", 13, 9)
	cutoff := before.Add(time.Minute)
	if !c.Entry(before, before.Add(time.Minute), before, 30*time.Minute).Allowed || c.Entry(cutoff, cutoff.Add(time.Minute), cutoff, 30*time.Minute).Reason != "calendar_entry_cutoff" {
		t.Fatal("entry lead boundary")
	}
	if c.ExitDue(calTime("2022-03-30", 13, 34), calTime("2022-03-30", 13, 34), 5*time.Minute) || !c.ExitDue(calTime("2022-03-30", 13, 35), calTime("2022-03-30", 13, 35), 5*time.Minute) {
		t.Fatal("exit lead boundary")
	}
}

func TestCalendarMissingFutureAndClosedDates(t *testing.T) {
	r := calRecord("2022-03-30", 13, 40)
	r.KnownAt = calTime(r.Day, 12, 0)
	c := calFixture(t, r)
	for _, tc := range []struct {
		at     time.Time
		reason string
	}{
		{calTime(r.Day, 11, 0), "calendar_not_yet_known"}, {calTime("2022-03-31", 11, 0), "calendar_day_unknown"},
	} {
		if d := c.Window(tc.at, tc.at.Add(time.Minute), tc.at); d.Allowed || d.Reason != tc.reason {
			t.Fatal(d)
		}
	}
	var absent *Calendar
	at := calTime(r.Day, 11, 0)
	if absent.Window(at, at.Add(time.Minute), at).Allowed || absent.ID() != "" {
		t.Fatal("nil calendar granted access")
	}
	if d := c.Window(at, at.Add(time.Minute), at.Add(24*time.Hour)); d.Allowed || d.Reason != "calendar_invalid_window" {
		t.Fatal("future lookup clock authorized past window", d)
	}
	r.Phases = nil
	r.KnownAt = r.PublishedAt
	if d := calFixture(t, r).Window(at, at.Add(time.Minute), at); d.Allowed || d.Reason != "calendar_closed" {
		t.Fatal("explicit closed day", d)
	}
}

func TestCalendarLateHaltDeniesConfirmationWithoutRetrospectiveAdmission(t *testing.T) {
	r := calRecord("2022-03-30", 18, 40)
	updated := r
	updated.KnownAt = calTime(r.Day, 11, 1)
	updated.Phases = []Phase{{calTime(r.Day, 10, 0), calTime(r.Day, 11, 0), Continuous},
		{calTime(r.Day, 11, 0), calTime(r.Day, 11, 10), Halt}, {calTime(r.Day, 11, 10), calTime(r.Day, 18, 40), Continuous}}
	c := calFixture(t, r, updated)
	at := calTime(r.Day, 11, 0)
	if d := c.Window(at, at.Add(time.Minute), at); !d.Allowed {
		t.Fatal("future halt leaked into admission", d)
	}
	if d := c.Window(at, at.Add(time.Minute), at.Add(time.Minute)); d.Allowed || d.Mode != Halt {
		t.Fatal("late halt ignored at confirmation", d)
	}
	before := calFixture(t, r).Window(at, at.Add(time.Minute), at)
	after := c.Window(at, at.Add(time.Minute), at)
	if before.RecordID != after.RecordID || before.PhaseUntil != after.PhaseUntil {
		t.Fatal("future version altered the active record")
	}
}

func TestCalendarInstrumentHaltsCannotOverrideBoardRestrictions(t *testing.T) {
	r := calRecord("2022-03-30", 18, 40)
	specific := r
	specific.Ticker = "A"
	specific.Phases = []Phase{{calTime(r.Day, 10, 0), calTime(r.Day, 11, 0), Continuous},
		{calTime(r.Day, 11, 0), calTime(r.Day, 11, 10), Halt}, {calTime(r.Day, 11, 10), calTime(r.Day, 18, 40), Continuous}}
	boardHalt := r
	boardHalt.KnownAt = calTime(r.Day, 11, 50)
	boardHalt.Phases = []Phase{{calTime(r.Day, 10, 0), calTime(r.Day, 12, 0), Continuous}, {calTime(r.Day, 12, 0), calTime(r.Day, 18, 40), Halt}}
	c := calFixture(t, r, specific, boardHalt)
	at := calTime(r.Day, 11, 5)
	if c.WindowFor("A", at, at.Add(time.Minute), at).Allowed || !c.WindowFor("B", at, at.Add(time.Minute), at).Allowed {
		t.Fatal("instrument scope lost")
	}
	at = calTime(r.Day, 12, 0)
	if c.WindowFor("A", at, at.Add(time.Minute), at).Allowed || c.WindowFor("B", at, at.Add(time.Minute), at).Allowed {
		t.Fatal("stale instrument record reopened halted board")
	}
}

func TestCalendarUTCAndExplicitWeekendSession(t *testing.T) {
	r := calRecord("2026-11-07", 18, 40) // Explicit Saturday, not a weekday inference.
	c := calFixture(t, r)
	at := calTime(r.Day, 11, 0)
	a := c.Window(at, at.Add(time.Minute), at)
	b := c.Window(at.UTC(), at.Add(time.Minute).UTC(), at.UTC())
	if !a.Allowed || !reflect.DeepEqual(a, b) {
		t.Fatal("time-zone or weekday heuristic overrode declared session", a, b)
	}
}

func TestCalendarCanonicalSerializationIsDetached(t *testing.T) {
	r := calRecord("2022-03-30", 13, 40)
	c := calFixture(t, r)
	first := c.Artifact()
	copyBytes := c.Artifact()
	copyBytes[0] = 'x'
	var out Calendar
	if e := json.Unmarshal(first, &out); e != nil || out.ID() != c.ID() {
		t.Fatal("calendar round trip", e)
	}
	r.KnownAt = r.KnownAt.UTC()
	r.PublishedAt = r.PublishedAt.UTC()
	for i := range r.Phases {
		r.Phases[i].From = r.Phases[i].From.UTC()
		r.Phases[i].Until = r.Phases[i].Until.UTC()
	}
	if calFixture(t, r).ID() != c.ID() || string(c.Artifact()) != string(first) {
		t.Fatal("caller mutation or time-zone spelling changed canonical identity")
	}
}

func TestCalendarRejectsAmbiguousAndMalformedDeclarations(t *testing.T) {
	for _, mutate := range []func(*Document){
		func(d *Document) { d.Board = "OTHER" }, func(d *Document) { d.Records = append(d.Records, d.Records[0]) },
		func(d *Document) { d.Records[0].KnownAt = d.Records[0].PublishedAt.Add(-time.Second) },
		func(d *Document) { d.Records[0].Phases[1].From = d.Records[0].Phases[0].From },
		func(d *Document) { d.Records[0].Phases[1].Mode = "ASSUME_OPEN" },
		func(d *Document) { d.Records[0].SourceSHA256 = "made_up" }, func(d *Document) { d.Records[0].SourceURL = "http://example.test" },
	} {
		d := Document{Schema, "TQBR", []Record{calRecord("2022-03-30", 13, 40)}}
		mutate(&d)
		raw, _ := json.Marshal(d)
		if _, e := Parse(raw); e == nil {
			t.Fatal("invalid declaration accepted", string(raw))
		}
	}
	if _, e := Parse([]byte(`{"Schema":"declared-session-calendar-v1","Schema":"other"}`)); e == nil {
		t.Fatal("duplicate JSON accepted")
	}
}

func TestCalendarConcurrentQueriesRemainPure(t *testing.T) {
	c := calFixture(t, calRecord("2022-03-30", 13, 40))
	at := calTime("2022-03-30", 11, 0)
	want := c.Window(at, at.Add(time.Minute), at)
	var wg sync.WaitGroup
	for n := 0; n < 4; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				if got := c.Window(at, at.Add(time.Minute), at); !reflect.DeepEqual(got, want) {
					t.Error("mutable calendar", got)
				}
			}
		}()
	}
	wg.Wait()
}
