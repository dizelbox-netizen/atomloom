package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedStructuredNavigationFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want string }{
		{"html.project_jsonld_breadcrumb_paths", `{"html":"<script type=\"application/ld+json\">{\"@type\":\"BreadcrumbList\",\"itemListElement\":[{\"@type\":\"ListItem\",\"position\":2,\"name\":\"Second\"},{\"@type\":\"ListItem\",\"position\":1,\"name\":\"First\",\"item\":\"/first\"}]}</script>"}`, `[{"ordinal":1,"items":[{"position":1,"name":"First","href":"/first"},{"position":2,"name":"Second","href":null}]}]`},
		{"html.project_abbreviation_records", `{"html":"<p><abbr title=\"Portable Network Graphics\">PNG</abbr> and <abbr>XML</abbr></p>"}`, `[{"ordinal":1,"term":"PNG","expansion":"Portable Network Graphics"},{"ordinal":2,"term":"XML","expansion":null}]`},
		{"xml.project_linked_attribute_reference_edges", `{"text":"<r><node id=\"0001\" refs=\"0002 missing 0002\"/><node id=\"0002\" refs=\"0001\"/></r>","element":{"local":"node","namespace":""},"id":{"local":"id","namespace":""},"refs":{"local":"refs","namespace":""}}`, `{"nodes":2,"edges":[{"source_ordinal":1,"reference_ordinal":1,"target_ordinal":2},{"source_ordinal":1,"reference_ordinal":2,"target_ordinal":null},{"source_ordinal":1,"reference_ordinal":3,"target_ordinal":2},{"source_ordinal":2,"reference_ordinal":1,"target_ordinal":1}]}`},
		{"openapi.compile_saved_response_header_rules", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"get\":{\"responses\":{\"200\":{\"headers\":{\"X-Count\":{\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}},\"X-Label\":{\"schema\":{\"type\":\"string\"}}}}}}}}}","method":"GET","path":"/a","status_selector":"200"}`, `[{"name":"x-count","required":true,"kind":"int64"},{"name":"x-label","required":false,"kind":"string"}]`},
		{"http.audit_saved_response_status_sequence", `{"statuses":[100,103,204]}`, `{"informational_count":2,"terminal_status":204,"protocol_switch":false,"terminal_observed":true}`},
		{"http.project_saved_forwarded_shape", `{"values":["for=fictional;proto=https,host=\"example.invalid:8443\";by=marker"]}`, `[{"for":true,"proto":true,"host":false,"by":false},{"for":false,"proto":false,"host":true,"by":true}]`},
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
func TestSavedStructuredNavigationRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{projectSavedBreadcrumbs, al.Inputs{"html": `<script type="application/ld+json">{"@type":"BreadcrumbList","itemListElement":[{"@type":"ListItem","position":2,"name":"missing first"}]}</script>`}, al.Invalid},
		{projectSavedAbbreviations, al.Inputs{"html": "<abbr>\x00</abbr>"}, al.Invalid},
		{projectSavedXMLReferenceEdges, al.Inputs{"text": `<r><n id="x"/><n id="x"/></r>`, "element": al.Inputs{"local": "n", "namespace": ""}, "id": al.Inputs{"local": "id", "namespace": ""}, "refs": al.Inputs{"local": "refs", "namespace": ""}}, al.Conflict},
		{compileSavedHeaderRules, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"get":{"responses":{"200":{"headers":{"Bad":{"schema":{"type":"array"}}}}}}}}}`, "method": "GET", "path": "/", "status_selector": "200"}, al.Invalid},
		{auditSavedStatusSequence, al.Inputs{"statuses": []any{int64(101), int64(200)}}, al.Invalid},
		{projectSavedForwardedShapes, al.Inputs{"values": []any{"for=a;FOR=b"}}, al.Conflict},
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
