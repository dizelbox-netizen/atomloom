package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedAuthoredWebFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want string }{
		{"http.project_saved_problem_metadata", `{"text":"{\"title\":\"Synthetic\",\"status\":409,\"detail\":\"not emitted\",\"instance\":\"urn:private\",\"extension\":1}","observed_status":422}`, `{"type_kind":"implicit_about_blank","title":"Synthetic","declared_status":409,"status_consistent":false}`},
		{"openapi.bind_saved_json_response_body", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/demo\":{\"get\":{\"responses\":{\"200\":{\"content\":{\"application/json\":{\"schema\":{\"type\":\"object\",\"additionalProperties\":false,\"properties\":{\"n\":{\"type\":\"integer\",\"format\":\"int64\"},\"ok\":{\"type\":\"boolean\"}},\"required\":[\"n\"]}}}}}}}}}","method":"GET","path":"/demo","status":200,"body":"{\"n\":-9223372036854775808,\"ok\":true}"}`, `{"n":-9223372036854775808,"ok":true}`},
		{"html.project_authored_meter_progress", `{"html":"<meter min=\"-5\" max=\"9\" value=\"0\"></meter><progress max=\"10\"></progress>"}`, `[{"ordinal":1,"kind":"meter","min":-5,"max":9,"value":0},{"ordinal":2,"kind":"progress","min":null,"max":10,"value":null}]`},
		{"xml.group_leaf_values_by_parent_name", `{"text":"<r xmlns:p=\"urn:p\"><p:a><v>001</v></p:a><a><v>two</v></a><p:a><v/></p:a></r>","target":{"local":"v","namespace":""}}`, `[{"parent":{"local":"a","namespace":"urn:p"},"values":["001",""]},{"parent":{"local":"a","namespace":""},"values":["two"]}]`},
		{"http.decode_saved_structured_boolean_dictionary", `{"values":["ready, active=?0","*flag=?1"]}`, `[{"key":"ready","value":true},{"key":"active","value":false},{"key":"*flag","value":true}]`},
		{"html.project_authored_quotation_sources", `{"html":"<blockquote cite=\"/demo\"><q>Inner</q></blockquote><q cite=\"\">Separate</q>"}`, `[{"ordinal":1,"parent_ordinal":null,"kind":"blockquote","cite":"/demo","text":"Inner"},{"ordinal":2,"parent_ordinal":1,"kind":"q","cite":null,"text":"Inner"},{"ordinal":3,"parent_ordinal":null,"kind":"q","cite":"","text":"Separate"}]`},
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
	}
}
func TestSavedAuthoredWebRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{projectSavedProblem, al.Inputs{"text": `{"status":409,"status":410}`, "observed_status": int64(409)}, al.Invalid},
		{bindSavedResponseJSON, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/demo":{"get":{"responses":{"200":{"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"properties":{"n":{"type":"integer","format":"int64"},"ok":{"type":"boolean"}},"required":["n"]}}}}}}}}}`, "method": "GET", "path": "/demo", "status": int64(200), "body": `{"n":"7"}`}, al.Invalid},
		{projectSavedMeters, al.Inputs{"html": `<progress max="2" value="3"></progress>`}, al.Invalid},
		{groupSavedParentLeaves, al.Inputs{"text": "<r><v><x/></v></r>", "target": al.Inputs{"local": "v", "namespace": ""}}, al.Invalid},
		{decodeSavedBooleanDictionary, al.Inputs{"values": []any{"flag,flag=?0"}}, al.Conflict},
		{projectSavedQuotations, al.Inputs{"html": "<q>\x00</q>"}, al.Invalid},
	} {
		if v, e := x.fn(t.Context(), x.in); v != nil || !al.Is(e, x.code) {
			t.Fatal("whole refusal", v, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if v, e := x.fn(ctx, x.in); v != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel", v, e)
		}
	}
}
