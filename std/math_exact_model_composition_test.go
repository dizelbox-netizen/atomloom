package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactModelComposition(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	point := func(x, y int64) al.Inputs { return al.Inputs{"x": x, "y": y} }
	rpoint := func(x, y string) al.Inputs { return al.Inputs{"x": rat(x, "1"), "y": rat(y, "1")} }
	spatial := func(x, y, v int64) al.Inputs { return al.Inputs{"x": x, "y": y, "value": v} }
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		name string
		f    fn
		in   al.Inputs
		want any
	}{
		{"haar", model34Haar, al.Inputs{"values": ints(-1, 2, 3, 4), "inverse": false}, []any{"1", "3", "3", "1"}},
		{"haar_inverse", model34Haar, al.Inputs{"values": []any{"1", "3", "3", "1"}, "inverse": true}, []any{"-1", "2", "3", "4"}},
		{"newton", model34Newton, al.Inputs{"points": []any{point(0, 1), point(2, 5)}}, []any{al.Inputs{"node": int64(0), "coefficient": rat("1", "1")}, al.Inputs{"node": int64(2), "coefficient": rat("2", "1")}}},
		{"bezier", model34Bezier, al.Inputs{"points": []any{point(0, 1), point(2, 5)}, "numerator": int64(1), "denominator": int64(2)}, al.Inputs{"left": []any{rpoint("0", "1"), rpoint("1", "3")}, "right": []any{rpoint("1", "3"), rpoint("2", "5")}}},
		{"reward", model34Reward, al.Inputs{"initial_weights": ints(1, 0), "transition_weights": []any{ints(1, 1), ints(0, 1)}, "steps": int64(2), "rewards": ints(0, 2)}, al.Inputs{"total_expected_reward": rat("5", "2"), "steps": []any{al.Inputs{"step": int64(0), "expected_reward": rat("0", "1"), "cumulative_reward": rat("0", "1")}, al.Inputs{"step": int64(1), "expected_reward": rat("1", "1"), "cumulative_reward": rat("1", "1")}, al.Inputs{"step": int64(2), "expected_reward": rat("3", "2"), "cumulative_reward": rat("5", "2")}}}},
		{"evpi", model34EVPI, al.Inputs{"weights": ints(1, 1), "payoffs": []any{ints(2, 0), ints(0, 3)}}, al.Inputs{"actions": []any{al.Inputs{"action": int64(0), "expected_payoff": rat("1", "1")}, al.Inputs{"action": int64(1), "expected_payoff": rat("3", "2")}}, "optimal_actions": ints(1), "best_fixed_expected_payoff": rat("3", "2"), "perfect_expected_payoff": rat("5", "2"), "value_of_information": rat("1", "1")}},
		{"semivariogram", model34Semivariogram, al.Inputs{"points": []any{spatial(0, 0, 2), spatial(1, 0, 4)}, "upper_squared": ints(0, 2)}, al.Inputs{"bins": []any{al.Inputs{"upper_squared": int64(0), "pair_count": int64(0), "semivariance": nil}, al.Inputs{"upper_squared": int64(2), "pair_count": int64(1), "semivariance": rat("2", "1")}}, "outside_pairs": int64(0)}},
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
		{model34Haar, al.Inputs{"values": ints(1, 2, 3), "inverse": false}, al.Invalid},
		{model34Newton, al.Inputs{"points": []any{point(0, 1), point(0, 2)}}, al.Invalid},
		{model34Bezier, al.Inputs{"points": []any{point(0, 0)}, "numerator": int64(2), "denominator": int64(1)}, al.Invalid},
		{model34Reward, al.Inputs{"initial_weights": ints(1), "transition_weights": []any{ints(0)}, "steps": int64(0), "rewards": ints(0)}, al.Invalid},
		{model34EVPI, al.Inputs{"weights": ints(-1), "payoffs": []any{ints(0)}}, al.Invalid},
		{model34Semivariogram, al.Inputs{"points": []any{spatial(0, 0, 0)}, "upper_squared": ints(1, 1)}, al.Invalid},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal got %v %v want %v", got, e, tt.code)
		}
	}
}
