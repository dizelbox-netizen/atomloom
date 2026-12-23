package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactCombinatorialPlanning(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	partition := func(n, m int64, d bool) al.Inputs { return al.Inputs{"n": n, "max_part": m, "distinct": d} }
	congruence := func(a, b, m int64) al.Inputs { return al.Inputs{"a": a, "b": b, "modulus": m} }
	edge := func(a, b int64) al.Inputs { return al.Inputs{"a": a, "b": b} }
	option := func(c, v int64) al.Inputs { return al.Inputs{"cost": c, "value": v} }
	group := func(o ...any) al.Inputs { return al.Inputs{"options": o} }
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"partition", comb23Partition, partition(5, 5, false), "7"},
		{"partition_distinct", comb23Partition, partition(5, 5, true), "3"},
		{"partition_zero", comb23Partition, partition(0, 1, false), "1"},
		{"partition_bound", comb23Partition, partition(5, 2, false), "3"},
		{"rank", comb23Rank, al.Inputs{"sequence": ints(2, 1, 1)}, al.Inputs{"rank": "2", "permutation_count": "3"}},
		{"rank_wide", comb23Rank, al.Inputs{"sequence": ints(hi, lo, hi)}, al.Inputs{"rank": "1", "permutation_count": "3"}},
		{"unrank", comb23Unrank, al.Inputs{"multiset": ints(1, 2, 1), "rank": "2"}, ints(2, 1, 1)},
		{"unrank_wide", comb23Unrank, al.Inputs{"multiset": ints(hi, lo, hi), "rank": "0"}, ints(lo, hi, hi)},
		{"congruence", comb23Congruence, congruence(4, 2, 6), al.Inputs{"solvable": true, "first": i(2), "step": i(3), "count": i(2)}},
		{"congruence_zero", comb23Congruence, congruence(0, 0, hi), al.Inputs{"solvable": true, "first": i(0), "step": i(1), "count": hi}},
		{"congruence_negative", comb23Congruence, congruence(-2, -4, 6), al.Inputs{"solvable": true, "first": i(2), "step": i(3), "count": i(2)}},
		{"congruence_no", comb23Congruence, congruence(2, 1, 6), al.Inputs{"solvable": false, "first": nil, "step": nil, "count": i(0)}},
		{"cover", comb23VertexCover, al.Inputs{"weights": ints(1, 2, 1), "edges": []any{edge(0, 1), edge(1, 2)}}, al.Inputs{"weight": "2", "ordinals": ints(1)}},
		{"cover_single", comb23VertexCover, al.Inputs{"weights": ints(0), "edges": []any{}}, al.Inputs{"weight": "0", "ordinals": ints()}},
		{"budget", comb23Budget, al.Inputs{"groups": []any{group(option(0, 1), option(1, 5)), group(option(1, 2), option(2, 6))}, "budget": i(2)}, al.Inputs{"feasible": true, "value": "7", "cost": i(2), "choices": ints(0, 1)}},
		{"budget_wide", comb23Budget, al.Inputs{"groups": []any{group(option(0, hi)), group(option(0, hi))}, "budget": i(0)}, al.Inputs{"feasible": true, "value": "18446744073709551614", "cost": i(0), "choices": ints(0, 0)}},
		{"budget_infeasible", comb23Budget, al.Inputs{"groups": []any{group(option(2, 1))}, "budget": i(1)}, al.Inputs{"feasible": false, "value": nil, "cost": nil, "choices": []any{}}},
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
		{comb23Partition, partition(513, 1, false), al.Limit},
		{comb23Partition, partition(1, 0, false), al.Invalid},
		{comb23Rank, al.Inputs{"sequence": make([]any, 33)}, al.Limit},
		{comb23Unrank, al.Inputs{"multiset": ints(1, 1), "rank": "1"}, al.Invalid},
		{comb23Unrank, al.Inputs{"multiset": ints(1, 2), "rank": "01"}, al.Invalid},
		{comb23Congruence, congruence(1, 1, 0), al.Invalid},
		{comb23VertexCover, al.Inputs{"weights": ints(1, 2, 3), "edges": []any{edge(0, 1), edge(1, 0)}}, al.Conflict},
		{comb23VertexCover, al.Inputs{"weights": ints(1, 2, 3, 4), "edges": []any{edge(0, 1), edge(1, 2), edge(2, 0)}}, al.Invalid},
		{comb23Budget, al.Inputs{"groups": []any{group(option(-1, 2))}, "budget": i(1)}, al.Invalid},
		{comb23Budget, al.Inputs{"groups": []any{group(option(0, 2))}, "budget": i(513)}, al.Limit},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
