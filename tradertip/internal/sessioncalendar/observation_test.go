package sessioncalendar

import "testing"

func TestCalendarObservationClosedAsOfDoesNotAuthorizePastExecution(t *testing.T) {
	r := calRecord("2023-02-28", 18, 40)
	r.KnownAt = calTime(r.Day, 11, 0)
	c := calFixture(t, r)
	begin, end := calTime(r.Day, 10, 0), calTime(r.Day, 10, 5)
	if d := c.ObservationFor("A", begin, end, calTime(r.Day, 10, 30)); d.Allowed || d.Reason != "calendar_not_yet_known" {
		t.Fatal(d)
	}
	asof := calTime(r.Day, 11, 0)
	if d := c.ObservationFor("A", begin, end, asof); !d.Allowed || d.Basis != "closed_window_asof_declaration" {
		t.Fatal(d)
	}
	if d := c.WindowFor("A", begin, end, asof); d.Allowed || d.Reason != "calendar_invalid_window" {
		t.Fatal("observation reopened historical execution", d)
	}
	if d := calFixture(t, calRecord(r.Day, 18, 40)).ObservationFor("A", begin, end, begin); d.Allowed || d.Reason != "calendar_invalid_window" {
		t.Fatal("forming window observed", d)
	}
}

func TestCalendarObservationFutureRevisionAndInstrumentIntersection(t *testing.T) {
	r := calRecord("2023-02-28", 18, 40)
	specific := r
	specific.Ticker = "A"
	specific.KnownAt = calTime(r.Day, 11, 0)
	specific.Phases = []Phase{{From: calTime(r.Day, 10, 0), Until: calTime(r.Day, 18, 40), Mode: Halt}}
	c := calFixture(t, r, specific)
	begin, end := calTime(r.Day, 10, 0), calTime(r.Day, 10, 5)
	if d := c.ObservationFor("A", begin, end, calTime(r.Day, 10, 30)); !d.Allowed {
		t.Fatal("future instrument halt leaked", d)
	}
	if d := c.ObservationFor("A", begin, end, calTime(r.Day, 11, 0)); d.Allowed || d.Mode != Halt {
		t.Fatal(d)
	}
	if d := c.ObservationFor("B", begin, end, calTime(r.Day, 11, 0)); !d.Allowed {
		t.Fatal(d)
	}
}
