package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestGroupCountCompound(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	run := func(rows, keys []any) (any, error) {
		return c.Invoke(context.Background(), "records.group_count_compound@1.0.0", al.Inputs{"rows": rows, "keys": keys}, al.Limits{})
	}
	keys := []any{"x", "y"}
	hi := int64(9223372036854775807)
	a := al.Inputs{"x": hi, "y": nil}
	b := al.Inputs{"x": hi}
	near := al.Inputs{"x": hi - 1, "y": nil}
	txt := al.Inputs{"x": "9223372036854775807", "y": nil}
	row := func(k al.Inputs, n int64) al.Inputs { return al.Inputs{"key": k, "count": n} }
	rows := []any{a, b, near, txt, a, al.Inputs{"x": hi, "other": true}, al.Inputs{}}
	want := []any{row(a, 2), row(b, 2), row(near, 1), row(txt, 1), row(al.Inputs{}, 1)}
	if v, e := run(rows, keys); e != nil || !reflect.DeepEqual(v, want) {
		t.Fatal(v, e)
	}
	if v, e := run([]any{}, keys); e != nil || !reflect.DeepEqual(v, []any{}) {
		t.Fatal(v, e)
	}
	for _, bad := range [][]any{{}, {"x", "x"}, {"x", false}} {
		if v, e := run(rows, bad); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	if v, e := run([]any{al.Inputs{"x": al.Inputs{}}}, keys); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
}
