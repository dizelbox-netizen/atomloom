package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestJoinPreflight(t *testing.T) {
	var r al.Registry
	if err := registerJoinPreflight(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	lkeys, rkeys := []any{"station", "slot"}, []any{"site", "bucket"}
	call := func(op string, l, r, lk, rk []any) (any, error) {
		return c.Invoke(context.Background(), "quality.join_"+op+"@1.0.0",
			al.Inputs{"left": l, "right": r, "left_keys": lk, "right_keys": rk}, al.Limits{Bytes: 4 << 20})
	}
	coverage := func(l, r, ml, mr, lk, rk, m int64) al.Inputs {
		return al.Inputs{"left_rows": l, "right_rows": r, "matched_left_rows": ml, "matched_right_rows": mr, "left_only_keys": lk, "right_only_keys": rk, "matched_keys": m}
	}
	expansion := func(i, l, f, p int64) al.Inputs {
		return al.Inputs{"inner_rows": i, "left_join_rows": l, "full_join_rows": f, "largest_key_product": p}
	}
	left := func(s string, n any) al.Inputs {
		return al.Inputs{"station": s, "slot": n, "extra": "details not in report"}
	}
	right := func(s string, n any) al.Inputs { return al.Inputs{"site": s, "bucket": n} }
	manyL, manyR := make([]any, recordJoinMaxRows), make([]any, recordJoinMaxRows)
	for n := range manyL {
		manyL[n] = left("A", int64(1))
		manyR[n] = right("A", int64(1))
	}
	for _, tc := range []struct {
		name string
		l, r []any
		c, e al.Inputs
	}{
		{"duplicates and tuple differences",
			[]any{left("A", int64(1)), left("A", int64(1)), left("A", int64(1)), left("B", int64(2))},
			[]any{right("A", int64(1)), right("A", int64(1)), right("A", int64(2))},
			coverage(4, 3, 3, 2, 1, 1, 1), expansion(6, 7, 8, 6)},
		{"typed distinction", []any{left("A", int64(1))}, []any{right("A", "1")}, coverage(1, 1, 0, 0, 1, 1, 0), expansion(0, 1, 2, 0)},
		{"empty", []any{}, []any{}, coverage(0, 0, 0, 0, 0, 0, 0), expansion(0, 0, 0, 0)},
		{"only right", []any{}, []any{right("B", int64(2)), right("B", int64(2))}, coverage(0, 2, 0, 0, 0, 1, 0), expansion(0, 0, 2, 0)},
		{"maximum prediction without materialization", manyL, manyR, coverage(4096, 4096, 4096, 4096, 0, 0, 1), expansion(16777216, 16777216, 16777216, 16777216)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for op, w := range map[string]al.Inputs{"coverage": tc.c, "expansion": tc.e} {
				got, err := call(op, tc.l, tc.r, lkeys, rkeys)
				if err != nil || !reflect.DeepEqual(got, w) {
					t.Fatalf("%s wanted %v; got %v (%v)", op, w, got, err)
				}
			}
		})
	}
	for _, tc := range []struct {
		name         string
		l, r, lk, rk []any
		want         al.Code
	}{
		{"missing component", []any{al.Inputs{"station": "A"}}, []any{}, lkeys, rkeys, al.Invalid},
		{"null component", []any{}, []any{right("A", nil)}, lkeys, rkeys, al.Invalid},
		{"bool component", []any{left("A", true)}, []any{}, lkeys, rkeys, al.Invalid},
		{"unequal arity", []any{}, []any{}, lkeys, []any{"site"}, al.Invalid},
		{"duplicate field", []any{}, []any{}, []any{"station", "station"}, rkeys, al.Invalid},
		{"row limit", append(manyL, left("A", int64(1))), []any{}, lkeys, rkeys, al.Limit},
		{"key size", []any{left(strings.Repeat("a", recordJoinMaxKeyText+1), int64(1))}, []any{}, lkeys, rkeys, al.Limit},
		{"aggregate bytes", []any{al.Inputs{"station": "A", "slot": int64(1), "extra": strings.Repeat("a", recordJoinMaxBytes)}}, []any{}, lkeys, rkeys, al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, op := range []string{"coverage", "expansion"} {
				got, err := call(op, tc.l, tc.r, tc.lk, tc.rk)
				if got != nil || !al.Is(err, tc.want) {
					t.Fatalf("%s wanted %s; got %T (%v)", op, tc.want, got, err)
				}
			}
		})
	}
}
