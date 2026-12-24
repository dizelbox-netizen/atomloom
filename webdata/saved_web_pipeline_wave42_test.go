package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebPipelineWave42Fixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"api.compare_saved_jsonapi_resource_identities", `{"before":"{\"data\":[{\"type\":\"book\",\"id\":\"1\"},{\"type\":\"person\",\"id\":\"1\"}]}","after":"{\"data\":[{\"type\":\"person\",\"id\":\"1\"},{\"type\":\"book\",\"id\":\"2\"}]}"}`, `{"shared":[{"before_ordinal":2,"after_ordinal":1}],"before_only":[1],"after_only":[2]}`, `{"before":"{\"data\":[{\"type\":\"book\",\"id\":\"1\"},{\"type\":\"book\",\"id\":\"1\"}]}","after":"{\"data\":[]}"}`},
		{"api.audit_saved_graphql_fragment_type_coverage", `{"possible":["A","B","C"],"covered":["C","Other","A"]}`, `{"covered_count":2,"missing_possible_ordinals":[2],"unlisted_covered_ordinals":[2]}`, `{"possible":["A","A"],"covered":[]}`},
		{"html.project_authored_media_source_profiles", `{"html":"<video src=\"fixture\"><source src=\"one\" type=\"video/webm\"><source src=\"two\" media=\"screen\"></video><audio><source type=\"audio/ogg\"></audio>"}`, `[{"ordinal":1,"tag":"video","direct_src_present":true,"sources":[{"ordinal":1,"src_present":true,"media_present":false,"type_present":true},{"ordinal":2,"src_present":true,"media_present":true,"type_present":false}]},{"ordinal":2,"tag":"audio","direct_src_present":false,"sources":[{"ordinal":1,"src_present":false,"media_present":false,"type_present":true}]}]`, `{"html":"<video><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source><source></video>"}`},
		{"html.project_authored_role_token_inventory", `{"html":"<div role=\"Article region\"></div><p role=\"note\"></p>"}`, `[{"element_ordinal":4,"tag":"div","roles":["article","region"]},{"element_ordinal":5,"tag":"p","roles":["note"]}]`, `{"html":"<div role=\"button BUTTON\"></div>"}`},
		{"openapi.project_saved_array_parameter_profiles", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/r\":{\"parameters\":[{\"name\":\"ids\",\"in\":\"query\",\"schema\":{\"type\":\"array\",\"items\":{\"type\":\"integer\"}}},{\"name\":\"tags\",\"in\":\"header\",\"schema\":{\"type\":\"array\",\"items\":{\"type\":\"string\"}}}],\"get\":{\"parameters\":[{\"name\":\"ids\",\"in\":\"query\",\"schema\":{\"type\":\"array\",\"items\":{\"type\":\"integer\"}},\"style\":\"pipeDelimited\",\"explode\":false}]}}}}","method":"GET","path":"/r"}`, `[{"name":"ids","in":"query","item_type":"integer","style":"pipeDelimited","explode":false},{"name":"tags","in":"header","item_type":"string","style":"simple","explode":false}]`, `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/r\":{\"parameters\":[{\"name\":\"bad\",\"in\":\"query\",\"schema\":{\"type\":\"array\",\"items\":{\"type\":\"object\"}}}],\"get\":{\"parameters\":[]}}}}","method":"GET","path":"/r"}`},
		{"xml.audit_selected_child_attribute_uniqueness", `{"text":"<r><g><i key=\"a\"/><other/><i key=\"a\"/><i/><i key=\"\"/></g><g><i key=\"a\"/></g></r>","parent":{"namespace":"","local":"g"},"child":{"namespace":"","local":"i"},"attribute":{"namespace":"","local":"key"}}`, `[{"element_ordinal":2,"selected_children":4,"missing_ordinals":[3],"duplicates":[{"first_child_ordinal":1,"duplicate_child_ordinal":2}]},{"element_ordinal":8,"selected_children":1,"missing_ordinals":[],"duplicates":[]}]`, `{"text":"<r/>","parent":{"namespace":"","local":""},"child":{"namespace":"","local":"i"},"attribute":{"namespace":"","local":"key"}}`},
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
