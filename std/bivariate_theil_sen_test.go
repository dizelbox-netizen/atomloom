package std

import (
	"context"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestTheilSenSlopeExact(t *testing.T) {
	var reg al.Registry
	if e := registerBivariateInt(&reg); e != nil {
		t.Fatal(e)
	}
	compiler := al.Compiler{Atoms: reg.Snapshot()}
	p := func(x, y int64) al.Inputs { return al.Inputs{"x": x, "y": y} }
	input := func(rows []any) al.Inputs { return al.Inputs{"rows": rows, "x": "x", "y": "y"} }
	maxRows := make([]any, theilSenMaxRows)
	for i := range maxRows {
		maxRows[i] = p(int64(i), -2*int64(i))
	}
	corrupted := []any{p(0, 0), p(1, 2), p(2, 4), p(3, 6), p(4, 100)}
	for _, tc := range []struct {
		rows []any
		a, b string
	}{
		{corrupted, "2", "1"},
		{[]any{p(0, 0), p(1, 0), p(2, 0), p(3, 6)}, "1", "1"},
		{[]any{p(0, 0), p(1, 0), p(2, 0), p(3, 1)}, "1", "6"},
		{[]any{p(math.MinInt64, math.MaxInt64), p(math.MaxInt64, math.MinInt64)}, "-1", "1"},
		{[]any{p(math.MinInt64, math.MinInt64), p(math.MaxInt64, math.MaxInt64)}, "1", "1"},
		{[]any{p(math.MinInt64, math.MinInt64), p(math.MinInt64+1, math.MaxInt64)}, "18446744073709551615", "1"},
		{[]any{p(math.MinInt64, 0), p(math.MaxInt64, 1)}, "1", "18446744073709551615"},
		{[]any{p(-1, 7), p(4, 7)}, "0", "1"},
		{maxRows, "-2", "1"},
	} {
		n := int64(len(tc.rows))
		want := al.Inputs{"count": n, "pair_count": n * (n - 1) / 2,
			"slope": al.Inputs{"numerator": tc.a, "denominator": tc.b}}
		reverse := slices.Clone(tc.rows)
		slices.Reverse(reverse)
		for _, rows := range [][]any{tc.rows, reverse} {
			got, e := compiler.Invoke(context.Background(), "metrics.theil_sen_slope_int@1.0.0", input(rows), al.Limits{})
			if e != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("want %v, got %v (%v)", want, got, e)
			}
		}
	}
	ols, e := compiler.Invoke(context.Background(), "metrics.linear_fit_int@1.0.0", input(corrupted), al.Limits{})
	if e != nil || !reflect.DeepEqual(ols.(al.Inputs)["slope"], al.Inputs{"numerator": "102", "denominator": "5"}) {
		t.Fatalf("OLS witness: %v (%v)", ols, e)
	}
	invalidTail := slices.Clone(maxRows)
	invalidTail[len(invalidTail)-1] = al.Inputs{"x": int64(127), "y": "wrong"}
	for _, tc := range []struct {
		data al.Inputs
		code al.Code
	}{
		{input(append(slices.Clone(maxRows), p(128, 0))), al.Limit},
		{input([]any{}), al.Invalid},
		{input([]any{p(0, 0)}), al.Invalid},
		{input([]any{p(1, 2), p(1, 3)}), al.Invalid},
		{input([]any{p(1, 2), al.Inputs{"x": int64(2)}}), al.Invalid},
		{input(invalidTail), al.Invalid},
		{al.Inputs{"rows": corrupted, "x": "x", "y": "x"}, al.Invalid},
		{al.Inputs{"rows": corrupted, "x": strings.Repeat("x", bivariateFieldBytes+1), "y": "y"}, al.Limit},
	} {
		got, e := compiler.Invoke(context.Background(), "metrics.theil_sen_slope_int@1.0.0", tc.data, al.Limits{})
		if got != nil || !al.Is(e, tc.code) {
			t.Fatalf("want %s and no result, got %v (%v)", tc.code, got, e)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, e := theilSenSlope(ctx, input(maxRows))
	if got != nil || !al.Is(e, al.Canceled) {
		t.Fatalf("canceled: %v (%v)", got, e)
	}
}
