package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWorkflowShapesFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"html.project_authored_autocomplete_sections", `{"html":"<input autocomplete=\"SECTION-Box shipping postal-code\"><input autocomplete=\"section-box work email\"><select autocomplete=off></select>"}`, `[{"ordinal":1,"tag":"input","section_ordinal":1,"address_mode":"shipping","contact_mode":"","field":"postal-code"},{"ordinal":2,"tag":"input","section_ordinal":1,"address_mode":"","contact_mode":"work","field":"email"},{"ordinal":3,"tag":"select","section_ordinal":null,"address_mode":"","contact_mode":"","field":"off"}]`, `{"html":"<input autocomplete=\"work postal-code\">"}`},
		{"html.audit_authored_aria_ownership", `{"html":"<div id=a aria-owns=\"b missing\"></div><div id=b aria-owns=a></div>"}`, `{"edges":[{"owner_ordinal":4,"target_ordinal":5},{"owner_ordinal":4,"target_ordinal":null},{"owner_ordinal":5,"target_ordinal":4}],"has_explicit_cycle":true}`, `{"html":"<div aria-owns=x></div><div aria-owns=x id=x></div>"}`},
		{"http.audit_saved_preflight_methods_headers", `{"method":"PUT","requested_headers":["X-Count","X-Note"],"allowed_methods":["GET","PUT"],"allowed_headers":["x-count"]}`, `{"method_listed":true,"missing_requested_header_ordinals":[2]}`, `{"method":"PUT","requested_headers":["X-Count","X-Note"],"allowed_methods":["GET","PUT"],"allowed_headers":["*"]}`},
		{"api.project_saved_json_patch_footprint", `{"text":"[{\"op\":\"move\",\"from\":\"/a~1b/x\",\"path\":\"/a~1b/y\"},{\"op\":\"test\",\"path\":\"\",\"value\":null},{\"op\":\"copy\",\"from\":\"/x\",\"path\":\"/z/v\"}]"}`, `[{"ordinal":1,"op":"move","target_depth":2,"source_depth":2,"common_depth":1},{"ordinal":2,"op":"test","target_depth":0,"source_depth":null,"common_depth":null},{"ordinal":3,"op":"copy","target_depth":2,"source_depth":1,"common_depth":0}]`, `{"text":"[{\"op\":\"move\",\"from\":\"/a\",\"path\":\"/a/b\"}]"}`},
		{"openapi.project_saved_schema_composition", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Item\":{\"oneOf\":[true,{\"not\":{\"$ref\":\"#/components/schemas/Other\"}}],\"allOf\":[{\"type\":\"object\"}]}}}}","name":"Item"}`, `[{"ordinal":1,"parent_ordinal":0,"relation":"root","branch_ordinal":0,"shape":"object","ref_present":false},{"ordinal":2,"parent_ordinal":1,"relation":"allOf","branch_ordinal":1,"shape":"object","ref_present":false},{"ordinal":3,"parent_ordinal":1,"relation":"oneOf","branch_ordinal":1,"shape":"true","ref_present":false},{"ordinal":4,"parent_ordinal":1,"relation":"oneOf","branch_ordinal":2,"shape":"object","ref_present":false},{"ordinal":5,"parent_ordinal":4,"relation":"not","branch_ordinal":1,"shape":"object","ref_present":true}]`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Item\":{\"oneOf\":[]}}}}","name":"Item"}`},
		{"xml.project_effective_space_policy", `{"text":"<r xml:space=\"preserve\"><a/><b xml:space=\"default\"><c/></b><d space=\"default\"/></r>"}`, `[{"ordinal":1,"parent_ordinal":0,"mode":"preserve","authored":"preserve"},{"ordinal":2,"parent_ordinal":1,"mode":"preserve","authored":null},{"ordinal":3,"parent_ordinal":1,"mode":"default","authored":"default"},{"ordinal":4,"parent_ordinal":3,"mode":"default","authored":null},{"ordinal":5,"parent_ordinal":1,"mode":"preserve","authored":null}]`, `{"text":"<r xml:space=\"Preserve\"/>"}`},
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
