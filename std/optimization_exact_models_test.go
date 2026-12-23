package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactOptimizationModels(t *testing.T) {
	i := func(v int64) int64 { return v }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	hi := int64(math.MaxInt64)
	tests := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		key  string
		cap  int
	}{
		{"simplex", exactModelSimplex, al.Inputs{"samples": []any{i(0), i(1), i(2)}, "target": i(2)}, al.Inputs{"threshold": rat("1", "2"), "values": []any{rat("0", "1"), rat("1", "2"), rat("3", "2")}}, "samples", 4096},
		{"allocation", exactModelAllocation, al.Inputs{"rows": []any{al.Inputs{"desired": i(0), "capacity": i(3)}, al.Inputs{"desired": i(0), "capacity": i(3)}}, "target": i(3)}, al.Inputs{"feasible": true, "allocation": []any{i(2), i(1)}, "squared_error": "5"}, "rows", 256},
		{"allocation_impossible", exactModelAllocation, al.Inputs{"rows": []any{al.Inputs{"desired": i(0), "capacity": i(1)}}, "target": i(2)}, al.Inputs{"feasible": false, "allocation": nil, "squared_error": nil}, "rows", 256},
		{"isotonic", exactModelIsotonic, al.Inputs{"rows": []any{al.Inputs{"value": i(2), "weight": i(1)}, al.Inputs{"value": i(0), "weight": i(3)}, al.Inputs{"value": i(3), "weight": i(1)}}}, al.Inputs{"total_sse": rat("3", "1"), "blocks": []any{al.Inputs{"start": i(0), "end": i(2), "mean": rat("1", "2"), "weight": "4", "sse": rat("3", "1")}, al.Inputs{"start": i(2), "end": i(3), "mean": rat("3", "1"), "weight": "1", "sse": rat("0", "1")}}}, "rows", 4096},
		{"median", exactModelKMedian, al.Inputs{"samples": []any{i(9), i(1), i(10), i(0)}, "cluster_count": i(2)}, al.Inputs{"total_cost": "2", "clusters": []any{al.Inputs{"median": i(0), "cost": "1", "ordinals": []any{i(3), i(1)}}, al.Inputs{"median": i(9), "cost": "1", "ordinals": []any{i(0), i(2)}}}}, "samples", 128},
		{"tree", exactModelSearchTree, al.Inputs{"frequencies": []any{i(1), i(3), i(1)}}, al.Inputs{"weighted_depth": "7", "root": i(1), "nodes": []any{al.Inputs{"ordinal": i(0), "parent": i(1), "depth": i(2)}, al.Inputs{"ordinal": i(1), "parent": nil, "depth": i(1)}, al.Inputs{"ordinal": i(2), "parent": i(1), "depth": i(2)}}}, "frequencies", 128},
		{"power", exactModelMatrixPower, al.Inputs{"matrix": []any{[]any{hi}}, "exponent": i(2)}, []any{[]any{"85070591730234615847396907784232501249"}}, "matrix", 12},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.fn(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			got, e = tt.fn(ctx, tt.in)
			if got != nil || !al.Is(e, al.Canceled) {
				t.Fatal("cancel", e)
			}
			over := al.Inputs{}
			for k, v := range tt.in {
				over[k] = v
			}
			over[tt.key] = make([]any, tt.cap+1)
			got, e = tt.fn(t.Context(), over)
			if got != nil || !al.Is(e, al.Limit) {
				t.Fatal("cap", e)
			}
		})
	}
	bad := []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{exactModelSimplex, al.Inputs{"samples": []any{i(1)}, "target": i(-1)}},
		{exactModelAllocation, al.Inputs{"rows": []any{al.Inputs{"desired": i(1), "capacity": i(-1)}}, "target": i(0)}},
		{exactModelIsotonic, al.Inputs{"rows": []any{al.Inputs{"value": i(1), "weight": i(0)}}}},
		{exactModelKMedian, al.Inputs{"samples": []any{i(1)}, "cluster_count": i(2)}},
		{exactModelSearchTree, al.Inputs{"frequencies": []any{i(-1)}}},
		{exactModelMatrixPower, al.Inputs{"matrix": []any{[]any{i(1), i(2)}}, "exponent": i(0)}},
	}
	for j, tt := range bad {
		got, e := tt.fn(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad %d: %v %v", j, got, e)
		}
	}
}
