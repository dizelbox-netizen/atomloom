package std

import (
	"context"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestXMLExportRecords(t *testing.T) {
	c := al.Compiler{Atoms: Registry().Snapshot()}
	call := func(changes al.Inputs) (any, error) {
		in := al.Inputs{"root": "data", "row": "entry", "columns": []any{"value"}, "schema": al.Inputs{"value": "string"}, "rows": []any{al.Inputs{"value": "a&<>\"'\r\n\t🚦"}}}
		for k, v := range changes {
			in[k] = v
		}
		return c.Invoke(context.Background(), "xml.export_records@1.0.0", in, al.Limits{})
	}
	v, e := call(nil)
	if e != nil || v != "<data><entry><value>a&amp;&lt;&gt;&#34;&#39;&#xD;&#xA;&#x9;🚦</value></entry></data>" {
		t.Fatal(v, e)
	}
	v, e = call(al.Inputs{"rows": []any{}})
	if e != nil || v != "<data></data>" {
		t.Fatal(v, e)
	}
	for _, tc := range []al.Inputs{
		{"root": "xmlThing"}, {"row": "x:y"}, {"root": "8root"}, {"row": "a b"}, {"root": "киров"},
		{"columns": []any{"value", "value"}, "schema": al.Inputs{"value": "string", "other": "string"}},
		{"schema": al.Inputs{"value": "object"}},
		{"rows": []any{al.Inputs{"unknown": "x"}}},
		{"rows": []any{al.Inputs{"value": nil}}},
		{"rows": []any{al.Inputs{"value": "test\x00"}}},
		{"rows": []any{al.Inputs{"value": "\ufffe"}}},
	} {
		if v, e := call(tc); v != nil || !al.Is(e, al.Invalid) {
			t.Fatal(v, e)
		}
	}
	many := make([]any, 20)
	for i := range many {
		many[i] = al.Inputs{"value": strings.Repeat("&", 8192)}
	}
	if v, e := call(al.Inputs{"rows": many}); v != nil || !al.Is(e, al.Limit) {
		t.Fatal(v, e)
	}
}
