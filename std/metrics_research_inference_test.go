package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestResearchInferenceMetrics(t *testing.T) {
	i := func(x int64) int64 { return x }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	pair := func(a, b int64) al.Inputs { return al.Inputs{"left": a, "right": b} }
	cell := func(a, b, c, d int64) al.Inputs { return al.Inputs{"a": a, "b": b, "c": c, "d": d} }
	unit := func(v ...any) al.Inputs { return al.Inputs{"ratings": v} }
	tests := []struct {
		name   string
		run    func(context.Context, al.Inputs) (any, error)
		in     al.Inputs
		want   any
		capKey string
		cap    int
	}{
		{"brier", inferenceBrier, al.Inputs{"rows": []any{al.Inputs{"score": i(1), "actual": true}, al.Inputs{"score": i(1), "actual": false}}, "scale": i(2)}, al.Inputs{"count": i(2), "groups": i(1), "positive_count": i(1), "brier": rat("1", "4"), "reliability": rat("0", "1"), "resolution": rat("0", "1"), "uncertainty": rat("1", "4")}, "rows", 1024},
		{"swap", inferenceSwap, al.Inputs{"rows": []any{pair(0, 1), pair(0, 2), pair(0, 0)}}, al.Inputs{"nonzero": i(2), "zeros": i(1), "observed_sum": "3", "assignments": i(4), "extreme_assignments": i(2), "two_sided_p": rat("1", "2")}, "rows", 16},
		{"wide", inferenceSwap, al.Inputs{"rows": []any{pair(math.MinInt64, math.MaxInt64)}}, al.Inputs{"nonzero": i(1), "zeros": i(0), "observed_sum": "18446744073709551615", "assignments": i(2), "extreme_assignments": i(2), "two_sided_p": rat("1", "1")}, "rows", 16},
		{"wilcoxon", inferenceWilcoxon, al.Inputs{"rows": []any{pair(0, 1), pair(1, 0), pair(0, 2)}}, al.Inputs{"nonzero": i(3), "zeros": i(0), "positive_rank_twice": i(9), "negative_rank_twice": i(3), "assignments": "8", "extreme_assignments": "6", "two_sided_p": rat("3", "4")}, "rows", 64},
		{"fisher", inferenceFisher, al.Inputs{"table": cell(1, 0, 0, 1)}, al.Inputs{"total": i(2), "possible_tables": i(2), "observed_probability": rat("1", "2"), "two_sided_p": rat("1", "1")}, "", 0},
		{"mh", inferenceMH, al.Inputs{"strata": []any{cell(1, 2, 3, 4), cell(2, 1, 1, 2)}}, al.Inputs{"strata": i(2), "weighted_cross_ad": rat("16", "15"), "weighted_cross_bc": rat("23", "30"), "odds_ratio": rat("32", "23")}, "strata", 128},
		{"prefix", inferencePrefix, al.Inputs{"left": []any{"a", "b", "c"}, "right": []any{"b", "a", "d"}, "depth": i(3), "persistence": i(1), "scale": i(2)}, al.Inputs{"depth": i(3), "shared_at_depth": i(2), "weighted_prefix_overlap": rat("8", "21")}, "left", 256},
		{"alpha", inferenceAlpha, al.Inputs{"class_count": i(2), "units": []any{unit(i(0), i(1)), unit(i(1), i(1), nil), unit(i(0), nil)}}, al.Inputs{"units": i(3), "used_units": i(2), "usable_ratings": i(4), "observed_disagreement": rat("1", "2"), "expected_disagreement": rat("1", "2"), "alpha": rat("0", "1")}, "units", 512},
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
				t.Fatal("cancellation", e)
			}
			over := al.Inputs{}
			for k, v := range tt.in {
				over[k] = v
			}
			if tt.capKey != "" {
				over[tt.capKey] = make([]any, tt.cap+1)
			} else {
				over["table"] = cell(513, 0, 0, 0)
			}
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
		{inferenceBrier, al.Inputs{"scale": i(1), "rows": []any{al.Inputs{"score": i(2), "actual": true}}}},
		{inferenceSwap, al.Inputs{"rows": []any{al.Inputs{"left": true, "right": i(1)}}}},
		{inferenceWilcoxon, al.Inputs{"rows": []any{al.Inputs{"left": i(0), "right": i(1), "extra": i(2)}}}},
		{inferenceFisher, al.Inputs{"table": cell(0, 0, 0, 0)}},
		{inferenceMH, al.Inputs{"strata": []any{cell(1, -1, 2, 3)}}},
		{inferencePrefix, al.Inputs{"left": []any{"a", "a"}, "right": []any{"a", "b"}, "depth": i(2), "persistence": i(1), "scale": i(2)}},
		{inferenceAlpha, al.Inputs{"class_count": i(2), "units": []any{unit(i(2), nil)}}},
	}
	for j, tt := range bad {
		got, e := tt.run(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad %d: %v %v", j, got, e)
		}
	}
}
