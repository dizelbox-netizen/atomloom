package std

import (
	"context"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestJSONLeafEditsAtoms(t *testing.T) {
	var r al.Registry
	if e := registerJSONLeafEdits(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "json."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	diff := func(a, b al.Inputs) (any, error) {
		return call("diff_leaf_changes", al.Inputs{"before": a, "after": b})
	}
	apply := func(doc al.Inputs, patch []any) (any, error) {
		return call("apply_checked_changes", al.Inputs{"document": doc, "changes": patch})
	}
	present := func(v any) al.Inputs { return al.Inputs{"present": true, "value": v} }
	absent := al.Inputs{"present": false}
	edit := func(path []any, before, after al.Inputs) al.Inputs {
		return al.Inputs{"path": path, "before": before, "after": after}
	}
	const hi = int64(math.MaxInt64)
	const lo = int64(math.MinInt64)
	array1, array2 := []any{al.Inputs{"nested": hi}, nil}, []any{al.Inputs{"nested": lo}, nil}
	before := al.Inputs{"edit": al.Inputs{"old": nil, "a/b~": hi, "array": array1, "keep": false}, "empty": al.Inputs{}}
	after := al.Inputs{"edit": al.Inputs{"a/b~": lo, "array": array2, "keep": false, "new": nil}, "": al.Inputs{}}
	expected := []any{
		edit([]any{""}, absent, present(al.Inputs{})),
		edit([]any{"edit", "a/b~"}, present(hi), present(lo)),
		edit([]any{"edit", "array"}, present(array1), present(array2)),
		edit([]any{"edit", "new"}, absent, present(nil)),
		edit([]any{"edit", "old"}, present(nil), absent),
		edit([]any{"empty"}, present(al.Inputs{}), absent),
	}
	got, e := diff(before, after)
	if e != nil || !reflect.DeepEqual(got, expected) {
		t.Fatal(got, e)
	}
	reversed := slices.Clone(expected)
	slices.Reverse(reversed)
	out, e := apply(before, reversed)
	if e != nil || !reflect.DeepEqual(out, after) {
		t.Fatal(out, e)
	}
	if _, ok := before["edit"].(al.Inputs)["old"]; !ok || before["edit"].(al.Inputs)["a/b~"] != hi {
		t.Fatal("original mutated")
	}
	if noChange, e := diff(before, before); e != nil || !reflect.DeepEqual(noChange, []any{}) {
		t.Fatal(noChange, e)
	}
	if unchanged, e := apply(before, []any{}); e != nil || !reflect.DeepEqual(unchanged, before) {
		t.Fatal(unchanged, e)
	}
	stale := al.Inputs{"edit": al.Inputs{"old": nil, "a/b~": hi, "array": array1, "keep": false, "new": "stale"}, "empty": al.Inputs{}}
	for _, tc := range []struct {
		doc     al.Inputs
		changes []any
		code    al.Code
	}{
		{stale, expected, al.Conflict},
		{before, []any{edit([]any{"edit"}, present(before["edit"]), absent), expected[1]}, al.Conflict},
		{before, []any{expected[1], expected[1]}, al.Conflict},
		{before, []any{edit([]any{"missing", "child"}, absent, present(nil))}, al.Conflict},
		{before, []any{edit([]any{"edit", "array", "0"}, present(array1[0]), present(nil))}, al.Conflict},
		{before, []any{edit([]any{}, present(before), present(after))}, al.Invalid},
		{before, []any{edit([]any{"edit", int64(0)}, present(nil), absent)}, al.Invalid},
		{before, []any{edit([]any{"x"}, al.Inputs{"present": true}, present(nil))}, al.Invalid},
		{before, []any{edit([]any{"x"}, al.Inputs{"present": false, "value": nil}, present(nil))}, al.Invalid},
		{before, []any{edit([]any{"edit", "old"}, present(nil), present(nil))}, al.Invalid},
		{before, []any{edit([]any{strings.Repeat("x", jsonLeafPathBytes+1)}, absent, present(true))}, al.Limit},
		{before, slices.Repeat([]any{expected[0]}, jsonLeafMaxEdits+1), al.Limit},
		{before, []any{edit([]any{"large"}, absent, present(strings.Repeat("x", jsonLeafDocumentBytes)))}, al.Limit},
	} {
		if got, e := apply(tc.doc, tc.changes); got != nil || !al.Is(e, tc.code) {
			t.Fatalf("wanted %s; got %T (%v)", tc.code, got, e)
		}
	}
	if _, exists := stale[""]; exists {
		t.Fatal("partial preflight committed")
	}
	var deep any = true
	for i := 0; i < jsonLeafMaxDepth; i++ {
		deep = al.Inputs{"a": deep}
	}
	if out, e := apply(al.Inputs{}, []any{edit([]any{"nested"}, absent, present(deep))}); out != nil || !al.Is(e, al.Limit) {
		t.Fatal(out, e)
	}
}
