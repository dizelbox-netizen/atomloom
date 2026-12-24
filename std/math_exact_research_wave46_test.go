package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactResearchWave46(t *testing.T) {
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		f    fn
		in   al.Inputs
		want any
	}{
		{research46Influence, al.Inputs{"rows": []any{al.Inputs{"x": int64(0), "y": int64(1)}, al.Inputs{"x": int64(1), "y": int64(0)}, al.Inputs{"x": int64(2), "y": int64(4)}, al.Inputs{"x": int64(3), "y": int64(2)}}}, al.Inputs{"count": int64(4), "slope": al.Inputs{"numerator": "7", "denominator": "10"}, "intercept": al.Inputs{"numerator": "7", "denominator": "10"}, "residual_mean_square": al.Inputs{"numerator": "63", "denominator": "20"}, "observations": []any{al.Inputs{"ordinal": int64(0), "residual": al.Inputs{"numerator": "3", "denominator": "10"}, "leverage": al.Inputs{"numerator": "7", "denominator": "10"}, "cook_distance": al.Inputs{"numerator": "1", "denominator": "9"}}, al.Inputs{"ordinal": int64(1), "residual": al.Inputs{"numerator": "-7", "denominator": "5"}, "leverage": al.Inputs{"numerator": "3", "denominator": "10"}, "cook_distance": al.Inputs{"numerator": "4", "denominator": "21"}}, al.Inputs{"ordinal": int64(2), "residual": al.Inputs{"numerator": "19", "denominator": "10"}, "leverage": al.Inputs{"numerator": "3", "denominator": "10"}, "cook_distance": al.Inputs{"numerator": "361", "denominator": "1029"}}, al.Inputs{"ordinal": int64(3), "residual": al.Inputs{"numerator": "-4", "denominator": "5"}, "leverage": al.Inputs{"numerator": "7", "denominator": "10"}, "cook_distance": al.Inputs{"numerator": "64", "denominator": "81"}}}}},
		{research46Benefit, al.Inputs{"rows": []any{al.Inputs{"score": int64(0), "event": false}, al.Inputs{"score": int64(2), "event": true}, al.Inputs{"score": int64(4), "event": false}, al.Inputs{"score": int64(4), "event": true}}, "threshold": int64(2), "scale": int64(4)}, al.Inputs{"count": int64(4), "event_count": int64(2), "true_positive": int64(2), "false_positive": int64(1), "threshold": al.Inputs{"numerator": "1", "denominator": "2"}, "model_net_benefit": al.Inputs{"numerator": "1", "denominator": "4"}, "treat_all_net_benefit": al.Inputs{"numerator": "0", "denominator": "1"}, "treat_none_net_benefit": al.Inputs{"numerator": "0", "denominator": "1"}}},
		{research46Bland, al.Inputs{"pairs": []any{al.Inputs{"left": int64(1), "right": int64(2)}, al.Inputs{"left": int64(4), "right": int64(3)}, al.Inputs{"left": int64(8), "right": int64(11)}}}, al.Inputs{"count": int64(3), "mean_difference": al.Inputs{"numerator": "1", "denominator": "1"}, "difference_sample_variance": al.Inputs{"numerator": "4", "denominator": "1"}, "mean_pair_average": al.Inputs{"numerator": "29", "denominator": "6"}, "difference_slope_on_pair_average": al.Inputs{"numerator": "9", "denominator": "26"}, "difference_intercept": al.Inputs{"numerator": "-35", "denominator": "52"}, "regression_residual_mean_square": al.Inputs{"numerator": "50", "denominator": "13"}}},
		{research46PartialROC, al.Inputs{"rows": []any{al.Inputs{"score": int64(4), "event": true}, al.Inputs{"score": int64(4), "event": false}, al.Inputs{"score": int64(2), "event": true}, al.Inputs{"score": int64(0), "event": false}}, "fpr_numerator": int64(1), "fpr_denominator": int64(4)}, al.Inputs{"positive_count": int64(2), "negative_count": int64(2), "fpr_limit": al.Inputs{"numerator": "1", "denominator": "4"}, "partial_auc": al.Inputs{"numerator": "1", "denominator": "32"}, "mean_tpr_over_fpr": al.Inputs{"numerator": "1", "denominator": "8"}}},
		{research46Hotelling, al.Inputs{"observations": []any{[]any{int64(0), int64(0)}, []any{int64(1), int64(0)}, []any{int64(0), int64(1)}, []any{int64(3), int64(2)}}, "null_mean": []any{int64(0), int64(0)}}, al.Inputs{"observation_count": int64(4), "dimension": int64(2), "mean_difference": []any{al.Inputs{"numerator": "1", "denominator": "1"}, al.Inputs{"numerator": "3", "denominator": "4"}}, "t_squared": al.Inputs{"numerator": "13", "denominator": "5"}, "f_statistic": al.Inputs{"numerator": "13", "denominator": "15"}, "numerator_df": int64(2), "denominator_df": int64(2)}},
		{research46Oaxaca, al.Inputs{"rows": []any{al.Inputs{"group": int64(0), "x": int64(0), "y": int64(1)}, al.Inputs{"group": int64(0), "x": int64(1), "y": int64(3)}, al.Inputs{"group": int64(1), "x": int64(1), "y": int64(2)}, al.Inputs{"group": int64(1), "x": int64(3), "y": int64(8)}}}, al.Inputs{"group0_count": int64(2), "group1_count": int64(2), "group0_slope": al.Inputs{"numerator": "2", "denominator": "1"}, "group1_slope": al.Inputs{"numerator": "3", "denominator": "1"}, "group0_intercept": al.Inputs{"numerator": "1", "denominator": "1"}, "group1_intercept": al.Inputs{"numerator": "-1", "denominator": "1"}, "mean_gap_1_minus_0": al.Inputs{"numerator": "3", "denominator": "1"}, "endowment_component": al.Inputs{"numerator": "3", "denominator": "1"}, "coefficient_component": al.Inputs{"numerator": "0", "denominator": "1"}}},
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
		{research46Influence, al.Inputs{"rows": []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(0), "y": int64(1)}, al.Inputs{"x": int64(0), "y": int64(2)}, al.Inputs{"x": int64(1), "y": int64(4)}}}},
		{research46Influence, al.Inputs{"rows": []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(1), "y": int64(1)}, al.Inputs{"x": int64(2), "y": int64(2)}, al.Inputs{"x": int64(3), "y": int64(3)}}}},
		{research46Influence, al.Inputs{"rows": []any{al.Inputs{"x": int64(0), "y": int64(0)}}}},
		{research46Benefit, al.Inputs{"rows": []any{al.Inputs{"score": int64(3), "event": true}}, "threshold": int64(3), "scale": int64(3)}},
		{research46Benefit, al.Inputs{"rows": []any{al.Inputs{"score": int64(-1), "event": false}}, "threshold": int64(1), "scale": int64(2)}},
		{research46Benefit, al.Inputs{"rows": []any{al.Inputs{"score": int64(1), "event": int64(1)}}, "threshold": int64(1), "scale": int64(2)}},
		{research46Bland, al.Inputs{"pairs": []any{al.Inputs{"left": int64(0), "right": int64(2)}, al.Inputs{"left": int64(1), "right": int64(1)}, al.Inputs{"left": int64(2), "right": int64(0)}}}},
		{research46Bland, al.Inputs{"pairs": []any{al.Inputs{"left": int64(1), "right": int64(2)}}}},
		{research46PartialROC, al.Inputs{"rows": []any{al.Inputs{"score": int64(1), "event": true}}, "fpr_numerator": int64(1), "fpr_denominator": int64(2)}},
		{research46PartialROC, al.Inputs{"rows": []any{al.Inputs{"score": int64(0), "event": false}, al.Inputs{"score": int64(1), "event": true}}, "fpr_numerator": int64(0), "fpr_denominator": int64(2)}},
		{research46PartialROC, al.Inputs{"rows": []any{al.Inputs{"score": int64(0), "event": false}, al.Inputs{"score": int64(1), "event": true}}, "fpr_numerator": int64(3), "fpr_denominator": int64(2)}},
		{research46Hotelling, al.Inputs{"observations": []any{[]any{int64(1), int64(1)}, []any{int64(2), int64(2)}, []any{int64(3), int64(3)}}, "null_mean": []any{int64(0), int64(0)}}},
		{research46Hotelling, al.Inputs{"observations": []any{[]any{int64(1), int64(0)}, []any{int64(0), int64(1)}}, "null_mean": []any{int64(0), int64(0)}}},
		{research46Hotelling, al.Inputs{"observations": []any{[]any{int64(1), int64(0)}, []any{int64(0)}, []any{int64(0), int64(1)}}, "null_mean": []any{int64(0), int64(0)}}},
		{research46Oaxaca, al.Inputs{"rows": []any{al.Inputs{"group": int64(0), "x": int64(0), "y": int64(1)}, al.Inputs{"group": int64(0), "x": int64(1), "y": int64(2)}}}},
		{research46Oaxaca, al.Inputs{"rows": []any{al.Inputs{"group": int64(0), "x": int64(0), "y": int64(1)}, al.Inputs{"group": int64(0), "x": int64(0), "y": int64(2)}, al.Inputs{"group": int64(1), "x": int64(0), "y": int64(1)}, al.Inputs{"group": int64(1), "x": int64(1), "y": int64(2)}}}},
		{research46Oaxaca, al.Inputs{"rows": []any{al.Inputs{"group": int64(2), "x": int64(0), "y": int64(1)}}}},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || e == nil {
			t.Fatalf("expected atomic refusal: %#v %v", got, e)
		}
	}
}
