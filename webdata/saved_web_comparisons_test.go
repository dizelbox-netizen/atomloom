package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebComparisonFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want string }{
		{"http.decode_saved_priority_metadata", `{"values":["u=0","i=?0"]}`, `{"urgency":0,"incremental":false}`},
		{"http.compare_saved_vary_dimensions", `{"dimensions":["X-One","X-Two","X-Three","X-Four"],"before":{"X-One":["v"],"X-Two":[],"X-Three":["x","y"]},"after":{"x-one":["v"],"x-three":["y","x"]}}`, `{"same_present":1,"different_present":1,"one_absent":1,"both_absent":1,"equivalent":false}`},
		{"html.project_form_scalar_constraints", `{"html":"<form id=\"demo\"><input type=number min=\"-10\" max=\"20\" step=\"2\" value=\"ignored\"><input type=range step=any><input type=hidden value=\"ignored\"></form>","form_id":"demo"}`, `[{"ordinal":1,"kind":"number","min":-10,"max":20,"step":2,"step_any":false},{"ordinal":2,"kind":"range","min":null,"max":null,"step":null,"step_any":true}]`},
		{"html.project_authored_labelledby_text", `{"html":"<span id=\"one\">First</span><b id=\"two\">Second</b><div id=\"target\" aria-labelledby=\"two one\"></div>","id":"target"}`, `[{"ordinal":1,"text":"Second"},{"ordinal":2,"text":"First"}]`},
		{"xml.project_inherited_language_records", `{"text":"<r xml:lang=\"en\"><v/><a xml:lang=\"\"><v/></a><v xml:lang=\"es\"/></r>","target":{"namespace":"","local":"v"}}`, `[{"element_ordinal":2,"language":"en","source_ordinal":1},{"element_ordinal":4,"language":null,"source_ordinal":3},{"element_ordinal":5,"language":"es","source_ordinal":5}]`},
		{"openapi.audit_saved_response_media_profile", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"get\":{\"responses\":{\"2XX\":{\"content\":{\"application/json\":{}}},\"204\":{}}}}}}","method":"GET","path":"/a","status":201,"content_type":["Application/JSON;charset=UTF-8"],"body_present":true}`, `{"selector":"2XX","basis":"range","body_present":true,"declared_content":true,"media_matches":true,"consistent":true}`},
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
func TestSavedWebComparisonRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{decodeSavedPriority, al.Inputs{"values": []any{"i=?0, i"}}, al.Conflict},
		{compareSavedVaryDimensions, al.Inputs{"dimensions": []any{"X-Allowed"}, "before": al.Inputs{"X-Undeclared": []any{"private"}}, "after": al.Inputs{}}, al.Invalid},
		{projectSavedScalarConstraints, al.Inputs{"html": `<form id="f"><input type=number step="0"></form>`, "form_id": "f"}, al.Invalid},
		{projectSavedLabelledby, al.Inputs{"html": `<p id="x" aria-labelledby="x">self</p>`, "id": "x"}, al.Invalid},
		{projectSavedLanguageInheritance, al.Inputs{"text": "<p:x/>", "target": al.Inputs{"namespace": "", "local": "x"}}, al.Invalid},
		{auditSavedResponseMediaProfile, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/a":{"get":{"responses":{"2XX":{"content":{"application/json":{}}},"204":{}}}}}}`, "method": "GET", "path": "/a", "status": int64(201), "body_present": true, "content_type": []any{"text/plain", "text/plain"}}, al.Invalid},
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
