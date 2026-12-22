package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestMoneyAllocationInvoke(t *testing.T) {
	r := new(al.Registry)
	if e := moneyAllocation(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	m := func(n int64) al.Inputs { return al.Inputs{"minor": n, "currency": "RUB"} }
	invoke := func(t *testing.T, op string, in al.Inputs, want any, code al.Code) {
		t.Helper()
		out, e := c.Invoke(context.Background(), "money."+op+"@1.0.0", in, al.Limits{})
		if code != "" {
			if !al.Is(e, code) || out != nil {
				t.Fatalf("%v %v, wanted %s", out, e, code)
			}
			return
		}
		if e != nil || !reflect.DeepEqual(out, want) {
			t.Fatalf("got %v %v; want %v", out, e, want)
		}
	}
	for _, tc := range []struct {
		name, round        string
		amount, n, d, want int64
		err                al.Code
	}{
		{"discard-negative", "toward_zero", -5, 1, 2, -2, ""},
		{"away-positive", "half_away", 5, 1, 2, 3, ""},
		{"away-negative", "half_away", 5, -1, 2, -3, ""},
		{"even-positive", "half_even", 5, 1, 2, 2, ""},
		{"even-up-negative", "half_even", -7, 1, 2, -4, ""},
		{"even-minimum-tie", "half_even", math.MinInt64 + 1, 1, 2, -4611686018427387904, ""},
		{"away-minimum-tie", "half_away", math.MinInt64 + 1, 1, 2, -4611686018427387904, ""},
		{"even-above-half", "half_even", 8, 1, 3, 3, ""},
		{"huge-cancel", "toward_zero", math.MinInt64, math.MaxInt64, math.MaxInt64, math.MinInt64, ""},
		{"signed-numerator", "half_even", -1, math.MinInt64, 2, 4611686018427387904, ""},
		{"zero-amount", "half_away", math.MinInt64, 0, 3, 0, ""},
		{"overflow", "half_even", math.MinInt64, -1, 1, 0, al.Invalid},
		{"negative-denominator", "half_even", 100, 1, -1, 0, al.Invalid},
		{"invalid-mode", "ceil", 100, 1, 1, 0, al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			invoke(t, "scale", al.Inputs{"amount": m(tc.amount), "numerator": tc.n, "denominator": tc.d, "rounding": tc.round}, m(tc.want), tc.err)
		})
	}
	ints := func(xs ...int64) []any {
		out := make([]any, len(xs))
		for i, x := range xs {
			out[i] = x
		}
		return out
	}
	many := make([]any, moneyAllocationMaxWeights+1)
	for _, tc := range []struct {
		name    string
		total   int64
		weights []any
		want    []int64
		err     al.Code
	}{
		{"ties", 5, ints(1, 1, 1), []int64{2, 2, 1}, ""},
		{"negative-ties", -5, ints(1, 1, 1), []int64{-2, -2, -1}, ""},
		{"skips-zero-weight", 1, ints(0, 7, 7), []int64{0, 1, 0}, ""},
		{"remainders-before-index", 1, ints(1, 2), []int64{0, 1}, ""},
		{"minimum-single", math.MinInt64, ints(0, 1), []int64{0, math.MinInt64}, ""},
		{"minimum-huge", math.MinInt64, ints(math.MaxInt64, math.MaxInt64, 0), []int64{-4611686018427387904, -4611686018427387904, 0}, ""},
		{"maximum-huge", math.MaxInt64, ints(math.MaxInt64, math.MaxInt64), []int64{4611686018427387904, 4611686018427387903}, ""},
		{"zero-total", 0, ints(1, 2), []int64{0, 0}, ""},
		{"zero-weights", 5, ints(0, 0), nil, al.Invalid},
		{"negative-weight", 5, ints(1, -1), nil, al.Invalid},
		{"weight-type", 5, []any{"1"}, nil, al.Invalid},
		{"no-weights", 5, ints(), nil, al.Invalid},
		{"too-many-weights", 5, many, nil, al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := make([]any, len(tc.want))
			for i, x := range tc.want {
				want[i] = m(x)
			}
			invoke(t, "allocate", al.Inputs{"amount": m(tc.total), "weights": tc.weights}, want, tc.err)
		})
	}
}
