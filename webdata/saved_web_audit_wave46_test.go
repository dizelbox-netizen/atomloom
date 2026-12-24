package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebAuditWave46Fixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"http.audit_saved_cors_exposed_header_coverage", `{"text":"{\"headers\":[{\"name\":\"Access-Control-Expose-Headers\",\"value\":\"X-Trace, Content-Type, Set-Cookie, *, x-trace\"},{\"name\":\"X-Trace\",\"value\":\"fixture\"},{\"name\":\"Content-Type\",\"value\":\"text/plain\"}]}"}`, `[{"ordinal":1,"token":"x-trace","wildcard_literal":false,"field_occurrences":1,"repeated_token":false,"cors_safelisted_name":false,"forbidden_response_name":false},{"ordinal":2,"token":"content-type","wildcard_literal":false,"field_occurrences":1,"repeated_token":false,"cors_safelisted_name":true,"forbidden_response_name":false},{"ordinal":3,"token":"set-cookie","wildcard_literal":false,"field_occurrences":0,"repeated_token":false,"cors_safelisted_name":false,"forbidden_response_name":true},{"ordinal":4,"token":"*","wildcard_literal":true,"field_occurrences":null,"repeated_token":false,"cors_safelisted_name":false,"forbidden_response_name":false},{"ordinal":5,"token":"x-trace","wildcard_literal":false,"field_occurrences":1,"repeated_token":true,"cors_safelisted_name":false,"forbidden_response_name":false}]`, `{"text":"{\"headers\":[{\"name\":\"Access-Control-Expose-Headers\",\"value\":\"x,,bad\"}]}"}`},
		{"api.project_saved_graphql_error_extension_codes", `{"text":"{\"errors\":[{\"extensions\":{\"code\":\"FIXTURE\"}},{},{\"extensions\":{}},{\"extensions\":{\"code\":\"FIXTURE\"}}]}"}`, `[{"ordinal":1,"extensions_present":true,"code":"FIXTURE","code_occurrence":1},{"ordinal":2,"extensions_present":false,"code":null,"code_occurrence":0},{"ordinal":3,"extensions_present":true,"code":null,"code_occurrence":0},{"ordinal":4,"extensions_present":true,"code":"FIXTURE","code_occurrence":2}]`, `{"text":"{\"errors\":[{\"extensions\":{\"code\":123}}]}"}`},
		{"api.audit_saved_jsonapi_member_collisions", `{"text":"{\"data\":{\"type\":\"book\",\"id\":\"fixture\",\"attributes\":{\"title\":\"abc\",\"id\":null,\"author\":\"x\"},\"relationships\":{\"author\":{\"data\":null},\"type\":{},\"other\":{}}}}"}`, `[{"member":"author","attribute":true,"relationship":true,"reserved_type_or_id":false},{"member":"id","attribute":true,"relationship":false,"reserved_type_or_id":true},{"member":"type","attribute":false,"relationship":true,"reserved_type_or_id":true}]`, `{"text":"{\"data\":{\"attributes\":[]}}"}`},
		{"openapi.audit_named_required_property_declarations", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Book\":{\"type\":\"object\",\"required\":[\"title\",\"other\"],\"properties\":{\"title\":{\"type\":\"string\"},\"extra\":{\"type\":\"boolean\"}}}}}}","name":"Book"}`, `[{"ordinal":1,"member":"title","locally_declared":true},{"ordinal":2,"member":"other","locally_declared":false}]`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Book\":{\"type\":\"object\",\"required\":[\"title\",\"title\"]}}}}","name":"Book"}`},
		{"html.audit_authored_accesskey_conflicts", `{"html":"<button accesskey='A x'></button><a accesskey='a'></a><input accesskey='X z'>"}`, `[{"key":"a","element_ordinals":[4,5],"element_count":2},{"key":"x","element_ordinals":[4,6],"element_count":2}]`, `{"html":"<button accesskey='two'></button>"}`},
		{"xml.audit_selected_leaf_text_uniqueness", `{"text":"<r><key>x</key><other>ignore</other><key> x</key><key>x</key><key/><key/></r>","name":{"namespace":"","local":"key"}}`, `[{"element_ordinal":2,"first_element_ordinal":2,"occurrence":1},{"element_ordinal":4,"first_element_ordinal":4,"occurrence":1},{"element_ordinal":5,"first_element_ordinal":2,"occurrence":2},{"element_ordinal":6,"first_element_ordinal":6,"occurrence":1},{"element_ordinal":7,"first_element_ordinal":6,"occurrence":2}]`, `{"text":"<r><key><nested/></key></r>","name":{"namespace":"","local":"key"}}`},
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
