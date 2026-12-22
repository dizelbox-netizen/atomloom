package std

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSnapshotFieldChangesSemanticsAndLimits(t *testing.T) {
	const hi = int64(9223372036854775807)
	const lo = int64(-9223372036854775808)
	obj := al.Inputs{"warehouse": []any{false, hi}}
	fields := []any{"price", "memo", "status", "nested", "unlisted"}
	changes := []any{
		al.Inputs{"id": hi, "before": al.Inputs{"price": hi, "status": nil, "nested": obj, "unlisted": "same"}, "after": al.Inputs{"price": lo, "memo": nil, "nested": al.Inputs{"warehouse": []any{false, lo}}, "unlisted": "same"}},
		al.Inputs{"id": lo, "before": nil, "after": al.Inputs{"price": hi}},
		al.Inputs{"id": int64(3), "before": al.Inputs{"price": hi}, "after": nil},
		al.Inputs{"id": int64(4), "before": al.Inputs{"ignored": "x"}, "after": al.Inputs{"ignored": "y"}},
	}
	call := func(changes, fields []any) (any, error) {
		return (al.Compiler{Atoms: Registry().Snapshot()}).Invoke(t.Context(), "records.snapshot_field_changes@1.0.0", al.Inputs{"changes": changes, "fields": fields}, al.Limits{})
	}
	row := func(field, kind string, bp bool, b any, ap bool, a any) al.Inputs {
		return al.Inputs{"id": hi, "field": field, "kind": kind, "before_present": bp, "before": b, "after_present": ap, "after": a}
	}
	expected := []any{
		row("price", "changed", true, hi, true, lo),
		row("memo", "added", false, nil, true, nil),
		row("status", "removed", true, nil, false, nil),
		row("nested", "changed", true, obj, true, al.Inputs{"warehouse": []any{false, lo}}),
	}
	got, e := call(changes, fields)
	if e != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("wrong exact report %v, %v", got, e)
	}
	direct, e := snapshotFieldChanges(t.Context(), al.Inputs{"changes": changes, "fields": fields})
	if e != nil {
		t.Fatal(e)
	}
	direct.([]any)[3].(al.Inputs)["before"].(al.Inputs)["warehouse"].([]any)[0] = true
	if !reflect.DeepEqual(obj, al.Inputs{"warehouse": []any{false, hi}}) {
		t.Fatal("output aliases direct input")
	}
	if empty, e := call([]any{}, fields); e != nil || !reflect.DeepEqual(empty, []any{}) {
		t.Fatal("empty output not records", e)
	}
	bigFields := make([]any, 33)
	before, after := al.Inputs{}, al.Inputs{}
	for i := range bigFields {
		f := fmt.Sprintf("a%d", i)
		bigFields[i] = f
		before[f] = int64(0)
		after[f] = int64(1)
	}
	many := make([]any, 257)
	for i := range many {
		many[i] = al.Inputs{"id": int64(i), "before": before, "after": after}
	}
	longBefore, longAfter := al.Inputs{}, al.Inputs{}
	for _, x := range bigFields[:32] {
		f := x.(string)
		longBefore[f] = strings.Repeat("b", 200)
		longAfter[f] = strings.Repeat("a", 200)
	}
	byteFanout := make([]any, 65)
	for i := range byteFanout {
		byteFanout[i] = al.Inputs{"id": fmt.Sprintf("%03d%s", i, strings.Repeat("x", 247)), "before": longBefore, "after": longAfter}
	}
	for _, bad := range []struct {
		name         string
		rows, fields []any
		code         al.Code
	}{
		{"duplicate field", changes, []any{"price", "price"}, al.Invalid},
		{"no field", changes, []any{}, al.Invalid},
		{"fields limit", changes, bigFields, al.Limit},
		{"field byte limit", changes, []any{strings.Repeat("x", 257)}, al.Limit},
		{"repeated id", append(append([]any{}, changes...), changes[0]), fields, al.Invalid},
		{"malformed tail", append(append([]any{}, changes...), al.Inputs{"id": int64(55), "before": nil, "after": nil}), fields, al.Invalid},
		{"mixed id", append(append([]any{}, changes...), al.Inputs{"id": "55", "before": nil, "after": al.Inputs{}}), fields, al.Invalid},
		{"equal full rows", []any{al.Inputs{"id": int64(1), "before": al.Inputs{"x": int64(1)}, "after": al.Inputs{"x": int64(1)}}}, fields, al.Invalid},
		{"non-object side", []any{al.Inputs{"id": int64(1), "before": true, "after": nil}}, fields, al.Invalid},
		{"encoded input cap", []any{al.Inputs{"id": int64(1), "before": al.Inputs{"memo": strings.Repeat("x", 1<<20)}, "after": al.Inputs{}}}, fields, al.Limit},
		{"cell expansion cap", many, bigFields[:32], al.Limit},
		{"output byte cap", byteFanout, bigFields[:32], al.Limit},
	} {
		t.Run(bad.name, func(t *testing.T) {
			if value, e := call(bad.rows, bad.fields); !al.Is(e, bad.code) || value != nil {
				t.Fatalf("expected atomic %s, got %v", bad.code, e)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, e := snapshotFieldChanges(ctx, al.Inputs{"changes": changes, "fields": fields}); !al.Is(e, al.Canceled) || out != nil {
		t.Fatal("cancel emitted report")
	}
}
