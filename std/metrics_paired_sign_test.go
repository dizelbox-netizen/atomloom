package std

import (
	"context"
	"math"
	"math/big"
	"math/bits"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func pairedSignRow(left, right int64) al.Inputs { return al.Inputs{"left": left, "right": right} }

func pairedSignRows(greater, less, ties int) []any {
	out := make([]any, 0, greater+less+ties)
	for i := 0; i < greater; i++ {
		out = append(out, pairedSignRow(math.MinInt64, math.MaxInt64))
	}
	for i := 0; i < less; i++ {
		out = append(out, pairedSignRow(math.MaxInt64, math.MinInt64))
	}
	for i := 0; i < ties; i++ {
		out = append(out, pairedSignRow(math.MinInt64, math.MinInt64))
	}
	return out
}

func pairedSignWant(greater, less, ties int, p any) al.Inputs {
	return al.Inputs{"row_count": int64(greater + less + ties), "right_greater": int64(greater),
		"right_less": int64(less), "ties": int64(ties), "non_tied": int64(greater + less),
		"two_sided_probability": p}
}

func TestPairedSignExactExhaustiveSmall(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	const atom = "metrics.paired_sign_test_int@1.0.0"
	// Enumerate all equiprobable binary sign sequences directly, independent
	// of the production binomial recurrence. Inclusive tails are a union,
	// so the central case is 1 rather than a double-counted center.
	for n := 1; n <= 12; n++ {
		for g := 0; g <= n; g++ {
			m := min(g, n-g)
			var tail int64
			for pattern := 0; pattern < 1<<n; pattern++ {
				ones := bits.OnesCount(uint(pattern))
				if ones <= m || ones >= n-m {
					tail++
				}
			}
			ratio := new(big.Rat).SetFrac64(tail, int64(1<<n))
			want := pairedSignWant(g, n-g, 2, al.Inputs{"numerator": ratio.Num().String(), "denominator": ratio.Denom().String()})
			got, err := c.Invoke(t.Context(), atom, al.Inputs{"rows": pairedSignRows(g, n-g, 2)}, al.Limits{})
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("n=%d right_greater=%d: got %v err %v want %v", n, g, got, err, want)
			}
		}
	}
}

func TestPairedSignBoundaries(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	const atom = "metrics.paired_sign_test_int@1.0.0"
	cases := []struct {
		name                string
		greater, less, ties int
		p                   any
	}{
		{"empty", 0, 0, 0, nil},
		{"ties only", 0, 0, 4, nil},
		{"two sided extreme", 5, 0, 0, al.Inputs{"numerator": "1", "denominator": "16"}},
		{"central", 2, 2, 0, al.Inputs{"numerator": "1", "denominator": "1"}},
		{"eight of ten", 8, 2, 2, al.Inputs{"numerator": "7", "denominator": "64"}},
		{"flipped", 2, 8, 2, al.Inputs{"numerator": "7", "denominator": "64"}},
		{"cap extreme", 1024, 0, 0, al.Inputs{"numerator": "1", "denominator": new(big.Int).Lsh(big.NewInt(1), 1023).String()}},
		{"cap central", 512, 512, 0, al.Inputs{"numerator": "1", "denominator": "1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.Invoke(t.Context(), atom, al.Inputs{"rows": pairedSignRows(tc.greater, tc.less, tc.ties)}, al.Limits{})
			want := pairedSignWant(tc.greater, tc.less, tc.ties, tc.p)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v err %v want %v", got, err, want)
			}
		})
	}
	// Input order has no effect on counts or probability.
	r := pairedSignRows(8, 2, 2)
	a, _ := c.Invoke(t.Context(), atom, al.Inputs{"rows": r}, al.Limits{})
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	b, err := c.Invoke(t.Context(), atom, al.Inputs{"rows": r}, al.Limits{})
	if err != nil || !reflect.DeepEqual(a, b) {
		t.Fatal("order changed exact report")
	}
}

func TestPairedSignRefusals(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	const atom = "metrics.paired_sign_test_int@1.0.0"
	for _, tc := range []struct {
		name string
		rows []any
		code al.Code
	}{
		{"too many rows", pairedSignRows(1025, 0, 0), al.Limit},
		{"missing", []any{al.Inputs{"left": int64(0)}}, al.Invalid},
		{"null", []any{al.Inputs{"left": int64(0), "right": nil}}, al.Invalid},
		{"string", []any{al.Inputs{"left": "1", "right": int64(0)}}, al.Invalid},
		{"bool", []any{al.Inputs{"left": false, "right": int64(0)}}, al.Invalid},
		{"extra", []any{al.Inputs{"left": int64(0), "right": int64(0), "id": "x"}}, al.Invalid},
		{"late invalid", []any{pairedSignRow(1, 2), al.Inputs{"left": int64(0), "right": nil}}, al.Invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.Invoke(t.Context(), atom, al.Inputs{"rows": tc.rows}, al.Limits{})
			if got != nil || !al.Is(err, tc.code) {
				t.Fatalf("got %v err %v expected %s", got, err, tc.code)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := pairedSignTestInt(ctx, nil); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("canceled: got %v err %v", got, err)
	}
}
