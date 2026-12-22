package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRecordPivotSparse(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(rows, cols []any) (any, error) {
		return c.Invoke(context.Background(), "records.pivot_sparse@1.0.0", al.Inputs{"rows": rows, "keys": []any{"scope", "row"}, "column_field": "column", "value_field": "value", "columns": cols}, al.Limits{})
	}
	decl := func(from any, name, kind string, nullable bool) al.Inputs {
		return al.Inputs{"from": from, "name": name, "kind": kind, "nullable": nullable}
	}
	cell := func(scope string, r, col, v any) al.Inputs {
		return al.Inputs{"scope": scope, "row": r, "column": col, "value": v, "ignored_meta": "safe-fixture"}
	}
	cols := []any{decl(int64(1), "amount", "int64", true), decl("1", "caption", "string", false), decl(int64(27), "flag", "bool", false)}
	first := cell("north", int64(9007199254740993), int64(1), nil)
	rows := []any{first, cell("north", int64(9007199254740992), "1", ""), cell("south", int64(9007199254740993), int64(27), false),
		cell("north", int64(9007199254740993), "1", "Киров"), cell("north", int64(9007199254740992), int64(1), int64(math.MinInt64))}
	want := []any{
		al.Inputs{"scope": "north", "row": int64(9007199254740993), "amount": nil, "caption": "Киров"},
		al.Inputs{"scope": "north", "row": int64(9007199254740992), "caption": "", "amount": int64(math.MinInt64)},
		al.Inputs{"scope": "south", "row": int64(9007199254740993), "flag": false},
	}
	if v, e := call(rows, cols); e != nil || !reflect.DeepEqual(v, want) {
		t.Fatal(v, e)
	}
	if v, e := call([]any{}, cols); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatal(v, e)
	}
	for _, test := range []struct {
		rows, cols []any
		code       al.Code
	}{
		{[]any{first, first}, cols, al.Conflict},
		{[]any{}, []any{cols[0], decl(int64(1), "alias", "bool", false)}, al.Conflict},
		{[]any{}, []any{decl(int64(1), "row", "int64", false)}, al.Invalid},
		{[]any{cell("north", int64(1), "1", nil)}, cols, al.Invalid},
		{[]any{cell("north", int64(1), int64(1), "8")}, cols, al.Invalid},
		{[]any{cell("north", int64(1), int64(2), int64(8))}, cols, al.Invalid},
		{[]any{al.Inputs{"scope": "north", "row": int64(1), "column": int64(1)}}, cols, al.Invalid},
		{[]any{al.Inputs{"scope": "north", "column": int64(1), "value": nil}}, cols, al.Invalid},
		{[]any{cell(strings.Repeat("x", 257), int64(1), int64(1), nil)}, cols, al.Limit},
	} {
		if v, e := call(test.rows, test.cols); v != nil || !al.Is(e, test.code) {
			t.Fatal(v, e, test.code)
		}
	}
	wide := []any{cell("n", int64(1), "1", strings.Repeat("a", sparsePivotBytes/2)), cell("n", int64(2), "1", strings.Repeat("b", sparsePivotBytes/2))}
	if v, e := call(wide, cols); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}
