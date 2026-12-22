package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSnapshotFieldSummary(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(changes, fields []any) (any, error) {
		return c.Invoke(context.Background(), "records.snapshot_field_summary@1.0.0", al.Inputs{"changes": changes, "fields": fields}, al.Limits{})
	}
	change := func(id, a, b any) al.Inputs { return al.Inputs{"id": id, "before": a, "after": b} }
	field := func(name string, a, r, c, u int64) al.Inputs {
		return al.Inputs{"field": name, "added": a, "removed": r, "changed": c, "unchanged": u}
	}
	leftObject := al.Inputs{"z": true, "a": []any{int64(3), nil}}
	rightObject := al.Inputs{"a": []any{int64(3), nil}, "z": true}
	v, e := call([]any{
		change(int64(1), nil, al.Inputs{"amount": int64(7)}),
		change(int64(2), al.Inputs{"note": "private test value"}, nil),
		change(int64(3), al.Inputs{"note": nil, "amount": int64(math.MaxInt64), "nested": leftObject}, al.Inputs{"amount": int64(math.MaxInt64 - 1), "nested": rightObject}),
		change(int64(4), al.Inputs{"amount": int64(math.MinInt64)}, al.Inputs{"amount": int64(math.MinInt64), "note": nil}),
		change(int64(5), al.Inputs{"note": "old"}, al.Inputs{"note": nil}),
	}, []any{"note", "nested", "amount"})
	want := al.Inputs{"rows_added": int64(1), "rows_removed": int64(1), "rows_updated": int64(3),
		"fields": []any{field("note", 1, 1, 1, 0), field("nested", 0, 0, 0, 3), field("amount", 0, 0, 1, 2)}}
	if e != nil || !reflect.DeepEqual(v, want) {
		t.Fatal(v, e, want)
	}
	empty, e := call([]any{}, []any{"note"})
	if e != nil || !reflect.DeepEqual(empty, al.Inputs{"rows_added": int64(0), "rows_removed": int64(0), "rows_updated": int64(0), "fields": []any{field("note", 0, 0, 0, 0)}}) {
		t.Fatal(empty, e)
	}
	row := al.Inputs{"note": "text"}
	normal := change("r", nil, row)
	for _, changes := range [][]any{
		{change("r", row, row)}, {change("r", nil, nil)}, {change("r", row, int64(0))},
		{change("", nil, row)}, {change(true, nil, row)}, {normal, normal}, {normal, change(int64(2), row, nil)},
		{al.Inputs{"id": "r", "before": nil, "unexpected": row}},
	} {
		if v, e := call(changes, []any{"note"}); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	for _, fields := range [][]any{{}, {"note", "note"}, {false}, {""}} {
		if v, e := call([]any{normal}, fields); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	big := strings.Repeat("x", snapshotDiffBytes/2)
	if v, e := call([]any{change("r", al.Inputs{"large": big}, al.Inputs{"large": big + "!"})}, []any{"note"}); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}
