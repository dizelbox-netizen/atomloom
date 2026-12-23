package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactAdvancedLinearAlgebra(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	matrix := func(a ...any) al.Inputs { return al.Inputs{"matrix": a} }
	inertia := func(p, n, z int64) al.Inputs { return al.Inputs{"positive": p, "negative": n, "zero": z} }
	mahal := func(a, q []any) al.Inputs { return al.Inputs{"samples": a, "query": q} }
	ridge := func(a, y []any, n, d int64) al.Inputs {
		return al.Inputs{"matrix": a, "rhs": y, "lambda_numerator": n, "lambda_denominator": d}
	}
	syl := func(a, b, c []any) al.Inputs { return al.Inputs{"left": a, "right": b, "rhs": c} }
	hi := int64(math.MaxInt64)
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"permanent", lin27Permanent, matrix(ints(1, 2), ints(3, 4)), "10"},
		{"permanent_signed", lin27Permanent, matrix(ints(1, 1), ints(1, -1)), "0"},
		{"permanent_wide", lin27Permanent, matrix(ints(hi, hi), ints(hi, hi)), "170141183460469231694793815568465002498"},
		{"inertia", lin27Inertia, matrix(ints(2, 1), ints(1, 2)), inertia(2, 0, 0)},
		{"inertia_block", lin27Inertia, matrix(ints(0, 1, 0), ints(1, 0, 0), ints(0, 0, 0)), inertia(1, 1, 1)},
		{"inertia_swap", lin27Inertia, matrix(ints(0, 1), ints(1, -1)), inertia(1, 1, 0)},
		{"inertia_zero", lin27Inertia, matrix(ints(0, 0), ints(0, 0)), inertia(0, 0, 2)},
		{"orthogonal", lin27Orthogonal, matrix(ints(1, 1, 2), ints(1, 0, 2)), al.Inputs{"rank": i(2), "source_columns": ints(0, 1), "basis": []any{[]any{rat("1", "1"), rat("1", "1")}, []any{rat("1", "2"), rat("-1", "2")}}, "squared_norms": []any{rat("2", "1"), rat("1", "2")}}},
		{"orthogonal_zero", lin27Orthogonal, matrix(ints(0, 0)), al.Inputs{"rank": i(0), "source_columns": []any{}, "basis": []any{}, "squared_norms": []any{}}},
		{"mahalanobis", lin27Mahalanobis, mahal([]any{ints(0), ints(2)}, ints(3)), al.Inputs{"defined": true, "distance_squared": rat("4", "1")}},
		{"mahalanobis_singular", lin27Mahalanobis, mahal([]any{ints(0, 0), ints(2, 2)}, ints(3, 3)), al.Inputs{"defined": false, "distance_squared": nil}},
		{"ridge", lin27Ridge, ridge([]any{ints(1), ints(1)}, ints(1, 3), 2, 1), al.Inputs{"coefficients": []any{rat("1", "1")}, "squared_error": rat("4", "1"), "squared_norm": rat("1", "1"), "objective": rat("6", "1")}},
		{"ridge_singular_design", lin27Ridge, ridge([]any{ints(1, 1)}, ints(3), 1, 1), al.Inputs{"coefficients": []any{rat("1", "1"), rat("1", "1")}, "squared_error": rat("1", "1"), "squared_norm": rat("2", "1"), "objective": rat("3", "1")}},
		{"sylvester", lin27Sylvester, syl([]any{ints(1)}, []any{ints(2)}, []any{ints(3)}), al.Inputs{"status": "unique", "rank": i(1), "free_columns": []any{}, "solution": []any{[]any{rat("1", "1")}}}},
		{"sylvester_rectangular", lin27Sylvester, syl([]any{ints(1)}, []any{ints(2, 0), ints(0, 3)}, []any{ints(6, 8)}), al.Inputs{"status": "unique", "rank": i(2), "free_columns": []any{}, "solution": []any{[]any{rat("2", "1"), rat("2", "1")}}}},
		{"sylvester_under", lin27Sylvester, syl([]any{ints(1)}, []any{ints(-1)}, []any{ints(0)}), al.Inputs{"status": "underdetermined", "rank": i(0), "free_columns": ints(0), "solution": []any{[]any{rat("0", "1")}}}},
		{"sylvester_inconsistent", lin27Sylvester, syl([]any{ints(1)}, []any{ints(-1)}, []any{ints(1)}), al.Inputs{"status": "inconsistent", "rank": i(0), "free_columns": ints(0), "solution": nil}},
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
		{lin27Permanent, matrix(ints(1, 2)), al.Invalid},
		{lin27Permanent, matrix(make([]any, 15)...), al.Limit},
		{lin27Inertia, matrix(ints(1, 2), ints(3, 4)), al.Invalid},
		{lin27Orthogonal, matrix(ints(1), ints(1, 2)), al.Invalid},
		{lin27Mahalanobis, mahal([]any{ints(0)}, ints(1)), al.Invalid},
		{lin27Mahalanobis, mahal([]any{ints(0), ints(1)}, ints(1, 2)), al.Invalid},
		{lin27Ridge, ridge([]any{ints(1)}, ints(2), 0, 1), al.Invalid},
		{lin27Ridge, ridge([]any{ints(1)}, ints(2), 1, 0), al.Invalid},
		{lin27Sylvester, syl([]any{ints(1)}, []any{ints(1)}, []any{ints(1, 2)}), al.Invalid},
		{lin27Sylvester, syl(make([]any, 5), []any{ints(1)}, []any{ints(1)}), al.Limit},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
