package webdata

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedContentRange(t *testing.T) {
	const name = "http.decode_content_range@1.0.0"
	r := new(al.Registry)
	if err := registerSavedContentRange(r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	spec, ok := c.Atoms.Lookup(name)
	if !ok || spec.Effect != al.Pure || len(spec.Capabilities) != 0 ||
		spec.Output != al.Object || !reflect.DeepEqual(spec.Inputs, al.Ports{"values": al.Array}) {
		t.Fatal("unexpected saved Content-Range descriptor")
	}
	for _, tc := range []struct {
		raw, kind            string
		start, end, total, n any
	}{
		{" \tByTeS 00042-01233/01234\t ", "partial", int64(42), int64(1233), int64(1234), int64(1192)},
		{"bytes 0-0/*", "partial", int64(0), int64(0), nil, int64(1)},
		{"bytes 0-9223372036854775806/9223372036854775807", "partial", int64(0), int64(math.MaxInt64 - 1), int64(math.MaxInt64), int64(math.MaxInt64)},
		{"bytes 1-9223372036854775807/*", "partial", int64(1), int64(math.MaxInt64), nil, int64(math.MaxInt64)},
		{"bytes 9223372036854775807-9223372036854775807/*", "partial", int64(math.MaxInt64), int64(math.MaxInt64), nil, int64(1)},
		{"bytes */" + strings.Repeat("0", 120), "unsatisfied", nil, nil, int64(0), nil},
		{"bytes */9223372036854775807", "unsatisfied", nil, nil, int64(math.MaxInt64), nil},
	} {
		got, err := c.Invoke(t.Context(), name, al.Inputs{"values": []any{tc.raw}}, al.Limits{})
		want := al.Inputs{"kind": tc.kind, "start": tc.start, "end_inclusive": tc.end,
			"complete_length": tc.total, "declared_span_length": tc.n}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v %v, want %#v", got, err, want)
		}
	}
	check := func(values []any, code al.Code) {
		t.Helper()
		got, err := c.Invoke(t.Context(), name, al.Inputs{"values": values}, al.Limits{})
		var rejection *al.Error
		if got != nil || !errors.As(err, &rejection) || rejection.Code != code || strings.Contains(err.Error(), "private-range-marker") {
			t.Fatalf("expected atomic %s, received %#v %v", code, got, err)
		}
	}
	for _, raw := range []string{
		"private-range-marker", "bytes 3-2/4", "bytes 0-3/3", "bytes 0-0/0",
		"bytes */*", "bytes -2/3", "bytes 0-/3", "bytes 0-2/", "bytes 0-2/3/4",
		"bytes 0-2/+3", "bytes 0-2/-3", "bytes 0-2/３", "bytes 0-2/3, bytes 3-4/5",
		"bytes 0-2/3\r", "bytes  0-2/3", "bytes\t0-2/3", "bytes 0-2 /3",
		"bytes=0-2/3", "records 0-2/3", "byteſ 0-2/3", "bytes 0-2/3\u00a0",
	} {
		check([]any{raw}, al.Invalid)
	}
	for _, values := range [][]any{{}, {true}, {nil}, {"bytes */0", "bytes */0"}} {
		check(values, al.Invalid)
	}
	for _, raw := range []string{
		"bytes */" + strings.Repeat("0", 121),
		"bytes 0-9223372036854775807/*",
		"bytes 9223372036854775808-9223372036854775808/*",
		"bytes 0-9223372036854775808/*", "bytes */9223372036854775808",
	} {
		check([]any{raw}, al.Limit)
	}
}
