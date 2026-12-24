package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestExactStatisticalDesign(t *testing.T) {
	ints := func(v ...int64) []any {
		a := make([]any, len(v))
		for i, x := range v {
			a[i] = x
		}
		return a
	}
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	groups := []any{ints(1, 2, 4), ints(3, 5, 8)}
	type fn func(context.Context, al.Inputs) (any, error)
	for _, tt := range []struct {
		name string
		f    fn
		in   al.Inputs
		want any
	}{
		{"pacf", stat40PACF, al.Inputs{"samples": ints(1, 2, 1, 3), "max_lag": int64(2)}, []any{al.Inputs{"lag": int64(1), "partial_autocorrelation": rat("-21", "44"), "prediction_variance": rat("1495", "2816")}, al.Inputs{"lag": int64(2), "partial_autocorrelation": rat("35", "299"), "prediction_variance": rat("2505", "4784")}}},
		{"local", stat40Local, al.Inputs{"nodes": ints(-1, 0, 1), "at": int64(0), "degree": int64(1), "order": int64(1)}, []any{rat("-1", "2"), rat("0", "1"), rat("1", "2")}},
		{"bowker", stat40Bowker, al.Inputs{"counts": []any{ints(3, 2), ints(1, 4)}}, al.Inputs{"degrees_freedom": int64(1), "statistic": rat("1", "3")}},
		{"stuart", stat40Stuart, al.Inputs{"counts": []any{ints(3, 2), ints(1, 4)}}, al.Inputs{"degrees_freedom": int64(1), "marginal_differences": []any{"1", "-1"}, "statistic": rat("1", "3")}},
		{"welch", stat40Welch, al.Inputs{"groups": groups}, al.Inputs{"defined": true, "df_numerator": int64(1), "df_denominator": rat("676", "205"), "statistic": rat("81", "26"), "groups": []any{al.Inputs{"count": int64(3), "mean": rat("7", "3"), "sample_variance": rat("7", "3")}, al.Inputs{"count": int64(3), "mean": rat("16", "3"), "sample_variance": rat("19", "3")}}}},
		{"brown", stat40Brown, al.Inputs{"groups": groups}, al.Inputs{"df_numerator": int64(1), "df_denominator": int64(4), "ss_between": rat("2", "3"), "ss_within": rat("20", "3"), "statistic": rat("2", "5"), "groups": []any{al.Inputs{"count": int64(3), "median": rat("2", "1"), "mean_absolute_deviation": rat("1", "1")}, al.Inputs{"count": int64(3), "median": rat("5", "1"), "mean_absolute_deviation": rat("5", "3")}}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.f(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tt.want)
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
		{stat40PACF, al.Inputs{"samples": ints(1), "max_lag": int64(1)}, al.Invalid},
		{stat40Local, al.Inputs{"nodes": ints(1, 1), "at": int64(0), "degree": int64(1), "order": int64(1)}, al.Invalid},
		{stat40Bowker, al.Inputs{"counts": []any{ints(1, -1), ints(0, 1)}}, al.Invalid},
		{stat40Stuart, al.Inputs{"counts": []any{ints(1, 2), ints(3)}}, al.Invalid},
		{stat40Welch, al.Inputs{"groups": []any{ints(1), ints(2, 3)}}, al.Invalid},
		{stat40Brown, al.Inputs{"groups": []any{ints(1, 2), ints(3)}}, al.Invalid},
	} {
		if got, e := tt.f(t.Context(), tt.in); got != nil || !al.Is(e, tt.code) {
			t.Fatalf("refusal got %v %v want %v", got, e, tt.code)
		}
	}
}
