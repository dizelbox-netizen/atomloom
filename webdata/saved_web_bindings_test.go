package webdata

import (
	"context"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedWebBindingsFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"html.project_authored_datalist_bindings", `{"html":"<input list=x><datalist id=x><option value=hidden><option></datalist><input list=y><input list=z><p id=z></p>"}`, `[{"input_ordinal":4,"state":"datalist","datalist_ordinal":5,"option_count":2},{"input_ordinal":8,"state":"missing","datalist_ordinal":null,"option_count":null},{"input_ordinal":9,"state":"wrong_element","datalist_ordinal":null,"option_count":null}]`, `{"html":"<input list=x><datalist id=x></datalist><p id=x></p>"}`},
		{"html.project_fieldset_legends", `{"html":"<fieldset disabled=false><legend>Outer <b>fields</b></legend><input><fieldset><select></select></fieldset></fieldset>"}`, `[{"ordinal":1,"legend":"Outer fields","disabled_authored":true,"control_count":1},{"ordinal":2,"legend":null,"disabled_authored":false,"control_count":1}]`, `{"html":"<fieldset><legend>one</legend><legend>two</legend></fieldset>"}`},
		{"html.project_output_dependency_edges", `{"html":"<input id=a><output for=\"missing a\"></output>"}`, `[{"output_ordinal":5,"reference_ordinal":1,"target_ordinal":null,"target_tag":null},{"output_ordinal":5,"reference_ordinal":2,"target_ordinal":4,"target_tag":"input"}]`, `{"html":"<output for=\"a a\"></output>"}`},
		{"html.project_table_caption_records", `{"html":"<table><caption>Daily <b>summary</b></caption><tr><td><table><tr><td>nested</td></tr></table></td></tr><tr><td>row2</td></tr></table>"}`, `[{"ordinal":1,"caption":"Daily summary","row_count":2},{"ordinal":2,"caption":null,"row_count":1}]`, `{"html":"<table><caption>one</caption><caption>two</caption></table>"}`},
		{"http.audit_saved_trailer_declarations", `{"declared":["x-summary, X-Count","x-footer"],"observed":["X-Footer","x-summary","x-summary","x-orphan"]}`, `{"counts_by_declaration":[2,0,1],"missing_declaration_ordinals":[2],"extra_observation_ordinals":[4]}`, `{"declared":["x-a, X-A"],"observed":[]}`},
		{"openapi.project_saved_operation_tags", `{"text":"{\"openapi\":\"3.1.0\",\"tags\":[{\"name\":\"global\"},{\"name\":\"selected\"}],\"paths\":{\"/a\":{\"get\":{\"tags\":[\"selected\",\"local\"]}}}}","method":"GET","path":"/a"}`, `[{"ordinal":1,"tag":"selected","global_ordinal":2},{"ordinal":2,"tag":"local","global_ordinal":null}]`, `{"text":"{\"openapi\":\"3.1.0\",\"tags\":[{\"name\":\"global\"},{\"name\":\"selected\"}],\"paths\":{\"/a\":{\"get\":{\"tags\":[\"selected\",\"selected\"]}}}}","method":"GET","path":"/a"}`},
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
			if got, e := c.Invoke(t.Context(), x.op+"@1.0.0", bad.(al.Inputs), al.Limits{}); got != nil || !al.Is(e, al.Conflict) {
				t.Fatal("whole conflict", got, e)
			}
			ctx, stop := context.WithCancel(t.Context())
			stop()
			if got, e := c.Invoke(ctx, x.op+"@1.0.0", v.(al.Inputs), al.Limits{}); got != nil || !al.Is(e, al.Canceled) {
				t.Fatal("whole cancel", got, e)
			}
		})
	}
}
