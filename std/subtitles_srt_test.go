package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSRTCueRoundTrip(t *testing.T) {
	r := new(al.Registry)
	if e := registerSRT(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(name, key string, value any) (any, error) {
		return c.Invoke(context.Background(), "srt."+name+"@1.0.0", al.Inputs{key: value}, al.Limits{})
	}
	row := func(start, end int64, text string) al.Inputs {
		return al.Inputs{"start_ms": start, "end_ms": end, "text": text}
	}
	literal := "  Привет, 雪 🧪!  \n<i>literal</i>\t end "
	canonical := "1\n00:00:00,125 --> 00:00:01,500\n" + literal + "\n\n2\n00:00:01,500 --> 01:00:02,003\n次の行\n"
	expected := []any{row(125, 1500, literal), row(1500, 3602003, "次の行")}
	got, e := call("decode", "text", "\ufeff"+strings.ReplaceAll(canonical+"\n", "\n", "\r\n"))
	if e != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("decode %v %v; want %v", got, e, expected)
	}
	if got, e := call("encode", "rows", expected); e != nil || got != canonical {
		t.Fatalf("encode %q %v", got, e)
	}
	if got, e := call("decode", "text", strings.TrimSuffix(canonical, "\n")); e != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("without final newline %v %v", got, e)
	}
	if got, e := call("decode", "text", ""); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("empty decode %v %v", got, e)
	}
	if got, e := call("encode", "rows", []any{}); e != nil || got != "" {
		t.Fatalf("empty encode %v %v", got, e)
	}
	boundary := "1\n99:59:59,998 --> 99:59:59,999\nlast\n"
	if got, e := call("encode", "rows", []any{row(359999998, 359999999, "last")}); e != nil || got != boundary {
		t.Fatalf("max timestamp %q %v", got, e)
	}
	for _, tc := range []struct {
		name, input string
		code        al.Code
	}{
		{"initial-index", "2\n00:00:00,000 --> 00:00:01,000\nx", al.Invalid},
		{"repeated-index", strings.Replace(canonical, "\n\n2", "\n\n1", 1), al.Invalid},
		{"leading-zero-index", "01\n00:00:00,000 --> 00:00:01,000\nx", al.Invalid},
		{"overlap", strings.Replace(canonical, "\n2\n00:00:01,500", "\n2\n00:00:01,499", 1), al.Invalid},
		{"zero-span", "1\n00:00:01,000 --> 00:00:01,000\nx", al.Invalid},
		{"bad-minute", "1\n00:60:00,000 --> 01:00:01,000\nx", al.Invalid},
		{"bad-seconds", "1\n00:00:60,000 --> 01:00:01,000\nx", al.Invalid},
		{"period-timestamp", "1\n00:00:00.000 --> 00:00:01,000\nx", al.Invalid},
		{"bad-hour-width", "1\n000:00:00,000 --> 00:00:01,000\nx", al.Invalid},
		{"bad-separator", "1\n00:00:00,000-->00:00:01,000\nx", al.Invalid},
		{"position-settings", "1\n00:00:00,000 --> 00:00:01,000 X1:20\nx", al.Invalid},
		{"empty-text", "1\n00:00:00,000 --> 00:00:01,000\n  ", al.Invalid},
		{"whitespace-separator", strings.Replace(canonical, "\n\n2", "\n \n2", 1), al.Invalid},
		{"repeated-separator", strings.Replace(canonical, "\n\n2", "\n\n\n2", 1), al.Invalid},
		{"bare-cr", strings.Replace(canonical, "\n", "\r", 1), al.Invalid},
		{"control", "1\n00:00:00,000 --> 00:00:01,000\nx\x00", al.Invalid},
		{"cue-size", "1\n00:00:00,000 --> 00:00:01,000\n" + strings.Repeat("x", srtMaxCueBytes+1), al.Limit},
		{"line-count", "1\n00:00:00,000 --> 00:00:01,000\n" + strings.Repeat("x\n", srtMaxCueLines) + "x", al.Limit},
		{"file-size", strings.Repeat("x", srtMaxBytes+1), al.Limit},
	} {
		t.Run("decode-"+tc.name, func(t *testing.T) {
			if v, e := call("decode", "text", tc.input); v != nil || !al.Is(e, tc.code) {
				t.Fatalf("%v %v want %s", v, e, tc.code)
			}
		})
	}
	for _, tc := range []struct {
		name string
		rows []any
		code al.Code
	}{
		{"negative-time", []any{row(-1, 1, "x")}, al.Invalid},
		{"above-max", []any{row(359999999, 360000000, "x")}, al.Invalid},
		{"order", []any{row(5, 7, "x"), row(1, 3, "y")}, al.Invalid},
		{"overlap", []any{row(5, 7, "x"), row(6, 8, "y")}, al.Invalid},
		{"blank-text-line", []any{row(0, 3, "x\n \ny")}, al.Invalid},
		{"trailing-newline", []any{row(0, 3, "x\n")}, al.Invalid},
		{"extra-field", []any{al.Inputs{"start_ms": int64(0), "end_ms": int64(3), "text": "x", "index": int64(1)}}, al.Invalid},
		{"string-timestamp", []any{al.Inputs{"start_ms": "0", "end_ms": int64(3), "text": "x"}}, al.Invalid},
	} {
		t.Run("encode-"+tc.name, func(t *testing.T) {
			if v, e := call("encode", "rows", tc.rows); v != nil || !al.Is(e, tc.code) {
				t.Fatalf("%v %v want %s", v, e, tc.code)
			}
		})
	}
	var overflowRows []any
	for i := int64(0); i < 40; i++ {
		overflowRows = append(overflowRows, row(i, i+1, strings.Repeat("x", srtMaxCueBytes)))
	}
	if _, e := call("encode", "rows", overflowRows); !al.Is(e, al.Limit) {
		t.Fatal("cumulative output size", e)
	}
	var manyRows []any
	var manySource strings.Builder
	for i := int64(0); i <= srtMaxCues; i++ {
		manyRows = append(manyRows, row(i, i+1, "x"))
		if i != 0 {
			manySource.WriteByte('\n')
		}
		fmt.Fprintf(&manySource, "%d\n%s --> %s\nx\n", i+1, srtStamp(i), srtStamp(i+1))
	}
	if _, e := call("encode", "rows", manyRows); !al.Is(e, al.Limit) {
		t.Fatal("encode cue count", e)
	}
	if _, e := call("decode", "text", manySource.String()); !al.Is(e, al.Limit) {
		t.Fatal("decode cue count", e)
	}
}
