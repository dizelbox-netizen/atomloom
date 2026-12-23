package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactAlgebra(t *testing.T) {
	i := func(v int64) int64 { return v }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	matrix := func(rows ...[]int64) []any {
		a := make([]any, len(rows))
		for j, row := range rows {
			r := make([]any, len(row))
			for k, v := range row {
				r[k] = v
			}
			a[j] = r
		}
		return a
	}
	hi := int64(math.MaxInt64)
	congr := func(a, m int64) al.Inputs { return al.Inputs{"remainder": a, "modulus": m} }
	tests := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		key  string
		cap  int
	}{
		{"det", algebraDeterminant, al.Inputs{"matrix": matrix([]int64{0, hi}, []int64{hi, 0})}, "-85070591730234615847396907784232501249", "matrix", 16},
		{"rank", algebraRank, al.Inputs{"matrix": matrix([]int64{1, 2, 3}, []int64{2, 4, 6})}, i(1), "matrix", 16},
		{"unique", algebraSolve, al.Inputs{"matrix": matrix([]int64{2, 1}, []int64{0, 2}), "rhs": []any{i(1), i(1)}}, al.Inputs{"status": "unique", "rank": i(2), "free_columns": []any{}, "particular": []any{rat("1", "4"), rat("1", "2")}}, "matrix", 16},
		{"under", algebraSolve, al.Inputs{"matrix": matrix([]int64{0, 2}), "rhs": []any{i(1)}}, al.Inputs{"status": "underdetermined", "rank": i(1), "free_columns": []any{i(0)}, "particular": []any{rat("0", "1"), rat("1", "2")}}, "matrix", 16},
		{"inconsistent", algebraSolve, al.Inputs{"matrix": matrix([]int64{1}, []int64{1}), "rhs": []any{i(1), i(2)}}, al.Inputs{"status": "inconsistent", "rank": i(1), "free_columns": []any{}, "particular": nil}, "matrix", 16},
		{"multiply", algebraMultiply, al.Inputs{"left": matrix([]int64{hi, hi}), "right": matrix([]int64{hi}, []int64{hi})}, []any{[]any{"170141183460469231694793815568465002498"}}, "left", 32},
		{"crt", algebraCRT, al.Inputs{"rows": []any{congr(-1, 4), congr(5, 6)}}, al.Inputs{"consistent": true, "remainder": "11", "modulus": "12"}, "rows", 64},
		{"crt_conflict", algebraCRT, al.Inputs{"rows": []any{congr(0, 4), congr(1, 2)}}, al.Inputs{"consistent": false, "remainder": nil, "modulus": nil}, "rows", 64},
		{"interpolate", algebraInterpolate, al.Inputs{"points": []any{al.Inputs{"x": i(0), "y": i(0)}, al.Inputs{"x": i(2), "y": i(1)}}, "queries": []any{i(1), i(3)}}, []any{al.Inputs{"ordinal": i(0), "value": rat("1", "2")}, al.Inputs{"ordinal": i(1), "value": rat("3", "2")}}, "points", 32},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.fn(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			got, e = tt.fn(ctx, tt.in)
			if got != nil || !al.Is(e, al.Canceled) {
				t.Fatal("canceled", e)
			}
			over := al.Inputs{}
			for k, v := range tt.in {
				over[k] = v
			}
			over[tt.key] = make([]any, tt.cap+1)
			got, e = tt.fn(t.Context(), over)
			if got != nil || !al.Is(e, al.Limit) {
				t.Fatal("cap", e)
			}
		})
	}
	bad := []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{algebraDeterminant, al.Inputs{"matrix": matrix([]int64{1, 2})}},
		{algebraRank, al.Inputs{"matrix": matrix([]int64{1}, []int64{1, 2})}},
		{algebraSolve, al.Inputs{"matrix": matrix([]int64{1}), "rhs": []any{i(1), i(2)}}},
		{algebraMultiply, al.Inputs{"left": matrix([]int64{1, 2}), "right": matrix([]int64{1})}},
		{algebraCRT, al.Inputs{"rows": []any{congr(0, 4), congr(1, 2), congr(0, 0)}}},
		{algebraInterpolate, al.Inputs{"points": []any{al.Inputs{"x": i(0), "y": i(1)}, al.Inputs{"x": i(0), "y": i(2)}}, "queries": []any{i(0)}}},
	}
	for j, tt := range bad {
		got, e := tt.fn(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad %d: %v %v", j, got, e)
		}
	}
}
