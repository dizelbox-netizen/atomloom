package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCalendarICSEncode(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	ctx := context.Background()
	call := func(stamp string, events []any) (any, error) {
		return c.Invoke(ctx, "calendar.encode_ics@1.0.0", al.Inputs{"events": events, "dtstamp": stamp}, al.Limits{})
	}
	makeEvent := func(uid, kind, a, b, s string) al.Inputs {
		return al.Inputs{"uid": uid, "kind": kind, "start": a, "end": b, "summary": s}
	}
	const stamp = "2028-02-28T01:02:03Z"
	long := strings.Repeat("x", 65) + "🚦Киров"
	a := makeEvent("all,day;label\\@fixture.invalid", "all_day", "2028-02-29", "2028-03-01", long+"\n	literal & < >")
	b := makeEvent("timed@fixture.invalid", "utc", "2028-02-29T23:59:00Z", "2028-03-01T00:01:00Z", "")
	v, e := call(stamp, []any{a, b})
	if e != nil {
		t.Fatal(e)
	}
	encoded := v.(string)
	want := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//AtomLoom//Local Calendar//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:all\\,day\\;label\\\\@fixture.invalid\r\nDTSTAMP:20280228T010203Z\r\n" +
		"DTSTART;VALUE=DATE:20280229\r\nDTEND;VALUE=DATE:20280301\r\nSUMMARY:" + strings.Repeat("x", 65) + "\r\n 🚦Киров\\n\tliteral & < >\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:timed@fixture.invalid\r\nDTSTAMP:20280228T010203Z\r\nDTSTART:20280229T235900Z\r\nDTEND:20280301T000100Z\r\nSUMMARY:\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	if encoded != want {
		t.Fatalf("unexpected wire %q; want %q", encoded, want)
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(encoded, "\r\n"), "\r\n") {
		if len(line) > 75 || !utf8.ValidString(line) {
			t.Fatal(line)
		}
	}
	got, e := c.Invoke(ctx, "calendar.decode_ics@1.0.0", al.Inputs{"text": encoded}, al.Limits{})
	if e != nil || !reflect.DeepEqual(got, []any{a, b}) {
		t.Fatal(got, e)
	}
	if v, e := call(stamp, []any{}); e != nil || v != icsCalendarHeader+icsCalendarFooter {
		t.Fatal(v, e)
	}
	for _, bad := range []string{"2028-02-28T01:02:03+00:00", "2028-02-28T01:02:03.0Z", "2028-02-28T01:02:60Z", "0000-02-28T01:02:03Z"} {
		if v, e := call(bad, []any{}); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	for _, bad := range []al.Inputs{
		makeEvent("bad", "all_day", "2027-02-29", "2027-03-01", ""),
		makeEvent("bad", "utc", "2028-02-29", "2028-03-01", ""),
		makeEvent("bad", "all_day", "2028-03-01", "2028-03-01", ""),
		makeEvent("", "all_day", "2028-02-29", "2028-03-01", ""),
		makeEvent("has\nnewline", "all_day", "2028-02-29", "2028-03-01", ""),
		makeEvent("bad", "all_day", "2028-02-29", "2028-03-01", "would\r\nchange"),
		al.Inputs{"uid": "bad", "kind": "all_day", "start": "2028-02-29", "end": "2028-03-01", "summary": "", "extra": true},
	} {
		if v, e := call(stamp, []any{bad}); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	if v, e := call(stamp, []any{a, a}); v != nil || !al.Is(e, al.Conflict) {
		t.Fatal(v, e)
	}
	if v, e := call(stamp, []any{makeEvent("big", "all_day", "2028-02-29", "2028-03-01", strings.Repeat(",", 4096))}); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	for _, capFixture := range []struct {
		quantity int
		text     string
	}{
		{40, strings.Repeat("x", 8000)}, // physical text cap
		{24, strings.Repeat("&", 8000)}, // JSON reimport expansion cap
	} {
		rows := make([]any, capFixture.quantity)
		for j := range rows {
			rows[j] = makeEvent(fmt.Sprintf("event-%d", j), "all_day", "2028-02-29", "2028-03-01", capFixture.text)
		}
		if v, e := call(stamp, rows); v != nil || !al.Is(e, al.Limit) {
			t.Fatal(v, e)
		}
	}
}
