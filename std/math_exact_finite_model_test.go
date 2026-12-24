package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactFiniteModel(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	row := func(x, s, n int64) al.Inputs { return al.Inputs{"score": x, "successes": s, "total": n} }
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		name string
		f    fn
		in   al.Inputs
		want any
	}{
		{"irreducible", finite39Irreducible, al.Inputs{"coefficients": ints(1, 1, 1), "prime": int64(2)}, true},
		{"reducible", finite39Irreducible, al.Inputs{"coefficients": ints(1, 0, 1), "prime": int64(2)}, false},
		{"inverse", finite39Inverse, al.Inputs{"coefficients": ints(0, 1), "modulus": ints(1, 1, 1), "prime": int64(2)}, al.Inputs{"invertible": true, "inverse": ints(1, 1)}},
		{"nonunit", finite39Inverse, al.Inputs{"coefficients": ints(1, 1), "modulus": ints(1, 0, 1), "prime": int64(2)}, al.Inputs{"invertible": false, "inverse": nil}},
		{"hmm", finite39HMM, al.Inputs{"initial_weights": ints(1, 1), "transition_weights": []any{ints(1, 0), ints(0, 1)}, "emission_weights": []any{ints(1, 1), ints(1, 1)}, "observations": ints(0, 1)}, al.Inputs{"defined": true, "evidence_probability": rat("1", "4"), "steps": []any{al.Inputs{"step": int64(0), "posterior": []any{rat("1", "2"), rat("1", "2")}}, al.Inputs{"step": int64(1), "posterior": []any{rat("1", "2"), rat("1", "2")}}}}},
		{"lump", finite39Lump, al.Inputs{"transition_weights": []any{ints(1, 0), ints(0, 1)}, "groups": ints(7, 7)}, al.Inputs{"lumpable": true, "groups": ints(7), "transition": []any{[]any{rat("1", "1")}}, "witness": nil}},
		{"poisson", finite39Poisson, al.Inputs{"left_count": int64(1), "right_count": int64(3), "left_exposure": int64(2), "right_exposure": int64(2)}, al.Inputs{"total_count": int64(4), "observed_probability": rat("1", "4"), "lower_tail": rat("5", "16"), "upper_tail": rat("15", "16"), "two_sided_probability_ordering": rat("5", "8")}},
		{"trend", finite39Trend, al.Inputs{"rows": []any{row(0, 1, 2), row(1, 2, 2)}}, al.Inputs{"score": rat("1", "2"), "variance": rat("1", "4"), "statistic_squared": rat("1", "1")}},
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
		{finite39Irreducible, al.Inputs{"coefficients": ints(1, 1), "prime": int64(4)}, al.Invalid},
		{finite39Inverse, al.Inputs{"coefficients": ints(1), "modulus": ints(1), "prime": int64(2)}, al.Invalid},
		{finite39HMM, al.Inputs{"initial_weights": ints(1), "transition_weights": []any{ints(1)}, "emission_weights": []any{ints(1)}, "observations": ints(1)}, al.Invalid},
		{finite39Lump, al.Inputs{"transition_weights": []any{ints(1)}, "groups": ints(1, 2)}, al.Invalid},
		{finite39Poisson, al.Inputs{"left_count": int64(0), "right_count": int64(0), "left_exposure": int64(0), "right_exposure": int64(1)}, al.Invalid},
		{finite39Trend, al.Inputs{"rows": []any{row(0, 1, 2), row(0, 1, 2)}}, al.Invalid},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal got %v %v want %v", got, e, tt.code)
		}
	}
}
