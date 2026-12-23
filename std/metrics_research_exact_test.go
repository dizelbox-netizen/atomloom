package std

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestResearchExactMetrics(t *testing.T) {
	i := func(n int64) int64 { return n }
	r := func(n, d string) al.Inputs { return al.Inputs{"numerator": n, "denominator": d} }
	const lo, hi = int64(math.MinInt64), int64(math.MaxInt64)
	pair := []any{al.Inputs{"x": lo, "y": hi}, al.Inputs{"x": hi, "y": lo}}
	tests := []struct {
		name string
		run  func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
	}{
		{"quantile", researchQuantileLoss, al.Inputs{"rows": []any{al.Inputs{"actual": lo, "prediction": hi}, al.Inputs{"actual": hi, "prediction": lo}}, "quantile": i(1), "scale": i(4)}, al.Inputs{"count": i(2), "actual_below": i(1), "equal": i(0), "actual_above": i(1), "mean_loss": r("18446744073709551615", "2")}},
		{"interval", researchIntervalScore, al.Inputs{"rows": []any{al.Inputs{"actual": hi, "lower": lo, "upper": lo}}, "alpha": i(1), "scale": i(2)}, al.Inputs{"count": i(1), "below": i(0), "covered": i(0), "above": i(1), "mean_width": r("0", "1"), "mean_score": r("73786976294838206460", "1")}},
		{"pearson", researchPearson, al.Inputs{"rows": pair}, al.Inputs{"count": i(2), "defined": true, "sign": i(-1), "r_squared": r("1", "1")}},
		{"spearman", researchSpearman, al.Inputs{"rows": []any{al.Inputs{"x": i(1), "y": i(1)}, al.Inputs{"x": i(1), "y": i(2)}, al.Inputs{"x": i(2), "y": i(3)}}}, al.Inputs{"count": i(3), "defined": true, "sign": i(1), "r_squared": r("3", "4")}},
		{"undefined", researchPearson, al.Inputs{"rows": []any{al.Inputs{"x": i(1), "y": i(1)}, al.Inputs{"x": i(1), "y": i(2)}}}, al.Inputs{"count": i(2), "defined": false, "sign": nil, "r_squared": nil}},
		{"autocovariance", researchAutocovariance, al.Inputs{"samples": []any{i(0), i(2)}, "lags": []any{i(1), i(0)}}, []any{al.Inputs{"lag": i(1), "pairs": i(1), "autocovariance": r("-1", "1")}, al.Inputs{"lag": i(0), "pairs": i(2), "autocovariance": r("1", "1")}}},
		{"class", researchClassScores, al.Inputs{"class_count": i(3), "rows": []any{al.Inputs{"actual": i(0), "predicted": i(1)}}}, []any{al.Inputs{"class": i(0), "support": i(1), "predicted": i(0), "true_positive": i(0), "precision": nil, "recall": r("0", "1"), "f1": r("0", "1")}, al.Inputs{"class": i(1), "support": i(0), "predicted": i(1), "true_positive": i(0), "precision": r("0", "1"), "recall": nil, "f1": r("0", "1")}, al.Inputs{"class": i(2), "support": i(0), "predicted": i(0), "true_positive": i(0), "precision": nil, "recall": nil, "f1": nil}}},
		{"brier", researchBrier, al.Inputs{"class_count": i(2), "scale": hi, "rows": []any{al.Inputs{"actual": i(0), "scores": []any{i(0), hi}}}}, al.Inputs{"count": i(1), "class_count": i(2), "mean_brier": r("2", "1")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, e := tt.run(t.Context(), tt.in)
			if e != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, %v; want %#v", got, e, tt.want)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			got, e = tt.run(ctx, tt.in)
			if got != nil || !al.Is(e, al.Canceled) {
				t.Fatal("cancellation", e)
			}
			over := al.Inputs{}
			for k, v := range tt.in {
				over[k] = v
			}
			field := "rows"
			if tt.name == "autocovariance" {
				field = "samples"
			}
			over[field] = make([]any, researchRowsCap+1)
			got, e = tt.run(t.Context(), over)
			if got != nil || !al.Is(e, al.Limit) {
				t.Fatal("row cap", e)
			}
		})
	}
	bad := []struct {
		run func(context.Context, al.Inputs) (any, error)
		in  al.Inputs
	}{
		{researchQuantileLoss, al.Inputs{"quantile": i(0), "scale": i(1), "rows": []any{al.Inputs{"actual": i(1), "prediction": i(0)}}}},
		{researchIntervalScore, al.Inputs{"alpha": i(1), "scale": i(2), "rows": []any{al.Inputs{"actual": i(1), "lower": i(2), "upper": i(0)}}}},
		{researchPearson, al.Inputs{"rows": []any{al.Inputs{"x": i(1), "y": i(0)}}}},
		{researchSpearman, al.Inputs{"rows": []any{al.Inputs{"x": i(1), "y": i(0)}, al.Inputs{"x": true, "y": i(1)}}}},
		{researchAutocovariance, al.Inputs{"samples": []any{i(1)}, "lags": []any{i(0), i(0)}}},
		{researchClassScores, al.Inputs{"class_count": i(2), "rows": []any{al.Inputs{"actual": i(2), "predicted": i(0)}}}},
		{researchBrier, al.Inputs{"scale": hi, "class_count": i(2), "rows": []any{al.Inputs{"actual": i(0), "scores": []any{hi, hi}}}}},
	}
	for j, tt := range bad {
		got, e := tt.run(t.Context(), tt.in)
		if got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("bad case %d: %v", j, e)
		}
	}
}
