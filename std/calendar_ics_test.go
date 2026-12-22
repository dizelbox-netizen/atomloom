package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCalendarICS(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(s string) (any, error) {
		return c.Invoke(context.Background(), "calendar.decode_ics@1.0.0", al.Inputs{"text": s}, al.Limits{})
	}
	const head = "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//Synthetic Fixture//Calendar//EN\nCALSCALE:GREGORIAN\n"
	const tail = "END:VCALENDAR"
	const all = "BEGIN:VEVENT\nUID:all-day@fixture.invalid\nDTSTAMP:20280101T000000Z\nDTSTART;VALUE=DATE:20280229\nDTEND;VALUE=DATE:20280301\nSUMMARY:Киров\\, склад\n \t🚦 \\nвторая\\; линия\\\\\nEND:VEVENT\n"
	const timed = "BEGIN:VEVENT\nUID:timed@fixture.invalid\nDTSTAMP:20280101T000000Z\nDTSTART:20280229T235900Z\nDTEND:20280301T000100Z\nEND:VEVENT\n"
	want := []any{
		al.Inputs{"uid": "all-day@fixture.invalid", "kind": "all_day", "start": "2028-02-29", "end": "2028-03-01", "summary": "Киров, склад\t🚦 \nвторая; линия\\"},
		al.Inputs{"uid": "timed@fixture.invalid", "kind": "utc", "start": "2028-02-29T23:59:00Z", "end": "2028-03-01T00:01:00Z", "summary": ""},
	}
	for _, source := range []string{head + all + timed + tail, strings.ReplaceAll(head+all+timed+tail+"\n", "\n", "\r\n")} {
		got, e := call(source)
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(got, e, want)
		}
	}
	if v, e := call(head + tail); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatal(v, e)
	}
	for _, s := range []string{
		" " + head + tail, head + tail + "\r", head + tail + "\n\n",
		strings.Replace(head, "VERSION:2.0", "VERSION:2.0\nVERSION:2.0", 1) + all + tail,
		strings.Replace(head, "CALSCALE", "METHOD", 1) + timed + tail,
		head + strings.Replace(all, "20280229", "20270229", 1) + tail,
		head + strings.Replace(all, "20280301", "20280229", 1) + tail,
		head + strings.Replace(all, "DTEND;VALUE=DATE:20280301", "DTEND:20280301T010000Z", 1) + tail,
		head + strings.Replace(timed, "DTEND:20280301T000100Z\n", "", 1) + tail,
		head + strings.Replace(timed, "20280229T235900Z", "20280229T235960Z", 1) + tail,
		head + strings.Replace(timed, "20280229T235900Z", "20280229T235900+0300", 1) + tail,
		head + strings.Replace(timed, "20280229T235900Z", "20280229T235900.1Z", 1) + tail,
		head + strings.Replace(timed, "20280229T235900Z", "00000229T235900Z", 1) + tail,
		head + strings.Replace(timed, "DTSTART:", "DTSTART;TZID=Europe/Moscow:", 1) + tail,
		head + strings.Replace(all, "DTSTART;VALUE=DATE:", "DTSTART;VALUE=DATE;VALUE=DATE:", 1) + tail,
		head + strings.Replace(timed, "DTEND:20280301T000100Z", "DTEND:20280301T000100Z\nDTEND:20280301T000200Z", 1) + tail,
		head + strings.Replace(timed, "END:VEVENT\n", "RRULE:FREQ=DAILY\nEND:VEVENT\n", 1) + tail,
		head + strings.Replace(timed, "END:VEVENT\n", "ATTACH:https://example.invalid/fixture\nEND:VEVENT\n", 1) + tail,
		head + strings.Replace(timed, "END:VEVENT\n", "URL:https://example.invalid/fixture\nEND:VEVENT\n", 1) + tail,
		head + strings.Replace(timed, "END:VEVENT\n", "BEGIN:VALARM\nEND:VALARM\nEND:VEVENT\n", 1) + tail,
		head + strings.Replace(timed, "END:VEVENT\n", "COMMENT:no\nEND:VEVENT\n", 1) + tail,
		head + strings.Replace(timed, "END:VEVENT\n", "SUMMARY:bad\\q\nEND:VEVENT\n", 1) + tail,
		head + strings.Replace(timed, "END:VEVENT\n", "SUMMARY:bad\rCR\nEND:VEVENT\n", 1) + tail,
		head + strings.Replace(timed, "END:VEVENT\n", "SUMMARY:bad\x00control\nEND:VEVENT\n", 1) + tail,
	} {
		if v, e := call(s); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e, s)
		}
	}
	if v, e := call(head + timed + timed + tail); v != nil || !al.Is(e, al.Conflict) {
		t.Fatal(v, e)
	}
	foldOver := strings.Replace(timed, "END:VEVENT\n", "SUMMARY:"+strings.Repeat("x", icsMaxLine/2)+"\n "+strings.Repeat("y", icsMaxLine/2)+"\nEND:VEVENT\n", 1)
	if v, e := call(head + foldOver + tail); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	if v, e := call(strings.Repeat("x", icsMaxSource+1)); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	var many strings.Builder
	many.WriteString(head)
	for j := 0; j <= icsMaxEvents; j++ {
		many.WriteString(strings.Replace(timed, "timed@", fmt.Sprintf("timed-%d@", j), 1))
	}
	many.WriteString(tail)
	if v, e := call(many.String()); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	// Verify invalid UTF-8 at the handler boundary (the public typed string may
	// normalize or reject it already before dispatch).
	if v, e := decodeCalendarICS(al.Inputs{"text": head + "\xff" + tail}); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
}
