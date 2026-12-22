package std

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRecordsSnapshotDiff(t *testing.T) {
	var registry al.Registry
	if e := registerSnapshotDiff(&registry); e != nil {
		t.Fatal(e)
	}
	compiler := al.Compiler{Atoms: registry.Snapshot()}
	call := func(key string, before, after []any) (any, error) {
		return compiler.Invoke(context.Background(), "records.snapshot_diff@1.0.0", al.Inputs{"key": key, "before": before, "after": after}, al.Limits{Bytes: 4 << 20})
	}
	row := func(id any) al.Inputs { return al.Inputs{"key": id} }
	change := func(id, old, next any) al.Inputs { return al.Inputs{"id": id, "before": old, "after": next} }
	old := al.Inputs{"key": int64(math.MaxInt64), "optional": nil}
	updated := row(int64(math.MaxInt64))
	newRow := row(int64(1))
	rm1, rm2 := row(int64(-4)), row(int64(-2))
	same := al.Inputs{"key": int64(9), "nested": al.Inputs{"items": []any{"x", int64(math.MinInt64)}}}
	before := []any{rm1, old, same, rm2}
	after := []any{same, newRow, updated}
	inputBefore, _ := json.Marshal([]any{before, after})
	got, e := call("key", before, after)
	inputAfter, _ := json.Marshal([]any{before, after})
	want := []any{change(int64(1), nil, newRow), change(int64(math.MaxInt64), old, updated), change(int64(-4), rm1, nil), change(int64(-2), rm2, nil)}
	if e != nil || !reflect.DeepEqual(got, want) || string(inputBefore) != string(inputAfter) {
		t.Fatal(got, e)
	}
	if got, e = call("key", []any{row("same")}, []any{row("same")}); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	many := make([]any, snapshotDiffRows+1)
	for i := range many {
		many[i] = row(int64(i))
	}
	for _, tc := range []struct {
		name, key     string
		before, after []any
		code          al.Code
	}{
		{"missing", "key", []any{al.Inputs{}}, []any{}, al.Invalid},
		{"null", "key", []any{row(nil)}, []any{}, al.Invalid},
		{"mixed across", "key", []any{row("1")}, []any{row(int64(1))}, al.Invalid},
		{"mixed inside", "key", []any{}, []any{row("1"), row(int64(1))}, al.Invalid},
		{"duplicate before", "key", []any{row("a"), row("a")}, []any{}, al.Invalid},
		{"duplicate after", "key", []any{}, []any{row("a"), row("a")}, al.Invalid},
		{"empty id", "key", []any{row("")}, []any{}, al.Invalid},
		{"empty field", "", []any{}, []any{}, al.Invalid},
		{"long field", strings.Repeat("f", 257), []any{}, []any{}, al.Limit},
		{"long id", "key", []any{row(strings.Repeat("i", 257))}, []any{}, al.Limit},
		{"row cap", "key", []any{}, many, al.Limit},
		{"input cap", "key", []any{al.Inputs{"key": "a", "p": strings.Repeat("x", snapshotDiffBytes)}}, []any{}, al.Limit},
		{"output cap", "key", []any{}, []any{al.Inputs{"key": "a", "p": strings.Repeat("x", snapshotDiffBytes-33)}}, al.Limit},
	} {
		if out, e := call(tc.key, tc.before, tc.after); !al.Is(e, tc.code) || out != nil {
			t.Fatalf("%s: got (%v, %v), want %s", tc.name, out, e, tc.code)
		}
	}
}
