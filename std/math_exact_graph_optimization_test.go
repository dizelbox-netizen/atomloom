package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactGraphOptimization(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	edge := func(a, b int64) al.Inputs { return al.Inputs{"a": a, "b": b} }
	weighted := func(a, b, w int64) al.Inputs { return al.Inputs{"a": a, "b": b, "weight": w} }
	directed := func(a, b int64) al.Inputs { return al.Inputs{"from": a, "to": b} }
	g := func(n int64, edges ...any) al.Inputs { return al.Inputs{"node_count": n, "edges": edges} }
	network := func(n, s, t int64, edges ...any) al.Inputs {
		v := g(n, edges...)
		v["source"], v["target"] = s, t
		return v
	}
	w := func(weights []any, edges ...any) al.Inputs { return al.Inputs{"weights": weights, "edges": edges} }
	hi := int64(math.MaxInt64)
	triangle := []any{weighted(0, 1, 1), weighted(1, 2, 1), weighted(2, 0, 1)}
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"tree_sum", graph24TreeSum, g(3, triangle...), "3"},
		{"tree_sum_wide", graph24TreeSum, g(3, weighted(0, 1, hi), weighted(1, 2, hi)), "85070591730234615847396907784232501249"},
		{"tree_disconnected", graph24TreeSum, g(3, weighted(0, 1, 1)), "0"},
		{"tree_single", graph24TreeSum, g(1, []any{}...), "1"},
		{"resistance", graph24Resistance, network(3, 0, 1, triangle...), al.Inputs{"connected": true, "resistance": rat("2", "3")}},
		{"resistance_component", graph24Resistance, network(4, 0, 1, weighted(0, 1, 2), weighted(2, 3, 1)), al.Inputs{"connected": true, "resistance": rat("1", "2")}},
		{"resistance_none", graph24Resistance, network(3, 0, 2, weighted(0, 1, 1)), al.Inputs{"connected": false, "resistance": nil}},
		{"color", graph24Color, g(3, edge(0, 1), edge(1, 2), edge(2, 0)), al.Inputs{"color_count": i(3), "colors": ints(0, 1, 2)}},
		{"color_path", graph24Color, g(3, edge(0, 1), edge(1, 2)), al.Inputs{"color_count": i(2), "colors": ints(0, 1, 0)}},
		{"clique", graph24Clique, w(ints(1, 2, 3), edge(0, 1), edge(1, 2)), al.Inputs{"weight": "5", "ordinals": ints(1, 2)}},
		{"clique_tie", graph24Clique, w(ints(1, 1), []any{}...), al.Inputs{"weight": "1", "ordinals": ints(1)}},
		{"cut", graph24Cut, g(3, triangle...), al.Inputs{"weight": "2", "side_one": ints(2)}},
		{"cut_wide", graph24Cut, g(3, weighted(0, 1, hi), weighted(0, 2, hi)), al.Inputs{"weight": "18446744073709551614", "side_one": ints(1, 2)}},
		{"feedback", graph24Feedback, w(ints(1, 1, 1), directed(0, 1), directed(1, 2), directed(2, 0)), al.Inputs{"weight": "1", "ordinals": ints(2)}},
		{"feedback_loop", graph24Feedback, w(ints(0, hi), directed(0, 0), directed(0, 1)), al.Inputs{"weight": "0", "ordinals": ints(0)}},
		{"feedback_dag", graph24Feedback, w(ints(0, 0), directed(0, 1)), al.Inputs{"weight": "0", "ordinals": ints()}},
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
		{graph24TreeSum, g(17, []any{}...), al.Limit},
		{graph24TreeSum, g(2, weighted(0, 1, 0)), al.Invalid},
		{graph24Resistance, network(2, 0, 2, weighted(0, 1, 1)), al.Invalid},
		{graph24Color, g(2, edge(0, 1), edge(1, 0)), al.Conflict},
		{graph24Color, g(11, []any{}...), al.Limit},
		{graph24Clique, w(ints(-1), []any{}...), al.Invalid},
		{graph24Cut, g(2, weighted(0, 0, 1)), al.Invalid},
		{graph24Feedback, w(ints(1), directed(0, 1)), al.Invalid},
		{graph24Feedback, w(ints(1, 1), directed(0, 0), directed(0, 0)), al.Conflict},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
