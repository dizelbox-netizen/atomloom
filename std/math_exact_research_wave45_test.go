package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactResearchWave45(t *testing.T) {
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		f    fn
		in   al.Inputs
		want any
	}{
		{research45Chao, al.Inputs{"counts": []any{int64(1), int64(1), int64(2), int64(5)}}, al.Inputs{"observed_richness": int64(4), "total_observations": "9", "singletons": int64(2), "doubletons": int64(1), "estimated_unseen": al.Inputs{"numerator": "1", "denominator": "2"}, "estimated_richness": al.Inputs{"numerator": "9", "denominator": "2"}}},
		{research45Moran, al.Inputs{"values": []any{int64(0), int64(2), int64(5)}, "edges": []any{al.Inputs{"from": int64(0), "to": int64(1), "weight": int64(2)}, al.Inputs{"from": int64(1), "to": int64(2), "weight": int64(1)}}}, al.Inputs{"node_count": int64(3), "edge_count": int64(2), "undirected_weight_sum": "3", "moran_i": al.Inputs{"numerator": "1", "denominator": "19"}, "randomization_expectation": al.Inputs{"numerator": "-1", "denominator": "2"}}},
		{research45Lack, al.Inputs{"rows": []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(0), "y": int64(2)}, al.Inputs{"x": int64(1), "y": int64(1)}, al.Inputs{"x": int64(2), "y": int64(4)}}}, al.Inputs{"row_count": int64(4), "distinct_x_count": int64(3), "slope": al.Inputs{"numerator": "15", "denominator": "11"}, "intercept": al.Inputs{"numerator": "8", "denominator": "11"}, "pure_error_ss": al.Inputs{"numerator": "2", "denominator": "1"}, "lack_of_fit_ss": al.Inputs{"numerator": "18", "denominator": "11"}, "residual_ss": al.Inputs{"numerator": "40", "denominator": "11"}, "lack_of_fit_df": int64(1), "pure_error_df": int64(1), "f_statistic": al.Inputs{"numerator": "9", "denominator": "11"}}},
		{research45Blom, al.Inputs{"pairs": []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(1), "y": int64(2)}, al.Inputs{"x": int64(2), "y": int64(1)}, al.Inputs{"x": int64(3), "y": int64(3)}}}, al.Inputs{"count": int64(4), "median_x": al.Inputs{"numerator": "3", "denominator": "2"}, "median_y": al.Inputs{"numerator": "3", "denominator": "2"}, "concordant_quadrants": int64(2), "discordant_quadrants": int64(2), "median_ties_excluded": int64(0), "beta": al.Inputs{"numerator": "0", "denominator": "1"}}},
		{research45NegBin, al.Inputs{"successes": int64(3), "failures": int64(2), "p_numerator": int64(1), "p_denominator": int64(2)}, al.Inputs{"probability": al.Inputs{"numerator": "3", "denominator": "16"}, "mean_failures": al.Inputs{"numerator": "3", "denominator": "1"}, "failure_variance": al.Inputs{"numerator": "6", "denominator": "1"}}},
		{research45Fano, al.Inputs{"counts": []any{int64(0), int64(1), int64(4)}}, al.Inputs{"count": int64(3), "mean": al.Inputs{"numerator": "5", "denominator": "3"}, "sample_variance": al.Inputs{"numerator": "13", "denominator": "3"}, "dispersion_index": al.Inputs{"numerator": "13", "denominator": "5"}}},
	} {
		got, e := tt.f(t.Context(), tt.in)
		if e != nil || !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("got %#v %v want %#v", got, e, tt.want)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, e := tt.f(ctx, tt.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("cancel: %v %v", got, e)
		}
	}
	for _, tt := range []struct {
		f  fn
		in al.Inputs
	}{
		{research45Chao, al.Inputs{"counts": []any{int64(0), int64(1)}}},
		{research45Chao, al.Inputs{"counts": []any{true}}},
		{research45Moran, al.Inputs{"values": []any{int64(1), int64(1)}, "edges": []any{al.Inputs{"from": int64(0), "to": int64(1), "weight": int64(1)}}}},
		{research45Moran, al.Inputs{"values": []any{int64(0), int64(1)}, "edges": []any{al.Inputs{"from": int64(1), "to": int64(0), "weight": int64(1)}}}},
		{research45Moran, al.Inputs{"values": []any{int64(0), int64(1)}, "edges": []any{al.Inputs{"from": int64(0), "to": int64(1), "weight": int64(1)}, al.Inputs{"from": int64(0), "to": int64(1), "weight": int64(2)}}}},
		{research45Moran, al.Inputs{"values": []any{int64(0), int64(1)}, "edges": []any{al.Inputs{"from": int64(0), "to": int64(1), "weight": int64(0)}}}},
		{research45Lack, al.Inputs{"rows": []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(1), "y": int64(1)}, al.Inputs{"x": int64(2), "y": int64(2)}}}},
		{research45Lack, al.Inputs{"rows": []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(1), "y": int64(1)}, al.Inputs{"x": int64(2), "y": int64(2)}}}},
		{research45Lack, al.Inputs{"rows": []any{al.Inputs{"x": int64(1), "y": int64(1)}, al.Inputs{"x": int64(1), "y": int64(2)}, al.Inputs{"x": int64(2), "y": int64(3)}, al.Inputs{"x": int64(2), "y": int64(4)}}}},
		{research45Blom, al.Inputs{"pairs": []any{al.Inputs{"x": int64(0), "y": int64(1)}, al.Inputs{"x": int64(0), "y": int64(2)}}}},
		{research45Blom, al.Inputs{"pairs": []any{al.Inputs{"x": int64(0), "y": int64(1), "z": int64(2)}, al.Inputs{"x": int64(1), "y": int64(2)}}}},
		{research45NegBin, al.Inputs{"successes": int64(0), "failures": int64(2), "p_numerator": int64(1), "p_denominator": int64(2)}},
		{research45NegBin, al.Inputs{"successes": int64(1), "failures": int64(256), "p_numerator": int64(1), "p_denominator": int64(2)}},
		{research45NegBin, al.Inputs{"successes": int64(2), "failures": int64(1), "p_numerator": int64(0), "p_denominator": int64(2)}},
		{research45Fano, al.Inputs{"counts": []any{int64(0), int64(0)}}},
		{research45Fano, al.Inputs{"counts": []any{int64(2), int64(-1)}}},
		{research45Fano, al.Inputs{"counts": []any{int64(1)}}},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || e == nil {
			t.Fatalf("expected atomic refusal: %#v %v", got, e)
		}
	}
}
