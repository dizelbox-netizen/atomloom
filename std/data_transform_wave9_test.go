package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave9Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	categories := []any{"", "a"}
	codes := []any{al.Inputs{"ordinal": int64(0), "state": "missing", "code": nil}, al.Inputs{"ordinal": int64(1), "state": "null", "code": nil}, al.Inputs{"ordinal": int64(2), "state": "value", "code": int64(0)}}
	catRows := []any{al.Inputs{}, al.Inputs{"x": nil}, al.Inputs{"x": ""}}
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.allocate_integer_budget_int", al.Inputs{"weights": []any{int64(math.MaxInt64), int64(math.MaxInt64), int64(0)}, "total": int64(math.MaxInt64)}, []any{al.Inputs{"ordinal": int64(0), "allocation": int64(4611686018427387904)}, al.Inputs{"ordinal": int64(1), "allocation": int64(4611686018427387903)}, al.Inputs{"ordinal": int64(2), "allocation": int64(0)}}},
		{"records.assign_threshold_bins_int", al.Inputs{"rows": []any{al.Inputs{"x": int64(math.MinInt64)}, al.Inputs{"x": int64(0)}, al.Inputs{"x": int64(math.MaxInt64)}}, "field": "x", "edges": []any{int64(0), int64(math.MaxInt64)}}, []any{al.Inputs{"ordinal": int64(0), "bin": int64(0), "lower": nil, "upper": int64(0)}, al.Inputs{"ordinal": int64(1), "bin": int64(1), "lower": int64(0), "upper": int64(math.MaxInt64)}, al.Inputs{"ordinal": int64(2), "bin": int64(2), "lower": int64(math.MaxInt64), "upper": nil}}},
		{"records.encode_categories", al.Inputs{"rows": catRows, "field": "x", "categories": categories}, codes},
		{"records.decode_categories", al.Inputs{"codes": codes, "field": "x", "categories": categories}, catRows},
		{"records.rebase_group_values_int", al.Inputs{"rows": []any{al.Inputs{"key": "a", "value": int64(math.MinInt64)}}, "baselines": []any{al.Inputs{"key": "a", "value": int64(-1)}}}, []any{al.Inputs{"ordinal": int64(0), "ratio": al.Inputs{"numerator": "9223372036854775808", "denominator": "1"}}}},
		{"records.exact_lag_features_int", al.Inputs{"rows": []any{al.Inputs{"key": "x", "at": int64(math.MinInt64 + 1), "value": int64(4)}, al.Inputs{"key": "x", "at": int64(math.MinInt64), "value": int64(0)}, al.Inputs{"key": "y", "at": int64(math.MinInt64 + 1), "value": int64(9)}}, "lags": []any{int64(1), int64(2)}}, []any{
			al.Inputs{"ordinal": int64(0), "features": []any{al.Inputs{"lag": int64(1), "value": int64(0)}, al.Inputs{"lag": int64(2), "value": nil}}},
			al.Inputs{"ordinal": int64(1), "features": []any{al.Inputs{"lag": int64(1), "value": nil}, al.Inputs{"lag": int64(2), "value": nil}}},
			al.Inputs{"ordinal": int64(2), "features": []any{al.Inputs{"lag": int64(1), "value": nil}, al.Inputs{"lag": int64(2), "value": nil}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave9Refusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{allocateIntegerBudget, al.Inputs{"weights": []any{int64(0)}, "total": int64(1)}},
		{assignThresholdBins, al.Inputs{"rows": []any{}, "field": "x", "edges": []any{int64(1), int64(1)}}},
		{encodeCategories, al.Inputs{"rows": []any{al.Inputs{"x": "unknown"}}, "field": "x", "categories": []any{"a"}}},
		{decodeCategories, al.Inputs{"codes": []any{al.Inputs{"ordinal": int64(0), "state": "null", "code": int64(0)}}, "field": "x", "categories": []any{"a"}}},
		{rebaseGroupValues, al.Inputs{"rows": []any{}, "baselines": []any{al.Inputs{"key": "a", "value": int64(0)}}}},
		{exactLagFeatures, al.Inputs{"rows": []any{}, "lags": []any{int64(0)}}},
		{exactLagFeatures, al.Inputs{"rows": []any{al.Inputs{"key": "x", "at": int64(0), "value": int64(1)}, al.Inputs{"key": "x", "at": int64(0), "value": int64(2)}}, "lags": []any{int64(1)}}},
	}
	for i, tc := range bad {
		if got, e := tc.f(t.Context(), tc.in); got != nil || e == nil {
			t.Fatalf("case %d accepted", i)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, e := tc.f(ctx, tc.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("cancel %d %v", i, e)
		}
	}
}
