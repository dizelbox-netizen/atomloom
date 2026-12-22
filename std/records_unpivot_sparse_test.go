package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRecordUnpivotSparse(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	decl := func(id any, name, kind string, n bool) al.Inputs {
		return al.Inputs{"from": id, "name": name, "kind": kind, "nullable": n}
	}
	cols := []any{decl("1", "memo", "string", false), decl(int64(1), "temp", "int64", true), decl(int64(math.MinInt64), "ready", "bool", false)}
	call := func(op string, rows, columns []any, f string) (any, error) {
		return c.Invoke(context.Background(), op+"@1.0.0", al.Inputs{"rows": rows, "columns": columns, "keys": []any{"scope", "id"}, "column_field": f, "value_field": "value"}, al.Limits{})
	}
	const unpivot = "records.unpivot_sparse"
	a := al.Inputs{"scope": "киров", "id": int64(math.MinInt64), "ready": false, "memo": "", "temp": nil}
	b := al.Inputs{"scope": "киров", "id": int64(math.MaxInt64), "temp": int64(math.MaxInt64)}
	cells := func(i int64, col, v any) al.Inputs {
		return al.Inputs{"scope": "киров", "id": i, "column": col, "value": v}
	}
	want := []any{cells(math.MinInt64, "1", ""), cells(math.MinInt64, int64(1), nil), cells(math.MinInt64, int64(math.MinInt64), false), cells(math.MaxInt64, int64(1), int64(math.MaxInt64))}
	got, e := call(unpivot, []any{a, b}, cols, "column")
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e, want)
	}
	back, e := call("records.pivot_sparse", got.([]any), cols, "column")
	if e != nil || !reflect.DeepEqual(back, []any{a, b}) {
		t.Fatal(back, e)
	}
	if v, e := call(unpivot, []any{}, cols, "column"); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatal(v, e)
	}
	for _, tc := range []struct {
		rows, cols []any
		field      string
		code       al.Code
	}{
		{[]any{a, a}, cols, "column", al.Conflict},
		{[]any{a, al.Inputs{"scope": "киров", "id": int64(math.MinInt64), "memo": "other"}}, cols, "column", al.Conflict},
		{[]any{al.Inputs{"scope": "киров", "id": int64(2)}}, cols, "column", al.Invalid},
		{[]any{al.Inputs{"scope": "киров", "id": int64(2), "unknown": "x"}}, cols, "column", al.Invalid},
		{[]any{al.Inputs{"scope": "киров", "id": int64(2), "memo": nil}}, cols, "column", al.Invalid},
		{[]any{al.Inputs{"scope": "киров", "id": int64(2), "temp": "1"}}, cols, "column", al.Invalid},
		{[]any{a}, cols, "scope", al.Invalid},
		{[]any{a}, cols, "value", al.Invalid},
		{[]any{a}, []any{cols[0], decl("1", "alias", "string", true)}, "column", al.Conflict},
	} {
		if v, e := call(unpivot, tc.rows, tc.cols, tc.field); v != nil || !al.Is(e, tc.code) {
			t.Fatal(v, e, tc.code)
		}
	}
	word := strings.Repeat("a", sparsePivotBytes/2)
	if v, e := call(unpivot, []any{al.Inputs{"scope": "a", "id": int64(1), "memo": word}, al.Inputs{"scope": "a", "id": int64(2), "memo": word}}, cols, "column"); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}
