package std

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSQLiteForeignKeyProjection(t *testing.T) {
	mk := func(id, seq int64, child, from string, to any) al.Inputs {
		return al.Inputs{"child": child, "id": id, "seq": seq, "parent": " P ", "from": from, "to": to, "on_update": "CASCADE", "on_delete": "SET NULL", "match": "NONE"}
	}
	call := func(ctx context.Context, rows ...any) (any, error) {
		return sqliteForeignKeyProjection(ctx, al.Inputs{"rows": rows})
	}
	a, b := mk(math.MaxInt64, 0, " child ", " a ", "x"), mk(math.MaxInt64, 1, " child ", "б", "y")
	c, d := mk(10, 0, " child ", "z", nil), mk(11, 0, " child ", "z", nil)
	got, e := call(t.Context(), b, d, a, c)
	if e != nil {
		t.Fatal(e)
	}
	rule := func(cols ...any) al.Inputs {
		return al.Inputs{"child": " child ", "parent": " P ", "columns": cols, "on_update": "CASCADE", "on_delete": "SET NULL", "match": "NONE"}
	}
	implied := rule(al.Inputs{"from": "z", "to": nil})
	explicit := rule(al.Inputs{"from": " a ", "to": "x"}, al.Inputs{"from": "б", "to": "y"})
	if !reflect.DeepEqual(got, []any{implied, implied, explicit}) {
		t.Fatal(got)
	}
	got.([]any)[2].(al.Inputs)["columns"].([]any)[0].(al.Inputs)["from"] = "edited"
	if a["from"] != " a " {
		t.Fatal("result aliases source")
	}
	for name, change := range map[string]func(al.Inputs){
		"null-mix":                     func(r al.Inputs) { r["to"] = nil },
		"bad-action":                   func(r al.Inputs) { r["on_delete"] = "set null" },
		"bad-match":                    func(r al.Inputs) { r["match"] = "FULL" },
		"good-but-inconsistent-action": func(r al.Inputs) { r["on_delete"] = "RESTRICT" },
		"from-empty":                   func(r al.Inputs) { r["from"] = "" },
		"parent-nul":                   func(r al.Inputs) { r["parent"] = "x\x00" },
		"invalid-utf8":                 func(r al.Inputs) { r["from"] = "\xff" },
		"unknown":                      func(r al.Inputs) { r["extra"] = nil },
		"missing":                      func(r al.Inputs) { delete(r, "to") },
		"type-confusion":               func(r al.Inputs) { r["seq"] = true },
		"slot-duplicate":               func(r al.Inputs) { r["seq"] = int64(0) },
		"slot-gap":                     func(r al.Inputs) { r["seq"] = int64(2) },
		"negative-id":                  func(r al.Inputs) { r["id"] = int64(-1) },
	} {
		t.Run(name, func(t *testing.T) {
			tail := mk(math.MaxInt64, 1, " child ", "б", "y")
			change(tail)
			if got, e := call(t.Context(), a, c, tail); got != nil || !al.Is(e, al.Invalid) {
				t.Fatal(got, e)
			}
		})
	}
	overflow := mk(0, math.MaxInt64, "c", "a", nil)
	if got, e := call(t.Context(), overflow); got != nil || !al.Is(e, al.Limit) {
		t.Fatal(got, e)
	}
	if got, e := call(t.Context(), make([]any, sqliteFKMaxRows+1)...); got != nil || !al.Is(e, al.Limit) {
		t.Fatal(got, e)
	}
	large := make([]any, sqliteFKMaxRows)
	for i := range large {
		large[i] = mk(int64(i), 0, strings.Repeat("x", 120), strings.Repeat("y", 120), strings.Repeat("z", 120))
	}
	if got, e := call(t.Context(), large...); got != nil || !al.Is(e, al.Limit) {
		t.Fatal(got, e)
	}
	if got, e := call(t.Context()); e != nil || !reflect.DeepEqual(got, []any{}) {
		t.Fatal(got, e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, e := call(ctx, a); got != nil || !al.Is(e, al.Canceled) {
		t.Fatal(got, e)
	}
}
