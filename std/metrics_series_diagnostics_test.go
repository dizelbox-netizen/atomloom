package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestExactSeriesDiagnostics(t *testing.T) {
	i := func(v int64) int64 { return v }
	rat := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	pair := func(a, p int64) al.Inputs { return al.Inputs{"actual": a, "prediction": p} }
	lo, hi := int64(math.MinInt64), int64(math.MaxInt64)
	tests := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		key  string
		cap  int
	}{
		{"dw", seriesDiagnosticDW, al.Inputs{"samples": []any{i(1), i(-1)}}, al.Inputs{"count": i(2), "statistic": rat("2", "1")}, "samples", 4096},
		{"mase", seriesDiagnosticMASE, al.Inputs{"training": []any{i(0), i(2), i(4)}, "lag": i(1), "rows": []any{pair(0, 3), pair(0, 1)}}, al.Inputs{"count": i(2), "training_pairs": i(2), "mae": rat("2", "1"), "naive_scale": rat("2", "1"), "mase": rat("1", "1")}, "rows", 4096},
		{"mase_null", seriesDiagnosticMASE, al.Inputs{"training": []any{i(1), i(1)}, "lag": i(1), "rows": []any{pair(0, 1)}}, al.Inputs{"count": i(1), "training_pairs": i(1), "mae": rat("1", "1"), "naive_scale": rat("0", "1"), "mase": nil}, "rows", 4096},
		{"smape", seriesDiagnosticSMAPE, al.Inputs{"rows": []any{pair(0, 0), pair(lo, hi)}}, al.Inputs{"count": i(2), "both_zero": i(1), "mean_smape": rat("1", "1")}, "rows", 256},
		{"median", seriesDiagnosticMedian, al.Inputs{"samples": []any{lo, hi, hi}, "window": i(2)}, []any{al.Inputs{"start": i(0), "end": i(2), "median": rat("-1", "2")}, al.Inputs{"start": i(1), "end": i(3), "median": rat("9223372036854775807", "1")}}, "samples", 2048},
		{"ljung", seriesDiagnosticLjungBox, al.Inputs{"samples": []any{i(0), i(2)}, "max_lag": i(1)}, al.Inputs{"count": i(2), "max_lag": i(1), "statistic": rat("2", "1"), "lags": []any{al.Inputs{"lag": i(1), "autocorrelation": rat("-1", "2")}}}, "samples", 2048},
		{"ljung_null", seriesDiagnosticLjungBox, al.Inputs{"samples": []any{i(3), i(3)}, "max_lag": i(1)}, al.Inputs{"count": i(2), "max_lag": i(1), "statistic": nil, "lags": []any{al.Inputs{"lag": i(1), "autocorrelation": nil}}}, "samples", 2048},
		{"tukey", seriesDiagnosticTukey, al.Inputs{"samples": []any{i(0), i(1), i(2), i(100)}, "multiplier": i(3), "scale": i(2)}, al.Inputs{"count": i(4), "q1": i(0), "q3": i(2), "iqr": "2", "lower_fence": rat("-3", "1"), "upper_fence": rat("5", "1"), "below_ordinals": []any{}, "above_ordinals": []any{i(3)}}, "samples", 4096},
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
		{seriesDiagnosticDW, al.Inputs{"samples": []any{i(1)}}},
		{seriesDiagnosticMASE, al.Inputs{"training": []any{i(0), i(1)}, "lag": i(2), "rows": []any{pair(0, 1)}}},
		{seriesDiagnosticSMAPE, al.Inputs{"rows": []any{al.Inputs{"actual": true, "prediction": i(1)}}}},
		{seriesDiagnosticMedian, al.Inputs{"samples": []any{i(0)}, "window": i(2)}},
		{seriesDiagnosticLjungBox, al.Inputs{"samples": []any{i(0), i(1)}, "max_lag": i(2)}},
		{seriesDiagnosticTukey, al.Inputs{"samples": []any{i(0)}, "multiplier": i(-1), "scale": i(2)}},
	}
	for j, tt := range bad {
		got, e := tt.fn(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad %d: %v %v", j, got, e)
		}
	}
}
