package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"strings"
	"testing"
)

func TestRecordsForwardFillGrouped(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(rows []any) (any, error) {
		return c.Invoke(context.Background(), "records.forward_fill_grouped@1.0.0", al.Inputs{"rows": rows, "group": "g", "field": "v"}, al.Limits{})
	}
	a := al.Inputs{"g": "A"}
	input := []any{a, al.Inputs{"g": "A", "v": false}, a, al.Inputs{"g": "A", "v": nil}, a, al.Inputs{"g": "B", "v": int64(9223372036854775807)}, al.Inputs{"g": "B"}, a}
	expected := []any{a, al.Inputs{"g": "A", "v": false}, al.Inputs{"g": "A", "v": false}, al.Inputs{"g": "A", "v": nil}, a, al.Inputs{"g": "B", "v": int64(9223372036854775807)}, al.Inputs{"g": "B", "v": int64(9223372036854775807)}, a}
	got, e := call(input)
	if e != nil || !reflect.DeepEqual(got, expected) || len(a) != 1 {
		t.Fatal(got, e, a)
	}
	for _, badRows := range [][]any{{al.Inputs{"g": true}}, {al.Inputs{"g": "A", "v": al.Inputs{}}}} {
		if v, e := call(badRows); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	rows := []any{al.Inputs{"g": "A", "v": strings.Repeat("z", 300<<10)}, a}
	if v, e := call(rows); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(e)
	}
}
