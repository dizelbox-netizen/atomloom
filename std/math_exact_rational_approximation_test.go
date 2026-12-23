package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactRationalApproximation(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	strings := func(v ...string) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	endpoint := func(n, d int64) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	pade := func(c []any, p, q int64) al.Inputs {
		return al.Inputs{"coefficients": c, "numerator_degree": p, "denominator_degree": q}
	}
	bisect := func(c []any, l, u al.Inputs, k int64) al.Inputs {
		return al.Inputs{"coefficients": c, "lower": l, "upper": u, "iterations": k}
	}
	bracket := func(l, u any, ls, us int64, exact bool, k int64) al.Inputs {
		return al.Inputs{"lower": l, "upper": u, "lower_sign": ls, "upper_sign": us, "exact": exact, "iterations_performed": k}
	}
	romberg := func(s []any, a, b al.Inputs) al.Inputs { return al.Inputs{"samples": s, "start": a, "end": b} }
	lp := func(c, l, u, rows []any, max bool) al.Inputs {
		return al.Inputs{"objective": c, "lower": l, "upper": u, "constraints": rows, "maximize": max}
	}
	constraint := func(c []any, b int64) al.Inputs { return al.Inputs{"coefficients": c, "bound": b} }
	matrix := func(a ...any) al.Inputs { return al.Inputs{"matrix": a} }
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"pade", approx26Pade, pade(ints(1, 1, 1), 1, 1), al.Inputs{"status": "unique", "numerator": []any{rat("1", "1"), rat("0", "1")}, "denominator": []any{rat("1", "1"), rat("-1", "1")}}},
		{"pade_inconsistent", approx26Pade, pade(ints(0, 1), 0, 1), al.Inputs{"status": "inconsistent", "numerator": nil, "denominator": nil}},
		{"pade_under", approx26Pade, pade(ints(0, 0), 0, 1), al.Inputs{"status": "underdetermined", "numerator": nil, "denominator": nil}},
		{"pade_no_den", approx26Pade, pade(ints(1, 2), 1, 0), al.Inputs{"status": "unique", "numerator": []any{rat("1", "1"), rat("2", "1")}, "denominator": []any{rat("1", "1")}}},
		{"bernstein", approx26Bernstein, al.Inputs{"coefficients": ints(0, 2, -2)}, al.Inputs{"coefficients": []any{rat("0", "1"), rat("1", "1"), rat("0", "1")}, "lower_bound": rat("0", "1"), "upper_bound": rat("1", "1")}},
		{"bisect", approx26Bisection, bisect(ints(-2, 0, 1), endpoint(1, 1), endpoint(2, 1), 2), bracket(rat("5", "4"), rat("3", "2"), -1, 1, false, 2)},
		{"bisect_exact", approx26Bisection, bisect(ints(-1, 1), endpoint(0, 1), endpoint(2, 1), 8), bracket(rat("1", "1"), rat("1", "1"), 0, 0, true, 1)},
		{"bisect_endpoint", approx26Bisection, bisect(ints(-1, 1), endpoint(1, 1), endpoint(3, 1), 8), bracket(rat("1", "1"), rat("1", "1"), 0, 0, true, 0)},
		{"romberg", approx26Romberg, romberg(ints(0, 1, 4), endpoint(0, 1), endpoint(2, 1)), al.Inputs{"estimate": rat("8", "3"), "table": []any{[]any{rat("4", "1")}, []any{rat("3", "1"), rat("8", "3")}}}},
		{"romberg_reverse", approx26Romberg, romberg(ints(2, 2), endpoint(1, 1), endpoint(0, 1)), al.Inputs{"estimate": rat("-2", "1"), "table": []any{[]any{rat("-2", "1")}}}},
		{"lp", approx26LP, lp(ints(1), ints(0), ints(2), []any{constraint(ints(2), 3)}, true), al.Inputs{"feasible": true, "objective": rat("3", "2"), "point": []any{rat("3", "2")}}},
		{"lp_infeasible", approx26LP, lp(ints(1), ints(0), ints(2), []any{constraint(ints(1), -1)}, false), al.Inputs{"feasible": false, "objective": nil, "point": nil}},
		{"lp_fixed", approx26LP, lp(ints(0, 0), ints(lo, 0), ints(lo, 2), []any{}, true), al.Inputs{"feasible": true, "objective": rat("0", "1"), "point": []any{rat("-9223372036854775808", "1"), rat("0", "1")}}},
		{"adj", approx26Adjugate, matrix(ints(1, 2), ints(3, 4)), []any{strings("4", "-2"), strings("-3", "1")}},
		{"adj_singular", approx26Adjugate, matrix(ints(1, 2), ints(2, 4)), []any{strings("4", "-2"), strings("-2", "1")}},
		{"adj_single", approx26Adjugate, matrix(ints(hi)), []any{strings("1")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.fn(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, stop := context.WithCancel(t.Context())
			stop()
			if got, e := tt.fn(ctx, tt.in); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("cancel %v %v", got, e)
			}
		})
	}
	for j, tt := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{approx26Pade, pade(ints(1, 2), 1, 1), al.Invalid},
		{approx26Pade, pade(ints(1), 9, 0), al.Limit},
		{approx26Bernstein, al.Inputs{"coefficients": make([]any, 66)}, al.Limit},
		{approx26Bisection, bisect(ints(1, 0, 1), endpoint(0, 1), endpoint(2, 1), 8), al.Invalid},
		{approx26Bisection, bisect(ints(-1, 1), endpoint(0, 1), endpoint(2, 1), 65), al.Limit},
		{approx26Romberg, romberg(ints(1, 2, 3, 4), endpoint(0, 1), endpoint(1, 1)), al.Invalid},
		{approx26Romberg, romberg(make([]any, 258), endpoint(0, 1), endpoint(1, 1)), al.Limit},
		{approx26LP, lp(ints(1), ints(2), ints(1), []any{}, true), al.Invalid},
		{approx26LP, lp(ints(1), ints(0), ints(1), make([]any, 13), true), al.Limit},
		{approx26Adjugate, matrix(ints(1, 2)), al.Invalid},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
