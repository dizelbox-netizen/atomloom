package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactResearchWave47(t *testing.T) {
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		f    fn
		in   al.Inputs
		want any
	}{
		{research47HT, al.Inputs{"values": []any{int64(4), int64(-3)}, "joint_weights": []any{[]any{int64(4), int64(2)}, []any{int64(2), int64(6)}}, "scale": int64(8)}, al.Inputs{"sample_count": int64(2), "estimated_total": al.Inputs{"numerator": "4", "denominator": "1"}, "estimated_variance": al.Inputs{"numerator": "68", "denominator": "1"}, "variance_nonnegative": true}},
		{research47Gehan, al.Inputs{"left": []any{al.Inputs{"time": int64(1), "event": true}, al.Inputs{"time": int64(3), "event": false}, al.Inputs{"time": int64(4), "event": true}}, "right": []any{al.Inputs{"time": int64(2), "event": false}, al.Inputs{"time": int64(3), "event": true}, al.Inputs{"time": int64(4), "event": false}}}, al.Inputs{"left_count": int64(3), "right_count": int64(3), "left_earlier_event": int64(3), "right_earlier_event": int64(1), "tied_time": int64(2), "unresolved_order": int64(3), "comparable_pairs": int64(4), "score_left_earlier": int64(2)}},
		{research47Tukey, al.Inputs{"table": []any{[]any{int64(1), int64(2), int64(5)}, []any{int64(4), int64(8), int64(9)}, []any{int64(8), int64(12), int64(20)}}}, al.Inputs{"row_count": int64(3), "column_count": int64(3), "additive_residual_ss": al.Inputs{"numerator": "70", "denominator": "3"}, "nonadditivity_ss": al.Inputs{"numerator": "2042041", "denominator": "114996"}, "remaining_ss": al.Inputs{"numerator": "213733", "denominator": "38332"}, "remaining_df": int64(3), "f_statistic": al.Inputs{"numerator": "2042041", "denominator": "213733"}}},
		{research47Occupation, al.Inputs{"initial_weights": []any{int64(2), int64(1)}, "transition_weights": []any{[]any{int64(1), int64(3)}, []any{int64(2), int64(1)}}, "target_state": int64(1), "steps": int64(3)}, al.Inputs{"state_count": int64(2), "target_state": int64(1), "transitions": int64(3), "observed_positions": int64(4), "distribution": []any{al.Inputs{"count": int64(0), "probability": al.Inputs{"numerator": "1", "denominator": "96"}}, al.Inputs{"count": int64(1), "probability": al.Inputs{"numerator": "61", "denominator": "288"}}, al.Inputs{"count": int64(2), "probability": al.Inputs{"numerator": "31", "denominator": "54"}}, al.Inputs{"count": int64(3), "probability": al.Inputs{"numerator": "31", "denominator": "162"}}, al.Inputs{"count": int64(4), "probability": al.Inputs{"numerator": "1", "denominator": "81"}}}, "expected_count": al.Inputs{"numerator": "5141", "denominator": "2592"}}},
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
		{research47HT, al.Inputs{"values": []any{int64(2)}, "joint_weights": []any{[]any{int64(0)}}, "scale": int64(8)}},
		{research47HT, al.Inputs{"values": []any{int64(1), int64(2)}, "joint_weights": []any{[]any{int64(4), int64(1)}, []any{int64(2), int64(4)}}, "scale": int64(8)}},
		{research47HT, al.Inputs{"values": []any{int64(1), int64(2)}, "joint_weights": []any{[]any{int64(7), int64(1)}, []any{int64(1), int64(6)}}, "scale": int64(8)}},
		{research47HT, al.Inputs{"values": []any{int64(1), int64(2)}, "joint_weights": []any{[]any{int64(2), int64(3)}, []any{int64(3), int64(4)}}, "scale": int64(8)}},
		{research47HT, al.Inputs{"values": []any{int64(1)}, "joint_weights": []any{[]any{int64(1), int64(2)}}, "scale": int64(8)}},
		{research47HT, al.Inputs{"values": []any{int64(1)}, "joint_weights": []any{[]any{int64(1)}}, "scale": int64(1000001)}},
		{research47Gehan, al.Inputs{"left": []any{al.Inputs{"time": int64(-1), "event": true}}, "right": []any{al.Inputs{"time": int64(0), "event": true}}}},
		{research47Gehan, al.Inputs{"left": []any{al.Inputs{"time": int64(1), "event": int64(1)}}, "right": []any{al.Inputs{"time": int64(0), "event": true}}}},
		{research47Gehan, al.Inputs{"left": []any{}, "right": []any{al.Inputs{"time": int64(0), "event": true}}}},
		{research47Gehan, al.Inputs{"left": []any{al.Inputs{"time": int64(0), "event": true, "extra": int64(0)}}, "right": []any{al.Inputs{"time": int64(0), "event": true}}}},
		{research47Tukey, al.Inputs{"table": []any{[]any{int64(1), int64(2)}, []any{int64(3), int64(4)}}}},
		{research47Tukey, al.Inputs{"table": []any{[]any{int64(1), int64(1), int64(1)}, []any{int64(1), int64(1), int64(1)}, []any{int64(1), int64(1), int64(1)}}}},
		{research47Tukey, al.Inputs{"table": []any{[]any{int64(1), int64(2), int64(3)}, []any{int64(1)}, []any{int64(3), int64(4), int64(5)}}}},
		{research47Occupation, al.Inputs{"initial_weights": []any{int64(0), int64(0)}, "transition_weights": []any{[]any{int64(1), int64(1)}, []any{int64(1), int64(1)}}, "target_state": int64(0), "steps": int64(1)}},
		{research47Occupation, al.Inputs{"initial_weights": []any{int64(1), int64(0)}, "transition_weights": []any{[]any{int64(1), int64(1)}, []any{int64(0), int64(0)}}, "target_state": int64(0), "steps": int64(1)}},
		{research47Occupation, al.Inputs{"initial_weights": []any{int64(1), int64(0)}, "transition_weights": []any{[]any{int64(1), int64(1)}, []any{int64(1), int64(1)}}, "target_state": int64(2), "steps": int64(1)}},
		{research47Occupation, al.Inputs{"initial_weights": []any{int64(1), int64(0)}, "transition_weights": []any{[]any{int64(1), int64(1)}, []any{int64(1), int64(1)}}, "target_state": int64(0), "steps": int64(25)}},
		{research47Occupation, al.Inputs{"initial_weights": []any{int64(1), int64(0)}, "transition_weights": []any{[]any{int64(1), int64(1)}, []any{int64(1), int64(-1)}}, "target_state": int64(0), "steps": int64(1)}},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || e == nil {
			t.Fatalf("expected whole refusal: %#v %v", got, e)
		}
	}
}
