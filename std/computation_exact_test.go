package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactComputation(t *testing.T) {
	i := func(x int64) int64 { return x }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	const lo, hi = int64(math.MinInt64), int64(math.MaxInt64)
	interval := func(a, b, v int64) al.Inputs { return al.Inputs{"start": a, "end": b, "value": v} }
	edges := func(field string, a, b, w int64) al.Inputs { return al.Inputs{"from": a, "to": b, field: w} }
	cover := func(cost int64, member ...any) al.Inputs { return al.Inputs{"cost": cost, "members": member} }
	tests := []struct {
		name   string
		run    func(context.Context, al.Inputs) (any, error)
		in     al.Inputs
		want   any
		capKey string
		cap    int
	}{
		{"schedule", exactSchedule, al.Inputs{"rows": []any{interval(0, hi, hi), interval(lo, 0, hi), interval(lo, hi, hi)}}, al.Inputs{"total_value": "18446744073709551614", "selected_ordinals": []any{i(1), i(0)}}, "rows", 4096},
		{"cover", exactCover, al.Inputs{"universe_count": i(2), "rows": []any{cover(hi, i(0)), cover(hi, i(1)), cover(hi, i(0)), cover(hi, i(1))}}, al.Inputs{"feasible": true, "total_cost": "18446744073709551614", "selected_ordinals": []any{i(0), i(1)}}, "rows", 18},
		{"cover_impossible", exactCover, al.Inputs{"universe_count": i(2), "rows": []any{cover(1, i(0))}}, al.Inputs{"feasible": false, "total_cost": nil, "selected_ordinals": []any{}}, "rows", 18},
		{"shortest", exactShortest, al.Inputs{"node_count": i(3), "source": i(0), "target": i(2), "edges": []any{edges("cost", 0, 1, hi), edges("cost", 1, 2, hi)}}, al.Inputs{"reachable": true, "distance": "18446744073709551614", "nodes": []any{i(0), i(1), i(2)}, "edge_ordinals": []any{i(0), i(1)}}, "edges", 4096},
		{"flow", exactFlow, al.Inputs{"node_count": i(2), "source": i(0), "target": i(1), "edges": []any{edges("capacity", 0, 1, hi), edges("capacity", 0, 1, hi)}}, al.Inputs{"maximum_flow": "18446744073709551614", "cut_capacity": "18446744073709551614", "source_side": []any{i(0)}, "edge_flows": []any{al.Inputs{"edge_ordinal": i(0), "flow": hi}, al.Inputs{"edge_ordinal": i(1), "flow": hi}}}, "edges", 512},
		{"forest", exactForest, al.Inputs{"node_count": i(4), "edges": []any{edges("weight", 0, 1, lo), edges("weight", 1, 2, lo), edges("weight", 0, 2, hi)}}, al.Inputs{"components": i(2), "total_weight": "-18446744073709551616", "edge_ordinals": []any{i(0), i(1)}}, "edges", 4096},
		{"lcs", exactLCS, al.Inputs{"left": []any{i(1), i(2), i(3)}, "right": []any{i(2), i(1), i(3)}}, al.Inputs{"length": i(2), "matches": []any{al.Inputs{"left_ordinal": i(1), "right_ordinal": i(0)}, al.Inputs{"left_ordinal": i(2), "right_ordinal": i(2)}}}, "left", 512},
		{"segments", exactSegments, al.Inputs{"samples": []any{i(0), i(0), i(10), i(10)}, "segment_count": i(2)}, al.Inputs{"total_sse": rat("0", "1"), "segments": []any{al.Inputs{"start": i(0), "end": i(2), "mean": rat("0", "1"), "sse": rat("0", "1")}, al.Inputs{"start": i(2), "end": i(4), "mean": rat("10", "1"), "sse": rat("0", "1")}}}, "samples", 128},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.run(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			got, e = tt.run(ctx, tt.in)
			if got != nil || !al.Is(e, al.Canceled) {
				t.Fatal("canceled", e)
			}
			over := al.Inputs{}
			for k, v := range tt.in {
				over[k] = v
			}
			over[tt.capKey] = make([]any, tt.cap+1)
			got, e = tt.run(t.Context(), over)
			if got != nil || !al.Is(e, al.Limit) {
				t.Fatal("cap", e)
			}
		})
	}
	bad := []struct {
		run func(context.Context, al.Inputs) (any, error)
		in  al.Inputs
	}{
		{exactSchedule, al.Inputs{"rows": []any{interval(0, 0, 1)}}},
		{exactCover, al.Inputs{"universe_count": i(1), "rows": []any{cover(1, i(0), i(0))}}},
		{exactShortest, al.Inputs{"node_count": i(2), "source": i(0), "target": i(1), "edges": []any{edges("cost", 0, 1, -1)}}},
		{exactFlow, al.Inputs{"node_count": i(2), "source": i(0), "target": i(0), "edges": []any{}}},
		{exactForest, al.Inputs{"node_count": i(2), "edges": []any{edges("weight", 0, 0, 1)}}},
		{exactLCS, al.Inputs{"left": []any{true}, "right": []any{}}},
		{exactSegments, al.Inputs{"samples": []any{i(1)}, "segment_count": i(2)}},
	}
	for j, tt := range bad {
		got, e := tt.run(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad %d: %v %v", j, got, e)
		}
	}
}
