package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactProbabilityEventPlanning(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	trial := func(n, d int64) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	rec := func(key string, k int64, n, d string) al.Inputs { return al.Inputs{key: k, "probability": rat(n, d)} }
	leaf := func(n, d int64) al.Inputs { return al.Inputs{"kind": "leaf", "numerator": n, "denominator": d} }
	gate := func(m int64, children ...int64) al.Inputs {
		return al.Inputs{"kind": "k_of_n", "minimum": m, "children": ints(children...)}
	}
	option := func(c, n, d int64) al.Inputs { return al.Inputs{"cost": c, "numerator": n, "denominator": d} }
	group := func(options ...any) al.Inputs { return al.Inputs{"options": options} }
	budget := func(b int64, groups ...any) al.Inputs { return al.Inputs{"budget": b, "groups": groups} }
	trans := func(a []any, n, l int64) al.Inputs { return al.Inputs{"samples": a, "state_count": n, "lag": l} }
	hist := func(a, b, bounds []any) al.Inputs { return al.Inputs{"left": a, "right": b, "boundaries": bounds} }
	bin := func(l, u, c int64) al.Inputs { return al.Inputs{"lower": l, "upper": u, "count": c} }
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"occupancy", event28Occupancy, al.Inputs{"boxes": i(2), "draws": i(2)}, []any{rec("occupied", 0, "0", "1"), rec("occupied", 1, "1", "2"), rec("occupied", 2, "1", "2")}},
		{"occupancy_zero", event28Occupancy, al.Inputs{"boxes": i(2), "draws": i(0)}, []any{rec("occupied", 0, "1", "1")}},
		{"first_success", event28FirstSuccess, al.Inputs{"trials": []any{trial(1, 2), trial(1, 3)}}, al.Inputs{"first_success": []any{rec("ordinal", 0, "1", "2"), rec("ordinal", 1, "1", "6")}, "no_success": rat("1", "3")}},
		{"first_certain", event28FirstSuccess, al.Inputs{"trials": []any{trial(1, 1), trial(1, 2)}}, al.Inputs{"first_success": []any{rec("ordinal", 0, "1", "1"), rec("ordinal", 1, "0", "1")}, "no_success": rat("0", "1")}},
		{"reliability_gate", event28Reliability, al.Inputs{"nodes": []any{leaf(1, 2), leaf(1, 2), leaf(1, 2), gate(2, 0, 1, 2)}}, al.Inputs{"probability": rat("1", "2"), "nodes": []any{rec("ordinal", 0, "1", "2"), rec("ordinal", 1, "1", "2"), rec("ordinal", 2, "1", "2"), rec("ordinal", 3, "1", "2")}}},
		{"reliability_tree", event28Reliability, al.Inputs{"nodes": []any{leaf(1, 2), leaf(1, 2), gate(1, 0, 1), leaf(1, 3), gate(2, 2, 3)}}, al.Inputs{"probability": rat("1", "4"), "nodes": []any{rec("ordinal", 0, "1", "2"), rec("ordinal", 1, "1", "2"), rec("ordinal", 2, "3", "4"), rec("ordinal", 3, "1", "3"), rec("ordinal", 4, "1", "4")}}},
		{"budget", event28Budget, budget(2, group(option(1, 1, 2), option(2, 1, 1)), group(option(1, 1, 2))), al.Inputs{"feasible": true, "probability": rat("1", "4"), "cost": i(2), "choices": ints(0, 0)}},
		{"budget_zero_tie", event28Budget, budget(2, group(option(0, 0, 1)), group(option(0, 1, 2), option(2, 1, 1))), al.Inputs{"feasible": true, "probability": rat("0", "1"), "cost": i(0), "choices": ints(0, 0)}},
		{"budget_infeasible", event28Budget, budget(0, group(option(1, 1, 1))), al.Inputs{"feasible": false, "probability": nil, "cost": nil, "choices": []any{}}},
		{"transitions", event28Transitions, trans(ints(0, 1, 0, 1), 3, 1), al.Inputs{"transition_count": i(3), "counts": []any{ints(0, 2, 0), ints(1, 0, 0), ints(0, 0, 0)}, "source_counts": ints(2, 1, 0), "conditional_probabilities": []any{[]any{rat("0", "1"), rat("1", "1"), rat("0", "1")}, []any{rat("1", "1"), rat("0", "1"), rat("0", "1")}, []any{nil, nil, nil}}}},
		{"hist", event28Histogram, hist(ints(0, 0), ints(-1, 0, 1), ints(0, 1, 2)), al.Inputs{"pair_count": i(6), "underflow": i(2), "overflow": i(0), "bins": []any{bin(0, 1, 2), bin(1, 2, 2)}}},
		{"hist_wide", event28Histogram, hist(ints(lo, hi), ints(lo, hi), ints(lo, 0, hi)), al.Inputs{"pair_count": i(4), "underflow": i(1), "overflow": i(1), "bins": []any{bin(lo, 0, 0), bin(0, hi, 2)}}},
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
		{event28Occupancy, al.Inputs{"boxes": i(0), "draws": i(1)}, al.Invalid},
		{event28Occupancy, al.Inputs{"boxes": i(2), "draws": i(129)}, al.Limit},
		{event28FirstSuccess, al.Inputs{"trials": []any{trial(2, 1)}}, al.Invalid},
		{event28FirstSuccess, al.Inputs{"trials": make([]any, 129)}, al.Limit},
		{event28Reliability, al.Inputs{"nodes": []any{leaf(1, 2), gate(1, 0, 0)}}, al.Conflict},
		{event28Reliability, al.Inputs{"nodes": []any{leaf(1, 2), leaf(1, 2)}}, al.Invalid},
		{event28Budget, budget(257, group(option(1, 1, 1))), al.Limit},
		{event28Budget, budget(1, group(option(-1, 1, 1))), al.Invalid},
		{event28Transitions, trans(ints(0, 2), 2, 1), al.Invalid},
		{event28Transitions, trans(ints(0, 1), 2, 2), al.Invalid},
		{event28Histogram, hist(ints(1), ints(2), ints(1, 1)), al.Invalid},
		{event28Histogram, hist(make([]any, 4097), ints(1), ints(0, 1)), al.Limit},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
