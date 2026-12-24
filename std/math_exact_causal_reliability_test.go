package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactCausalReliability(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	obs := func(t bool, y, m0, m1, n, d int64) al.Inputs {
		return al.Inputs{"treated": t, "outcome": y, "mu0": m0, "mu1": m1, "propensity_numerator": n, "propensity_denominator": d}
	}
	study := func(x int64) al.Inputs {
		return al.Inputs{"effect_numerator": x, "effect_denominator": int64(1), "variance_numerator": int64(1), "variance_denominator": int64(1)}
	}
	comp := func(n, d int64) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		name string
		f    fn
		in   al.Inputs
		want any
	}{
		{"aipw", causal43AIPW, al.Inputs{"rows": []any{obs(true, 3, 1, 2, 1, 2), obs(false, 1, 1, 2, 1, 2)}}, al.Inputs{"count": int64(2), "treated_count": int64(1), "effect": rat("2", "1"), "score_mean_variance": rat("1", "1"), "scores": []any{rat("3", "1"), rat("1", "1")}}},
		{"sensitivity", causal43Rosenbaum, al.Inputs{"differences": ints(1, -1, 2), "gamma_numerator": int64(2), "gamma_denominator": int64(1)}, al.Inputs{"positive": int64(2), "negative": int64(1), "tied": int64(0), "lower_tail_probability_bound": rat("7", "27"), "upper_tail_probability_bound": rat("20", "27")}},
		{"capture", causal43Capture, al.Inputs{"first": int64(5), "second": int64(4), "overlap": int64(2)}, al.Inputs{"observed_union": "7", "estimate": rat("9", "1"), "variance_estimate": rat("5", "1")}},
		{"meta", causal43Meta, al.Inputs{"studies": []any{study(1), study(3)}}, al.Inputs{"studies": int64(2), "degrees_freedom": int64(1), "fixed_effect": rat("2", "1"), "fixed_variance": rat("1", "2"), "heterogeneity_q": rat("2", "1"), "tau_squared_dl": rat("1", "1"), "random_effect": rat("2", "1"), "random_variance": rat("1", "1")}},
		{"beta", causal43Beta, al.Inputs{"alpha": int64(1), "beta": int64(1), "successes": int64(1), "failures": int64(0), "lower_numerator": int64(0), "lower_denominator": int64(1), "upper_numerator": int64(1), "upper_denominator": int64(2)}, al.Inputs{"posterior_alpha": int64(2), "posterior_beta": int64(1), "posterior_mean": rat("2", "3"), "interval_mass": rat("1", "4")}},
		{"importance", causal43Importance, al.Inputs{"components": []any{comp(1, 2), comp(1, 3)}, "required": int64(1)}, al.Inputs{"required": int64(1), "reliability": rat("2", "3"), "importance": []any{al.Inputs{"component": int64(0), "pivotal_probability": rat("2", "3")}, al.Inputs{"component": int64(1), "pivotal_probability": rat("1", "2")}}}},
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
		{causal43AIPW, al.Inputs{"rows": []any{obs(true, 0, 0, 0, 0, 1), obs(false, 0, 0, 0, 1, 2)}}, al.Invalid},
		{causal43Rosenbaum, al.Inputs{"differences": ints(1), "gamma_numerator": int64(1), "gamma_denominator": int64(2)}, al.Invalid},
		{causal43Capture, al.Inputs{"first": int64(1), "second": int64(2), "overlap": int64(2)}, al.Invalid},
		{causal43Meta, al.Inputs{"studies": []any{study(1)}}, al.Invalid},
		{causal43Beta, al.Inputs{"alpha": int64(0), "beta": int64(1), "successes": int64(0), "failures": int64(0), "lower_numerator": int64(0), "lower_denominator": int64(1), "upper_numerator": int64(1), "upper_denominator": int64(1)}, al.Invalid},
		{causal43Importance, al.Inputs{"components": []any{comp(1, 2)}, "required": int64(0)}, al.Invalid},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal got %v %v want %v", got, e, tt.code)
		}
	}
}
