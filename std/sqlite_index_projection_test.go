package std

import (
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSQLiteIndexProjection(t *testing.T) {
	meta := al.Inputs{"table": "tbl", "name": "idx", "seq": int64(0), "unique": int64(1), "origin": "c", "partial": int64(0), "column_count": int64(2)}
	first := al.Inputs{"table": "tbl", "index": "idx", "seqno": int64(0), "cid": int64(3), "name": "label", "desc": int64(1), "coll": "NOCASE", "key": int64(1)}
	aux := al.Inputs{"table": "tbl", "index": "idx", "seqno": int64(1), "cid": int64(-1), "name": nil, "desc": int64(0), "coll": "BINARY", "key": int64(0)}
	req := al.Inputs{"indexes": []any{meta}, "columns": []any{aux, first}}
	run := func(v al.Inputs) (any, error) {
		return (al.Compiler{Atoms: Registry().Snapshot()}).Invoke(t.Context(), "sql.sqlite_index_projection@1.0.0", v, al.Limits{})
	}
	got, e := run(req)
	want := []any{al.Inputs{"table": "tbl", "index": "idx", "unique": true, "origin": "c", "columns": []any{al.Inputs{"column": "label", "descending": true, "collation": "NOCASE"}}}}
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	for _, columns := range [][]any{{aux}, {first}, {first, first}, {}, {first, aux, aux}} {
		if got, e = run(al.Inputs{"indexes": []any{meta}, "columns": columns}); got != nil || !al.Is(e, al.Invalid) {
			t.Fatal(got, e)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e = sqliteIndexProjection(ctx, req); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}
