package std

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSQLiteSchemaProjection(t *testing.T) {
	row := func(table, name string, cid int64) al.Inputs {
		return al.Inputs{"table": table, "name": name, "cid": cid, "type": "TEXT", "notnull": int64(0), "dflt_value": nil, "pk": int64(0), "hidden": int64(0)}
	}
	a, b, c := row("a", "b:c", 0), row("a", "b", 1), row("ab", ":c", 0)
	b["dflt_value"] = "NULL"
	call := func(ctx context.Context, r ...any) (any, error) {
		return sqliteSchemaProjection(ctx, al.Inputs{"rows": r})
	}
	got, e := call(t.Context(), c, b, a)
	if e != nil {
		t.Fatal(e)
	}
	result := got.([]any)
	var ids, defaults []any
	for _, raw := range result {
		r := raw.(al.Inputs)
		ids = append(ids, r["id"])
		defaults = append(defaults, r["dflt_value"])
	}
	if !reflect.DeepEqual(ids, []any{"1:ab:c", "1:ab", "2:ab:c"}) || !reflect.DeepEqual(defaults, []any{nil, "NULL", nil}) {
		t.Fatal(result)
	}
	result[0].(al.Inputs)["name"] = "tampered"
	if a["name"] != "b:c" {
		t.Fatal("source mutated")
	}
	for _, bad := range []al.Inputs{row("a", "b:c", 1), row("a", "different", 0), row("a", "", -1)} {
		if got, e := call(t.Context(), a, bad); got != nil || !al.Is(e, al.Invalid) {
			t.Fatalf("invalid returned %v, %v", got, e)
		}
	}
	bad := row("z", "late", 0)
	bad["notnull"] = true
	if got, e := call(t.Context(), a, b, bad); got != nil || !al.Is(e, al.Invalid) {
		t.Fatal("partial/bad flags", e)
	}
	large := make([]any, 128)
	for i := range large {
		r := row("z", strings.Repeat("q", 100)+string(rune(0x400+i)), int64(i))
		r["dflt_value"] = strings.Repeat("x", sqliteSchemaTextBytes)
		large[i] = r
	}
	if got, e := call(t.Context(), large...); got != nil || !al.Is(e, al.Limit) {
		t.Fatal("partial/bad cap", e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := call(ctx, a); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal("partial/bad cancel", e)
	}
}
