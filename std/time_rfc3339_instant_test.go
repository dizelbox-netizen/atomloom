package std

import (
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestExactRFC3339Instant(t *testing.T) {
	const name = "time.decode_rfc3339_instant@1.0.0"
	c := al.Compiler{Atoms: Registry().Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 ||
		spec.Output != al.Object || !reflect.DeepEqual(spec.Inputs, al.Ports{"text": al.String}) {
		t.Fatal("unexpected instant descriptor")
	}
	for _, tc := range []struct {
		raw, utc  string
		sec, nano int64
	}{
		{"1970-01-01T00:00:00Z", "1970-01-01T00:00:00Z", 0, 0},
		{"1970-01-01T00:00:00.000000000+00:00", "1970-01-01T00:00:00Z", 0, 0},
		{"1970-01-01T00:00:00.000000001Z", "1970-01-01T00:00:00.000000001Z", 0, 1},
		{"1969-12-31T23:59:59.5Z", "1969-12-31T23:59:59.5Z", -1, 500000000},
		{"1969-12-31T23:59:59.999999999Z", "1969-12-31T23:59:59.999999999Z", -1, 999999999},
		{"1970-01-01T00:45:00.123456789+00:45", "1970-01-01T00:00:00.123456789Z", 0, 123456789},
		{"1969-12-31T19:00:00.1-05:00", "1970-01-01T00:00:00.1Z", 0, 100000000},
		{"1969-12-31T00:01:00-23:59", "1970-01-01T00:00:00Z", 0, 0},
		{"0001-01-01T00:00:00Z", "0001-01-01T00:00:00Z", -62135596800, 0},
		{"9999-12-31T23:59:59.999999999Z", "9999-12-31T23:59:59.999999999Z", 253402300799, 999999999},
	} {
		got, err := c.Invoke(t.Context(), name, al.Inputs{"text": tc.raw}, al.Limits{})
		want := al.Inputs{"seconds": tc.sec, "nanoseconds": tc.nano, "utc": tc.utc}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: received %#v %v; want %#v", tc.raw, got, err, want)
		}
	}
	refuse := func(raw string, code al.Code) {
		t.Helper()
		got, err := c.Invoke(t.Context(), name, al.Inputs{"text": raw}, al.Limits{})
		if got != nil || !al.Is(err, code) || strings.Contains(err.Error(), "private-marker") {
			t.Fatalf("expected redacted %s, got %#v %v", code, got, err)
		}
	}
	for _, raw := range []string{
		"", "private-marker", "1969-12-31T23:59:59z", "1969-12-31t23:59:59Z", "1969-12-31 23:59:59Z",
		"1969-12-31T23:59:59Z\n", "1970-01-01T00:00:00-00:00", "1970-01-01T00:00:00+24:00",
		"1970-01-01T00:00:00+00:60", "1970-01-01T00:00:00+0100", "1970-01-01T00:00:00.1",
		"1970-01-01T00:00:00,1Z", "1970-01-01T00:00:00.Z", "1970-01-01T00:00:00.1234567890Z",
		"1970-01-01T24:00:00Z", "2016-12-31T23:59:60Z", "1900-02-29T01:00:00Z",
		"0000-12-31T23:59:59-01:00", "0001-01-01T00:00:00+00:01", "9999-12-31T23:59:59-00:01",
	} {
		refuse(raw, al.Invalid)
	}
	refuse("1970-01-01T00:00:00.1234567890+00:00", al.Limit)
}
