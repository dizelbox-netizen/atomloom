package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactCalibrationDesign(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	pair := func(n, d int64) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	stratum := func(n int64, v ...int64) al.Inputs { return al.Inputs{"population": n, "samples": ints(v...)} }
	plan := func(n, l, h int64) al.Inputs {
		return al.Inputs{"population": n, "variance_numerator": int64(1), "variance_denominator": int64(1), "min_sample": l, "max_sample": h}
	}
	obs := func(o, p int64) al.Inputs { return al.Inputs{"observed": o, "predicted": p} }
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		name string
		f    fn
		in   al.Inputs
		want any
	}{
		{"ratio", cal42Ratio, al.Inputs{"rows": []any{pair(2, 1), pair(6, 2)}}, al.Inputs{"count": int64(2), "mean_numerator": rat("4", "1"), "mean_denominator": rat("3", "2"), "defined": true, "ratio": rat("8", "3"), "residual_sample_variance": rat("8", "9"), "delta_variance": rat("16", "81")}},
		{"stratified", cal42Stratified, al.Inputs{"strata": []any{stratum(4, 1, 3), stratum(2, 4, 6)}}, al.Inputs{"total_population": "6", "mean": rat("3", "1"), "variance": rat("2", "9"), "variance_defined": true, "strata": []any{al.Inputs{"population": int64(4), "sample_count": int64(2), "mean": rat("2", "1"), "sample_variance": rat("2", "1"), "variance_numerator_component": rat("8", "1")}, al.Inputs{"population": int64(2), "sample_count": int64(2), "mean": rat("5", "1"), "sample_variance": rat("2", "1"), "variance_numerator_component": rat("0", "1")}}}},
		{"allocation", cal42Allocation, al.Inputs{"strata": []any{plan(4, 1, 4), plan(2, 1, 2)}, "budget": int64(3)}, al.Inputs{"possible": true, "allocation": ints(2, 1), "modeled_variance": rat("1", "6")}},
		{"conformal", cal42Conformal, al.Inputs{"calibration": []any{obs(2, 1), obs(4, 2)}, "prediction": int64(5), "alpha_numerator": int64(1), "alpha_denominator": int64(3)}, al.Inputs{"calibration_count": int64(2), "rank": int64(2), "finite": true, "radius": "2", "lower": "3", "upper": "7"}},
		{"conformal_unbounded", cal42Conformal, al.Inputs{"calibration": []any{obs(2, 1)}, "prediction": int64(5), "alpha_numerator": int64(1), "alpha_denominator": int64(3)}, al.Inputs{"calibration_count": int64(1), "rank": int64(2), "finite": false, "radius": nil, "lower": nil, "upper": nil}},
		{"bibd", cal42BIBD, al.Inputs{"treatments": int64(3), "blocks": []any{ints(0, 1), ints(0, 2), ints(1, 2)}}, al.Inputs{"block_sizes": ints(2, 2, 2), "replications": ints(2, 2, 2), "pair_counts": []any{ints(0, 1, 1), ints(1, 0, 1), ints(1, 1, 0)}, "uniform_block_size": true, "uniform_replication": true, "uniform_pair_count": true, "balanced_incomplete": true}},
		{"contrasts", cal42Contrasts, al.Inputs{"contrasts": []any{ints(1, -1, 0), ints(1, 1, -2)}, "weights": ints(1, 1, 1)}, al.Inputs{"weighted_sums": []any{"0", "0"}, "weighted_gram": []any{[]any{"2", "0"}, []any{"0", "6"}}, "centered": true, "pairwise_orthogonal": true, "nonzero": true, "valid_orthogonal_contrasts": true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.f(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, stop := context.WithCancel(t.Context())
			stop()
			if got, e := tt.f(ctx, tt.in); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("cancel %v %v", got, e)
			}
		})
	}
	for _, tt := range []struct {
		f    fn
		in   al.Inputs
		code al.Code
	}{
		{cal42Ratio, al.Inputs{"rows": []any{pair(1, 1)}}, al.Invalid},
		{cal42Stratified, al.Inputs{"strata": []any{stratum(1, 1, 2)}}, al.Invalid},
		{cal42Allocation, al.Inputs{"strata": []any{plan(2, 1, 3)}, "budget": int64(1)}, al.Invalid},
		{cal42Conformal, al.Inputs{"calibration": []any{obs(2, 1)}, "prediction": int64(5), "alpha_numerator": int64(1), "alpha_denominator": int64(1)}, al.Invalid},
		{cal42BIBD, al.Inputs{"treatments": int64(2), "blocks": []any{ints(0, 0)}}, al.Invalid},
		{cal42Contrasts, al.Inputs{"contrasts": []any{ints(1)}, "weights": ints(0)}, al.Invalid},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal got %v %v want %v", got, e, tt.code)
		}
	}
}
