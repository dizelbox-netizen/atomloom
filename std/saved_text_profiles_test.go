package std

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedTextProfiles(t *testing.T) {
	text := func(s string) al.Inputs { return al.Inputs{"text": s} }
	toml := []any{al.Inputs{"name": "", "entries": []any{al.Inputs{"key": "n", "value": int64(-9223372036854775808)}}}, al.Inputs{"name": "demo", "entries": []any{al.Inputs{"key": "a", "value": []any{int64(1), true, "x"}}}}}
	ts := "n = -9223372036854775808\n\n[demo]\na = [1,true,\"x\"]\n"
	table := al.Inputs{"headers": []any{"A", "B"}, "alignments": []any{"left", "center"}, "rows": []any{[]any{"x|y", "a\\b"}, []any{"", "z"}}}
	ms := "| A | B |\n| :--- | :---: |\n| x\\|y | a\\\\b |\n|  | z |\n"
	graph := al.Inputs{"name": "demo", "nodes": []any{al.Inputs{"id": "a", "label": "A \"quote\""}, al.Inputs{"id": "b"}}, "edges": []any{al.Inputs{"from": "a", "to": "b", "label": "Ω"}}}
	ds := "digraph demo {\n  a [label=\"A \\\"quote\\\"\"];\n  b;\n  a -> b [label=\"Ω\"];\n}\n"
	cases := []struct {
		name string
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		want any
		bad  []al.Inputs
	}{
		{"toml read", savedTOMLRead, text(ts), toml, []al.Inputs{text("x = 1\nx = 2"), text("x = null"), text("x = [[1]]"), text("[a.b]\nx = true")}},
		{"toml write", savedTOMLWrite, al.Inputs{"sections": toml}, ts, []al.Inputs{al.Inputs{"sections": []any{al.Inputs{"name": "", "entries": []any{al.Inputs{"key": "x", "value": nil}}}}}}},
		{"md read", savedMDTableRead, text(ms), table, []al.Inputs{text("| A | B |\n| --- | --- |\n| x |\n"), text("| A |\n| -- |\n")}},
		{"md write", savedMDTableWrite, al.Inputs{"table": table}, ms, []al.Inputs{al.Inputs{"table": al.Inputs{"headers": []any{"A"}, "alignments": []any{"none"}, "rows": []any{[]any{"x", "y"}}}}}},
		{"dot read", savedDOTRead, text(ds), graph, []al.Inputs{text("digraph x { a; a -> b; }"), text("digraph x { a [href=\"x\"]; }"), text(ds + " extra")}},
		{"dot write", savedDOTWrite, al.Inputs{"graph": graph}, ds, []al.Inputs{al.Inputs{"graph": al.Inputs{"name": "x", "nodes": []any{}, "edges": []any{al.Inputs{"from": "a", "to": "b"}}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, e := tc.fn(t.Context(), tc.in)
			if e != nil || !reflect.DeepEqual(v, tc.want) {
				t.Fatalf("got %#v err %v wanted %#v", v, e, tc.want)
			}
			for _, bad := range append(tc.bad, al.Inputs{}) {
				if v, e := tc.fn(t.Context(), bad); e == nil || v != nil {
					t.Fatal("invalid accepted")
				}
			}
			c, cancel := context.WithCancel(t.Context())
			cancel()
			if v, e := tc.fn(c, tc.in); e == nil || v != nil {
				t.Fatal("cancel accepted")
			}
		})
	}
}
