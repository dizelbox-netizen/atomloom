package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestExactNumberTheory(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	strings := func(v ...string) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	i := func(v int64) int64 { return v }
	bounds := func(a, b, c, xl, xh, yl, yh int64) al.Inputs {
		return al.Inputs{"a": a, "b": b, "c": c, "x_min": xl, "x_max": xh, "y_min": yl, "y_max": yh}
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	type entry struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}
	for _, tt := range []entry{
		{"compose", ntCompose, al.Inputs{"outer": ints(1, 2, 3), "inner": ints(2, 1, 0)}, strings("17", "14", "3")},
		{"compose_zero", ntCompose, al.Inputs{"outer": ints(1, 2, 3), "inner": ints(0)}, strings("1")},
		{"compose_big", ntCompose, al.Inputs{"outer": ints(0, 0, 1), "inner": ints(lo, 1)}, strings("85070591730234615865843651857942052864", "-18446744073709551616", "1")},
		{"resultant", ntResultant, al.Inputs{"left": ints(-2, 1), "right": ints(-3, 1)}, "-1"},
		{"resultant_swap", ntResultant, al.Inputs{"left": ints(-3, 1), "right": ints(-2, 1)}, "1"},
		{"resultant_shared", ntResultant, al.Inputs{"left": ints(4, -4, 1), "right": ints(-2, 1)}, "0"},
		{"resultant_constant", ntResultant, al.Inputs{"left": ints(3), "right": ints(1, 2, 3)}, "9"},
		{"resultant_constant_both", ntResultant, al.Inputs{"left": ints(2), "right": ints(3)}, "1"},
		{"deflate", ntDeflate, al.Inputs{"coefficients": ints(4, -4, 1, 0), "root": i(2)}, al.Inputs{"multiplicity": i(2), "coefficients": strings("1")}},
		{"deflate_none", ntDeflate, al.Inputs{"coefficients": ints(1, 1), "root": i(0)}, al.Inputs{"multiplicity": i(0), "coefficients": strings("1", "1")}},
		{"nth_root", ntNthRoot, al.Inputs{"value": i(10), "degree": i(2)}, al.Inputs{"root": i(3), "remainder": i(1)}},
		{"nth_root_big", ntNthRoot, al.Inputs{"value": hi, "degree": i(63)}, al.Inputs{"root": i(1), "remainder": hi - 1}},
		{"nth_root_one", ntNthRoot, al.Inputs{"value": hi, "degree": i(1)}, al.Inputs{"root": hi, "remainder": i(0)}},
		{"nth_root_zero", ntNthRoot, al.Inputs{"value": i(0), "degree": i(3)}, al.Inputs{"root": i(0), "remainder": i(0)}},
		{"continued", ntContinuedFraction, al.Inputs{"numerator": i(-7), "denominator": i(3)}, strings("-3", "1", "2")},
		{"continued_big", ntContinuedFraction, al.Inputs{"numerator": lo, "denominator": i(-1)}, strings("9223372036854775808")},
		{"dio", ntDiophantineCount, bounds(2, 3, 6, 0, 6, 0, 6), "2"},
		{"dio_negative", ntDiophantineCount, bounds(-2, 3, 1, -5, 5, -5, 5), "4"},
		{"dio_all", ntDiophantineCount, bounds(0, 0, 0, lo, hi, lo, hi), "340282366920938463463374607431768211456"},
		{"dio_one", ntDiophantineCount, bounds(0, -2, -4, lo, hi, 2, 2), "18446744073709551616"},
		{"dio_equal", ntDiophantineCount, bounds(1, -1, 0, lo, hi, lo, hi), "18446744073709551616"},
		{"dio_no", ntDiophantineCount, bounds(6, 9, 1, lo, hi, lo, hi), "0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.fn(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if got, e := tt.fn(ctx, tt.in); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("cancel got %v %v", got, e)
			}
		})
	}
	type refusal struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}
	for j, tt := range []refusal{
		{ntCompose, al.Inputs{"outer": ints(), "inner": ints(1)}, al.Invalid},
		{ntCompose, al.Inputs{"outer": make([]any, 18), "inner": ints(1)}, al.Limit},
		{ntResultant, al.Inputs{"left": ints(0), "right": ints(1)}, al.Invalid},
		{ntResultant, al.Inputs{"left": ints(1), "right": make([]any, 10)}, al.Limit},
		{ntDeflate, al.Inputs{"coefficients": ints(0, 0), "root": i(2)}, al.Invalid},
		{ntDeflate, al.Inputs{"coefficients": make([]any, 66), "root": i(2)}, al.Limit},
		{ntNthRoot, al.Inputs{"value": i(-1), "degree": i(2)}, al.Invalid},
		{ntNthRoot, al.Inputs{"value": i(1), "degree": i(64)}, al.Invalid},
		{ntContinuedFraction, al.Inputs{"numerator": i(1), "denominator": i(0)}, al.Invalid},
		{ntDiophantineCount, bounds(1, 1, 1, 2, 1, 0, 1), al.Invalid},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d got %v %v", j, got, e)
		}
	}
}
