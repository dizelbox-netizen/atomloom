package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStateCompareSegments(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(a, b []any) (any, error) {
		return c.Invoke(context.Background(), "state.compare_segments@1.0.0", al.Inputs{"actual": a, "expected": b}, al.Limits{})
	}
	seg := func(a, b int64, s string) al.Inputs { return al.Inputs{"start": a, "end": b, "state": s} }
	diff := func(a, b int64, x, y string) al.Inputs {
		return al.Inputs{"start": a, "end": b, "actual": x, "expected": y}
	}
	whole := []any{seg(math.MinInt64, math.MaxInt64, "a")}
	for _, tc := range []struct{ a, b, want []any }{
		{whole, whole, []any{}},
		{whole, []any{seg(math.MinInt64, 0, "b"), seg(0, math.MaxInt64, "b")}, []any{diff(math.MinInt64, math.MaxInt64, "a", "b")}},
		{[]any{seg(-8, -5, "a"), seg(-5, 5, "b"), seg(5, 8, "a")}, []any{seg(-8, -5, "a"), seg(-5, 0, "c"), seg(0, 2, "b"), seg(2, 8, "d")},
			[]any{diff(-5, 0, "b", "c"), diff(2, 5, "b", "d"), diff(5, 8, "a", "d")}},
	} {
		v, e := call(tc.a, tc.b)
		if e != nil || !reflect.DeepEqual(v, tc.want) {
			t.Fatal(v, e, tc.want)
		}
	}
	for _, a := range [][]any{
		{}, {seg(0, 1, "a")}, {seg(math.MinInt64, 0, "a"), seg(1, math.MaxInt64, "a")},
		{seg(math.MinInt64, 1, "a"), seg(0, math.MaxInt64, "a")},
		{seg(0, math.MaxInt64, "a"), seg(math.MinInt64, 0, "a")},
		{seg(math.MinInt64, math.MaxInt64, "")}, {seg(2, 2, "a")},
		{al.Inputs{"start": int64(0), "end": int64(1), "state": "a", "extra": true}},
	} {
		if v, e := call(a, whole); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	makeRows := func(n int, prefix string) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = seg(int64(i), int64(i+1), prefix+string(rune('a'+i%2)))
		}
		return out
	}
	more := makeRows(stateTransitionMaxRows+2, "short")
	if v, e := call(more, more); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	left, right := makeRows(3000, strings.Repeat("a", 250)), makeRows(3000, strings.Repeat("b", 250))
	if v, e := call(left, right); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}
