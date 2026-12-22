package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRecordOrderAtoms(t *testing.T) {
	var r al.Registry
	if e := registerRecordOrder(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, rows, cols []any) (any, error) {
		in := al.Inputs{"rows": rows}
		if op == "partition_by" {
			in["keys"] = cols
		} else {
			in["order"] = cols
		}
		return c.Invoke(context.Background(), "records."+op+"@1.0.0", in, al.Limits{Bytes: 4 << 20})
	}
	row := func(id, g string, v, b any) al.Inputs { return al.Inputs{"id": id, "group": g, "value": v, "flag": b} }
	col := func(f, k, d, n string) al.Inputs { return al.Inputs{"field": f, "kind": k, "direction": d, "nulls": n} }
	key := func(f, k string) al.Inputs { return al.Inputs{"field": f, "kind": k} }
	rank := func(n int64, r any) al.Inputs { return al.Inputs{"rank": n, "row": r} }
	part := func(key, rows []any) al.Inputs { return al.Inputs{"key": key, "rows": rows} }
	a, b := row("a", "ки", int64(math.MaxInt64), false), row("b", "a", nil, true)
	d, e := row("d", "ки", int64(math.MaxInt64), false), row("e", "a", int64(math.MinInt64), nil)
	f, g := row("f", "a", int64(math.MinInt64), true), row("g", "b", int64(0), false)
	rows := []any{a, b, d, e, f, g}
	order := []any{col("group", "string", "asc", "error"), col("value", "int64", "desc", "last"), col("flag", "bool", "desc", "first")}
	keys := []any{key("group", "string"), key("value", "int64")}
	wantOrdered := []any{e, f, b, g, a, d}
	wantRank := []any{rank(1, e), rank(2, f), rank(3, b), rank(4, g), rank(5, a), rank(5, d)}
	wantParts := []any{part([]any{"ки", int64(math.MaxInt64)}, []any{a, d}), part([]any{"a", nil}, []any{b}), part([]any{"a", int64(math.MinInt64)}, []any{e, f}), part([]any{"b", int64(0)}, []any{g})}
	many := make([]any, recordOrderMaxRows+1)
	for i := range many {
		many[i] = al.Inputs{"score": int64(i)}
	}
	for _, tc := range []struct {
		op               string
		rows, cols, want []any
		code             al.Code
	}{
		{"order_by", rows, order, wantOrdered, ""},
		{"dense_rank_by", rows, order, wantRank, ""},
		{"partition_by", rows, keys, wantParts, ""},
		{"order_by", rows, []any{col("value", "int64", "asc", "first")}, []any{b, e, f, g, a, d}, ""},
		{"order_by", rows, []any{col("value", "int64", "desc", "first")}, []any{b, a, d, g, e, f}, ""},
		{"order_by", []any{}, order, []any{}, ""},
		{"partition_by", []any{}, keys, []any{}, ""},
		{"order_by", rows, []any{col("value", "int64", "desc", "error")}, nil, al.Invalid},
		{"order_by", []any{al.Inputs{"group": "a"}}, order, nil, al.Invalid},
		{"order_by", []any{row("x", "a", "8", true)}, order, nil, al.Invalid},
		{"order_by", rows, []any{col("group", "string", "first", "first")}, nil, al.Invalid},
		{"order_by", rows, []any{col("group", "string", "asc", "missing")}, nil, al.Invalid},
		{"order_by", rows, []any{col("group", "string", "asc", "last"), col("group", "string", "desc", "first")}, nil, al.Invalid},
		{"partition_by", rows, []any{al.Inputs{"field": "group", "kind": "string", "direction": "asc"}}, nil, al.Invalid},
		{"partition_by", rows, []any{key("group", "object")}, nil, al.Invalid},
		{"partition_by", many[:recordOrderMaxGroups+1], []any{key("score", "int64")}, nil, al.Limit},
		{"dense_rank_by", many, []any{col("score", "int64", "asc", "last")}, nil, al.Limit},
		{"order_by", []any{al.Inputs{"group": strings.Repeat("s", recordOrderMaxStringBytes+1)}}, []any{col("group", "string", "asc", "last")}, nil, al.Limit},
		{"dense_rank_by", []any{al.Inputs{"value": int64(1), "body": strings.Repeat("x", recordOrderMaxOutputBytes)}}, []any{col("value", "int64", "desc", "last")}, nil, al.Limit},
	} {
		got, err := call(tc.op, tc.rows, tc.cols)
		if tc.code != "" {
			if got != nil || !al.Is(err, tc.code) {
				t.Fatalf("%s: want %s; got %T (%v)", tc.op, tc.code, got, err)
			}
		} else if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: want %v; got %v (%v)", tc.op, tc.want, got, err)
		}
	}
	if !reflect.DeepEqual(rows, []any{a, b, d, e, f, g}) || rows[1].(al.Inputs)["value"] != nil {
		t.Fatal("input changed")
	}
}
