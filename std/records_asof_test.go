package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRecordJoinAsOf(t *testing.T) {
	var r al.Registry
	if err := registerRecordsAsOf(&r); err != nil {
		t.Fatal(err)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	row := func(key any, tick int64) al.Inputs { return al.Inputs{"key": key, "tick": tick} }
	pair := func(left, right any) al.Inputs { return al.Inputs{"left": left, "right": right} }
	invoke := func(left, right []any, age int64) (any, error) {
		return c.Invoke(context.Background(), "records.join_asof_keyed@1.0.0", al.Inputs{
			"left": left, "right": right, "left_key": "key", "right_key": "key", "left_tick": "tick", "right_tick": "tick", "max_age": age,
		}, al.Limits{})
	}
	old, future := row("k", -3), row("k", 3)
	equal, after, before, late := row("k", 3), row("k", 0), row("k", -4), row("k", 7)
	typed, typedRight := row(int64(4), 1), row("4", 1)
	min, max, minusOne := row("bounds", math.MinInt64), row("bounds", math.MaxInt64), row("bounds", -1)
	for _, tc := range []struct {
		name              string
		left, right, want []any
		age               int64
	}{
		{"unsorted inclusive and no future", []any{equal, after, before, late, typed, after}, []any{future, old, typedRight}, []any{pair(equal, future), pair(after, old), pair(before, nil), pair(late, nil), pair(typed, nil), pair(after, old)}, 3},
		{"signed extremes", []any{max, min, minusOne}, []any{min}, []any{pair(max, nil), pair(min, min), pair(minusOne, min)}, math.MaxInt64},
		{"zero exact only", []any{equal, after}, []any{future, old}, []any{pair(equal, future), pair(after, nil)}, 0},
		{"empty", []any{}, []any{}, []any{}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, e := invoke(tc.left, tc.right, tc.age)
			if e != nil || !reflect.DeepEqual(v, tc.want) {
				t.Fatalf("got %#v %v; want %#v", v, e, tc.want)
			}
		})
	}
	for _, tc := range []struct {
		left, right []any
		age         int64
		code        al.Code
	}{
		{[]any{}, []any{old, old}, 0, al.Conflict},
		{[]any{}, []any{}, -1, al.Invalid},
		{[]any{row(nil, 2)}, []any{}, 0, al.Invalid},
		{[]any{al.Inputs{"key": "k", "tick": "1"}}, []any{}, 0, al.Invalid},
		{[]any{}, []any{al.Inputs{"key": "k"}}, 0, al.Invalid},
		{[]any{row(strings.Repeat("q", recordJoinMaxKeyText+1), 0)}, []any{}, 0, al.Limit},
	} {
		if v, e := invoke(tc.left, tc.right, tc.age); v != nil || !al.Is(e, tc.code) {
			t.Fatalf("want %s: %#v %v", tc.code, v, e)
		}
	}
	big := al.Inputs{"key": "k", "tick": int64(-3), "payload": strings.Repeat("x", recordJoinMaxBytes/3)}
	if v, e := invoke([]any{after, after, after, after}, []any{big}, 3); v != nil || !al.Is(e, al.Limit) {
		t.Fatalf("repeated right row must obey output cap: %T %v", v, e)
	}
}
