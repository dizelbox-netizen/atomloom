package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func joinTestCompiler(t *testing.T) al.Compiler {
	t.Helper()
	var r al.Registry
	if e := registerRecordsJoins(&r); e != nil {
		t.Fatal(e)
	}
	return al.Compiler{Atoms: r.Snapshot()}
}

func TestTypedRecordJoins(t *testing.T) {
	c := joinTestCompiler(t)
	first := al.Inputs{"zone": "north/", "sku": int64(math.MaxInt64), "title": "first"}
	missing := al.Inputs{"zone": "south", "sku": int64(math.MinInt64)}
	otherType := al.Inputs{"zone": "north/", "sku": "9223372036854775807"}
	duplicate := al.Inputs{"zone": "north/", "sku": int64(math.MaxInt64), "title": "again"}
	zero := al.Inputs{"zone": "", "sku": int64(0)}
	rightFirst := al.Inputs{"region": "north/", "id": int64(math.MaxInt64), "title": "matched"}
	rightZero := al.Inputs{"region": "", "id": int64(0)}
	left := []any{first, missing, otherType, duplicate, zero}
	right := []any{rightZero, rightFirst, al.Inputs{"region": "east", "id": int64(math.MinInt64)}}
	pair := func(a, b any) any { return al.Inputs{"left": a, "right": b} }
	for _, tc := range []struct {
		name string
		want []any
	}{
		{"left", []any{pair(first, rightFirst), pair(missing, nil), pair(otherType, nil), pair(duplicate, rightFirst), pair(zero, rightZero)}},
		{"inner", []any{pair(first, rightFirst), pair(duplicate, rightFirst), pair(zero, rightZero)}},
		{"full", []any{pair(first, rightFirst), pair(missing, nil), pair(otherType, nil), pair(duplicate, rightFirst), pair(zero, rightZero), pair(nil, right[2])}},
		{"semi", []any{first, duplicate, zero}},
		{"anti", []any{missing, otherType}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, e := c.Invoke(context.Background(), "records.join_"+tc.name+"@1.0.0", al.Inputs{"left": left, "right": right, "left_keys": []any{"zone", "sku"}, "right_keys": []any{"region", "id"}}, al.Limits{})
			if e != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v %v; want %#v", got, e, tc.want)
			}
		})
	}

	got, e := c.Invoke(context.Background(), "records.join_inner@1.0.0", al.Inputs{
		"left":  []any{al.Inputs{"a": "A|B", "b": "C"}, al.Inputs{"a": "A", "b": "B|C"}},
		"right": []any{al.Inputs{"a": "A", "b": "B|C"}}, "left_keys": []any{"a", "b"}, "right_keys": []any{"a", "b"},
	}, al.Limits{})
	if e != nil || !reflect.DeepEqual(got, []any{pair(al.Inputs{"a": "A", "b": "B|C"}, al.Inputs{"a": "A", "b": "B|C"})}) {
		t.Fatalf("composite collision: %#v %v", got, e)
	}
}

func TestTypedRecordJoinAmbiguityAndBounds(t *testing.T) {
	c := joinTestCompiler(t)
	call := func(mode string, left, right, lk, rk []any) (any, error) {
		return c.Invoke(context.Background(), "records.join_"+mode+"@1.0.0", al.Inputs{"left": left, "right": right, "left_keys": lk, "right_keys": rk}, al.Limits{})
	}
	keys := []any{"k"}
	row := al.Inputs{"k": "key"}
	rows := []any{row}
	empty := []any{}
	dupes := []any{row, al.Inputs{"k": "key", "note": "different"}}
	for _, mode := range []string{"left", "inner", "full"} {
		if v, e := call(mode, empty, dupes, keys, keys); v != nil || !al.Is(e, al.Conflict) {
			t.Fatalf("%s wanted conflict: %#v %v", mode, v, e)
		}
	}
	if v, e := call("semi", rows, dupes, keys, keys); e != nil || !reflect.DeepEqual(v, rows) {
		t.Fatalf("duplicate semi: %#v %v", v, e)
	}
	if v, e := call("anti", rows, dupes, keys, keys); e != nil || !reflect.DeepEqual(v, empty) {
		t.Fatalf("duplicate anti: %#v %v", v, e)
	}
	if v, e := call("inner", empty, empty, keys, keys); e != nil || !reflect.DeepEqual(v, empty) {
		t.Fatalf("empty: %#v %v", v, e)
	}
	for _, tc := range []struct {
		lk, rk, left []any
		code         al.Code
	}{
		{empty, keys, rows, al.Invalid},
		{[]any{"k", "k"}, []any{"a", "b"}, rows, al.Invalid},
		{[]any{"k", "other"}, keys, rows, al.Invalid},
		{[]any{false}, keys, rows, al.Invalid},
		{[]any{""}, keys, rows, al.Invalid},
		{[]any{strings.Repeat("x", 257)}, keys, rows, al.Limit},
		{keys, keys, []any{al.Inputs{"x": int64(1)}}, al.Invalid},
		{keys, keys, []any{al.Inputs{"k": nil}}, al.Invalid},
		{keys, keys, []any{al.Inputs{"k": true}}, al.Invalid},
		{keys, keys, []any{al.Inputs{"k": []any{"key"}}}, al.Invalid},
		{keys, keys, []any{al.Inputs{"k": strings.Repeat("p", 1025)}}, al.Limit},
	} {
		if v, e := call("left", tc.left, rows, tc.lk, tc.rk); v != nil || !al.Is(e, tc.code) {
			t.Fatalf("wanted %s: %#v %v", tc.code, v, e)
		}
	}
	many := make([]any, recordJoinMaxRows+1)
	for i := range many {
		many[i] = row
	}
	if v, e := call("left", many, rows, keys, keys); v != nil || !al.Is(e, al.Limit) {
		t.Fatalf("row cap: %T %v", v, e)
	}
	huge := al.Inputs{"k": "key", "text": strings.Repeat("a", recordJoinMaxBytes/3)}
	if v, e := call("inner", []any{row, row, row, row}, []any{huge}, keys, keys); v != nil || !al.Is(e, al.Limit) {
		t.Fatalf("output amplification cap: %T %v", v, e)
	}
	if v, e := call("anti", []any{huge, huge, huge, huge}, empty, keys, keys); v != nil || !al.Is(e, al.Limit) {
		t.Fatalf("input cap: %T %v", v, e)
	}
}
