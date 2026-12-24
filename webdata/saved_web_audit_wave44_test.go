package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebAuditWave44Fixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"http.audit_saved_http2_header_order", `{"text":"{\"headers\":[{\"name\":\":method\",\"value\":\"GET\"},{\"name\":\"accept\",\"value\":\"application/json\"},{\"name\":\":path\",\"value\":\"/fixture\"},{\"name\":\":METHOD\",\"value\":\"GET\"},{\"name\":\":status\",\"value\":\"200\"},{\"name\":\":unknown\",\"value\":\"x\"}]}"}`, `{"pseudo_count":5,"regular_count":1,"pseudo_after_regular_ordinals":[3,4,5,6],"duplicate_pseudo_ordinals":[4],"uppercase_name_ordinals":[4],"unknown_pseudo_ordinals":[6],"mixed_request_response_pseudo":true}`, `{"text":"{\"headers\":[{\"name\":\"bad name\",\"value\":\"x\"}]}"}`},
		{"api.project_saved_graphql_interface_edges", `{"text":"{\"kind\":\"OBJECT\",\"name\":\"Book\",\"interfaces\":[{\"name\":\"Node\",\"kind\":\"INTERFACE\"},{\"name\":\"CatalogItem\"}]}"}`, `[{"ordinal":1,"implementer":"Book","interface":"Node","kind_declared":true},{"ordinal":2,"implementer":"Book","interface":"CatalogItem","kind_declared":false}]`, `{"text":"{\"kind\":\"OBJECT\",\"name\":\"Book\",\"interfaces\":[{\"name\":\"Node\"},{\"name\":\"Node\"}]}"}`},
		{"api.project_saved_jsonapi_error_sources", `{"text":"{\"errors\":[{\"status\":\"422\",\"code\":\"fixture\",\"source\":{\"pointer\":\"/data/attributes/a~1b\"}},{\"source\":{\"parameter\":\"page\",\"header\":\"Accept\"}},{\"status\":\"503\"},{\"source\":{\"pointer\":\"\"}}]}"}`, `[{"ordinal":1,"status":422,"code_present":true,"source_present":true,"pointer_token_count":3,"parameter_present":false,"header_present":false},{"ordinal":2,"status":null,"code_present":false,"source_present":true,"pointer_token_count":null,"parameter_present":true,"header_present":true},{"ordinal":3,"status":503,"code_present":false,"source_present":false,"pointer_token_count":null,"parameter_present":false,"header_present":false},{"ordinal":4,"status":null,"code_present":false,"source_present":true,"pointer_token_count":0,"parameter_present":false,"header_present":false}]`, `{"text":"{\"errors\":[{\"source\":{\"pointer\":\"/a~2b\"}}]}"}`},
		{"openapi.project_named_string_constraints", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Name\":{\"type\":\"string\",\"minLength\":2,\"maxLength\":30,\"pattern\":\"^[A-Z]\",\"format\":\"fixture\"}}}}","name":"Name"}`, `{"min_length":2,"max_length":30,"pattern_declared":true,"format_declared":true}`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Name\":{\"type\":\"string\",\"minLength\":5,\"maxLength\":2}}}}","name":"Name"}`},
		{"html.project_authored_aria_disabled_states", `{"html":"<button aria-disabled=true disabled></button><a aria-disabled=false></a><input disabled><div disabled></div>"}`, `[{"element_ordinal":4,"aria_disabled":true,"disabled_attribute":true,"native_tag_supports_disabled":true},{"element_ordinal":5,"aria_disabled":false,"disabled_attribute":false,"native_tag_supports_disabled":false},{"element_ordinal":6,"aria_disabled":null,"disabled_attribute":true,"native_tag_supports_disabled":true},{"element_ordinal":7,"aria_disabled":null,"disabled_attribute":true,"native_tag_supports_disabled":false}]`, `{"html":"<button aria-disabled=maybe></button>"}`},
		{"xml.project_selected_leaf_booleans", `{"text":"<r><flag> true </flag><other>yes</other><flag>0</flag><flag>1</flag><flag>false</flag></r>","name":{"namespace":"","local":"flag"}}`, `[{"element_ordinal":2,"value":true},{"element_ordinal":4,"value":false},{"element_ordinal":5,"value":true},{"element_ordinal":6,"value":false}]`, `{"text":"<r><flag>yes</flag></r>","name":{"namespace":"","local":"flag"}}`},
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
				t.Fatalf("got %v want %v err %v", got, want, e)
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
