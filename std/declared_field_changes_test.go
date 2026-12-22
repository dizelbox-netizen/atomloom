package std

import (
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestDeclaredFieldChanges(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(a, b al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "quality.declared_field_changes@1.0.0", al.Inputs{"before": a, "after": b}, al.Limits{})
	}
	old := al.Inputs{"kind": "null", "required": false}
	next := al.Inputs{"kind": "null", "required": true}
	text := al.Inputs{"kind": "string", "required": true}
	a := al.Inputs{"x": old, "removed": text, "unchanged": text}
	b := al.Inputs{"added": text, "x": next, "unchanged": text}
	want := []any{
		al.Inputs{"field": "added", "change": "added", "before": nil, "after": text},
		al.Inputs{"field": "removed", "change": "removed", "before": text, "after": nil},
		al.Inputs{"field": "x", "change": "changed", "before": old, "after": next},
	}
	got, e := call(a, b)
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, e)
	}
	if got, e := call(a, a); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	for _, bad := range []al.Inputs{
		{"f": al.Inputs{"kind": "integer", "required": true}},
		{"f": al.Inputs{"kind": "string", "required": true, "nullable": true}},
		{"f": al.Inputs{"kind": "string", "required": "true"}},
		{"f": nil},
	} {
		if got, e := call(a, bad); got != nil || !al.Is(e, al.Invalid) {
			t.Fatal(got, e)
		}
	}
}
