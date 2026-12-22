package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestStructuredFields(t *testing.T) {
	var r al.Registry
	if e := Register(&r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	call := func(atom string, in al.Inputs) any {
		t.Helper()
		out, e := c.Invoke(context.Background(), atom+"@1.0.0", in, al.Limits{})
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	scripts := call("html.inline_script_text", al.Inputs{"type": "application/ld+json", "html": `<script type="application/ld+json">{bad}</script><script type="application/ld+json"> {"@type":"Product","data":{"a/b":-49.3333333333333333,"images":["x",null,"y"]}} </script><script type="application/ld+json" src="https://example.test">{"@type":"Product"}</script>`})
	selected := call("records.where_json_string_equals", al.Inputs{"rows": scripts, "raw_field": "text", "pointer": "/@type", "equals": "Product"}).([]any)
	if len(selected) != 1 {
		t.Fatal(selected)
	}
	source := selected[0].(al.Inputs)["text"]
	got := call("json.read_scalar_text", al.Inputs{"text": source, "pointer": "/data/a~1b", "kind": "number_or_string", "fallback": ""})
	if got != "-49.3333333333333333" {
		t.Fatal(got)
	}
	got = call("json.read_string_array", al.Inputs{"text": source, "pointer": "/data/images"})
	if !reflect.DeepEqual(got, []any{"x", "y"}) {
		t.Fatal(got)
	}
	got = call("url.filter_https_paths", al.Inputs{"items": []any{"https://example.test/custom/x", "https://example.test/custom/x?q=1", "http://example.test/custom/x", "https://u@example.test/custom/x", "https://example.test.evil/custom/x"}, "host": "example.test", "path_prefix": "/custom/", "max_bytes": int64(100)})
	if !reflect.DeepEqual(got, []any{"https://example.test/custom/x"}) {
		t.Fatal(got)
	}
}
