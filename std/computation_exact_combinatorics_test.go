package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactCombinatorics(t *testing.T) {
	i := func(v int64) int64 { return v }
	hi, lo := int64(math.MaxInt64), int64(math.MinInt64)
	interval := func(a, b int64) al.Inputs { return al.Inputs{"start": a, "end": b} }
	cover := func(a, b, c int64) al.Inputs { return al.Inputs{"start": a, "end": b, "cost": c} }
	tests := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		key  string
		cap  int
	}{
		{"subset", combinatoricSubsetCount, al.Inputs{"samples": []any{i(0), i(0), i(1), i(1)}, "target": i(1)}, "8", "samples", 256},
		{"composition", combinatoricCompositionCount, al.Inputs{"capacities": []any{i(2), i(2), i(2)}, "target": i(3)}, "7", "capacities", 128},
		{"rank", combinatoricRank, al.Inputs{"population": i(5), "selected": []any{i(1), i(3)}}, al.Inputs{"rank": "5", "total": "10", "choose": i(2)}, "selected", 256},
		{"unrank", combinatoricUnrank, al.Inputs{"population": i(5), "choose": i(2), "rank": "5"}, []any{i(1), i(3)}, "", 0},
		{"stab", combinatoricStabbing, al.Inputs{"rows": []any{interval(lo, 0), interval(-1, 1), interval(0, hi)}}, al.Inputs{"count": i(2), "points": []any{i(-1), hi - 1}}, "rows", 4096},
		{"cover", combinatoricIntervalCover, al.Inputs{"rows": []any{cover(lo, 0, hi), cover(0, hi, hi)}, "start": lo, "end": hi}, al.Inputs{"feasible": true, "total_cost": "18446744073709551614", "selected_ordinals": []any{i(0), i(1)}}, "rows", 512},
		{"cover_impossible", combinatoricIntervalCover, al.Inputs{"rows": []any{cover(0, 1, 1), cover(2, 3, 1)}, "start": i(0), "end": i(3)}, al.Inputs{"feasible": false, "total_cost": nil, "selected_ordinals": []any{}}, "rows", 512},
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
			if tt.key != "" {
				over[tt.key] = make([]any, tt.cap+1)
			} else {
				over["population"] = i(257)
			}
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
		{combinatoricSubsetCount, al.Inputs{"samples": []any{i(-1)}, "target": i(0)}},
		{combinatoricCompositionCount, al.Inputs{"capacities": []any{i(-1)}, "target": i(0)}},
		{combinatoricRank, al.Inputs{"population": i(3), "selected": []any{i(1), i(1)}}},
		{combinatoricUnrank, al.Inputs{"population": i(3), "choose": i(1), "rank": "03"}},
		{combinatoricStabbing, al.Inputs{"rows": []any{interval(1, 1)}}},
		{combinatoricIntervalCover, al.Inputs{"start": i(0), "end": i(1), "rows": []any{cover(3, 4, -1)}}},
	}
	for j, tt := range bad {
		got, e := tt.fn(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad %d: %v %v", j, got, e)
		}
	}
}
