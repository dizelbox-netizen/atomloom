package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebFieldsFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"http.verify_saved_content_digest", `{"data":"Zml4dHVyZQ==","values":["sha-256=:8W0F7GspJI0sYa2x6SY/eOT3us4blVAUotF4cs/kBk0=:","sha-512=:4lrDhF+MvhKAGi36WonUxV3EeQDztu3Jqe5ZDzwrkxL2ZdADnJOCi3tY8zlQvIF6CVWpxQAKjT4oBWnwh0XKaA==:"]}`, `[{"algorithm":"sha-256","matches":true},{"algorithm":"sha-512","matches":false}]`, `{"data":"Zml4dHVyZQ==","values":["sha-256=:8W0F7GspJI0sYa2x6SY/eOT3us4blVAUotF4cs/kBk0=:","sha-256=:8W0F7GspJI0sYa2x6SY/eOT3us4blVAUotF4cs/kBk0=:"]}`},
		{"api.project_saved_graphql_error_paths", `{"text":"{\"errors\":[{\"message\":\"synthetic\",\"path\":[\"items\",2,\"name\"]},{\"message\":\"fixture\"}]}"}`, `[{"ordinal":1,"path_present":true,"field_segments":2,"index_segments":1},{"ordinal":2,"path_present":false,"field_segments":0,"index_segments":0}]`, `{"text":"{\"errors\":[{\"message\":\"synthetic\",\"path\":[-1]}]}"}`},
		{"api.audit_saved_jsonapi_sparse_fields", `{"text":"{\"data\":[{\"type\":\"book\",\"attributes\":{\"name\":\"A\",\"extra\":0},\"relationships\":{\"author\":{}}},{\"type\":\"other\",\"attributes\":{\"unlisted\":1}}]}","fields":{"book":["name","author"]}}`, `[{"ordinal":1,"fieldset_declared":true,"field_count":3,"outside_fieldset":1},{"ordinal":2,"fieldset_declared":false,"field_count":1,"outside_fieldset":null}]`, `{"text":"{\"data\":[{\"type\":\"book\",\"attributes\":{\"same\":1},\"relationships\":{\"same\":{}}}]}","fields":{"book":[]}}`},
		{"html.project_form_submit_override_presence", `{"html":"<button formaction=\"/fixture\" formnovalidate>One</button><input type=image form=f><button type=button>Skip</button>"}`, `[{"ordinal":1,"tag":"button","type":"submit","overrides":{"form":false,"formaction":true,"formenctype":false,"formmethod":false,"formnovalidate":true,"formtarget":false}},{"ordinal":2,"tag":"input","type":"image","overrides":{"form":true,"formaction":false,"formenctype":false,"formmethod":false,"formnovalidate":false,"formtarget":false}}]`, `{"html":"<button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button><button></button>"}`},
		{"xml.project_xlink_declaration_shapes", `{"text":"<r xmlns:x=\"http://www.w3.org/1999/xlink\"><a x:type=\"simple\" x:href=\"fixture\"/><b x:type=\"arc\" x:from=\"a\" x:to=\"b\"/></r>"}`, `[{"ordinal":2,"type":"simple","present":{"href":true,"role":false,"arcrole":false,"title":false,"label":false,"from":false,"to":false,"show":false,"actuate":false}},{"ordinal":3,"type":"arc","present":{"href":false,"role":false,"arcrole":false,"title":false,"label":false,"from":true,"to":true,"show":false,"actuate":false}}]`, `{"text":"<r xmlns:x=\"http://www.w3.org/1999/xlink\" x:href=\"fixture\"/>"}`},
		{"openapi.project_named_integer_constraints", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Tick\":{\"type\":\"integer\",\"format\":\"int64\",\"minimum\":-5,\"exclusiveMaximum\":9,\"multipleOf\":2}}}}","name":"Tick"}`, `{"minimum":-5,"maximum":null,"exclusive_minimum":null,"exclusive_maximum":9,"multiple_of":2}`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Tick\":{\"type\":\"integer\",\"multipleOf\":0}}}}","name":"Tick"}`},
	} {
		t.Run(x.op, func(t *testing.T) {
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
				t.Fatalf("got %v want %v error %v", got, want, e)
			}
			bad, e := al.Decode([]byte(x.bad))
			if e != nil {
				t.Fatal(e)
			}
			if got, e := c.Invoke(t.Context(), x.op+"@1.0.0", bad.(al.Inputs), al.Limits{}); got != nil || e == nil {
				t.Fatal("whole refusal", got, e)
			}
			ctx, stop := context.WithCancel(t.Context())
			stop()
			if got, e := c.Invoke(ctx, x.op+"@1.0.0", v.(al.Inputs), al.Limits{}); got != nil || !al.Is(e, al.Canceled) {
				t.Fatal("whole cancel", got, e)
			}
		})
	}
}
