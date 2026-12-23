package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestResearchExtendedMetrics(t *testing.T) {
	i := func(x int64) int64 { return x }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	const lo, hi = int64(math.MinInt64), int64(math.MaxInt64)
	obs := []any{al.Inputs{"id": "a", "tick": i(2), "event": true}, al.Inputs{"id": "b", "tick": i(4), "event": false}}
	cell := func(r, c, n int64) al.Inputs { return al.Inputs{"row": r, "column": c, "count": n} }
	tests := []struct {
		name   string
		run    func(context.Context, al.Inputs) (any, error)
		in     al.Inputs
		want   any
		capKey string
		cap    int
	}{
		{"weighted", extendedWeightedMoments, al.Inputs{"rows": []any{al.Inputs{"value": i(0), "weight": i(1)}, al.Inputs{"value": i(2), "weight": i(3)}}}, al.Inputs{"count": i(2), "total_weight": "4", "mean": rat("3", "2"), "population_variance": rat("3", "4")}, "rows", 4096},
		{"trim", extendedTrimmedMean, al.Inputs{"samples": []any{i(1000), i(1), i(100), i(0), i(2)}, "trim": i(1)}, al.Inputs{"count": i(5), "retained": i(3), "trimmed_mean": rat("103", "3"), "winsorized_mean": rat("204", "5")}, "samples", 4096},
		{"gini", extendedGiniDifference, al.Inputs{"samples": []any{lo, i(0), hi}}, al.Inputs{"count": i(3), "pairs": i(3), "mean_absolute_pair_difference": rat("12297829382473034410", "1")}, "samples", 4096},
		{"contingency", extendedContingency, al.Inputs{"cells": []any{cell(0, 0, 5), cell(1, 1, 5)}, "row_count": i(2), "column_count": i(2)}, al.Inputs{"total": "10", "degrees_of_freedom": i(1), "pearson_chi_squared": rat("10", "1"), "cramers_v_squared": rat("1", "1")}, "cells", 256},
		{"rolling", extendedRollingSlope, al.Inputs{"samples": []any{lo, hi, lo}, "window": i(2)}, []any{al.Inputs{"start": i(0), "end": i(2), "slope": rat("18446744073709551615", "1")}, al.Inputs{"start": i(1), "end": i(3), "slope": rat("-18446744073709551615", "1")}}, "samples", 2048},
		{"mrr", extendedMRR, al.Inputs{"ranks": []any{i(1), i(2), nil}}, al.Inputs{"count": i(3), "hits": i(2), "mean_reciprocal_rank": rat("1", "2")}, "ranks", 4096},
		{"rmst", extendedRMST, al.Inputs{"observations": obs, "horizon": i(4)}, al.Inputs{"count": i(2), "horizon": i(4), "restricted_mean": rat("3", "1")}, "observations", 256},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.run(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v err=%v want %#v", got, e, tt.want)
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
		{extendedWeightedMoments, al.Inputs{"rows": []any{al.Inputs{"value": i(2), "weight": i(0)}}}},
		{extendedTrimmedMean, al.Inputs{"samples": []any{i(1), i(2)}, "trim": i(1)}},
		{extendedGiniDifference, al.Inputs{"samples": []any{i(1)}}},
		{extendedContingency, al.Inputs{"row_count": i(2), "column_count": i(2), "cells": []any{cell(0, 0, hi), cell(0, 0, 1), cell(1, 1, 1)}}},
		{extendedContingency, al.Inputs{"row_count": i(2), "column_count": i(2), "cells": []any{cell(0, 0, 1), cell(1, 0, 1)}}},
		{extendedRollingSlope, al.Inputs{"samples": []any{i(1), i(2)}, "window": i(3)}},
		{extendedMRR, al.Inputs{"ranks": []any{i(1025)}}},
		{extendedRMST, al.Inputs{"observations": obs, "horizon": i(5)}},
	}
	for j, tt := range bad {
		got, e := tt.run(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad %d: %v %v", j, got, e)
		}
	}
}
