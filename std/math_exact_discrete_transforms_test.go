package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestExactDiscreteTransforms(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	strs := func(v ...string) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	transform := func(a []any, inverse bool) al.Inputs { return al.Inputs{"values": a, "inverse": inverse} }
	matrix := func(a ...any) al.Inputs { return al.Inputs{"matrix": a} }
	modular := func(a, b []any, p int64) al.Inputs { return al.Inputs{"matrix": a, "rhs": b, "prime": p} }
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"subset", discrete29Subset, transform(ints(1, 2, 3, 4), false), strs("1", "3", "4", "10")},
		{"subset_inverse", discrete29Subset, transform(strs("1", "3", "4", "10"), true), strs("1", "2", "3", "4")},
		{"subset_wide", discrete29Subset, transform(ints(hi, hi), false), strs("9223372036854775807", "18446744073709551614")},
		{"divisor", discrete29Divisor, transform(ints(1, 2, 3, 4), false), strs("1", "3", "4", "7")},
		{"divisor_inverse", discrete29Divisor, transform(strs("1", "3", "4", "7"), true), strs("1", "2", "3", "4")},
		{"chebyshev", discrete29Chebyshev, al.Inputs{"coefficients": ints(0, 0, 1)}, []any{rat("1", "2"), rat("0", "1"), rat("1", "2")}},
		{"chebyshev_cubic", discrete29Chebyshev, al.Inputs{"coefficients": ints(0, 0, 0, 1)}, []any{rat("0", "1"), rat("3", "4"), rat("0", "1"), rat("1", "4")}},
		{"smith", discrete29Smith, matrix(ints(2, 0), ints(0, 3)), al.Inputs{"rank": i(2), "invariant_factors": strs("1", "6")}},
		{"smith_singular", discrete29Smith, matrix(ints(2, 4, 6), ints(4, 8, 12)), al.Inputs{"rank": i(1), "invariant_factors": strs("2")}},
		{"smith_wide", discrete29Smith, matrix(ints(lo, 0), ints(0, lo)), al.Inputs{"rank": i(2), "invariant_factors": strs("9223372036854775808", "9223372036854775808")}},
		{"modular", discrete29Modular, modular([]any{ints(2)}, ints(1), 5), al.Inputs{"status": "unique", "rank": i(1), "free_columns": []any{}, "particular": ints(3), "solution_count": "1"}},
		{"modular_under", discrete29Modular, modular([]any{ints(1, 1)}, ints(1), 5), al.Inputs{"status": "underdetermined", "rank": i(1), "free_columns": ints(1), "particular": ints(1, 0), "solution_count": "5"}},
		{"modular_inconsistent", discrete29Modular, modular([]any{ints(1), ints(1)}, ints(0, 1), 2), al.Inputs{"status": "inconsistent", "rank": i(1), "free_columns": []any{}, "particular": nil, "solution_count": "0"}},
		{"differences", discrete29Difference, al.Inputs{"samples": ints(1, 4, 9)}, al.Inputs{"levels": []any{strs("1", "4", "9"), strs("3", "5"), strs("2")}, "previous": "0", "next": "16"}},
		{"differences_wide", discrete29Difference, al.Inputs{"samples": ints(lo, hi)}, al.Inputs{"levels": []any{strs("-9223372036854775808", "9223372036854775807"), strs("18446744073709551615")}, "previous": "-27670116110564327423", "next": "27670116110564327422"}},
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
		{discrete29Subset, transform(ints(1, 2, 3), false), al.Invalid},
		{discrete29Subset, transform(strs("01", "2"), false), al.Invalid},
		{discrete29Subset, transform(strs(strings.Repeat("9", 128), "1"), false), al.Limit},
		{discrete29Divisor, transform(strs("-0"), false), al.Invalid},
		{discrete29Divisor, transform(make([]any, 4097), false), al.Limit},
		{discrete29Chebyshev, al.Inputs{"coefficients": make([]any, 66)}, al.Limit},
		{discrete29Smith, matrix(make([]any, 5)...), al.Limit},
		{discrete29Modular, modular([]any{ints(1)}, ints(1), 4), al.Invalid},
		{discrete29Modular, modular([]any{ints(1)}, ints(1), 2147483648), al.Limit},
		{discrete29Difference, al.Inputs{"samples": make([]any, 65)}, al.Limit},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
