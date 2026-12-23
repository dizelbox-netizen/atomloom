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

func sqlitePlanRow(id, parent, aux int64, detail string) al.Inputs {
	return al.Inputs{"id": id, "parent": parent, "notused": aux, "detail": detail}
}

func sqlitePlanProjected(row al.Inputs, depth int64, kind string) al.Inputs {
	return al.Inputs{"id": row["id"], "parent": row["parent"], "notused": row["notused"], "detail": row["detail"], "depth": depth, "kind": kind}
}

func TestSQLiteQueryPlanProjection(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	invoke := func(rows []any) (any, error) {
		return c.Invoke(t.Context(), "sql.sqlite_query_plan_projection@1.0.0", al.Inputs{"rows": rows}, al.Limits{})
	}
	// Deliberately shuffled parent order, multiple roots, deep chain through
	// MaxInt64, exact opaque auxiliary values and literal prefix labels.
	one := sqlitePlanRow(math.MaxInt64, 8, math.MinInt64, "SEARCH items USING COVERING INDEX ix (a=?)")
	two := sqlitePlanRow(3, math.MaxInt64, 7, "SCAN CONSTANT ROW")
	three := sqlitePlanRow(9, 0, 0, "USE TEMP B-TREE FOR ORDER BY")
	four := sqlitePlanRow(8, 0, 216, "CO-ROUTINE q")
	five := sqlitePlanRow(2, 8, 0, "scan literal lowercase  ")
	six := sqlitePlanRow(6, 9, 99, "SCAN t\n detail with \u00e9")
	seven := sqlitePlanRow(7, 9, math.MaxInt64, "USE TEMP B-TREE")
	input := []any{one, two, three, four, five, six, seven}
	before, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	want := []any{
		sqlitePlanProjected(one, 1, "search"),
		sqlitePlanProjected(two, 2, "scan"),
		sqlitePlanProjected(three, 0, "temp_btree"),
		sqlitePlanProjected(four, 0, "other"),
		sqlitePlanProjected(five, 1, "other"),
		sqlitePlanProjected(six, 1, "scan"),
		sqlitePlanProjected(seven, 1, "other"),
	}
	got, err := invoke(input)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("projection: got %v err %v", got, err)
	}
	after, err := json.Marshal(input)
	if err != nil || string(before) != string(after) {
		t.Fatal("input mutated")
	}
	got, err = invoke([]any{})
	if err != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("empty capture: %v %v", got, err)
	}
}

func TestSQLiteQueryPlanProjectionRefusals(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	invoke := func(rows []any) (any, error) {
		return c.Invoke(t.Context(), "sql.sqlite_query_plan_projection@1.0.0", al.Inputs{"rows": rows}, al.Limits{})
	}
	refuse := func(name string, rows []any, code al.Code) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			out, err := invoke(rows)
			if out != nil || !al.Is(err, code) {
				t.Fatalf("want %s/no result, got %v %v", code, out, err)
			}
		})
	}
	base := sqlitePlanRow(1, 0, 0, "SCAN t")
	refuse("id zero", []any{sqlitePlanRow(0, 0, 0, "SCAN t")}, al.Invalid)
	refuse("id negative", []any{sqlitePlanRow(-1, 0, 0, "SCAN t")}, al.Invalid)
	refuse("negative parent", []any{sqlitePlanRow(1, -1, 0, "SCAN t")}, al.Invalid)
	refuse("missing parent", []any{sqlitePlanRow(2, 1, 0, "SCAN t")}, al.Invalid)
	refuse("duplicate ID", []any{base, base}, al.Conflict)
	refuse("self", []any{sqlitePlanRow(1, 1, 0, "SCAN t")}, al.Conflict)
	refuse("closed cycle", []any{base, sqlitePlanRow(2, 3, 0, "other"), sqlitePlanRow(3, 2, 0, "other")}, al.Conflict)
	refuse("missing field", []any{al.Inputs{"id": int64(1), "parent": int64(0), "detail": "SCAN t"}}, al.Invalid)
	refuse("extra field", []any{al.Inputs{"id": int64(1), "parent": int64(0), "notused": int64(0), "detail": "SCAN t", "x": true}}, al.Invalid)
	refuse("wrong ID kind", []any{al.Inputs{"id": true, "parent": int64(0), "notused": int64(0), "detail": "SCAN t"}}, al.Invalid)
	refuse("wrong parent kind", []any{al.Inputs{"id": int64(1), "parent": "0", "notused": int64(0), "detail": "SCAN t"}}, al.Invalid)
	refuse("wrong detail kind", []any{al.Inputs{"id": int64(1), "parent": int64(0), "notused": int64(0), "detail": []any{}}}, al.Invalid)
	refuse("wrong auxiliary kind", []any{al.Inputs{"id": int64(1), "parent": int64(0), "notused": nil, "detail": "SCAN t"}}, al.Invalid)
	refuse("detail blank", []any{sqlitePlanRow(1, 0, 0, "")}, al.Invalid)
	refuse("detail NUL", []any{sqlitePlanRow(1, 0, 0, "SCAN\x00t")}, al.Invalid)
	refuse("detail cap", []any{sqlitePlanRow(1, 0, 0, strings.Repeat("x", sqlitePlanMaxDetail+1))}, al.Limit)
	wideDetail := strings.Repeat("é", sqlitePlanMaxDetail/2)
	got, detailErr := invoke([]any{sqlitePlanRow(1, 0, 0, wideDetail)})
	if detailErr != nil || got.([]any)[0].(al.Inputs)["detail"] != wideDetail {
		t.Fatalf("exact UTF-8 detail byte boundary: %v", detailErr)
	}
	refuse("UTF-8 detail cap", []any{sqlitePlanRow(1, 0, 0, wideDetail+"é")}, al.Limit)
	chain := make([]any, sqlitePlanMaxDepth+2)
	for i := range chain {
		chain[i] = sqlitePlanRow(int64(i+1), int64(i), 0, "node")
	}
	// Exactly depth64 accepted, depth65 refused.
	ok, err := invoke(chain[:len(chain)-1])
	if err != nil || ok.([]any)[len(chain)-2].(al.Inputs)["depth"] != int64(sqlitePlanMaxDepth) {
		t.Fatalf("exact depth boundary: %v", err)
	}
	refuse("depth cap", chain, al.Limit)
	rootRows := make([]any, sqlitePlanMaxRows+1)
	for i := range rootRows {
		rootRows[i] = sqlitePlanRow(int64(i+1), 0, 0, "root")
	}
	ok, err = invoke(rootRows[:sqlitePlanMaxRows])
	if err != nil || len(ok.([]any)) != sqlitePlanMaxRows {
		t.Fatalf("exact row boundary: %v", err)
	}
	refuse("row cap", rootRows, al.Limit)
	wide := make([]any, 512)
	for i := range wide {
		wide[i] = sqlitePlanRow(int64(i+1), 0, 0, strings.Repeat("d", sqlitePlanMaxDetail))
	}
	refuse("serialized output cap", wide, al.Limit)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := sqliteQueryPlanProjection(ctx, al.Inputs{"rows": []any{base}}); got != nil || !al.Is(err, al.Canceled) {
		t.Fatalf("cancel: %v %v", got, err)
	}
}
