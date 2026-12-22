package webdata

import (
	"context"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestHTMLDocumentAtoms(t *testing.T) {
	r := new(al.Registry)
	if e := registerHTMLDocument(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(op string, in al.Inputs) (any, error) {
		return c.Invoke(context.Background(), "html."+op+"@1.0.0", in, al.Limits{})
	}
	verify := func(t *testing.T, op string, in al.Inputs, want any) {
		t.Helper()
		got, e := call(op, in)
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, %v; want %v", got, e, want)
		}
	}
	fixture := `<!doctype html><html lang="ru"><head><title>  One &amp; two </title>
 <meta name="description" content="First"><meta property="og:title" content="Welcome">
 <meta name="description" content="Second"><meta http-equiv="refresh" content="0;url=https://example.org">
 </head><body><meta name="ignored" content="not in head">
 <h1 id="first">  Hello   <em>world</em><script>secret</script></h1>
 <template><h2>hidden template</h2></template><h3>Next<br>line</h3>
 <table><tr><th>Item</th><th>Value</th></tr>
 <tr><td>A<table><tr><td>Nested</td></tr></table></td><td> 10 </td></tr>
 <tr><td>B</td><td><style>secret</style>20</td></tr></table>
 <table><tr><td> Second </td></tr></table></body></html>`
	verify(t, "document_metadata", al.Inputs{"html": fixture}, al.Inputs{"title": "One & two", "language": "ru", "meta": []any{
		al.Inputs{"kind": "name", "key": "description", "content": "First"},
		al.Inputs{"kind": "property", "key": "og:title", "content": "Welcome"},
		al.Inputs{"kind": "name", "key": "description", "content": "Second"},
	}})
	verify(t, "outline", al.Inputs{"html": fixture}, []any{
		al.Inputs{"level": int64(1), "text": "Hello world", "id": "first"},
		al.Inputs{"level": int64(3), "text": "Next line", "id": ""},
	})
	verify(t, "table_grid", al.Inputs{"html": fixture, "index": int64(0)}, al.Inputs{"headers": []any{"Item", "Value"}, "rows": []any{[]any{"A", "10"}, []any{"B", "20"}}})
	verify(t, "table_grid", al.Inputs{"html": fixture, "index": int64(1)}, al.Inputs{"headers": []any{}, "rows": []any{[]any{"Second"}}})
	verify(t, "outline", al.Inputs{"html": `<h2>un<em>broken</em> word</h2>`}, []any{al.Inputs{"level": int64(2), "text": "unbroken word", "id": ""}})
	verify(t, "table_grid", al.Inputs{"html": `<table><tr><th rowspan="1">Name</th><td colspan="1">3</td></tr></table>`, "index": int64(0)}, al.Inputs{"headers": []any{}, "rows": []any{[]any{"Name", "3"}}})
	for _, tc := range []struct {
		name, op, src string
		index         int64
		code          al.Code
	}{
		{"rowspan", "table_grid", `<table><tr><td rowspan="2">a</td></tr></table>`, 0, al.Invalid},
		{"colspan", "table_grid", `<table><tr><td colspan="2">a</td></tr></table>`, 0, al.Invalid},
		{"invalid span", "table_grid", `<table><tr><td rowspan="">a</td></tr></table>`, 0, al.Invalid},
		{"ragged", "table_grid", `<table><tr><td>a</td><td>b</td></tr><tr><td>a</td></tr></table>`, 0, al.Invalid},
		{"no table", "table_grid", `<h1>not a table</h1>`, 0, al.Invalid},
		{"no rows", "table_grid", `<table></table>`, 0, al.Invalid},
		{"negative index", "table_grid", fixture, -1, al.Invalid},
		{"too many columns", "table_grid", "<table><tr>" + strings.Repeat("<td>a</td>", 129) + "</tr></table>", 0, al.Limit},
		{"too many rows", "table_grid", "<table>" + strings.Repeat("<tr><td>a</td></tr>", 513) + "</table>", 0, al.Limit},
		{"heading field cap", "outline", "<h1>" + strings.Repeat("a", 8193) + "</h1>", 0, al.Limit},
		{"headings count", "outline", strings.Repeat("<h1>x</h1>", 1025), 0, al.Limit},
		{"metadata cap", "document_metadata", "<meta name=x content='" + strings.Repeat("a", 8193) + "'>", 0, al.Limit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := al.Inputs{"html": tc.src}
			if tc.op == "table_grid" {
				in["index"] = tc.index
			}
			got, e := call(tc.op, in)
			if got != nil || !al.Is(e, tc.code) {
				t.Fatalf("%v %v want %s", got, e, tc.code)
			}
		})
	}
}
