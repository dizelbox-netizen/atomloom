package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestColumnTextProfile(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(rows, columns []any) (any, error) {
		return c.Invoke(context.Background(), "quality.column_text_profile@1.0.0",
			al.Inputs{"rows": rows, "columns": columns}, al.Limits{})
	}
	sample := []any{al.Inputs{"x": nil}, al.Inputs{"x": ""}, al.Inputs{"x": "\u00a0\t"}, al.Inputs{"x": true}, al.Inputs{"x": "😀"}, al.Inputs{"x": " А "}, al.Inputs{}}
	want := func(name string, missing, null, empty, blank, other, text, padded int64) al.Inputs {
		return al.Inputs{"column": name, "missing": missing, "null": null, "empty": empty, "blank": blank, "non_text": other, "text": text, "padded": padded}
	}
	result, e := call(sample, []any{"unknown", "x"})
	if e != nil || !reflect.DeepEqual(result, []any{want("unknown", 7, 0, 0, 0, 0, 0, 0), want("x", 1, 1, 1, 1, 1, 2, 1)}) {
		t.Fatal(result, e)
	}
	result, e = call([]any{}, []any{"x"})
	if e != nil || !reflect.DeepEqual(result, []any{want("x", 0, 0, 0, 0, 0, 0, 0)}) {
		t.Fatal(result, e)
	}
	for _, badCols := range [][]any{{}, {"x", "x"}, {false}, {""}} {
		if out, e := call(sample, badCols); out != nil || !al.Is(e, al.Invalid) {
			t.Fatal(out, e)
		}
	}
	if out, e := call(sample, make([]any, 65)); out != nil || !al.Is(e, al.Limit) {
		t.Fatal(out, e)
	}
}
