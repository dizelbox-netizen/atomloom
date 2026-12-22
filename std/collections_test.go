package std_test

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestCollectionBehaviour(t *testing.T) {
	c := al.Compiler{Atoms: std.Registry().Snapshot()}
	for _, tc := range []struct {
		op   string
		in   al.Inputs
		want any
		code al.Code
	}{
		{"array.take", al.Inputs{"items": []any{"x"}, "count": int64(math.MaxInt64)}, []any{"x"}, ""},
		{"array.drop", al.Inputs{"items": []any{"x"}, "count": int64(1)}, []any{}, ""},
		{"array.take", al.Inputs{"items": []any{"x"}, "count": int64(-1)}, nil, al.Invalid},
		{"array.chunk", al.Inputs{"items": []any{"x", "y", "z"}, "size": int64(2)}, []any{[]any{"x", "y"}, []any{"z"}}, ""},
		{"array.zip", al.Inputs{"left": []any{"x"}, "right": []any{}}, nil, al.Invalid},
		{"array.intersection", al.Inputs{"left": []any{"b", "a", "b", nil}, "right": []any{"a", "b"}}, []any{"b", "a"}, ""},
		{"array.union", al.Inputs{"left": []any{al.Inputs{"b": "2", "a": "1"}}, "right": []any{al.Inputs{"a": "1", "b": "2"}}}, []any{al.Inputs{"a": "1", "b": "2"}}, ""},
		{"object.merge_disjoint", al.Inputs{"left": al.Inputs{"a": true}, "right": al.Inputs{"a": false}}, nil, al.Conflict},
		{"object.keys", al.Inputs{"object": al.Inputs{"z": 1, "a": 2}}, []any{"a", "z"}, ""},
		{"records.mean_int", al.Inputs{"rows": []any{al.Inputs{"n": int64(math.MaxInt64)}, al.Inputs{"n": int64(math.MaxInt64)}}, "field": "n"}, int64(math.MaxInt64), ""},
		{"records.median_int", al.Inputs{"rows": []any{al.Inputs{"n": int64(math.MinInt64)}, al.Inputs{"n": int64(math.MaxInt64)}}, "field": "n"}, int64(0), ""},
		{"records.rename_field", al.Inputs{"rows": []any{al.Inputs{"x": 1, "y": 2}}, "from": "x", "to": "y"}, nil, al.Conflict},
		{"records.where_present", al.Inputs{"rows": []any{al.Inputs{"key": nil}, al.Inputs{"key": "a"}, al.Inputs{}}, "field": "key"}, []any{al.Inputs{"key": "a"}}, ""},
		{"records.top_int", al.Inputs{"rows": []any{al.Inputs{"key": "first", "n": int64(7)}, al.Inputs{"key": "second", "n": int64(7)}, al.Inputs{"key": "third", "n": int64(1)}}, "field": "n", "count": int64(1)}, []any{al.Inputs{"key": "first", "n": int64(7)}}, ""},
	} {
		t.Run(tc.op, func(t *testing.T) {
			got, err := c.Invoke(context.Background(), tc.op+"@1.0.0", tc.in, al.Limits{})
			if tc.code != "" {
				if !al.Is(err, tc.code) {
					t.Fatalf("wanted %s, got %v", tc.code, err)
				}
			} else if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v (%v), wanted %#v", got, err, tc.want)
			}
		})
	}
}
