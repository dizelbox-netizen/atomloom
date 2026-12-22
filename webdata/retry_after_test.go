package webdata

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedRetryAfter(t *testing.T) {
	r := new(al.Registry)
	if err := registerRetryAfter(r); err != nil {
		t.Fatal(err)
	}
	const name = "http.decode_retry_after@1.0.0"
	c := al.Compiler{Atoms: r.Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 || spec.Output != al.Object ||
		!reflect.DeepEqual(spec.Inputs, al.Ports{"values": al.Array, "reference_unix": al.Int}) {
		t.Fatal("unexpected Retry-After descriptor")
	}
	const future = "Fri, 31 Dec 1999 23:59:59 GMT"
	const old = "Mon, 01 Jan 1900 00:00:00 GMT"
	const epoch = "Thu, 01 Jan 1970 00:00:00 GMT"
	const stamp int64 = 946684799
	const oldStamp int64 = -2208988800
	for _, tc := range []struct {
		raw, kind string
		reference int64
		delay     int64
		target    any
	}{
		{"\t 000120 \t", "delay_seconds", math.MinInt64, 120, nil},
		{strings.Repeat("0", 128), "delay_seconds", math.MaxInt64, 0, nil},
		{"9223372036854775807", "delay_seconds", math.MaxInt64, math.MaxInt64, nil},
		{future, "imf_fixdate", stamp - 20, 20, stamp},
		{future, "imf_fixdate", stamp, 0, stamp},
		{future, "imf_fixdate", math.MaxInt64, 0, stamp},
		{old, "imf_fixdate", math.MinInt64, math.MaxInt64 + oldStamp + 1, oldStamp},
		{epoch, "imf_fixdate", -math.MaxInt64, math.MaxInt64, int64(0)},
		{"Tue, 29 Feb 2000 00:00:00 GMT", "imf_fixdate", 951782399, 1, int64(951782400)},
		{"Fri, 31 Dec 9999 23:59:59 GMT", "imf_fixdate", math.MaxInt64, 0, int64(253402300799)},
	} {
		got, err := c.Invoke(t.Context(), name, al.Inputs{"values": []any{tc.raw}, "reference_unix": tc.reference}, al.Limits{})
		want := al.Inputs{"kind": tc.kind, "delay_seconds": tc.delay, "target_unix": tc.target}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("result=%#v error=%v want=%#v", got, err, want)
		}
	}

	for _, tc := range []struct {
		values []any
		ref    int64
		code   al.Code
	}{
		{nil, 0, al.Invalid},
		{[]any{"1", "1"}, 0, al.Invalid},
		{[]any{int64(1)}, 0, al.Invalid},
		{[]any{nil}, 0, al.Invalid},
		{[]any{"\t  "}, 0, al.Invalid},
		{[]any{"1, 2"}, 0, al.Invalid},
		{[]any{future + ", " + future}, 0, al.Invalid},
		{[]any{"9223372036854775808"}, 0, al.Limit},
		{[]any{strings.Repeat("0", 129)}, 0, al.Limit},
		{[]any{epoch}, math.MinInt64, al.Limit},
		{[]any{future}, stamp - math.MaxInt64 - 1, al.Limit},
	} {
		checkSavedRetryAfterRefused(t, c, name, tc.values, tc.ref, tc.code)
	}
	for _, raw := range []string{
		"+5", "-0", "1.0", "１２", "`2`", "\"42\"", " 5\r\n", "\u00a01", "\x001", "not-for-diagnostics",
		"Sat, 31 Dec 1999 23:59:59 GMT", "fri, 31 Dec 1999 23:59:59 GMT",
		"Fri, 31 Dec 1999 23:59:59 UTC", "Fri, 31 Dec 1999 23:59:60 GMT",
		"Fri, 31 Dec 1999 23:59:59 gmt", "Fri,\t31 Dec 1999 23:59:59 GMT",
		"Fri, 31 dec 1999 23:59:59 GMT", "Fri, 31 Dec 1999 23:59:59 GMT\n",
		"Friday, 31-Dec-99 23:59:59 GMT", "Fri Dec 31 23:59:59 1999",
		"Thu, 29 Feb 1900 00:00:00 GMT", "Sun, 31 Dec 1899 23:59:59 GMT",
	} {
		checkSavedRetryAfterRefused(t, c, name, []any{raw}, 0, al.Invalid)
	}
}

func checkSavedRetryAfterRefused(t *testing.T, c al.Compiler, name string, values []any, reference int64, code al.Code) {
	t.Helper()
	got, err := c.Invoke(t.Context(), name, al.Inputs{"values": values, "reference_unix": reference}, al.Limits{})
	var e *al.Error
	if got != nil || !errors.As(err, &e) || e.Code != code || strings.Contains(err.Error(), "not-for-diagnostics") {
		t.Fatalf("expected atomic %s; received %#v %v", code, got, err)
	}
}
