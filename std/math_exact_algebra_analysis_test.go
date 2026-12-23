package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactAlgebraAnalysis(t *testing.T) {
	i := func(v int64) int64 { return v }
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
	roots := func(a []any, l, u int64) al.Inputs { return al.Inputs{"coefficients": a, "lower": l, "upper": u} }
	integral := func(a []any, s, e al.Inputs) al.Inputs { return al.Inputs{"coefficients": a, "start": s, "end": e} }
	matrix := func(a ...any) al.Inputs { return al.Inputs{"matrix": a} }
	hi := int64(math.MaxInt64)
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"roots", alg25Roots, roots(ints(-1, 0, 1), -2, 2), i(2)},
		{"roots_repeated", alg25Roots, roots(ints(1, -2, 1), -2, 2), i(1)},
		{"roots_none", alg25Roots, roots(ints(1, 0, 1), -10, 10), i(0)},
		{"roots_constant", alg25Roots, roots(ints(5, 0, 0), -1, 1), i(0)},
		{"integral", alg25Integral, integral(ints(0, 1), endpoint(0, 1), endpoint(1, 1)), rat("1", "2")},
		{"integral_reverse", alg25Integral, integral(ints(0, 0, 3), endpoint(1, 2), endpoint(0, 1)), rat("-1", "8")},
		{"integral_zero", alg25Integral, integral(ints(0, 0), endpoint(-1, 2), endpoint(1, 2)), rat("0", "1")},
		{"characteristic", alg25Characteristic, matrix(ints(2, 1), ints(1, 2)), strings("3", "-4", "1")},
		{"characteristic_wide", alg25Characteristic, matrix(ints(hi, 0), ints(0, hi)), strings("85070591730234615847396907784232501249", "-18446744073709551614", "1")},
		{"nullspace", alg25Nullspace, matrix(ints(1, 2, 3), ints(2, 4, 6)), al.Inputs{"rank": i(1), "free_columns": ints(1, 2), "basis": []any{[]any{rat("-2", "1"), rat("1", "1"), rat("0", "1")}, []any{rat("-3", "1"), rat("0", "1"), rat("1", "1")}}}},
		{"nullspace_none", alg25Nullspace, matrix(ints(1, 0), ints(0, 1)), al.Inputs{"rank": i(2), "free_columns": []any{}, "basis": []any{}}},
		{"ldlt", alg25LDLT, matrix(ints(2, 1), ints(1, 2)), al.Inputs{"positive_definite": true, "first_nonpositive_pivot": nil, "lower": []any{[]any{rat("1", "1"), rat("0", "1")}, []any{rat("1", "2"), rat("1", "1")}}, "diagonal": []any{rat("2", "1"), rat("3", "2")}}},
		{"ldlt_zero_pivot", alg25LDLT, matrix(ints(1, 1), ints(1, 1)), al.Inputs{"positive_definite": false, "first_nonpositive_pivot": i(1), "lower": nil, "diagonal": nil}},
		{"least_squares", alg25LeastSquares, al.Inputs{"matrix": []any{ints(1), ints(1)}, "rhs": ints(1, 3)}, al.Inputs{"full_rank": true, "coefficients": []any{rat("2", "1")}, "squared_error": rat("2", "1")}},
		{"least_squares_line", alg25LeastSquares, al.Inputs{"matrix": []any{ints(1, 0), ints(1, 1), ints(1, 2)}, "rhs": ints(1, 3, 5)}, al.Inputs{"full_rank": true, "coefficients": []any{rat("1", "1"), rat("2", "1")}, "squared_error": rat("0", "1")}},
		{"least_squares_singular", alg25LeastSquares, al.Inputs{"matrix": []any{ints(1, 2), ints(2, 4)}, "rhs": ints(1, 2)}, al.Inputs{"full_rank": false, "coefficients": nil, "squared_error": nil}},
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
		{alg25Roots, roots(ints(0), -1, 1), al.Invalid},
		{alg25Roots, roots(ints(-1, 1), 1, 2), al.Invalid},
		{alg25Roots, roots(make([]any, 18), -1, 1), al.Limit},
		{alg25Integral, integral(ints(1), endpoint(0, 0), endpoint(1, 1)), al.Invalid},
		{alg25Integral, integral(make([]any, 66), endpoint(0, 1), endpoint(1, 1)), al.Limit},
		{alg25Characteristic, matrix(ints(1, 2)), al.Invalid},
		{alg25Characteristic, matrix(make([]any, 9)...), al.Limit},
		{alg25Nullspace, matrix(ints(1), ints(1, 2)), al.Invalid},
		{alg25LDLT, matrix(ints(1, 2), ints(3, 4)), al.Invalid},
		{alg25LeastSquares, al.Inputs{"matrix": []any{ints(1), ints(2)}, "rhs": ints(1)}, al.Invalid},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
