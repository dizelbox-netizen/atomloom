package std

import (
	"context"
	"encoding/json"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactStencilsMatched(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	blocks := []any{ints(0, 1, 0), ints(0, 1, 1)}
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		name string
		f    fn
		in   al.Inputs
		want any
	}{
		{"stencil", stencil32Weights, al.Inputs{"nodes": ints(-1, 0, 1), "at": int64(0), "order": int64(1)}, []any{rat("-1", "2"), rat("0", "1"), rat("1", "2")}},
		{"reciprocal", stencil32Reciprocal, al.Inputs{"coefficients": ints(2, 1), "terms": int64(4)}, []any{rat("1", "2"), rat("-1", "4"), rat("1", "8"), rat("-1", "16")}},
		{"reciprocal_min", stencil32Reciprocal, al.Inputs{"coefficients": ints(-1<<63, 1), "terms": int64(2)}, []any{rat("-1", "9223372036854775808"), rat("-1", "85070591730234615865843651857942052864")}},
		{"reversion", stencil32Reversion, al.Inputs{"coefficients": ints(0, 1, 1), "terms": int64(4)}, []any{rat("0", "1"), rat("1", "1"), rat("-1", "1"), rat("2", "1")}},
		{"cochran", stencil32Cochran, al.Inputs{"blocks": blocks}, al.Inputs{"blocks": int64(2), "treatments": int64(3), "degrees_freedom": int64(2), "statistic": rat("3", "1"), "success_counts": ints(0, 2, 1)}},
		{"friedman", stencil32Friedman, al.Inputs{"blocks": blocks}, al.Inputs{"blocks": int64(2), "treatments": int64(3), "degrees_freedom": int64(2), "statistic": rat("3", "1"), "rank_sums": []any{rat("5", "2"), rat("11", "2"), rat("4", "1")}, "tie_correction": rat("3", "4")}},
		{"cmh", stencil32CMH, al.Inputs{"strata": []any{al.Inputs{"a": int64(1), "b": int64(2), "c": int64(3), "d": int64(4)}}}, al.Inputs{"score": rat("-1", "5"), "variance": rat("14", "25"), "informative_strata": int64(1), "statistic": rat("1", "14")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.f(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				g, _ := json.Marshal(got)
				w, _ := json.Marshal(tt.want)
				t.Fatalf("got %s %v want %s", g, e, w)
			}
			ctx, stop := context.WithCancel(t.Context())
			stop()
			if got, e := tt.f(ctx, tt.in); got != nil || !al.Is(e, al.Canceled) {
				t.Fatalf("cancel %v %v", got, e)
			}
		})
	}
	for _, tt := range []struct {
		f    fn
		in   al.Inputs
		code al.Code
	}{
		{stencil32Weights, al.Inputs{"nodes": ints(1, 1), "at": int64(0), "order": int64(0)}, al.Invalid},
		{stencil32Weights, al.Inputs{"nodes": ints(1), "at": int64(0), "order": int64(1)}, al.Invalid},
		{stencil32Reciprocal, al.Inputs{"coefficients": ints(0), "terms": int64(1)}, al.Invalid},
		{stencil32Reciprocal, al.Inputs{"coefficients": ints(1), "terms": int64(17)}, al.Limit},
		{stencil32Reversion, al.Inputs{"coefficients": ints(0, 0, 1), "terms": int64(2)}, al.Invalid},
		{stencil32Cochran, al.Inputs{"blocks": []any{ints(1, 2, 0), ints(0, 0, 1)}}, al.Invalid},
		{stencil32Friedman, al.Inputs{"blocks": []any{ints(1, 2, 0), ints(1, 2)}}, al.Invalid},
		{stencil32CMH, al.Inputs{"strata": []any{al.Inputs{"a": int64(0), "b": int64(0), "c": int64(0), "d": int64(0)}}}, al.Invalid},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal got %v %v want %v", got, e, tt.code)
		}
	}
}
