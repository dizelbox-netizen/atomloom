package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebRelationsFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"html.project_form_label_associations", `{"html":"<label for=\"amount\">Amount</label><form id=\"f\"><input id=\"amount\" value=\"not emitted\"><input id=\"unlabelled\"><label for=\"amount\">Amount again</label></form>","form_id":"f"}`, `[{"ordinal":1,"tag":"input","labels":["Amount","Amount again"]},{"ordinal":2,"tag":"input","labels":[]}]`, `{"html":"<form id=\"f\"><input id=\"x\"><input id=\"x\"></form>","form_id":"f"}`},
		{"html.project_table_row_groups", `{"html":"<table><thead><tr><th>title</th></tr></thead><tbody><tr><td>row</td></tr><tr><td>row</td></tr></tbody><tfoot></tfoot></table>","index":0}`, `[{"kind":"thead","first_row":0,"end_exclusive":1,"rows":1},{"kind":"tbody","first_row":1,"end_exclusive":3,"rows":2},{"kind":"tfoot","first_row":3,"end_exclusive":3,"rows":0}]`, `{"html":"<table><thead><tr><th>title</th></tr></thead><tbody><tr><td>row</td></tr><tr><td>row</td></tr></tbody><tfoot></tfoot></table>","index":-1}`},
		{"http.audit_saved_exchange_correlation", `{"requests":["one","two","last"],"responses":[{"key":"two","status":103},{"key":"one","status":201},{"key":"two","status":200},{"key":"orphan","status":404}]}`, `{"rows":[{"request_ordinal":1,"informational":0,"terminal_status":201,"terminal_response_ordinal":2},{"request_ordinal":2,"informational":1,"terminal_status":200,"terminal_response_ordinal":3},{"request_ordinal":3,"informational":0,"terminal_status":null,"terminal_response_ordinal":null}],"requests_with_terminal":2,"orphan_responses":1}`, `{"requests":["one","two","last"],"responses":[{"key":"one","status":200},{"key":"one","status":103}]}`},
		{"http.decode_saved_proxy_status_shape", `{"values":["\"fixture, internal\";error=connection_timeout;received-status=502;details=\"not emitted\", second;received-status=200"]}`, `[{"ordinal":1,"error":"connection_timeout","received_status":502,"details_present":true},{"ordinal":2,"error":null,"received_status":200,"details_present":false}]`, `{"values":["proxy;received-status=999"]}`},
		{"openapi.compile_saved_scalar_query_rule", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"parameters\":[{\"in\":\"query\",\"name\":\"flag\",\"required\":true,\"schema\":{\"type\":\"boolean\"}}],\"get\":{\"parameters\":[{\"in\":\"query\",\"name\":\"flag\",\"schema\":{\"type\":\"boolean\"}},{\"in\":\"query\",\"name\":\"n\",\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}}]}}}}","method":"GET","path":"/a"}`, `{"type":"object","fields":{"flag":{"type":"bool"},"n":{"type":"int64"}},"required":["n"],"allow_extra":false}`, `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"parameters\":[{\"in\":\"query\",\"name\":\"flag\",\"required\":true,\"schema\":{\"type\":\"boolean\"}}],\"get\":{\"parameters\":[{\"in\":\"query\",\"name\":\"flag\",\"schema\":{\"type\":\"boolean\"}},{\"in\":\"query\",\"name\":\"n\",\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}}]}}}}","method":"get","path":"/a"}`},
		{"html.project_selected_boolean_attributes", `{"html":"<button disabled=\"false\">Authored attribute</button><button hidden>Second</button>","selector":"button","attributes":["disabled","hidden"]}`, `[{"ordinal":1,"tag":"button","attributes":{"disabled":true,"hidden":false}},{"ordinal":2,"tag":"button","attributes":{"disabled":false,"hidden":true}}]`, `{"html":"<button disabled=\"false\">Authored attribute</button><button hidden>Second</button>","selector":"button","attributes":["value"]}`},
	} {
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
			t.Fatalf("%s got %v want %v err %v", x.op, got, want, e)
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
			t.Fatal("cancel", got, e)
		}
	}
}
