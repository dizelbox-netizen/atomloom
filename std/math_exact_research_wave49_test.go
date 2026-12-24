package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactResearchWave49(t *testing.T) {
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		f    fn
		in   al.Inputs
		want any
	}{
		{research49Siegel, al.Inputs{"rows": []any{al.Inputs{"x": int64(0), "y": int64(0)}, al.Inputs{"x": int64(1), "y": int64(2)}, al.Inputs{"x": int64(2), "y": int64(4)}, al.Inputs{"x": int64(3), "y": int64(30)}, al.Inputs{"x": int64(4), "y": int64(8)}}}, al.Inputs{"sample_count": int64(5), "usable_unordered_pairs": int64(10), "slope": al.Inputs{"numerator": "2", "denominator": "1"}, "intercept": al.Inputs{"numerator": "0", "denominator": "1"}}},
		{research49Replacement, al.Inputs{"values": []any{int64(2), int64(4), int64(6), int64(10), int64(20)}, "replacements": int64(1), "numerator": int64(1), "denominator": int64(2), "support_lower": int64(0), "support_upper": int64(30)}, al.Inputs{"sample_count": int64(5), "replacements": int64(1), "rank": int64(3), "observed": int64(6), "lower": int64(4), "upper": int64(10)}},
		{research49Cluster, al.Inputs{"clusters": []any{al.Inputs{"treated": true, "values": []any{int64(4), int64(6)}}, al.Inputs{"treated": false, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(8)}}, al.Inputs{"treated": false, "values": []any{int64(2), int64(3), int64(4)}}}}, al.Inputs{"cluster_count": int64(4), "treated_cluster_count": int64(2), "sample_count": int64(7), "treated_sample_count": int64(3), "control_sample_count": int64(4), "observed_treated_minus_control_mean": al.Inputs{"numerator": "7", "denominator": "2"}, "assignment_count": int64(6), "two_sided_extreme_count": int64(2), "conditional_randomization_p": al.Inputs{"numerator": "1", "denominator": "3"}}},
		{research49Cuped, al.Inputs{"rows": []any{al.Inputs{"treated": false, "pre": int64(0), "post": int64(1)}, al.Inputs{"treated": false, "pre": int64(1), "post": int64(3)}, al.Inputs{"treated": true, "pre": int64(2), "post": int64(7)}, al.Inputs{"treated": true, "pre": int64(3), "post": int64(8)}}}, al.Inputs{"sample_count": int64(4), "pooled_pre_mean": al.Inputs{"numerator": "3", "denominator": "2"}, "theta": al.Inputs{"numerator": "5", "denominator": "2"}, "raw_treated_minus_control_mean": al.Inputs{"numerator": "11", "denominator": "2"}, "adjusted_treated_minus_control_mean": al.Inputs{"numerator": "1", "denominator": "2"}, "arms": []any{al.Inputs{"treated": false, "sample_count": int64(2), "raw_mean": al.Inputs{"numerator": "2", "denominator": "1"}, "adjusted_mean": al.Inputs{"numerator": "9", "denominator": "2"}, "raw_sample_variance": al.Inputs{"numerator": "2", "denominator": "1"}, "adjusted_sample_variance": al.Inputs{"numerator": "1", "denominator": "8"}}, al.Inputs{"treated": true, "sample_count": int64(2), "raw_mean": al.Inputs{"numerator": "15", "denominator": "2"}, "adjusted_mean": al.Inputs{"numerator": "5", "denominator": "1"}, "raw_sample_variance": al.Inputs{"numerator": "1", "denominator": "2"}, "adjusted_sample_variance": al.Inputs{"numerator": "9", "denominator": "8"}}}}},
	} {
		got, e := tt.f(t.Context(), tt.in)
		if e != nil || !reflect.DeepEqual(got, tt.want) {
			t.Fatalf("got %#v %v want %#v", got, e, tt.want)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, e := tt.f(ctx, tt.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("cancel %v %v", got, e)
		}
	}
	for _, tt := range []struct {
		f  fn
		in al.Inputs
	}{
		{research49Siegel, al.Inputs{"rows": []any{al.Inputs{"x": int64(1), "y": int64(2)}}}},
		{research49Siegel, al.Inputs{"rows": []any{al.Inputs{"x": int64(1), "y": int64(2)}, al.Inputs{"x": int64(1), "y": int64(3)}}}},
		{research49Siegel, al.Inputs{"rows": []any{al.Inputs{"x": true, "y": int64(1)}, al.Inputs{"x": int64(2), "y": int64(3)}}}},
		{research49Replacement, al.Inputs{"values": []any{}, "replacements": int64(0), "numerator": int64(1), "denominator": int64(2), "support_lower": int64(0), "support_upper": int64(1)}},
		{research49Replacement, al.Inputs{"values": []any{int64(1), int64(2)}, "replacements": int64(-1), "numerator": int64(1), "denominator": int64(2), "support_lower": int64(0), "support_upper": int64(2)}},
		{research49Replacement, al.Inputs{"values": []any{int64(1), int64(2)}, "replacements": int64(3), "numerator": int64(1), "denominator": int64(2), "support_lower": int64(0), "support_upper": int64(2)}},
		{research49Replacement, al.Inputs{"values": []any{int64(1), int64(2)}, "replacements": int64(1), "numerator": int64(0), "denominator": int64(2), "support_lower": int64(0), "support_upper": int64(2)}},
		{research49Replacement, al.Inputs{"values": []any{int64(1), int64(3)}, "replacements": int64(1), "numerator": int64(1), "denominator": int64(2), "support_lower": int64(0), "support_upper": int64(2)}},
		{research49Replacement, al.Inputs{"values": []any{int64(1), int64(2)}, "replacements": int64(1), "numerator": int64(3), "denominator": int64(2), "support_lower": int64(0), "support_upper": int64(2)}},
		{research49Cluster, al.Inputs{"clusters": []any{al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(2)}}}}},
		{research49Cluster, al.Inputs{"clusters": []any{al.Inputs{"treated": true, "values": []any{}}, al.Inputs{"treated": false, "values": []any{int64(2)}}}}},
		{research49Cluster, al.Inputs{"clusters": []any{al.Inputs{"treated": int64(1), "values": []any{int64(1)}}, al.Inputs{"treated": false, "values": []any{int64(2)}}}}},
		{research49Cluster, al.Inputs{"clusters": []any{al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": true, "values": []any{int64(1)}}, al.Inputs{"treated": false, "values": []any{int64(2)}}}}},
		{research49Cuped, al.Inputs{"rows": []any{al.Inputs{"treated": false, "pre": int64(0), "post": int64(1)}, al.Inputs{"treated": false, "pre": int64(1), "post": int64(2)}, al.Inputs{"treated": true, "pre": int64(2), "post": int64(3)}}}},
		{research49Cuped, al.Inputs{"rows": []any{al.Inputs{"treated": false, "pre": int64(1), "post": int64(1)}, al.Inputs{"treated": false, "pre": int64(1), "post": int64(2)}, al.Inputs{"treated": true, "pre": int64(1), "post": int64(3)}, al.Inputs{"treated": true, "pre": int64(1), "post": int64(4)}}}},
		{research49Cuped, al.Inputs{"rows": []any{al.Inputs{"treated": false, "pre": int64(0), "post": int64(1)}, al.Inputs{"treated": false, "pre": int64(1), "post": int64(1)}, al.Inputs{"treated": false, "pre": int64(2), "post": int64(2)}, al.Inputs{"treated": true, "pre": int64(3), "post": int64(3)}}}},
		{research49Cuped, al.Inputs{"rows": []any{al.Inputs{"treated": int64(1), "pre": int64(0), "post": int64(1)}, al.Inputs{"treated": false, "pre": int64(1), "post": int64(2)}, al.Inputs{"treated": true, "pre": int64(2), "post": int64(3)}, al.Inputs{"treated": true, "pre": int64(3), "post": int64(4)}}}},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || e == nil {
			t.Fatalf("expected whole refusal: %#v %v", got, e)
		}
	}
}
