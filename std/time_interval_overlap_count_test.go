package std

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestCountIntervalOverlapsHalfOpenStableAndBounded(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(rows []any, n int64) (any, error) {
		return c.Invoke(t.Context(), "time.count_interval_overlaps@1.0.0", al.Inputs{"rows": rows, "witness_limit": n}, al.Limits{})
	}
	iv := func(id string, start, end int64) al.Inputs { return al.Inputs{"id": id, "start": start, "end": end} }
	pair := func(left, right string, start, end int64) al.Inputs {
		return al.Inputs{"left_id": left, "right_id": right, "start": start, "end": end}
	}
	shape := func(n int64, w ...any) al.Inputs {
		if w == nil {
			w = []any{}
		}
		return al.Inputs{"pair_count": n, "witnesses": w, "truncated": n > int64(len(w))}
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	rows := []any{iv("z", 0, 2), iv("q", lo, 0), iv("v", lo, hi), iv("a", 0, hi), iv("touch", 2, hi)}
	expected := []any{pair("q", "v", lo, 0), pair("v", "z", 0, 2), pair("v", "a", 0, hi), pair("z", "a", 0, 2), pair("v", "touch", 2, hi), pair("a", "touch", 2, hi)}
	for _, tc := range []struct {
		rows []any
		n    int64
		want al.Inputs
	}{
		{rows, 64, shape(6, expected...)}, {rows, 3, shape(6, expected[:3]...)}, {rows, 0, shape(6)},
		{[]any{}, 0, shape(0)}, {[]any{iv("x", lo, 0), iv("y", 0, hi)}, 64, shape(0)},
		{[]any{iv("x", lo, hi), iv("y", lo, hi)}, 64, shape(1, pair("x", "y", lo, hi))},
	} {
		if got, e := call(tc.rows, tc.n); e != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatal(got, e, tc.want)
		}
	}
	dense := make([]any, maxOverlapCountRows)
	for i := range dense {
		dense[i] = iv(fmt.Sprint(i), lo, hi)
	}
	got, e := call(dense, maxOverlapCountWitnesses)
	if e != nil {
		t.Fatal(e)
	}
	result := got.(al.Inputs)
	if result["pair_count"] != int64(523776) || result["truncated"] != true ||
		len(result["witnesses"].([]any)) != maxOverlapCountWitnesses {
		t.Fatal(result)
	}
	for _, tc := range []struct {
		rows []any
		n    int64
		code al.Code
	}{
		{append(dense, iv("extra", lo, hi)), 0, al.Limit},
		{append(rows, iv("q", 3, 5)), 0, al.Invalid},
		{append(rows, iv("bad", hi, hi)), 0, al.Invalid},
		{[]any{al.Inputs{"id": "x", "start": lo, "end": hi, "unused": true}}, 0, al.Invalid},
		{[]any{iv(strings.Repeat("c", 65), lo, hi)}, 0, al.Limit},
		{[]any{iv("", lo, hi)}, 0, al.Invalid},
		{[]any{al.Inputs{"id": int64(1), "start": lo, "end": hi}}, 0, al.Invalid},
		{rows, -1, al.Invalid}, {rows, 65, al.Invalid},
	} {
		if got, e := call(tc.rows, tc.n); got != nil || !al.Is(e, tc.code) {
			t.Fatal(got, e, tc.code)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := countIntervalOverlaps(ctx, al.Inputs{"rows": dense, "witness_limit": int64(64)}); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}
