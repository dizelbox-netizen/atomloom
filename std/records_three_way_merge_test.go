package std

import (
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestRecordsThreeWayMerge(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	a := func(id any, fields al.Inputs) al.Inputs { fields["id"] = id; return fields }
	x := func(id any, v any) al.Inputs { return a(id, al.Inputs{"x": v}) }
	empty := []any{}
	for _, tc := range []struct {
		name    string
		b, l, r []any
		want    al.Inputs
		code    al.Code
	}{
		{"combine and preserve literal keys",
			[]any{x("1", int64(4)), x(int64(1), true), x("delete", int64(7))},
			[]any{x("1", nil), x(int64(1), true)},
			[]any{x("delete", int64(7)), a("1", al.Inputs{"x": int64(4), "y": false}), x(int64(1), true)},
			al.Inputs{"status": "merged", "rows": []any{x(int64(1), true), a("1", al.Inputs{"x": nil, "y": false})}}, ""},
		{"absence versus null and no partial result",
			[]any{x("z", int64(3)), x("a", int64(1)), x("d", int64(3))},
			[]any{a("z", al.Inputs{}), x("a", int64(2)), x("new", true)},
			[]any{x("z", nil), x("a", int64(1)), x("d", int64(4)), x("new", false)},
			al.Inputs{"status": "conflict", "conflicts": []any{
				al.Inputs{"key": "d", "reason": "delete_edit", "fields": []any{}},
				al.Inputs{"key": "new", "reason": "add_add", "fields": []any{}},
				al.Inputs{"key": "z", "reason": "field_conflict", "fields": []any{"x"}},
			}}, ""},
		{"agreed delete and agreed add", []any{x("old", true)}, []any{x("new", nil)}, []any{x("new", nil)},
			al.Inputs{"status": "merged", "rows": []any{x("new", nil)}}, ""},
		{"typed value mismatch", []any{x("x", int64(1))}, []any{x("x", "1")}, []any{x("x", true)},
			al.Inputs{"status": "conflict", "conflicts": []any{al.Inputs{"key": "x", "reason": "field_conflict", "fields": []any{"x"}}}}, ""},
		{"duplicate keys", []any{x("k", nil), x("k", false)}, empty, empty, nil, al.Conflict},
		{"missing key", empty, empty, []any{al.Inputs{"x": true}}, nil, al.Invalid},
		{"bad far tail", []any{x("x", true)}, []any{x("x", "L")}, []any{x("x", "R"), x("tail", al.Inputs{})}, nil, al.Invalid},
		{"mixed invalid ordered", empty, []any{al.Inputs{"id": "n", "a": al.Inputs{}, strings.Repeat("z", 257): true}}, empty, nil, al.Invalid},
		{"combined input cap", []any{x("b", strings.Repeat("b", 360<<10))}, []any{x("l", strings.Repeat("l", 360<<10))}, []any{x("r", strings.Repeat("r", 360<<10))}, nil, al.Limit},
		{"key cap", empty, []any{x(strings.Repeat("a", 257), nil)}, empty, nil, al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := func(l, r []any) (any, error) {
				return c.Invoke(t.Context(), "records.merge_three_way@1.0.0", al.Inputs{"base": tc.b, "left": l, "right": r, "key": "id"}, al.Limits{})
			}
			v, e := call(tc.l, tc.r)
			if tc.code != "" {
				if v != nil || !al.Is(e, tc.code) {
					t.Fatal(v, e)
				}
			} else {
				other, e2 := call(tc.r, tc.l)
				if e != nil || e2 != nil || !reflect.DeepEqual(v, tc.want) || !reflect.DeepEqual(other, v) {
					t.Fatal(v, e, other, e2)
				}
			}
		})
	}
}
