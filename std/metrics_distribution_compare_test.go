package std

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDistributionCompare(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	ratio := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	for _, tc := range []struct {
		a, b      []any
		gap, dist al.Inputs
		tick      any
	}{
		{[]any{int64(2), int64(0)}, []any{int64(1), int64(1)}, ratio("1", "2"), ratio("1", "1"), int64(0)},
		{[]any{int64(math.MinInt64)}, []any{int64(math.MaxInt64)}, ratio("1", "1"), ratio("18446744073709551615", "1"), int64(math.MinInt64)},
		{[]any{int64(1), int64(2)}, []any{int64(2), int64(1), int64(1), int64(2)}, ratio("0", "1"), ratio("0", "1"), nil},
		{[]any{int64(2), int64(0)}, []any{int64(3), int64(1)}, ratio("1", "2"), ratio("1", "1"), int64(0)},
		{[]any{int64(3), int64(1)}, []any{int64(2), int64(0)}, ratio("1", "2"), ratio("1", "1"), int64(0)},
		{[]any{int64(math.MaxInt64)}, []any{int64(math.MinInt64)}, ratio("1", "1"), ratio("18446744073709551615", "1"), int64(math.MinInt64)},
	} {
		got, e := c.Invoke(t.Context(), "metrics.compare_empirical_int@1.0.0", al.Inputs{"left": tc.a, "right": tc.b}, al.Limits{})
		want := al.Inputs{"left_count": int64(len(tc.a)), "right_count": int64(len(tc.b)), "max_cdf_gap": tc.gap, "first_max_tick": tc.tick, "wasserstein_1": tc.dist}
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("numeric mismatch: %#v %v", got, e)
		}
	}
	a, b := []any{"b", "a", "a"}, []any{"c", "b"}
	want := al.Inputs{"left_count": int64(3), "right_count": int64(2), "total_variation": ratio("2", "3"), "categories": []any{
		al.Inputs{"category": "a", "left_count": int64(2), "right_count": int64(0), "right_minus_left": ratio("-2", "3")},
		al.Inputs{"category": "b", "left_count": int64(1), "right_count": int64(1), "right_minus_left": ratio("1", "6")},
		al.Inputs{"category": "c", "left_count": int64(0), "right_count": int64(1), "right_minus_left": ratio("1", "2")},
	}}
	for i := 0; i < 2; i++ {
		got, e := c.Invoke(t.Context(), "metrics.categorical_total_variation@1.0.0", al.Inputs{"left": a, "right": b}, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("categorical mismatch: %#v %v", got, e)
		}
		a[0], a[2] = a[2], a[0]
		b[0], b[1] = b[1], b[0]
	}
	swapped, err := c.Invoke(t.Context(), "metrics.categorical_total_variation@1.0.0", al.Inputs{"left": b, "right": a}, al.Limits{})
	swappedWant := al.Inputs{"left_count": int64(2), "right_count": int64(3), "total_variation": ratio("2", "3"), "categories": []any{
		al.Inputs{"category": "a", "left_count": int64(0), "right_count": int64(2), "right_minus_left": ratio("2", "3")},
		al.Inputs{"category": "b", "left_count": int64(1), "right_count": int64(1), "right_minus_left": ratio("-1", "6")},
		al.Inputs{"category": "c", "left_count": int64(1), "right_count": int64(0), "right_minus_left": ratio("-1", "2")},
	}}
	if err != nil || !reflect.DeepEqual(swapped, swappedWant) {
		t.Fatalf("swapped mismatch: %#v %v", swapped, err)
	}
}
func TestDistributionCompareBoundaries(t *testing.T) {
	for _, spec := range []struct {
		f       func(context.Context, al.Inputs) (any, error)
		value   any
		invalid []any
	}{
		{compareEmpiricalInt, int64(7), []any{nil, true, "7", float64(7), []any{}, al.Inputs{}}},
		{categoricalTotalVariation, "z", []any{nil, true, int64(7), "", "\uFFFD", string([]byte{0xff}), strings.Repeat("a", 129), []any{}, al.Inputs{}}},
	} {
		input := func(a, b any) al.Inputs { return al.Inputs{"left": a, "right": b} }
		good := []any{spec.value}
		reject := func(a, b any) {
			t.Helper()
			v, e := spec.f(t.Context(), input(a, b))
			if e == nil || v != nil {
				t.Fatalf("expected refusal, got %v %v", v, e)
			}
		}
		for _, bad := range spec.invalid {
			reject([]any{bad}, good)
			reject(good, []any{bad})
		}
		reject([]any{}, good)
		reject(good, []any{})
		reject(nil, good)
		maxRows := make([]any, distributionSampleCap+1)
		for i := range maxRows {
			maxRows[i] = spec.value
		}
		if got, e := spec.f(t.Context(), input(maxRows[:distributionSampleCap], good)); e != nil || got == nil {
			t.Fatalf("cap refused: %v", e)
		}
		reject(maxRows, good)
		reject(good, maxRows)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if v, e := spec.f(ctx, input(good, good)); e == nil || v != nil {
			t.Fatalf("canceled returned %v %v", v, e)
		}
	}
	keys := make([]any, distributionCategoryCap+1)
	for i := range keys {
		keys[i] = fmt.Sprintf("%04d", i)
	}
	if v, e := categoricalTotalVariation(t.Context(), al.Inputs{"left": keys[:distributionCategoryCap], "right": []any{"0000"}}); e != nil || v == nil {
		t.Fatalf("distinct cap refused %v", e)
	}
	if v, e := categoricalTotalVariation(t.Context(), al.Inputs{"left": keys, "right": []any{"0000"}}); e == nil || v != nil {
		t.Fatalf("distinct overflow not refused")
	}
	for i := range keys {
		keys[i] = fmt.Sprintf("%04d", i) + strings.Repeat("\x00", 124)
	}
	if v, e := categoricalTotalVariation(t.Context(), al.Inputs{"left": keys[:distributionCategoryCap], "right": []any{keys[0]}}); e == nil || v != nil {
		t.Fatalf("escaped output overflow not refused")
	}
}
