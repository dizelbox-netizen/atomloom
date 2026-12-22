package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestRecordValueAliases(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	run := func(rows, aliases []any, mode string) (any, error) {
		return c.Invoke(context.Background(), "records.map_value_aliases@1.0.0",
			al.Inputs{"rows": rows, "aliases": aliases, "field": "code", "output": "mapped", "missing": mode}, al.Limits{})
	}
	a := func(from, to any) al.Inputs { return al.Inputs{"from": from, "to": to} }
	row := func(v any) al.Inputs { return al.Inputs{"code": v} }
	hi := int64(9223372036854775807)
	aliases := []any{a("1", nil), a(int64(1), hi), a(nil, false)}
	rows := []any{row("1"), row(int64(1)), row(nil), al.Inputs{}, row(true)}
	want := []any{al.Inputs{"code": "1", "mapped": nil}, al.Inputs{"code": int64(1), "mapped": hi}, al.Inputs{"code": nil, "mapped": false}, al.Inputs{}, row(true)}
	if v, e := run(rows, aliases, "omit"); e != nil || !reflect.DeepEqual(v, want) || len(rows[0].(al.Inputs)) != 1 {
		t.Fatal(v, e)
	}
	if v, e := run(rows, aliases, "error"); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
	if v, e := run(rows, append(aliases, a(nil, "duplicate")), "omit"); v != nil || !al.Is(e, al.Conflict) {
		t.Fatal(v, e)
	}
	if v, e := run([]any{al.Inputs{"mapped": nil}}, aliases, "omit"); v != nil || !al.Is(e, al.Conflict) {
		t.Fatal(v, e)
	}
	if v, e := run([]any{row([]any{})}, aliases, "omit"); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
	if v, e := run(rows, []any{al.Inputs{"from": nil}}, "omit"); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
}
