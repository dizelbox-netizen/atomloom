package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactComputationExtended(t *testing.T) {
	i := func(x int64) int64 { return x }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	hi := int64(math.MaxInt64)
	tests := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		key  string
		cap  int
	}{
		{"convolve", continuedConvolution, al.Inputs{"left": []any{hi, hi}, "right": []any{hi, hi}}, []any{"85070591730234615847396907784232501249", "170141183460469231694793815568465002498", "85070591730234615847396907784232501249"}, "left", 512},
		{"divide", continuedPolynomialDivide, al.Inputs{"dividend": []any{i(1), i(0), i(1), i(0)}, "divisor": []any{i(1), i(2)}}, al.Inputs{"quotient": []any{rat("-1", "4"), rat("1", "2")}, "remainder": []any{rat("5", "4")}}, "dividend", 64},
		{"inverse", continuedInverse, al.Inputs{"matrix": []any{[]any{i(0), i(2)}, []any{i(1), i(0)}}}, al.Inputs{"invertible": true, "inverse": []any{[]any{rat("0", "1"), rat("1", "1")}, []any{rat("1", "2"), rat("0", "1")}}}, "matrix", 16},
		{"singular", continuedInverse, al.Inputs{"matrix": []any{[]any{i(1), i(2)}, []any{i(2), i(4)}}}, al.Inputs{"invertible": false, "inverse": nil}, "matrix", 16},
		{"gcd", continuedGCD, al.Inputs{"left": i(0), "right": i(0)}, al.Inputs{"gcd": "0", "left_coefficient": "0", "right_coefficient": "0"}, "", 0},
		{"coins", continuedCoins, al.Inputs{"denominations": []any{i(1), i(3), i(4)}, "target": i(6)}, al.Inputs{"feasible": true, "minimum_count": i(2), "selection": []any{al.Inputs{"ordinal": i(1), "count": i(2)}}}, "denominations", 64},
		{"impossible", continuedCoins, al.Inputs{"denominations": []any{i(2), i(4)}, "target": i(3)}, al.Inputs{"feasible": false, "minimum_count": nil, "selection": []any{}}, "denominations", 64},
		{"partition", continuedPartition, al.Inputs{"samples": []any{hi, hi, hi}, "partition_count": i(2)}, al.Inputs{"minimum_max_sum": "18446744073709551614", "partitions": []any{al.Inputs{"start": i(0), "end": i(1), "sum": "9223372036854775807"}, al.Inputs{"start": i(1), "end": i(3), "sum": "18446744073709551614"}}}, "samples", 4096},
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
			if tt.key != "" {
				over := al.Inputs{}
				for k, v := range tt.in {
					over[k] = v
				}
				over[tt.key] = make([]any, tt.cap+1)
				got, e = tt.fn(t.Context(), over)
				if got != nil || !al.Is(e, al.Limit) {
					t.Fatal("cap", e)
				}
			}
		})
	}
	bad := []struct {
		fn func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{continuedConvolution, al.Inputs{"left": []any{true}, "right": []any{i(1)}}},
		{continuedPolynomialDivide, al.Inputs{"dividend": []any{i(1)}, "divisor": []any{i(0), i(0)}}},
		{continuedInverse, al.Inputs{"matrix": []any{[]any{i(1), i(2)}}}},
		{continuedGCD, al.Inputs{"left": true, "right": i(2)}},
		{continuedCoins, al.Inputs{"denominations": []any{i(2), i(2)}, "target": i(3)}},
		{continuedPartition, al.Inputs{"samples": []any{i(0), i(-1)}, "partition_count": i(1)}},
	}
	for j, tt := range bad {
		got, e := tt.fn(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad %d: %v %v", j, got, e)
		}
	}
}
