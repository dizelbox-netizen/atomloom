package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebAuditWave43Fixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"http.audit_saved_har_timing_total", `{"text":"{\"log\":{\"version\":\"1.2\",\"entries\":[{\"time\":10,\"timings\":{\"blocked\":1,\"dns\":1,\"connect\":2,\"ssl\":1,\"send\":1,\"wait\":3,\"receive\":2}},{\"time\":8,\"timings\":{\"send\":1,\"wait\":2,\"receive\":3}}]}}"}`, `[{"ordinal":1,"sum_without_ssl":10,"total_matches":true,"omitted_phase_count":0,"ssl_within_connect":true},{"ordinal":2,"sum_without_ssl":6,"total_matches":false,"omitted_phase_count":3,"ssl_within_connect":null}]`, `{"text":"{\"log\":{\"version\":\"1.2\",\"entries\":[{\"time\":1,\"timings\":{\"send\":-1,\"wait\":0,\"receive\":1}}]}}"}`},
		{"api.project_saved_graphql_argument_deprecations", `{"text":"{\"kind\":\"OBJECT\",\"fields\":[{\"name\":\"f\",\"args\":[{\"name\":\"old\",\"isDeprecated\":true,\"deprecationReason\":\"sample\"},{\"name\":\"unknown\"}]},{\"name\":\"g\",\"args\":[{\"name\":\"new\",\"isDeprecated\":false,\"deprecationReason\":null}]}]}"}`, `[{"field_ordinal":1,"argument_ordinal":1,"field":"f","argument":"old","deprecated":true,"reason_present":true},{"field_ordinal":1,"argument_ordinal":2,"field":"f","argument":"unknown","deprecated":null,"reason_present":null},{"field_ordinal":2,"argument_ordinal":1,"field":"g","argument":"new","deprecated":false,"reason_present":false}]`, `{"text":"{\"kind\":\"OBJECT\",\"fields\":[{\"name\":\"f\",\"args\":[{\"name\":\"dup\"},{\"name\":\"dup\"}]}]}"}`},
		{"openapi.project_saved_operation_callback_shapes", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/r\":{\"get\":{\"callbacks\":{\"completed\":{\"{$request.body#/callbackUrl}\":{\"post\":{},\"put\":{}}},\"other\":{\"{$request.query.url}\":{\"get\":{}}}}}}}}","method":"GET","path":"/r"}`, `[{"callback_ordinal":1,"expression_ordinal":1,"declared_methods":["POST","PUT"]},{"callback_ordinal":2,"expression_ordinal":1,"declared_methods":["GET"]}]`, `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/r\":{\"get\":{\"callbacks\":{\"bad\":{\"$ref\":\"#/components/callbacks/other\"}}}}}}","method":"GET","path":"/r"}`},
		{"html.project_authored_aria_expanded_bindings", `{"html":"<button aria-expanded=true aria-controls=\"panel missing\"></button><div id=panel></div><p aria-expanded=false></p>"}`, `[{"element_ordinal":4,"expanded":true,"control_target_ordinals":[5,null]},{"element_ordinal":6,"expanded":false,"control_target_ordinals":[]}]`, `{"html":"<button aria-expanded=maybe></button>"}`},
		{"html.project_authored_form_method_profiles", `{"html":"<form></form><form method=POST enctype=\"multipart/form-data\" action=\"/fixture\"></form><form method=get enctype=\"text/plain\"></form>"}`, `[{"ordinal":1,"method":"get","enctype":"application/x-www-form-urlencoded","method_authored":false,"enctype_authored":false,"action_present":false,"nondefault_enctype_without_post":false},{"ordinal":2,"method":"post","enctype":"multipart/form-data","method_authored":true,"enctype_authored":true,"action_present":true,"nondefault_enctype_without_post":false},{"ordinal":3,"method":"get","enctype":"text/plain","method_authored":true,"enctype_authored":true,"action_present":false,"nondefault_enctype_without_post":true}]`, `{"html":"<form method=put></form>"}`},
		{"xml.project_selected_leaf_civil_dates", `{"text":"<r><day> 2024-02-29 </day><other>ignored</other><day>0001-01-01</day></r>","name":{"namespace":"","local":"day"}}`, `[{"element_ordinal":2,"year":2024,"month":2,"day":29},{"element_ordinal":4,"year":1,"month":1,"day":1}]`, `{"text":"<r><day>2023-02-29</day></r>","name":{"namespace":"","local":"day"}}`},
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
