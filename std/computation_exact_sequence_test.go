package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactSequenceComputation(t *testing.T) {
	i := func(v int64) int64 { return v }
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
		{"recurrence", sequenceRecurrence, al.Inputs{"initial": []any{i(0), i(1)}, "coefficients": []any{i(1), i(1)}, "index": i(10), "modulus": i(100)}, i(55), "initial", 16},
		{"wide_index", sequenceRecurrence, al.Inputs{"initial": []any{i(1)}, "coefficients": []any{i(-1)}, "index": hi, "modulus": hi}, hi - 1, "initial", 16},
		{"gcd", sequencePolynomialGCD, al.Inputs{"left": []any{i(-1), i(0), i(1)}, "right": []any{i(-2), i(2)}}, []any{rat("-1", "1"), rat("1", "1")}, "left", 32},
		{"lis", sequenceLIS, al.Inputs{"samples": []any{i(3), i(1), i(1), i(2), i(4)}}, al.Inputs{"length": i(3), "ordinals": []any{i(1), i(3), i(4)}}, "samples", 4096},
		{"alignment", sequenceAlignment, al.Inputs{"left": []any{i(1), i(2)}, "right": []any{i(1), i(3)}, "insert_cost": hi, "delete_cost": hi, "substitute_cost": hi}, al.Inputs{"total_cost": "9223372036854775807", "alignment": []any{al.Inputs{"kind": "match", "left_ordinal": i(0), "right_ordinal": i(0)}, al.Inputs{"kind": "substitute", "left_ordinal": i(1), "right_ordinal": i(1)}}}, "left", 256},
		{"balance", sequenceBalance, al.Inputs{"samples": []any{hi, hi, i(1)}}, al.Inputs{"difference": "1", "left_sum": "9223372036854775807", "right_sum": "9223372036854775808", "left_ordinals": []any{i(0)}, "right_ordinals": []any{i(1), i(2)}}, "samples", 24},
		{"rotation", sequenceRotation, al.Inputs{"samples": []any{i(2), i(1), i(2), i(1)}}, al.Inputs{"start_ordinal": i(1), "rotation": []any{i(1), i(2), i(1), i(2)}}, "samples", 2048},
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
				t.Fatal("cancel", e)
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
		{sequenceRecurrence, al.Inputs{"initial": []any{i(1)}, "coefficients": []any{i(1), i(2)}, "index": i(1), "modulus": i(2)}},
		{sequencePolynomialGCD, al.Inputs{"left": []any{i(0)}, "right": []any{i(0)}}},
		{sequenceLIS, al.Inputs{"samples": []any{true}}},
		{sequenceAlignment, al.Inputs{"left": []any{i(1)}, "right": []any{i(1)}, "insert_cost": i(-1), "delete_cost": i(0), "substitute_cost": i(0)}},
		{sequenceBalance, al.Inputs{"samples": []any{i(-1)}}},
		{sequenceRotation, al.Inputs{"samples": []any{}}},
	}
	for j, tt := range bad {
		got, e := tt.fn(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad %d: %v %v", j, got, e)
		}
	}
}
