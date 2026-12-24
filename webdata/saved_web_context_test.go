package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebContextFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"http.project_saved_sse_id_trail", `{"initial":"x","updates":[{"id":null},{"id":"x"},{"id":""},{"id":"y"}]}`, `[{"ordinal":1,"transition":"carry","effective_id_present":true,"last_update_ordinal":0},{"ordinal":2,"transition":"repeat","effective_id_present":true,"last_update_ordinal":2},{"ordinal":3,"transition":"reset","effective_id_present":false,"last_update_ordinal":3},{"ordinal":4,"transition":"replace","effective_id_present":true,"last_update_ordinal":4}]`, `{"initial":"","updates":[{"id":"bad\nvalue"}]}`},
		{"api.project_saved_graphql_enum_inventory", `{"text":"{\"kind\":\"ENUM\",\"enumValues\":[{\"name\":\"READY\",\"isDeprecated\":false,\"deprecationReason\":null},{\"name\":\"OLD\",\"isDeprecated\":true,\"deprecationReason\":\"sample reason\"}]}"}`, `[{"ordinal":1,"name":"READY","deprecated":false,"reason_present":false},{"ordinal":2,"name":"OLD","deprecated":true,"reason_present":true}]`, `{"text":"{\"kind\":\"ENUM\",\"enumValues\":[{\"name\":\"A\",\"isDeprecated\":false,\"deprecationReason\":null},{\"name\":\"A\",\"isDeprecated\":true,\"deprecationReason\":null}]}"}`},
		{"api.audit_saved_graphql_argument_requirements", `{"definitions":[{"name":"unfilled","non_null":true,"has_default":false},{"name":"defaulted","non_null":true,"has_default":true},{"name":"optional","non_null":false,"has_default":false}],"supplied":["optional","unknown"]}`, `{"missing_required_ordinals":[1],"unknown_supplied_ordinals":[2],"known_supplied":1}`, `{"definitions":[{"name":"same","non_null":true,"has_default":false},{"name":"same","non_null":false,"has_default":false}],"supplied":[]}`},
		{"html.project_authored_language_scopes", `{"html":"<main lang=en><p></p><span lang=\"\"><b></b></span></main>"}`, `[{"ordinal":1,"parent_ordinal":null,"authored":null,"language":null,"scope_ordinal":null},{"ordinal":2,"parent_ordinal":1,"authored":null,"language":null,"scope_ordinal":null},{"ordinal":3,"parent_ordinal":1,"authored":null,"language":null,"scope_ordinal":null},{"ordinal":4,"parent_ordinal":3,"authored":"en","language":"en","scope_ordinal":4},{"ordinal":5,"parent_ordinal":4,"authored":null,"language":"en","scope_ordinal":4},{"ordinal":6,"parent_ordinal":4,"authored":"","language":"","scope_ordinal":6},{"ordinal":7,"parent_ordinal":6,"authored":null,"language":"","scope_ordinal":6}]`, `{"html":"<p lang=\"en--US\"></p>"}`},
		{"html.project_authored_dialog_commands", `{"html":"<button command=\"show-modal\" commandfor=\"d\"></button><dialog id=d open></dialog><button command=\"close\" commandfor=\"missing\"></button>"}`, `[{"invoker_ordinal":4,"target_ordinal":5,"command":"show-modal","target_state":"dialog","authored_open":true},{"invoker_ordinal":6,"target_ordinal":null,"command":"close","target_state":"missing","authored_open":null}]`, `{"html":"<button command=\"close\"></button>"}`},
		{"xml.project_leaf_whitespace_profiles", `{"text":"<r><a> é </a><b>\t\n</b><c/><d>ignored<e>x</e></d></r>"}`, `[{"element_ordinal":2,"utf8_bytes":4,"xml_space_runes":2,"other_runes":1},{"element_ordinal":3,"utf8_bytes":2,"xml_space_runes":2,"other_runes":0},{"element_ordinal":4,"utf8_bytes":0,"xml_space_runes":0,"other_runes":0},{"element_ordinal":6,"utf8_bytes":1,"xml_space_runes":0,"other_runes":1}]`, `{"text":"<r><a></r>"}`},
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
