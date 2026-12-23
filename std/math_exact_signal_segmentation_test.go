package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactSignalSegmentation(t *testing.T) {
	i := func(v int64) int64 { return v }
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	strings := func(v ...string) []any {
		a := make([]any, len(v))
		for j, x := range v {
			a[j] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	level := func(b int64, n, d string) al.Inputs { return al.Inputs{"block_size": b, "energy": rat(n, d)} }
	pattern := func(p []any, c int64, n, d string) al.Inputs {
		return al.Inputs{"pattern": p, "count": c, "fraction": rat(n, d)}
	}
	segment := func(s, e, m int64, c string) al.Inputs {
		return al.Inputs{"start": s, "end": e, "median": m, "cost": c}
	}
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	for _, tt := range []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"walsh", signal21Walsh, al.Inputs{"samples": ints(1, 2, 3, 4)}, strings("10", "-2", "-4", "0")},
		{"walsh_wide", signal21Walsh, al.Inputs{"samples": ints(hi, lo)}, strings("-1", "18446744073709551615")},
		{"haar", signal21Haar, al.Inputs{"samples": ints(1, 2, 3, 4)}, al.Inputs{"total_energy": "30", "dc_energy": rat("25", "1"), "levels": []any{level(2, "1", "1"), level(4, "4", "1")}}},
		{"haar_single", signal21Haar, al.Inputs{"samples": ints(-2)}, al.Inputs{"total_energy": "4", "dc_energy": rat("4", "1"), "levels": []any{}}},
		{"allan", signal21Allan, al.Inputs{"samples": ints(0, 1, 2, 3), "block_size": i(2)}, al.Inputs{"pair_count": i(1), "variance": rat("2", "1")}},
		{"allan_overlap", signal21Allan, al.Inputs{"samples": ints(0, 1, 3), "block_size": i(1)}, al.Inputs{"pair_count": i(2), "variance": rat("5", "4")}},
		{"templates", signal21Templates, al.Inputs{"samples": ints(1, 1, 1, 2), "template_size": i(1), "tolerance": i(0)}, al.Inputs{"candidate_pairs": i(3), "template_matches": i(3), "extended_matches": i(1), "conditional_fraction": rat("1", "3")}},
		{"templates_wide", signal21Templates, al.Inputs{"samples": ints(lo, hi, 0), "template_size": i(1), "tolerance": hi}, al.Inputs{"candidate_pairs": i(1), "template_matches": i(0), "extended_matches": i(0), "conditional_fraction": nil}},
		{"ordinal", signal21Ordinal, al.Inputs{"samples": ints(2, 2, 1, 3), "window": i(2)}, []any{pattern(ints(0, 1), 2, "2", "3"), pattern(ints(1, 0), 1, "1", "3")}},
		{"l1", signal21L1, al.Inputs{"samples": ints(1, 2, 5), "segment_count": i(2)}, al.Inputs{"cost": "1", "segments": []any{segment(0, 2, 1, "1"), segment(2, 3, 5, "0")}}},
		{"l1_tie", signal21L1, al.Inputs{"samples": ints(0, 0, 0), "segment_count": i(2)}, al.Inputs{"cost": "0", "segments": []any{segment(0, 1, 0, "0"), segment(1, 3, 0, "0")}}},
		{"l1_wide", signal21L1, al.Inputs{"samples": ints(lo, hi), "segment_count": i(1)}, al.Inputs{"cost": "18446744073709551615", "segments": []any{segment(0, 2, lo, "18446744073709551615")}}},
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
		{signal21Walsh, al.Inputs{"samples": ints(1, 2, 3)}, al.Invalid},
		{signal21Haar, al.Inputs{"samples": make([]any, 4097)}, al.Limit},
		{signal21Allan, al.Inputs{"samples": ints(1, 2), "block_size": i(2)}, al.Invalid},
		{signal21Templates, al.Inputs{"samples": ints(1, 2), "template_size": i(1), "tolerance": i(-1)}, al.Invalid},
		{signal21Templates, al.Inputs{"samples": make([]any, 1025), "template_size": i(1), "tolerance": i(0)}, al.Limit},
		{signal21Ordinal, al.Inputs{"samples": ints(1, 2), "window": i(1)}, al.Invalid},
		{signal21Ordinal, al.Inputs{"samples": ints(1, 2, 3, 4, 5, 6, 7, 8, 9), "window": i(9)}, al.Limit},
		{signal21L1, al.Inputs{"samples": ints(1, 2), "segment_count": i(3)}, al.Invalid},
		{signal21L1, al.Inputs{"samples": make([]any, 65), "segment_count": i(1)}, al.Limit},
	} {
		if got, e := tt.fn(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal %d %v %v", j, got, e)
		}
	}
}
