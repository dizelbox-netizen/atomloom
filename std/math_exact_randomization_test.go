package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactRandomizationOptimization(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	p := func(statName string, n, d string, tail, total int64, pn, pd string) al.Inputs {
		return al.Inputs{statName: rat(n, d), "extreme_labelings": tail, "labelings": total, "p_value": rat(pn, pd)}
	}
	pair := func(a, b []any) al.Inputs { return al.Inputs{"left": a, "right": b} }
	runs := func(r, z, o int64, tail, total, n, d string) al.Inputs {
		return al.Inputs{"runs": r, "zeros": z, "ones": o, "extreme_labelings": tail, "labelings": total, "p_value": rat(n, d)}
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"u", rand16MannWhitney, pair(ints(0, 1), ints(2, 3)), p("u_left", "0", "1", 2, 6, "1", "3")},
		{"u_tied", rand16MannWhitney, pair(ints(1), ints(1)), p("u_left", "1", "2", 2, 2, "1", "1")},
		{"ks", rand16KS, pair(ints(0, 1), ints(2, 3)), p("distance", "1", "1", 2, 6, "1", "3")},
		{"ks_tied", rand16KS, pair(ints(1), ints(1)), p("distance", "0", "1", 2, 2, "1", "1")},
		{"mean", rand16Mean, pair(ints(0, 1), ints(2, 3)), p("mean_difference", "-2", "1", 2, 6, "1", "3")},
		{"mean_wide", rand16Mean, pair(ints(lo), ints(hi)), p("mean_difference", "-18446744073709551615", "1", 2, 2, "1", "1")},
		{"runs", rand16Runs, al.Inputs{"samples": ints(0, 1, 0, 1)}, runs(4, 2, 2, "6", "6", "1", "1")},
		{"runs_one", rand16Runs, al.Inputs{"samples": ints(1, 1)}, runs(1, 0, 2, "1", "1", "1", "1")},
		{"assign", rand16Assignment, al.Inputs{"costs": []any{ints(2, 1), ints(1, 2)}}, al.Inputs{"cost": "2", "columns": ints(1, 0)}},
		{"assign_tie", rand16Assignment, al.Inputs{"costs": []any{ints(lo, lo), ints(lo, lo)}}, al.Inputs{"cost": "-18446744073709551616", "columns": ints(0, 1)}},
		{"independent", rand16Independent, al.Inputs{"weights": ints(3, 6, 3)}, al.Inputs{"weight": "6", "ordinals": ints(1)}},
		{"independent_empty", rand16Independent, al.Inputs{"weights": ints(-1, 0, lo)}, al.Inputs{"weight": "0", "ordinals": ints()}},
		{"independent_wide", rand16Independent, al.Inputs{"weights": ints(hi, 0, hi)}, al.Inputs{"weight": "18446744073709551614", "ordinals": ints(0, 2)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.fn(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := tt.fn(ctx, tt.in); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("cancel %v %v", got, e)
			}
		})
	}
	for j, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{rand16MannWhitney, pair(ints(), ints(1)), al.Invalid},
		{rand16KS, pair(make([]any, 19), ints(1)), al.Limit},
		{rand16Mean, pair(ints(1, 1, 1, 1, 1, 1, 1, 1, 1, 1), ints(1, 1, 1, 1, 1, 1, 1, 1, 1)), al.Limit},
		{rand16Runs, al.Inputs{"samples": ints(0, 2)}, al.Invalid},
		{rand16Runs, al.Inputs{"samples": make([]any, 129)}, al.Limit},
		{rand16Assignment, al.Inputs{"costs": []any{ints(1, 2)}}, al.Invalid},
		{rand16Assignment, al.Inputs{"costs": make([]any, 15)}, al.Limit},
		{rand16Independent, al.Inputs{"weights": ints()}, al.Invalid},
		{rand16Independent, al.Inputs{"weights": make([]any, 4097)}, al.Limit},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
	_ = i
}
