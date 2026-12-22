package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestVTTEncode(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(rows []any) (any, error) {
		return c.Invoke(context.Background(), "vtt.encode@1.0.0", al.Inputs{"rows": rows}, al.Limits{})
	}
	row := func(a, b int64, text string) al.Inputs { return al.Inputs{"start_ms": a, "end_ms": b, "text": text} }
	items := []any{row(0, 1, "Звук 🚦\n<v &amp;>literal</v>"), row(1, 359999999, "tail")}
	for _, tc := range []struct {
		rows []any
		want string
	}{
		{[]any{}, "WEBVTT\n\n"},
		{items, "WEBVTT\n\n00:00:00.000 --> 00:00:00.001\nЗвук 🚦\n<v &amp;>literal</v>\n\n00:00:00.001 --> 99:59:59.999\ntail\n"},
	} {
		v, e := call(tc.rows)
		if e != nil || v != tc.want {
			t.Fatal(v, e)
		}
		got, e := c.Invoke(context.Background(), "vtt.decode@1.0.0", al.Inputs{"text": v}, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, tc.rows) {
			t.Fatal(got, e)
		}
	}
	for _, v := range [][]any{
		{row(0, 1, "x --> y")}, {row(0, 1, "a\r\nb")}, {row(0, 1, "a\n\nb")}, {row(0, 1, "a\x00")},
		{row(0, 2, "a"), row(1, 3, "b")}, {row(-1, 1, "a")}, {row(1, 1, "a")}, {row(0, 360000000, "a")},
		{al.Inputs{"start_ms": int64(0), "end_ms": int64(1), "text": "a", "id": "1"}},
	} {
		if o, e := call(v); o != nil || !al.Is(e, al.Invalid) {
			t.Fatal(o, e)
		}
	}
	large := make([]any, 33)
	for j := range large {
		large[j] = row(int64(j), int64(j+1), strings.Repeat("x", srtMaxCueBytes))
	}
	if o, e := call(large); o != nil || !al.Is(e, al.Limit) {
		t.Fatal(o, e)
	}
}
