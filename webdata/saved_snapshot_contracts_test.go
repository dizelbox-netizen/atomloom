package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedSnapshotContractFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want string }{
		{"html.project_heading_link_sections", `{"html":"<a href=\"/pre\">Outside</a><h2>First</h2><p><a href=\"#id\">Label A</a></p><h3>Second</h3>"}`, `[{"ordinal":1,"level":2,"heading":"First","links":[{"href":"#id","label":"Label A"}]},{"ordinal":2,"level":3,"heading":"Second","links":[]}]`},
		{"xml.compare_keyed_attribute_observations", `{"before":"<r><i id=\"1\"/><i id=\"2\" v=\"\"/><i id=\"3\" v=\"x\"/><i id=\"4\" v=\"z\"/><i id=\"5\"/></r>","after":"<r><i id=\"1\" v=\"\"/><i id=\"2\"/><i id=\"3\" v=\"y\"/><i id=\"4\" v=\"z\"/><i id=\"6\"/></r>","element":{"local":"i","namespace":""},"key":{"local":"id","namespace":""},"attribute":{"local":"v","namespace":""}}`, `{"before_only":1,"after_only":1,"same_value":1,"changed_value":1,"attribute_appeared":1,"attribute_disappeared":1,"attribute_absent_both":0}`},
		{"openapi.compare_scalar_query_contracts", `{"before":[{"name":"id","kind":"int64","required":true}],"after":[{"name":"id","kind":"int64","required":false},{"name":"flag","kind":"bool","required":false}]}`, `{"before_in_after":true,"after_in_before":false}`},
		{"http.decode_saved_origin_request_line", `{"line":"GET /p%2Fq?x=hello+world HTTP/1.1"}`, `{"method":"GET","path":"/p%2Fq","query":"x=hello+world","has_query":true,"version":"HTTP/1.1"}`},
		{"http.decode_saved_header_occurrences", `{"text":"X-Test: value\r\nOther: a:b\r\nx-test: distinct\r\n\r\n"}`, `[{"name":"x-test","occurrences":2},{"name":"other","occurrences":1}]`},
		{"openapi.project_response_header_matrix", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"get\":{\"responses\":{\"200\":{\"headers\":{\"X-Trace\":{},\"X-Required\":{\"required\":true}}},\"204\":{},\"default\":{}}}}}}","method":"GET","path":"/a"}`, `[{"selector":"200","headers":[{"name":"x-required","required":true},{"name":"x-trace","required":false}]},{"selector":"204","headers":[]},{"selector":"default","headers":[]}]`},
	} {
		v, e := al.Decode([]byte(x.in))
		if e != nil {
			t.Fatal(e)
		}
		want, e := al.Decode([]byte(x.want))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", v.(al.Inputs), al.Limits{})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s got %v want %v err %v", x.op, got, want, e)
		}
	}
}
func TestSavedSnapshotContractRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{projectSavedHeadingLinks, al.Inputs{"html": "<h1>\x00</h1>"}, al.Invalid},
		{compareSavedXMLAttributes, al.Inputs{"before": `<r><i id="x"/><i id="x"/></r>`, "after": "<r/>", "element": al.Inputs{"local": "i", "namespace": ""}, "key": al.Inputs{"local": "id", "namespace": ""}, "attribute": al.Inputs{"local": "v", "namespace": ""}}, al.Conflict},
		{compareSavedQueryContracts, al.Inputs{"before": []any{al.Inputs{"name": "x", "kind": "float", "required": false}}, "after": []any{}}, al.Invalid},
		{decodeSavedOriginLine, al.Inputs{"line": "GET //example.invalid/a HTTP/1.1"}, al.Invalid},
		{decodeSavedHeaderOccurrences, al.Inputs{"text": "X-A: value\r\n folded\r\n\r\n"}, al.Invalid},
		{projectSavedResponseHeaderMatrix, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"get":{"responses":{"200":{"headers":{"Foo":{},"FOO":{}}}}}}}}`, "method": "GET", "path": "/"}, al.Conflict},
	} {
		if v, e := x.fn(t.Context(), x.in); v != nil || !al.Is(e, x.code) {
			t.Fatal("whole refusal", v, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if v, e := x.fn(ctx, x.in); v != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel", v, e)
		}
	}
}
