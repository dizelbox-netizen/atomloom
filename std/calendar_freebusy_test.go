package std

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedICSFreeBusy(t *testing.T) {
	const name = "calendar.decode_ics_freebusy@1.0.0"
	const tail = "\nEND:VFREEBUSY\nEND:VCALENDAR"
	const p = "19700101T000100Z/19700101T000200Z"
	prefix := "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:Invented Calendar\nCALSCALE:GREGORIAN\nBEGIN:VFREEBUSY\nUID:not-for-output\nDTSTAMP:19700101T000000Z"
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 ||
		spec.Output != al.Records || !reflect.DeepEqual(spec.Inputs, al.Ports{"text": al.String}) {
		t.Fatal("unexpected freebusy descriptor")
	}
	input := prefix + "\nDTSTART:19700101T000100Z\nDTEND:19700101T000500Z\nFREEBUSY:" + p +
		",\n 19700101T000400Z/19700101T000500Z\nFREEBUSY;FBTYPE=BUSY-TENTATIVE:19700101T000200Z/19700101T000400Z" +
		"\nFREEBUSY;FBTYPE=BUSY-UNAVAILABLE:" + p + tail
	want := []any{busyRecord(60, 120, "busy"), busyRecord(240, 300, "busy"),
		busyRecord(120, 240, "busy_tentative"), busyRecord(60, 120, "busy_unavailable")}
	for _, tc := range []struct {
		source string
		want   []any
	}{
		{strings.ReplaceAll(input, "\n", "\r\n") + "\r\n", want},
		{prefix + tail, []any{}},
		{prefix + "\nFREEBUSY;FBTYPE=BUSY:" + p + tail, []any{busyRecord(60, 120, "busy")}},
		{prefix + "\nFREEBUSY:" + strings.Repeat(p+",", 127) + p + tail, func() []any {
			rows := make([]any, 128)
			for i := range rows {
				rows[i] = busyRecord(60, 120, "busy")
			}
			return rows
		}()},
	} {
		got, err := c.Invoke(t.Context(), name, al.Inputs{"text": tc.source}, al.Limits{})
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("unexpected result %v", err)
		}
	}
	check := func(src string, code al.Code) {
		t.Helper()
		got, err := c.Invoke(t.Context(), name, al.Inputs{"text": src}, al.Limits{})
		var refusal *al.Error
		if got != nil || !errors.As(err, &refusal) || refusal.Code != code || strings.Contains(err.Error(), "not-for-output") {
			t.Fatalf("expected atomic %s; received %v", code, err)
		}
	}
	for _, field := range []string{
		"ATTENDEE:mailto:not-for-output@example.test", "ORGANIZER:mailto:not-for-output@example.test",
		"CONTACT:not-for-output", "URL:https://example.test", "COMMENT:ignored?", "X-EXTENSION:hidden",
		"FREEBUSY;FBTYPE=FREE:" + p, "FREEBUSY;FBTYPE=X-BUSY:" + p, "FREEBUSY;VALUE=PERIOD:" + p,
		"FREEBUSY:" + p + ",", "FREEBUSY:19700101T000100Z/PT1M", "FREEBUSY:19700101T000100/19700101T000200",
		"FREEBUSY:19700101T000100Z/19700101T000100Z", "FREEBUSY:20260229T000100Z/20260301T000100Z",
		"FREEBUSY:19700101T000160Z/19700101T000200Z",
		"DTSTART:19700101T000100Z", "DTEND:19700101T000200Z",
		"DTSTART:19700101T000300Z\nDTEND:19700101T000400Z\nFREEBUSY:" + p,
		"DTSTART:19700101T000300Z\nDTEND:19700101T000300Z",
		"DTSTART:19700101T000100Z\nDTSTART:19700101T000100Z\nDTEND:19700101T000300Z",
		"DTSTAMP:19700101T000100Z", "UID:second",
	} {
		check(prefix+"\n"+field+tail, al.Invalid)
	}
	check(strings.ReplaceAll(prefix+tail, "VFREEBUSY", "VEVENT"), al.Invalid)
	check(strings.ReplaceAll(prefix+tail, "\nUID:not-for-output", ""), al.Invalid)
	check(strings.ReplaceAll(prefix+tail, "\nDTSTAMP:19700101T000000Z", ""), al.Invalid)
	check(prefix+"\nFREEBUSY:"+strings.Repeat(p+",", 128)+p+tail, al.Limit)
	check(prefix+"\nUID:"+strings.Repeat("x", 8192)+tail, al.Limit)
	check(strings.ReplaceAll(prefix, "not-for-output", strings.Repeat("x", 257))+tail, al.Limit)
	check(strings.Repeat("x", 65537), al.Limit)
}

func busyRecord(start, end int64, kind string) any {
	return al.Inputs{"start": start, "end": end, "kind": kind}
}
