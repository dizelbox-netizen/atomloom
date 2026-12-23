package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactDesignPlanning(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	row := func(v ...int64) al.Inputs { return al.Inputs{"levels": ints(v...)} }
	missing := func(a, b int64) al.Inputs { return al.Inputs{"left_level": a, "right_level": b} }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	mass := func(v, w int64) al.Inputs { return al.Inputs{"value": v, "weight": w} }
	prob := func(v, n, d string) al.Inputs { return al.Inputs{"value": v, "probability": rat(n, d)} }
	period := func(d, l, c, h int64) al.Inputs {
		return al.Inputs{"demand": d, "purchase_limit": l, "purchase_cost": c, "holding_cost": h}
	}
	plan := func(rows []any, cap, init, end int64) al.Inputs {
		return al.Inputs{"periods": rows, "capacity": cap, "initial_stock": init, "terminal_stock": end}
	}
	purchase := func(j, s, b, e int64) al.Inputs {
		return al.Inputs{"ordinal": j, "start_stock": s, "purchase": b, "end_stock": e}
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"cover", design18Greedy, al.Inputs{"level_counts": ints(2, 2)}, []any{row(0, 0), row(0, 1), row(1, 0), row(1, 1)}},
		{"audit", design18Audit, al.Inputs{"level_counts": ints(2, 2), "rows": []any{row(0, 1), row(0, 1)}}, al.Inputs{"required": i(4), "covered": i(1), "complete": false, "pairs": []any{al.Inputs{"left_factor": i(0), "right_factor": i(1), "required": i(4), "covered": i(1), "missing": []any{missing(0, 0), missing(1, 0), missing(1, 1)}}}}},
		{"optimal", design18Optimal, al.Inputs{"candidates": []any{ints(1, 0), ints(1, 1), ints(1, 3)}, "count": i(2)}, al.Inputs{"determinant": "9", "ordinals": ints(0, 2), "full_rank": true}},
		{"optimal_singular", design18Optimal, al.Inputs{"candidates": []any{ints(1, 1), ints(2, 2), ints(3, 3)}, "count": i(2)}, al.Inputs{"determinant": "0", "ordinals": ints(0, 1), "full_rank": false}},
		{"crossings", design18Crossings, al.Inputs{"quantiles": ints(1, 2, 3), "scale": i(4), "rows": []any{al.Inputs{"predictions": ints(3, 1, 2)}, al.Inputs{"predictions": ints(0, 0, 1)}}}, al.Inputs{"violating_rows": i(1), "violating_pairs": i(2), "severity": "3", "max_pair_severity": "2", "rows": []any{al.Inputs{"ordinal": i(0), "violating_pairs": i(2), "severity": "3"}, al.Inputs{"ordinal": i(1), "violating_pairs": i(0), "severity": "0"}}}},
		{"crossings_wide", design18Crossings, al.Inputs{"quantiles": ints(1, 2), "scale": i(3), "rows": []any{al.Inputs{"predictions": ints(hi, lo)}}}, al.Inputs{"violating_rows": i(1), "violating_pairs": i(1), "severity": "18446744073709551615", "max_pair_severity": "18446744073709551615", "rows": []any{al.Inputs{"ordinal": i(0), "violating_pairs": i(1), "severity": "18446744073709551615"}}}},
		{"distribution", design18WeightedSum, al.Inputs{"left": []any{mass(0, 1), mass(1, 1)}, "right": []any{mass(0, 1), mass(1, 1)}}, []any{prob("0", "1", "4"), prob("1", "1", "2"), prob("2", "1", "4")}},
		{"distribution_wide", design18WeightedSum, al.Inputs{"left": []any{mass(lo, hi)}, "right": []any{mass(lo, hi)}}, []any{prob("-18446744073709551616", "1", "1")}},
		{"inventory", design18Inventory, plan([]any{period(1, 2, 1, 0), period(1, 1, 3, 0)}, 2, 0, 0), al.Inputs{"feasible": true, "cost": "2", "periods": []any{purchase(0, 0, 2, 1), purchase(1, 1, 0, 0)}}},
		{"inventory_infeasible", design18Inventory, plan([]any{period(3, 10, 1, 0)}, 2, 0, 0), al.Inputs{"feasible": false, "cost": nil, "periods": []any{}}},
		{"inventory_tie", design18Inventory, plan([]any{period(0, 1, 0, 0), period(1, 1, 0, 0)}, 1, 0, 0), al.Inputs{"feasible": true, "cost": "0", "periods": []any{purchase(0, 0, 0, 0), purchase(1, 0, 1, 0)}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.fn(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, stop := context.WithCancel(t.Context())
			stop()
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
		{design18Greedy, al.Inputs{"level_counts": ints(8, 8, 8, 2)}, al.Limit},
		{design18Greedy, al.Inputs{"level_counts": ints(0, 1)}, al.Invalid},
		{design18Audit, al.Inputs{"level_counts": ints(2, 2), "rows": []any{row(0, 2)}}, al.Invalid},
		{design18Audit, al.Inputs{"level_counts": ints(2, 2), "rows": make([]any, 1025)}, al.Limit},
		{design18Optimal, al.Inputs{"candidates": []any{ints(1, 1), ints(1, 2)}, "count": i(1)}, al.Invalid},
		{design18Optimal, al.Inputs{"candidates": make([]any, 13), "count": i(1)}, al.Limit},
		{design18Crossings, al.Inputs{"quantiles": ints(2, 1), "scale": i(3), "rows": []any{al.Inputs{"predictions": ints(0, 1)}}}, al.Invalid},
		{design18WeightedSum, al.Inputs{"left": []any{mass(1, 0)}, "right": []any{mass(0, 1)}}, al.Invalid},
		{design18WeightedSum, al.Inputs{"left": make([]any, 65), "right": []any{mass(0, 1)}}, al.Limit},
		{design18Inventory, plan([]any{period(1, 2, -1, 0)}, 2, 0, 0), al.Invalid},
		{design18Inventory, plan([]any{period(1, 2, 1, 0)}, 129, 0, 0), al.Limit},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
