package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave11Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	cases := []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.assign_stratified_folds", al.Inputs{"rows": []any{al.Inputs{"stratum": "a"}, al.Inputs{"stratum": "b"}, al.Inputs{"stratum": "a"}, al.Inputs{"stratum": "a"}}, "fold_count": int64(2)}, []any{
			al.Inputs{"ordinal": int64(0), "fold": int64(0), "stratum_ordinal": int64(0)}, al.Inputs{"ordinal": int64(1), "fold": int64(0), "stratum_ordinal": int64(0)}, al.Inputs{"ordinal": int64(2), "fold": int64(1), "stratum_ordinal": int64(1)}, al.Inputs{"ordinal": int64(3), "fold": int64(0), "stratum_ordinal": int64(2)}}},
		{"records.prorate_interval_amount_int", al.Inputs{"start": int64(math.MinInt64), "end": int64(math.MaxInt64), "amount": int64(-3), "boundaries": []any{int64(0)}}, []any{
			al.Inputs{"piece": int64(0), "start": int64(math.MinInt64), "end": int64(0), "amount": int64(-2)}, al.Inputs{"piece": int64(1), "start": int64(0), "end": int64(math.MaxInt64), "amount": int64(-1)}}},
		{"records.group_rank_intervals_int", al.Inputs{"rows": []any{al.Inputs{"key": "x", "value": int64(2)}, al.Inputs{"key": "x", "value": int64(1)}, al.Inputs{"key": "x", "value": int64(2)}, al.Inputs{"key": "y", "value": int64(2)}}}, []any{
			al.Inputs{"ordinal": int64(0), "rank_first": int64(2), "rank_last": int64(3), "group_count": int64(3)}, al.Inputs{"ordinal": int64(1), "rank_first": int64(1), "rank_last": int64(1), "group_count": int64(3)}, al.Inputs{"ordinal": int64(2), "rank_first": int64(2), "rank_last": int64(3), "group_count": int64(3)}, al.Inputs{"ordinal": int64(3), "rank_first": int64(1), "rank_last": int64(1), "group_count": int64(1)}}},
		{"records.group_pairwise_deltas_int", al.Inputs{"rows": []any{al.Inputs{"key": "x", "value": int64(math.MinInt64)}, al.Inputs{"key": "y", "value": int64(1)}, al.Inputs{"key": "x", "value": int64(math.MaxInt64)}}}, []any{al.Inputs{"earlier": int64(0), "later": int64(2), "delta": "18446744073709551615"}}},
		{"records.group_cumulative_shares_int", al.Inputs{"rows": []any{al.Inputs{"key": "x", "value": int64(math.MaxInt64)}, al.Inputs{"key": "x", "value": int64(math.MaxInt64)}, al.Inputs{"key": "y", "value": int64(0)}}}, []any{
			al.Inputs{"ordinal": int64(0), "cumulative": "9223372036854775807", "group_total": "18446744073709551614", "share": al.Inputs{"numerator": "1", "denominator": "2"}},
			al.Inputs{"ordinal": int64(1), "cumulative": "18446744073709551614", "group_total": "18446744073709551614", "share": al.Inputs{"numerator": "1", "denominator": "1"}},
			al.Inputs{"ordinal": int64(2), "cumulative": "0", "group_total": "0", "share": nil}}},
		{"records.interpolate_missing_group_values_int", al.Inputs{"rows": []any{al.Inputs{"key": "x", "at": int64(1), "value": nil}, al.Inputs{"key": "x", "at": int64(0), "value": int64(math.MinInt64)}, al.Inputs{"key": "x", "at": int64(2), "value": int64(math.MaxInt64)}, al.Inputs{"key": "x", "at": int64(3), "value": nil}}}, []any{
			al.Inputs{"ordinal": int64(0), "state": "interpolated", "value": al.Inputs{"numerator": "-1", "denominator": "2"}, "left_ordinal": int64(1), "right_ordinal": int64(2)},
			al.Inputs{"ordinal": int64(1), "state": "observed", "value": al.Inputs{"numerator": "-9223372036854775808", "denominator": "1"}, "left_ordinal": nil, "right_ordinal": nil},
			al.Inputs{"ordinal": int64(2), "state": "observed", "value": al.Inputs{"numerator": "9223372036854775807", "denominator": "1"}, "left_ordinal": nil, "right_ordinal": nil},
			al.Inputs{"ordinal": int64(3), "state": "unbracketed", "value": nil, "left_ordinal": nil, "right_ordinal": nil}}},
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
func TestDataTransformWave11Refusals(t *testing.T) {
	bad := []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{assignStratifiedFolds, al.Inputs{"rows": []any{}, "fold_count": int64(1)}},
		{prorateIntervalAmount, al.Inputs{"start": int64(0), "end": int64(1), "amount": int64(1), "boundaries": []any{int64(1)}}},
		{groupRankIntervals, al.Inputs{"rows": []any{al.Inputs{"key": "x", "value": nil}}}},
		{groupPairwiseDeltas, al.Inputs{"rows": []any{al.Inputs{"key": "x", "value": true}}}},
		{groupCumulativeShares, al.Inputs{"rows": []any{al.Inputs{"key": "x", "value": int64(-1)}}}},
		{interpolateMissingGroupValues, al.Inputs{"rows": []any{al.Inputs{"key": "x", "at": int64(0), "value": nil}, al.Inputs{"key": "x", "at": int64(0), "value": int64(1)}}}},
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
	rows := make([]any, 92)
	for i := range rows {
		rows[i] = al.Inputs{"key": "x", "value": int64(i)}
	}
	if v, e := groupPairwiseDeltas(t.Context(), al.Inputs{"rows": rows}); v != nil || e == nil {
		t.Fatal("pair cap accepted")
	}
}
