package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDecodeSyslog(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(s string) (any, error) {
		return c.Invoke(context.Background(), "logs.decode_syslog@1.0.0", al.Inputs{"text": s}, al.Limits{})
	}
	const a = "<134>1 2028-02-29T23:59:00Z node.invalid bench - READY -  Киров 🚦\tfixtures <literal>  "
	const b = "<132>1 2028-03-01T00:00:00Z - bench 007 - - "
	const cRow = "<191>1 1969-12-31T23:59:59Z - - - - -"
	row := func(stamp string, at, facility, severity int64, host, app, pid, id, msg any) al.Inputs {
		return al.Inputs{"timestamp": stamp, "at": at, "facility": facility, "severity": severity, "host": host, "app": app, "procid": pid, "msgid": id, "message": msg}
	}
	want := []any{
		row("2028-02-29T23:59:00Z", 1835481540, 16, 6, "node.invalid", "bench", nil, "READY", " Киров 🚦\tfixtures <literal>  "),
		row("2028-03-01T00:00:00Z", 1835481600, 16, 4, nil, "bench", "007", nil, ""),
		row("1969-12-31T23:59:59Z", -1, 23, 7, nil, nil, nil, nil, nil),
	}
	for _, s := range []string{a + "\n" + b + "\n" + cRow, a + "\r\n" + b + "\r\n" + cRow + "\r\n"} {
		if v, e := call(s); e != nil || !reflect.DeepEqual(v, want) {
			t.Fatal(v, e, want)
		}
	}
	if v, e := call(""); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatal(v, e)
	}
	if v, e := call("<0>1 1970-01-01T00:00:00Z - - - - -"); e != nil || !reflect.DeepEqual(v, []any{row("1970-01-01T00:00:00Z", 0, 0, 0, nil, nil, nil, nil, nil)}) {
		t.Fatal(v, e)
	}
	for _, bad := range []string{
		"<019>1 1970-01-01T00:00:00Z - - - - -",
		"<+19>1 1970-01-01T00:00:00Z - - - - -",
		"<192>1 1970-01-01T00:00:00Z - - - - -",
		"<34>2 1970-01-01T00:00:00Z - - - - -",
		"<34>1 - - - - - -",
		"<34>1 1970-01-01T00:00:00+00:00 - - - - -",
		"<34>1 1970-01-01T00:00:00.1Z - - - - -",
		"<34>1 1970-01-01T00:00:60Z - - - - -",
		"<34>1 0000-01-01T00:00:00Z - - - - -",
		"<34>1 2027-02-29T23:59:00Z - - - - -",
		"<34>1 1970-01-01T00:00:00Z node.invalid\tbench - - -",
		"<34>1 1970-01-01T00:00:00Z дом - - - -",
		"<34>1 1970-01-01T00:00:00Z - - - - [example]",
		"<34>1 1970-01-01T00:00:00Z - - - - - literal\x00",
		cRow + "\r", a + "\n\n" + cRow, a + "\n" + cRow + "\n\n", strings.Replace(a, "Z node", "Z  node", 1),
	} {
		if v, e := call(bad); v != nil || !al.Is(e, al.Invalid) || strings.Contains(e.Error(), "node.invalid") {
			t.Fatal(v, e)
		}
	}
	for _, oversize := range []string{
		strings.Repeat("x", syslogMaxSource+1),
		a + strings.Repeat("x", syslogMaxLine),
		strings.Replace(a, "bench", strings.Repeat("x", 49), 1),
		strings.Repeat(cRow+"\n", syslogMaxRows+1),
		strings.Repeat(cRow+" "+strings.Repeat("<", 3800)+"\n", 55),
	} {
		if v, e := call(oversize); v != nil || !al.Is(e, al.Limit) {
			t.Fatal(v, e)
		}
	}
	if v, e := decodeSyslog(al.Inputs{"text": a + "\xff"}); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
}
