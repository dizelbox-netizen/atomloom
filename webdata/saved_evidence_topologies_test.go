package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedEvidenceTopologiesFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"api.audit_saved_offset_pages", `{"pages":[{"offset":6,"observed_count":2},{"offset":0,"observed_count":3},{"offset":2,"observed_count":2},{"offset":9,"observed_count":0}],"total":10}`, `{"covered_slots":6,"empty_pages":1,"overlapping_pages":1,"gaps":[{"start":4,"end_exclusive":6},{"start":8,"end_exclusive":10}]}`, `{"pages":[{"offset":1,"observed_count":2},{"offset":1,"observed_count":0}],"total":10}`},
		{"http.audit_saved_content_decode_stages", `{"codings":["gzip","br"],"stages":[{"coding":"BR","input_bytes":30,"output_bytes":20},{"coding":"br","input_bytes":19,"output_bytes":100}],"wire_bytes":30,"body_bytes":101}`, `{"stages":[{"ordinal":1,"coding_matches":true,"input_bytes_match":true},{"ordinal":2,"coding_matches":false,"input_bytes_match":false}],"final_bytes_match":false}`, `{"codings":["gzip","br"],"stages":[{"coding":"BR","input_bytes":30,"output_bytes":20}],"wire_bytes":30,"body_bytes":101}`},
		{"html.project_authored_popover_bindings", `{"html":"<button popovertarget=\"details\" popovertargetaction=\"SHOW\">Open</button><div id=\"details\" popover=\"manual\"></div><input popovertarget=\"unknown\">"}`, `[{"invoker_ordinal":4,"target_ordinal":5,"action":"show","state":"popover","mode":"manual"},{"invoker_ordinal":6,"target_ordinal":null,"action":"toggle","state":"missing","mode":null}]`, `{"html":"<button popovertarget=\"p\"></button><div id=p popover></div><div id=p></div>"}`},
		{"html.project_table_column_group_ranges", `{"html":"<table><colgroup span=2></colgroup><colgroup><col><col span=3></colgroup><tr><td>x</td></tr></table>","index":0}`, `[{"ordinal":1,"start":0,"end_exclusive":2,"columns":2,"source":"group"},{"ordinal":2,"start":2,"end_exclusive":6,"columns":4,"source":"children"}]`, `{"html":"<table><colgroup span=2><col></colgroup></table>","index":0}`},
		{"html.project_authored_direction_scopes", `{"html":"<main dir=RTL><p>text</p><span dir=auto><b>words</b></span></main>"}`, `[{"ordinal":1,"parent_ordinal":null,"tag":"html","authored":null,"scope_ordinal":null,"mode":null},{"ordinal":2,"parent_ordinal":1,"tag":"head","authored":null,"scope_ordinal":null,"mode":null},{"ordinal":3,"parent_ordinal":1,"tag":"body","authored":null,"scope_ordinal":null,"mode":null},{"ordinal":4,"parent_ordinal":3,"tag":"main","authored":"rtl","scope_ordinal":4,"mode":"rtl"},{"ordinal":5,"parent_ordinal":4,"tag":"p","authored":null,"scope_ordinal":4,"mode":"rtl"},{"ordinal":6,"parent_ordinal":4,"tag":"span","authored":"auto","scope_ordinal":6,"mode":"auto"},{"ordinal":7,"parent_ordinal":6,"tag":"b","authored":null,"scope_ordinal":6,"mode":"auto"}]`, `{"html":"<main dir=\"sideways\"></main>"}`},
		{"openapi.project_saved_security_requirement_shape", `{"text":"{\"openapi\":\"3.1.0\",\"security\":[{\"outer\":[\"tag\"]}],\"paths\":{\"/records\":{\"get\":{\"security\":[{\"one\":[\"x\",\"y\"],\"two\":[]},{}]}}}}","method":"GET","path":"/records"}`, `{"source":"operation","alternatives":[{"ordinal":1,"all_of_scheme_count":2,"scope_counts_sorted":[0,2],"empty_requirement":false},{"ordinal":2,"all_of_scheme_count":0,"scope_counts_sorted":[],"empty_requirement":true}]}`, `{"text":"{\"openapi\":\"3.1.0\",\"security\":[{\"outer\":[\"tag\"]}],\"paths\":{\"/records\":{\"get\":{\"security\":[{\"one\":[\"x\",\"x\"]}]}}}}","method":"GET","path":"/records"}`},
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
