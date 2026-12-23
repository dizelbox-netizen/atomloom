package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestDataTransformWave20Exact(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	rows := []any{al.Inputs{"x": nil}, al.Inputs{}, al.Inputs{"x": false}, al.Inputs{"x": nil}}
	packed := al.Inputs{"field": "x", "dictionary": []any{nil, false}, "codes": []any{int64(0), nil, int64(1), int64(0)}, "rows": []any{al.Inputs{}, al.Inputs{}, al.Inputs{}, al.Inputs{}}}
	obs := []any{al.Inputs{"key": "a", "at": int64(math.MinInt64), "value": nil}, al.Inputs{"key": "a", "at": int64(math.MaxInt64 - 1), "value": nil}}
	for _, tc := range []struct {
		name string
		in   al.Inputs
		want any
	}{
		{"records.pack_dictionary_field", al.Inputs{"rows": rows, "field": "x"}, packed},
		{"records.unpack_dictionary_field", al.Inputs{"data": packed}, rows},
		{"records.align_channel_tick_grid_int", al.Inputs{"rows": []any{al.Inputs{"channel": "a", "at": int64(1), "value": int64(0)}}, "channels": []any{"a", "b"}, "ticks": []any{int64(1)}}, []any{al.Inputs{"channel": "a", "at": int64(1), "present": true, "value": int64(0)}, al.Inputs{"channel": "b", "at": int64(1), "present": false, "value": nil}}},
		{"records.group_source_freshness_int", al.Inputs{"rows": []any{al.Inputs{"key": "a", "source": "s", "at": int64(math.MinInt64), "value": nil}}, "keys": []any{"a"}, "sources": []any{"s"}, "cutoff": int64(math.MaxInt64), "max_age": int64(math.MaxInt64)}, []any{al.Inputs{"key": "a", "source": "s", "status": "stale", "at": int64(math.MinInt64), "age": "18446744073709551615", "value": nil, "ordinal": int64(0)}}},
		{"records.keyed_observation_value_ages_int", al.Inputs{"rows": obs}, []any{al.Inputs{"ordinal": int64(0), "previous_age": nil, "value_age": "0", "changed": false}, al.Inputs{"ordinal": int64(1), "previous_age": "18446744073709551614", "value_age": "18446744073709551614", "changed": false}}},
		{"records.group_temporal_value_exposures_int", al.Inputs{"rows": obs, "end": int64(math.MaxInt64), "max_age": int64(math.MaxInt64)}, []any{al.Inputs{"ordinal": int64(0), "key": "a", "start": int64(math.MinInt64), "end": int64(-1), "value": nil}, al.Inputs{"ordinal": int64(1), "key": "a", "start": int64(math.MaxInt64 - 1), "end": int64(math.MaxInt64), "value": nil}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(t.Context(), tc.name+"@1.0.0", tc.in, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v want %#v", got, e, tc.want)
			}
		})
	}
}
func TestDataTransformWave20Refusals(t *testing.T) {
	for _, tc := range []struct {
		f  func(context.Context, al.Inputs) (any, error)
		in al.Inputs
	}{
		{packDictionaryField, al.Inputs{"rows": []any{}, "field": ""}},
		{unpackDictionaryField, al.Inputs{"data": al.Inputs{"field": "x", "dictionary": []any{nil}, "codes": []any{}, "rows": []any{}}}},
		{alignChannelTickGrid, al.Inputs{"rows": []any{}, "channels": []any{"a"}, "ticks": []any{int64(1), int64(1)}}},
		{groupSourceFreshness, al.Inputs{"rows": []any{}, "keys": []any{"a"}, "sources": []any{"s"}, "cutoff": int64(0), "max_age": int64(-1)}},
		{keyedObservationValueAges, al.Inputs{"rows": []any{al.Inputs{"key": "a", "at": int64(1), "value": nil}, al.Inputs{"key": "a", "at": int64(1), "value": nil}}}},
		{groupTemporalValueExposures, al.Inputs{"rows": []any{al.Inputs{"key": "a", "at": int64(1), "value": nil}}, "end": int64(1), "max_age": int64(1)}},
	} {
		if got, e := tc.f(t.Context(), tc.in); got != nil || e == nil {
			t.Fatal("accepted invalid input")
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if got, e := tc.f(ctx, tc.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatalf("cancel: %v", e)
		}
	}
}
