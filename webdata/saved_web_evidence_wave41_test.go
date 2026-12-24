package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebEvidenceWave41Fixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"api.audit_saved_graphql_error_data_paths", `{"text":"{\"data\":{\"items\":[{\"name\":null},null,{}]},\"errors\":[{\"message\":\"synthetic\",\"path\":[\"items\",0,\"name\"]},{\"message\":\"synthetic\",\"path\":[\"items\",1,\"name\"]},{\"message\":\"synthetic\",\"path\":[\"items\",2,\"name\"]},{\"message\":\"synthetic\",\"path\":[\"items\",\"bad\"]},{\"message\":\"no path\"}]}"}`, `[{"ordinal":1,"state":"resolved_null","matched_segments":3},{"ordinal":2,"state":"null_ancestor","matched_segments":2},{"ordinal":3,"state":"missing","matched_segments":2},{"ordinal":4,"state":"container_mismatch","matched_segments":1},{"ordinal":5,"state":"path_absent","matched_segments":0}]`, `{"text":"{\"data\":null,\"errors\":[{\"message\":\"synthetic\",\"path\":[-1]}]}"}`},
		{"api.project_saved_graphql_field_type_inventory", `{"text":"{\"kind\":\"OBJECT\",\"fields\":[{\"name\":\"one\",\"type\":{\"kind\":\"NON_NULL\",\"name\":null,\"ofType\":{\"kind\":\"LIST\",\"name\":null,\"ofType\":{\"kind\":\"SCALAR\",\"name\":\"Int\",\"ofType\":null}}}},{\"name\":\"two\",\"type\":{\"kind\":\"OBJECT\",\"name\":\"Node\",\"ofType\":null}}]}"}`, `[{"ordinal":1,"field":"one","wrappers":["NON_NULL","LIST"],"terminal_kind":"SCALAR","terminal_name":"Int"},{"ordinal":2,"field":"two","wrappers":[],"terminal_kind":"OBJECT","terminal_name":"Node"}]`, `{"text":"{\"kind\":\"OBJECT\",\"fields\":[{\"name\":\"bad\",\"type\":{\"kind\":\"INPUT_OBJECT\",\"name\":\"Wrong\",\"ofType\":null}}]}"}`},
		{"html.project_authored_aria_live_regions", `{"html":"<div aria-live=polite aria-atomic=true aria-relevant=\"additions text\"></div><p aria-live=off aria-busy=false></p>"}`, `[{"element_ordinal":4,"live":"polite","atomic":true,"busy":null,"relevant":["additions","text"]},{"element_ordinal":5,"live":"off","atomic":null,"busy":false,"relevant":null}]`, `{"html":"<div aria-live=polite aria-relevant=\"all text\"></div>"}`},
		{"openapi.project_named_object_cardinality", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Row\":{\"type\":\"object\",\"minProperties\":2,\"maxProperties\":9}}}}","name":"Row"}`, `{"min_properties":2,"max_properties":9}`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Row\":{\"type\":\"object\",\"minProperties\":9,\"maxProperties\":2}}}}","name":"Row"}`},
		{"http.compare_saved_content_disposition_metadata", `{"before":["attachment; filename=\"note.txt\""],"after":["inline; filename*=UTF-8''note.txt"]}`, `{"same_disposition":false,"before_name_present":true,"after_name_present":true,"same_filename":true,"same_filename_source":false}`, `{"before":["attachment; filename=a; filename=b"],"after":["inline"]}`},
		{"xml.project_selected_leaf_decimal_parts", `{"text":"<r><p>-0.0030</p><p>12.00</p><p>0</p><p>123456789012345678901234567890.1</p></r>","name":{"namespace":"","local":"p"}}`, `[{"element_ordinal":2,"coefficient":"-30","scale":4},{"element_ordinal":3,"coefficient":"1200","scale":2},{"element_ordinal":4,"coefficient":"0","scale":0},{"element_ordinal":5,"coefficient":"1234567890123456789012345678901","scale":1}]`, `{"text":"<r><p>1e2</p></r>","name":{"namespace":"","local":"p"}}`},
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
