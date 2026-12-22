package webdata

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestStaticTableAtom(t *testing.T) {
	r := new(al.Registry)
	if e := registerStaticTable(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(caption string, columns, rows []any) (any, error) {
		return c.Invoke(context.Background(), "html.render_static_table@1.0.0", al.Inputs{"caption": caption, "columns": columns, "rows": rows}, al.Limits{})
	}
	column := func(key, label, kind string) al.Inputs { return al.Inputs{"key": key, "label": label, "kind": kind} }
	cols := []any{column("count", "Count", "int64"), column("note", "Note", "string")}
	rows := []any{al.Inputs{"count": int64(math.MaxInt64), "note": "<b>literal</b>", "ignored": []any{"ignored"}}, al.Inputs{"count": int64(math.MinInt64)}}
	const golden = `<table><caption>Read &amp; review</caption><thead><tr><th scope="col">Count</th><th scope="col">Note</th></tr></thead><tbody><tr><td>9223372036854775807</td><td>&lt;b&gt;literal&lt;/b&gt;</td></tr><tr><td>-9223372036854775808</td><td><span aria-label="Missing value">—</span></td></tr></tbody></table>`
	got, e := call("Read & review", cols, rows)
	if e != nil || got != golden {
		t.Fatalf("got %q %v\nwant %q", got, e, golden)
	}
	again, e := call("Read & review", cols, rows)
	if e != nil || again != got {
		t.Fatal("nondeterministic output", again, e)
	}
	v, e := call("<caption>Title</caption>", []any{column("kind", "<em>Flag</em>", "bool")}, []any{
		al.Inputs{"kind": false}, al.Inputs{"kind": true}, al.Inputs{"kind": nil}, al.Inputs{},
	})
	if e != nil {
		t.Fatal(e)
	}
	html := v.(string)
	for _, fragment := range []string{`<caption>&lt;caption&gt;Title&lt;/caption&gt;</caption>`, `<th scope="col">&lt;em&gt;Flag&lt;/em&gt;</th>`, `<td>false</td>`, `<td>true</td>`, `<span aria-label="Null value">null</span>`, `<span aria-label="Missing value">—</span>`} {
		if !strings.Contains(html, fragment) {
			t.Fatalf("missing %s in %s", fragment, html)
		}
	}
	if v, e = call("Empty", cols, []any{}); e != nil || !strings.Contains(v.(string), "<tbody></tbody>") {
		t.Fatal(v, e)
	}
	almostMaxCols := make([]any, 32)
	for i := range almostMaxCols {
		almostMaxCols[i] = column(fmt.Sprint(i), "Field", "string")
	}
	tooWide := append(append([]any{}, almostMaxCols...), column("extra", "Extra", "string"))
	many := func(n int, row al.Inputs) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = row
		}
		return out
	}
	for _, tc := range []struct {
		name, caption string
		cols, rows    []any
		code          al.Code
	}{
		{"empty caption", " ", cols, rows, al.Invalid},
		{"caption limit", strings.Repeat("x", 513), cols, rows, al.Limit},
		{"no columns", "ok", []any{}, rows, al.Invalid},
		{"duplicate keys", "ok", []any{column("count", "One", "int64"), column("count", "Two", "int64")}, rows, al.Invalid},
		{"wrong kind", "ok", cols, []any{al.Inputs{"count": "99"}}, al.Invalid},
		{"array not scalar", "ok", cols, []any{al.Inputs{"note": []any{"not scalar"}}}, al.Invalid},
		{"unsupported column kind", "ok", []any{column("count", "Count", "object")}, rows, al.Invalid},
		{"caller attribute impossible", "ok", []any{al.Inputs{"key": "count", "label": "Count", "kind": "int64", "attributes": "class=x"}}, rows, al.Invalid},
		{"label limit", "ok", []any{column("count", strings.Repeat("x", 129), "int64")}, rows, al.Limit},
		{"cell limit", "ok", cols, []any{al.Inputs{"note": strings.Repeat("x", 1025)}}, al.Limit},
		{"control in cell", "ok", cols, []any{al.Inputs{"note": "left\x00right"}}, al.Invalid},
		{"row ceiling", "ok", cols, many(257, al.Inputs{}), al.Limit},
		{"column ceiling", "ok", tooWide, rows, al.Limit},
		{"cell ceiling", "ok", almostMaxCols, many(65, al.Inputs{}), al.Limit},
		{"escaped HTML byte ceiling", "ok", cols, many(100, al.Inputs{"note": strings.Repeat("<", 1024)}), al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if v, e := call(tc.caption, tc.cols, tc.rows); v != nil || !al.Is(e, tc.code) {
				t.Fatalf("value %v error %v want %s", v, e, tc.code)
			}
		})
	}
}
