package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSQLiteInsertPlan(t *testing.T) {
	var r al.Registry
	if e := registerSQLitePlans(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	invoke := func(table string, cols, rows []any) (any, error) {
		return c.Invoke(context.Background(), "sql.sqlite_insert_plan@1.0.0", al.Inputs{"table": table, "columns": cols, "rows": rows}, al.Limits{})
	}
	cols := []any{"value", "name", "ready"}
	data := []any{al.Inputs{"value": int64(math.MinInt64), "name": "O’Neil; note", "ready": true},
		al.Inputs{"value": int64(math.MaxInt64), "name": nil, "ready": false}}
	got, e := invoke("order", cols, data)
	want := al.Inputs{"statement": `INSERT INTO "order" ("value", "name", "ready") VALUES (?, ?, ?), (?, ?, ?)`,
		"parameters": []any{int64(math.MinInt64), "O’Neil; note", true, int64(math.MaxInt64), nil, false}, "rows": int64(2)}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %v, want %v", got, e, want)
	}
	for _, tc := range []struct {
		table      string
		cols, rows []any
		code       al.Code
	}{
		{"schema.table", cols, data, al.Invalid},
		{"table", []any{"name", "NAME"}, data, al.Conflict},
		{"table", cols, []any{}, al.Invalid},
		{"table", cols, []any{al.Inputs{"value": true, "name": "x", "wrong": false}}, al.Invalid},
		{"table", cols, []any{al.Inputs{"value": []any{}, "name": "x", "ready": false}}, al.Invalid},
		{"table", cols, []any{al.Inputs{"value": int64(1), "name": strings.Repeat("a", sqlitePlanMaxParameterBytes), "ready": false}}, al.Limit},
	} {
		if v, e := invoke(tc.table, tc.cols, tc.rows); v != nil || !al.Is(e, tc.code) {
			t.Fatalf("%s: %v %v", tc.code, v, e)
		}
	}
	large := make([]any, 1000)
	for i := range large {
		large[i] = al.Inputs{"n": int64(i)}
	}
	if v, e := invoke("table", []any{"n"}, large); v != nil || !al.Is(e, al.Limit) {
		t.Fatalf("parameter bound: %v %v", v, e)
	}
}

func TestSQLiteSelectPlan(t *testing.T) {
	var r al.Registry
	if e := registerSQLitePlans(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	ctx := context.Background()
	in := al.Inputs{"table": "order", "columns": []any{"value", "note"},
		"where": []any{al.Inputs{"field": "value", "op": "ge", "value": int64(math.MinInt64)}, al.Inputs{"field": "note", "op": "is_not_null"}},
		"order": []any{al.Inputs{"field": "value", "direction": "desc"}}, "limit": int64(4), "offset": int64(1)}
	invoke := func(i al.Inputs) (any, error) { return c.Invoke(ctx, "sql.sqlite_select_plan@1.0.0", i, al.Limits{}) }
	want := al.Inputs{"statement": `SELECT "value", "note" FROM "order" WHERE "value" >= ? AND "note" IS NOT NULL ORDER BY "value" DESC LIMIT ? OFFSET ?`,
		"parameters": []any{int64(math.MinInt64), int64(4), int64(1)}}
	if got, e := invoke(in); e != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("select: %v %v", got, e)
	}
	for _, tc := range []struct {
		key   string
		value any
		code  al.Code
	}{
		{"offset", int64(-1), al.Invalid}, {"order", []any{}, al.Invalid}, {"limit", int64(1001), al.Limit},
		{"where", []any{al.Inputs{"field": "value", "op": "eq", "value": nil}}, al.Invalid},
		{"where", []any{al.Inputs{"field": "value", "op": "gte", "value": int64(7)}}, al.Invalid},
		{"where", []any{al.Inputs{"field": "value", "op": "is_null", "value": int64(7)}}, al.Invalid},
		{"order", []any{al.Inputs{"field": "value", "direction": "asc"}, al.Inputs{"field": "VALUE", "direction": "desc"}}, al.Conflict},
	} {
		old := in[tc.key]
		in[tc.key] = tc.value
		if v, e := invoke(in); v != nil || !al.Is(e, tc.code) {
			t.Fatalf("%s: %v %v", tc.key, v, e)
		}
		in[tc.key] = old
	}
}
