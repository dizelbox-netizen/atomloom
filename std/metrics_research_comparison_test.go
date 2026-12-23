package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestResearchComparisonMetrics(t *testing.T) {
	i := func(x int64) int64 { return x }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	const lo, hi = int64(math.MinInt64), int64(math.MaxInt64)
	tests := []struct {
		name   string
		run    func(context.Context, al.Inputs) (any, error)
		in     al.Inputs
		want   any
		capKey string
		cap    int
	}{
		{"ap", compareAveragePrecision, al.Inputs{"rows": []any{al.Inputs{"score": hi, "actual": true}, al.Inputs{"score": hi, "actual": false}, al.Inputs{"score": lo, "actual": true}}}, al.Inputs{"positives": i(2), "negatives": i(1), "average_precision": rat("7", "12")}, "rows", 1024},
		{"ap_undefined", compareAveragePrecision, al.Inputs{"rows": []any{al.Inputs{"score": i(0), "actual": false}}}, al.Inputs{"positives": i(0), "negatives": i(1), "average_precision": nil}, "rows", 1024},
		{"crps", compareEnsembleCRPS, al.Inputs{"rows": []any{al.Inputs{"actual": i(0), "ensemble": []any{i(-1), i(1)}}}}, al.Inputs{"count": i(1), "ensemble_members": i(2), "mean_crps": rat("1", "2")}, "rows", 1024},
		{"energy", compareEnergyDistance, al.Inputs{"left": []any{lo}, "right": []any{hi}}, al.Inputs{"left_count": i(1), "right_count": i(1), "energy_distance_squared": rat("36893488147419103230", "1")}, "left", 2048},
		{"shift", compareMedianShift, al.Inputs{"left": []any{i(0), i(2)}, "right": []any{i(5), i(6)}}, al.Inputs{"left_count": i(2), "right_count": i(2), "pairs": i(4), "median_shift": rat("9", "2")}, "left", 256},
		{"concordance", compareConcordance, al.Inputs{"rows": []any{al.Inputs{"x": i(1), "y": i(2)}, al.Inputs{"x": i(2), "y": i(3)}}}, al.Inputs{"count": i(2), "concordance_correlation": rat("1", "3")}, "rows", 4096},
		{"concordance_undefined", compareConcordance, al.Inputs{"rows": []any{al.Inputs{"x": hi, "y": hi}, al.Inputs{"x": hi, "y": hi}}}, al.Inputs{"count": i(2), "concordance_correlation": nil}, "rows", 4096},
		{"skill", compareBaselineSkill, al.Inputs{"rows": []any{al.Inputs{"actual": i(0), "prediction": i(1), "baseline": i(2)}}}, al.Inputs{"count": i(1), "model_mse": rat("1", "1"), "baseline_mse": rat("4", "1"), "skill": rat("3", "4")}, "rows", 4096},
		{"skill_undefined", compareBaselineSkill, al.Inputs{"rows": []any{al.Inputs{"actual": hi, "prediction": hi, "baseline": hi}}}, al.Inputs{"count": i(1), "model_mse": rat("0", "1"), "baseline_mse": rat("0", "1"), "skill": nil}, "rows", 4096},
		{"kappa", compareCohenKappa, al.Inputs{"class_count": i(2), "rows": []any{al.Inputs{"left": i(0), "right": i(0)}, al.Inputs{"left": i(0), "right": i(1)}, al.Inputs{"left": i(1), "right": i(1)}}}, al.Inputs{"count": i(3), "agreements": i(2), "observed_agreement": rat("2", "3"), "expected_agreement": rat("4", "9"), "kappa": rat("2", "5")}, "rows", 4096},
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
		{compareAveragePrecision, al.Inputs{"rows": []any{al.Inputs{"score": i(1), "actual": i(1)}}}},
		{compareEnsembleCRPS, al.Inputs{"rows": []any{al.Inputs{"actual": i(1), "ensemble": []any{}}}}},
		{compareEnergyDistance, al.Inputs{"left": []any{i(0)}, "right": []any{true}}},
		{compareMedianShift, al.Inputs{"left": []any{i(0)}, "right": []any{}}},
		{compareConcordance, al.Inputs{"rows": []any{al.Inputs{"x": i(0), "y": i(1)}}}},
		{compareBaselineSkill, al.Inputs{"rows": []any{al.Inputs{"actual": i(0), "prediction": i(1), "baseline": i(2), "extra": i(0)}}}},
		{compareCohenKappa, al.Inputs{"class_count": i(2), "rows": []any{al.Inputs{"left": i(0), "right": i(2)}}}},
	}
	for j, tt := range bad {
		got, e := tt.run(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad %d: %v %v", j, got, e)
		}
	}
}
