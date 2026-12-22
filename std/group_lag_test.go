package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestGroupLag(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(rows []any, offset int64) (any, error) {
		return c.Invoke(context.Background(), "records.group_lag@1.0.0",
			al.Inputs{"rows": rows, "key": "g", "field": "v", "output": "lag", "offset": offset}, al.Limits{})
	}
	row := func(g, v any) al.Inputs { return al.Inputs{"g": g, "v": v} }
	lag := func(g, v, p any) al.Inputs { return al.Inputs{"g": g, "v": v, "lag": p} }
	first := row("1", nil)
	obj := al.Inputs{"exact": int64(9223372036854775807)}
	rows := []any{first, row(int64(1), false), row("1", obj), row("1", "x"), row(int64(1), true), row("1", "y")}
	want := []any{first, row(int64(1), false), row("1", obj), lag("1", "x", nil), row(int64(1), true), lag("1", "y", obj)}
	if v, e := call(rows, 2); e != nil || !reflect.DeepEqual(v, want) || len(first) != 2 {
		t.Fatal(v, e, first)
	}
	if out, e := call([]any{lag("1", "x", nil)}, 2); out != nil || !al.Is(e, al.Conflict) {
		t.Fatal(out, e)
	}
	for _, badRows := range [][]any{{al.Inputs{"g": "a"}}, {row(true, 1)}, {row("", 1)}} {
		if v, e := call(badRows, 1); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	if v, e := call(rows, 0); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
	if v, e := call(rows, 4097); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
	if v, e := call([]any{}, 1); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatal(v, e)
	}
}
