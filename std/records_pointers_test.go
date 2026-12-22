package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestRecordPointerOperations(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	rows := []any{al.Inputs{"a/b": []any{al.Inputs{"~": int64(9223372036854775807)}}}, al.Inputs{"a/b": []any{al.Inputs{"~": nil}}}, al.Inputs{"a/b": []any{}}, al.Inputs{"a/b": false}}
	run := func(op string, cols al.Inputs, mode string) (any, error) {
		in := al.Inputs{"rows": rows, "columns": cols}
		if mode != "" {
			in["missing"] = mode
		}
		return c.Invoke(context.Background(), "records."+op+"@1.0.0", in, al.Limits{})
	}
	cols := al.Inputs{"value": "/a~1b/0/~0"}
	want := []any{al.Inputs{"value": int64(9223372036854775807)}, al.Inputs{"value": nil}, al.Inputs{}, al.Inputs{}}
	if v, e := run("project_pointers", cols, "omit"); e != nil || !reflect.DeepEqual(v, want) {
		t.Fatal(v, e)
	}
	if v, e := run("project_pointers", cols, "error"); v != nil || !al.Is(e, al.Invalid) {
		t.Fatal(v, e)
	}
	counts := []any{al.Inputs{"column": "value", "present": int64(1), "null": int64(1), "missing": int64(2)}}
	if v, e := run("pointer_presence", cols, ""); e != nil || !reflect.DeepEqual(v, counts) {
		t.Fatal(v, e)
	}
	for _, row := range []al.Inputs{{}, {"x": false}, {"x": "/a~2b"}, {"x": "/a~1b/00"}} {
		if v, e := run("pointer_presence", row, ""); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
}
