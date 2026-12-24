package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebAuditWave48Fixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"http.audit_saved_request_authority_observations", `{"expected":"Fixture.EXAMPLE:443","headers":[{"name":"HOST","value":"fixture.example:443"},{"name":"Accept","value":"text/plain"},{"name":":authority","value":"fixture.example"},{"name":"host","value":"FIXTURE.example:443"}]}`, `{"host_count":2,"authority_count":1,"all_supplied_match":false,"observations":[{"ordinal":1,"field_kind":"host","matches":true},{"ordinal":3,"field_kind":"authority","matches":false},{"ordinal":4,"field_kind":"host","matches":true}]}`, `{"expected":"fixture.example","headers":[{"name":"Host","value":"user@fixture.example"}]}`},
		{"api.audit_saved_graphql_enum_observation_coverage", `{"text":"{\"kind\":\"ENUM\",\"enumValues\":[{\"name\":\"READY\",\"isDeprecated\":false},{\"name\":\"OLD\",\"isDeprecated\":true}]}","values":["READY","OLD","OTHER",null,"READY"]}`, `[{"ordinal":1,"state":"known","declaration_ordinal":1},{"ordinal":2,"state":"deprecated","declaration_ordinal":2},{"ordinal":3,"state":"unknown","declaration_ordinal":null},{"ordinal":4,"state":"null","declaration_ordinal":null},{"ordinal":5,"state":"known","declaration_ordinal":1}]`, `{"text":"{\"kind\":\"ENUM\",\"enumValues\":[{\"name\":\"READY\",\"isDeprecated\":false},{\"name\":\"OLD\",\"isDeprecated\":true}]}","values":["bad-token"]}`},
		{"html.audit_authored_autofocus_scope_conflicts", `{"html":"<html><head></head><body><input autofocus><button autofocus></button><dialog><input autofocus><button autofocus></button><div popover><input autofocus></div></dialog></body></html>"}`, `[{"scope_kind":"document","scope_element_ordinal":0,"autofocus_ordinals":[4,5]},{"scope_kind":"dialog","scope_element_ordinal":6,"autofocus_ordinals":[7,8]}]`, `{"html":"<html><body><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus><input autofocus></body></html>"}`},
		{"openapi.audit_saved_security_inventory_coverage", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"securitySchemes\":{\"OAuth\":{\"type\":\"oauth2\"},\"Key\":{\"type\":\"apiKey\"}}},\"security\":[{\"Key\":[]}],\"paths\":{\"/fixture\":{\"get\":{\"security\":[{\"OAuth\":[\"read\",\"write\"],\"Key\":[]},{\"Key\":[]},{}]}}}}","method":"GET","path":"/fixture","inventory":{"OAuth":["read"],"Key":[]}}`, `{"source":"operation","status":"alternatives","any_covered":true,"alternatives":[{"ordinal":1,"required_scheme_count":2,"present_scheme_count":2,"required_scope_count":2,"missing_scope_count":1,"covers":false},{"ordinal":2,"required_scheme_count":1,"present_scheme_count":1,"required_scope_count":0,"missing_scope_count":0,"covers":true},{"ordinal":3,"required_scheme_count":0,"present_scheme_count":0,"required_scope_count":0,"missing_scope_count":0,"covers":true}]}`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"securitySchemes\":{\"OAuth\":{\"type\":\"oauth2\"},\"Key\":{\"type\":\"apiKey\"}}},\"security\":[{\"Key\":[]}],\"paths\":{\"/fixture\":{\"get\":{\"security\":[{\"OAuth\":[\"read\",\"write\"],\"Key\":[]},{\"Key\":[]},{}]}}}}","method":"GET","path":"/fixture","inventory":{"Unknown":[]}}`},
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
				t.Fatalf("got %v want %v err %v", got, want, e)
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
