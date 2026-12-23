package webdata

import (
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedDeclarationsRegistered(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	api := `{"openapi":"3.1.0","paths":{"/demo":{"parameters":[{"name":"x","in":"query","required":true},{"name":"X-ID","in":"header"}],"post":{"parameters":[{"name":"x","in":"query"},{"name":"y","in":"query","required":true}],"responses":{"default":{},"2XX":{},"201":{}}}}}}`
	req := al.Inputs{"text": api, "method": "POST", "path": "/demo"}
	for _, x := range []struct {
		op   string
		in   al.Inputs
		want any
	}{
		{"html.project_attribute_tokens", al.Inputs{"html": `<i class="a a&#9;b"></i><i class=""></i><i></i>`, "selector": "i", "attribute": "class"}, []any{al.Inputs{"present": true, "tokens": []any{"a", "a", "b"}}, al.Inputs{"present": true, "tokens": []any{}}, al.Inputs{"present": false, "tokens": []any{}}}},
		{"html.extract_embedded_json_object", al.Inputs{"html": `<script id="data" type="application/json">{"n":9223372036854775807,"x":["&amp;",null]}</script><template><script id=data></script></template>`, "id": "data"}, al.Inputs{"n": int64(9223372036854775807), "x": []any{"&amp;", nil}}},
		{"http.decode_content_languages", al.Inputs{"values": []any{"EN-us, zh-Hant", "sr-Latn-RS"}}, []any{"en-us", "zh-hant", "sr-latn-rs"}},
		{"http.decode_common_preferences", al.Inputs{"values": []any{"respond-async, wait=9223372036854775807", "return=minimal"}}, al.Inputs{"respond_async": true, "wait_seconds": int64(9223372036854775807), "return": "minimal"}},
		{"openapi.project_declared_response_statuses", req, []any{al.Inputs{"kind": "exact", "selector": "201"}, al.Inputs{"kind": "range", "selector": "2XX"}, al.Inputs{"kind": "default", "selector": "default"}}},
		{"openapi.project_declared_parameter_requirements", req, []any{al.Inputs{"name": "x-id", "location": "header", "required": false}, al.Inputs{"name": "x", "location": "query", "required": false}, al.Inputs{"name": "y", "location": "query", "required": true}}},
	} {
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", x.in, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, x.want) {
			t.Fatalf("%s got %v want %v err %v", x.op, got, x.want, e)
		}
	}
}
func TestSavedDeclarationsRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{projectSavedAttributeTokens, al.Inputs{"html": "", "selector": "i", "attribute": "src"}, al.Invalid},
		{extractSavedEmbeddedJSONObject, al.Inputs{"html": `<div id=data></div><script id=data type=application/json>{}</script>`, "id": "data"}, al.Conflict},
		{extractSavedEmbeddedJSONObject, al.Inputs{"html": `<script id=data type=application/json>{"hi":"\ud800"}</script>`, "id": "data"}, al.Invalid},
		{decodeSavedContentLanguages, al.Inputs{"values": []any{"en-US,en-us"}}, al.Conflict},
		{decodeSavedCommonPreferences, al.Inputs{"values": []any{"wait=9223372036854775808"}}, al.Invalid},
		{projectDeclaredStatuses, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"get":{"responses":{"20X":{}}}}}}`, "method": "GET", "path": "/"}, al.Invalid},
		{projectDeclaredParameters, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/{x}":{"get":{"parameters":[{"in":"path","name":"x"}]}}}}`, "method": "GET", "path": "/{x}"}, al.Invalid},
	} {
		if got, e := x.fn(t.Context(), x.in); got != nil || !al.Is(e, x.code) {
			t.Fatal("full refusal mismatch", got, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if got, e := x.fn(ctx, x.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel mismatch", got, e)
		}
	}
}
