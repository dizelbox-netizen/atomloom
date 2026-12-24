package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactInverseDesign(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	opt := func(c int64, a ...int64) al.Inputs { return al.Inputs{"items": ints(a...), "cost": c} }
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		name string
		f    fn
		in   al.Inputs
		want any
	}{
		{"pseudo", design37Pseudo, al.Inputs{"matrix": []any{ints(1, 2), ints(2, 4)}}, al.Inputs{"rank": int64(1), "pseudoinverse": []any{[]any{rat("1", "25"), rat("2", "25")}, []any{rat("2", "25"), rat("4", "25")}}}},
		{"pseudo_zero", design37Pseudo, al.Inputs{"matrix": []any{ints(0, 0)}}, al.Inputs{"rank": int64(0), "pseudoinverse": []any{[]any{rat("0", "1")}, []any{rat("0", "1")}}}},
		{"orthogonal", design37Orthogonal, al.Inputs{"moments": ints(3, 0, 2, 0, 2), "degree": int64(2)}, []any{al.Inputs{"degree": int64(0), "coefficients": []any{rat("1", "1")}, "squared_norm": rat("3", "1")}, al.Inputs{"degree": int64(1), "coefficients": []any{rat("0", "1"), rat("1", "1")}, "squared_norm": rat("2", "1")}, al.Inputs{"degree": int64(2), "coefficients": []any{rat("-2", "3"), rat("0", "1"), rat("1", "1")}, "squared_norm": rat("2", "3")}}},
		{"rank", design37Rank, al.Inputs{"alphabet_size": int64(3), "selection": ints(0, 2)}, al.Inputs{"rank": "2", "selection_count": "6"}},
		{"unrank", design37Unrank, al.Inputs{"alphabet_size": int64(3), "size": int64(2), "rank": "2"}, ints(0, 2)},
		{"vif", design37VIF, al.Inputs{"matrix": []any{ints(1, 2), ints(2, 4), ints(3, 6)}}, []any{al.Inputs{"column": int64(0), "status": "perfect_collinearity", "r_squared": rat("1", "1"), "vif": nil}, al.Inputs{"column": int64(1), "status": "perfect_collinearity", "r_squared": rat("1", "1"), "vif": nil}}},
		{"cover", design37Cover, al.Inputs{"universe_size": int64(2), "options": []any{opt(1, 0), opt(2, 1), opt(3, 0, 1)}}, al.Inputs{"possible": true, "cost": "3", "chosen": ints(0, 1)}},
		{"cover_impossible", design37Cover, al.Inputs{"universe_size": int64(2), "options": []any{opt(1, 0)}}, al.Inputs{"possible": false, "cost": nil, "chosen": []any{}}},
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
		{design37Pseudo, al.Inputs{"matrix": []any{ints(1), ints(1, 2)}}, al.Invalid},
		{design37Orthogonal, al.Inputs{"moments": ints(1, 0, 0), "degree": int64(1)}, al.Invalid},
		{design37Rank, al.Inputs{"alphabet_size": int64(3), "selection": ints(2, 1)}, al.Invalid},
		{design37Unrank, al.Inputs{"alphabet_size": int64(3), "size": int64(2), "rank": "6"}, al.Invalid},
		{design37VIF, al.Inputs{"matrix": []any{ints(1, 2)}}, al.Invalid},
		{design37Cover, al.Inputs{"universe_size": int64(2), "options": []any{opt(1, 0, 0)}}, al.Invalid},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal got %v %v want %v", got, e, tt.code)
		}
	}
}
