package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebClosuresFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"api.audit_saved_jsonapi_relationships", `{"text":"{\"data\":{\"type\":\"book\",\"id\":\"fixture-book\",\"relationships\":{\"author\":{\"data\":{\"type\":\"person\",\"id\":\"fixture-author\"}},\"unknown\":{\"data\":[{\"type\":\"person\",\"id\":\"fixture-outside\"}]},\"related\":{\"links\":{}}}},\"included\":[{\"type\":\"person\",\"id\":\"fixture-author\"}]}"}`, `{"primary_count":1,"included_count":1,"edges":[{"source_ordinal":1,"relationship_ordinal":1,"link_ordinal":1,"target_ordinal":2},{"source_ordinal":1,"relationship_ordinal":3,"link_ordinal":1,"target_ordinal":null}],"unresolved_links":1,"relationships_without_data":1}`, `{"text":"{\"data\":{\"type\":\"book\",\"id\":\"fixture-book\"},\"included\":[{\"type\":\"book\",\"id\":\"fixture-book\"}]}"}`},
		{"http.compare_saved_early_hint_preloads", `{"hints":[{"target":"/style?v=demo","relation":"preload","as":"style"},{"target":"/module","relation":"modulepreload","as":""}],"final":[{"target":"/extra","relation":"preload","as":"font"},{"target":"/style?v=demo","relation":"preload","as":"style"}]}`, `{"matched":[{"hint_ordinal":1,"final_ordinal":2}],"hint_only_ordinals":[2],"final_only_ordinals":[1]}`, `{"hints":[{"target":"/style?v=demo","relation":"preload","as":"style"},{"target":"/style?v=demo","relation":"preload","as":"style"}],"final":[]}`},
		{"openapi.project_saved_dependent_required_edges", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Reading\":{\"type\":\"object\",\"dependentRequired\":{\"label\":[\"unit\",\"reading\"],\"country\":[\"region\"],\"empty\":[]}}}}}","name":"Reading"}`, `[{"property":"country","requires":"region"},{"property":"label","requires":"unit"},{"property":"label","requires":"reading"}]`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Reading\":{\"type\":\"object\",\"dependentRequired\":{\"a\":[\"b\",\"b\"]}}}}}","name":"Reading"}`},
		{"html.project_control_form_owners", `{"html":"<form id=f><input><button form=q>go</button></form><select form=f></select><div id=q></div><output form=missing></output>"}`, `[{"control_ordinal":5,"tag":"input","basis":"ancestor","form_ordinal":4},{"control_ordinal":6,"tag":"button","basis":"explicit_nonform","form_ordinal":null},{"control_ordinal":7,"tag":"select","basis":"explicit","form_ordinal":4},{"control_ordinal":9,"tag":"output","basis":"explicit_missing","form_ordinal":null}]`, `{"html":"<form id=f></form><div id=f></div><input form=f>"}`},
		{"html.project_authored_shadow_slot_inventory", `{"html":"<div id=host><template shadowrootmode=open><slot name=badge>Fallback</slot><slot></slot></template><span slot=badge>badge</span><p>main</p><span slot=missing>unmatched</span></div>","host_id":"host"}`, `{"authored_mode":"open","slots":[{"ordinal":1,"default":false,"has_authored_fallback":true,"matched_child_ordinals":[1]},{"ordinal":2,"default":true,"has_authored_fallback":false,"matched_child_ordinals":[2]}],"unmatched_child_ordinals":[3]}`, `{"html":"<div id=host><template shadowrootmode=open><slot></slot><slot></slot></template></div>","host_id":"host"}`},
		{"xml.audit_xsi_nil_content", `{"text":"<r xmlns:i=\"http://www.w3.org/2001/XMLSchema-instance\"><a i:nil=\"true\"/><b i:nil=\"1\"> </b><c i:nil=\"0\"><d/></c><e nil=\"true\"/></r>"}`, `[{"ordinal":2,"nil":true,"direct_characters":false,"element_children":0,"nil_conflict":false},{"ordinal":3,"nil":true,"direct_characters":true,"element_children":0,"nil_conflict":true},{"ordinal":4,"nil":false,"direct_characters":false,"element_children":1,"nil_conflict":false}]`, `{"text":"<r xmlns:i=\"http://www.w3.org/2001/XMLSchema-instance\" i:nil=\"yes\"/>"}`},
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
