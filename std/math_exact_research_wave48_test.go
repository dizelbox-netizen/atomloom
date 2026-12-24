package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactResearchWave48(t *testing.T) {
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		f    fn
		in   al.Inputs
		want any
	}{
		{research48Huber, al.Inputs{"samples": []any{int64(0), int64(10)}, "delta": int64(2)}, al.Inputs{"sample_count": int64(2), "minimizer_lower": al.Inputs{"numerator": "2", "denominator": "1"}, "minimizer_upper": al.Inputs{"numerator": "8", "denominator": "1"}, "midpoint": al.Inputs{"numerator": "5", "denominator": "1"}, "doubled_loss": al.Inputs{"numerator": "32", "denominator": "1"}}},
		{research48Brier, al.Inputs{"rows": []any{al.Inputs{"left_score": int64(1), "right_score": int64(4), "event": "positive"}, al.Inputs{"left_score": int64(0), "right_score": int64(3), "event": "negative"}, al.Inputs{"left_score": int64(2), "right_score": int64(4), "event": "unknown"}}, "scale": int64(4)}, al.Inputs{"sample_count": int64(3), "unknown_outcomes": int64(1), "left_mean_brier": al.Inputs{"lower": al.Inputs{"numerator": "13", "denominator": "48"}, "upper": al.Inputs{"numerator": "13", "denominator": "48"}}, "right_mean_brier": al.Inputs{"lower": al.Inputs{"numerator": "3", "denominator": "16"}, "upper": al.Inputs{"numerator": "25", "denominator": "48"}}, "paired_right_minus_left_mean_brier": al.Inputs{"lower": al.Inputs{"numerator": "-1", "denominator": "12"}, "upper": al.Inputs{"numerator": "1", "denominator": "4"}}, "paired_sign_evidence": "sign_not_identified"}},
		{research48Estimability, al.Inputs{"matrix": []any{[]any{int64(1), int64(0), int64(1)}, []any{int64(0), int64(1), int64(1)}}, "contrasts": []any{[]any{int64(1), int64(1), int64(2)}, []any{int64(0), int64(0), int64(1)}, []any{int64(0), int64(0), int64(0)}}}, al.Inputs{"row_count": int64(2), "parameter_count": int64(3), "rank": int64(2), "contrasts": []any{al.Inputs{"ordinal": int64(0), "estimable": true, "row_weights": []any{al.Inputs{"numerator": "1", "denominator": "1"}, al.Inputs{"numerator": "1", "denominator": "1"}}, "null_witness": nil}, al.Inputs{"ordinal": int64(1), "estimable": false, "row_weights": nil, "null_witness": []any{al.Inputs{"numerator": "-1", "denominator": "1"}, al.Inputs{"numerator": "-1", "denominator": "1"}, al.Inputs{"numerator": "1", "denominator": "1"}}}, al.Inputs{"ordinal": int64(2), "estimable": true, "row_weights": []any{al.Inputs{"numerator": "0", "denominator": "1"}, al.Inputs{"numerator": "0", "denominator": "1"}}, "null_witness": nil}}}},
		{research48ARI, al.Inputs{"rows": []any{al.Inputs{"id": "0", "left": "A", "right": "X"}, al.Inputs{"id": "1", "left": "A", "right": "Y"}, al.Inputs{"id": "2", "left": "B", "right": "Y"}, al.Inputs{"id": "3", "left": "B", "right": "Y"}}}, al.Inputs{"sample_count": int64(4), "pair_count": int64(6), "same_both": int64(1), "same_left_only": int64(1), "same_right_only": int64(2), "different_both": int64(2), "adjusted_rand_defined": true, "adjusted_rand_index": al.Inputs{"numerator": "0", "denominator": "1"}}},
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
		{research48Huber, al.Inputs{"samples": []any{}, "delta": int64(1)}},
		{research48Huber, al.Inputs{"samples": []any{int64(1)}, "delta": int64(0)}},
		{research48Huber, al.Inputs{"samples": []any{true}, "delta": int64(1)}},
		{research48Brier, al.Inputs{"rows": []any{al.Inputs{"left_score": int64(1), "right_score": int64(4), "event": "missing"}}, "scale": int64(4)}},
		{research48Brier, al.Inputs{"rows": []any{al.Inputs{"left_score": int64(-1), "right_score": int64(1), "event": "positive"}}, "scale": int64(4)}},
		{research48Brier, al.Inputs{"rows": []any{al.Inputs{"left_score": int64(1), "right_score": int64(5), "event": "unknown"}}, "scale": int64(4)}},
		{research48Brier, al.Inputs{"rows": []any{al.Inputs{"left_score": int64(0), "right_score": int64(1), "event": "positive", "extra": int64(1)}}, "scale": int64(4)}},
		{research48Brier, al.Inputs{"rows": []any{}, "scale": int64(4)}},
		{research48Estimability, al.Inputs{"matrix": []any{[]any{int64(1), int64(0)}, []any{int64(0)}}, "contrasts": []any{[]any{int64(1), int64(0)}}}},
		{research48Estimability, al.Inputs{"matrix": []any{[]any{int64(1), int64(0)}}, "contrasts": []any{[]any{int64(1)}}}},
		{research48Estimability, al.Inputs{"matrix": []any{[]any{int64(1), int64(1), int64(1), int64(1), int64(1), int64(1), int64(1), int64(1), int64(1), int64(1), int64(1), int64(1), int64(1), int64(1), int64(1), int64(1), int64(1)}}, "contrasts": []any{[]any{int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0), int64(0)}}}},
		{research48Estimability, al.Inputs{"matrix": []any{[]any{int64(1)}}, "contrasts": []any{[]any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}, []any{int64(0)}}}},
		{research48Estimability, al.Inputs{"matrix": []any{[]any{true}}, "contrasts": []any{[]any{int64(1)}}}},
		{research48ARI, al.Inputs{"rows": []any{al.Inputs{"id": "0", "left": "A", "right": "B"}}}},
		{research48ARI, al.Inputs{"rows": []any{al.Inputs{"id": "x", "left": "A", "right": "B"}, al.Inputs{"id": "x", "left": "A", "right": "B"}}}},
		{research48ARI, al.Inputs{"rows": []any{al.Inputs{"id": "0", "left": "", "right": "B"}, al.Inputs{"id": "1", "left": "A", "right": "C"}}}},
		{research48ARI, al.Inputs{"rows": []any{al.Inputs{"id": "0", "left": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "right": "X"}, al.Inputs{"id": "1", "left": "B", "right": "Y"}}}},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || e == nil {
			t.Fatalf("expected whole refusal: %#v %v", got, e)
		}
	}
}
