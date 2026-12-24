package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebContractsFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"http.group_saved_vary_key_observations", `{"names":["Accept","X-Mode"],"observations":[{"accept":["a"],"x-mode":[]},{"ACCEPT":["a"],"X-Mode":[]},{"accept":["a"]},{"accept":["b"],"x-mode":[""]}]}`, `[{"ordinal":1,"first_equivalent_ordinal":1},{"ordinal":2,"first_equivalent_ordinal":1},{"ordinal":3,"first_equivalent_ordinal":3},{"ordinal":4,"first_equivalent_ordinal":4}]`, `{"names":["accept"],"observations":[{"Accept":["a"],"accept":["b"]}]}`},
		{"api.project_saved_graphql_root_types", `{"text":"{\"queryType\":{\"name\":\"Query\"},\"mutationType\":{\"name\":\"Change\",\"kind\":\"OBJECT\"},\"subscriptionType\":null}"}`, `[{"role":"query","name":"Query"},{"role":"mutation","name":"Change"}]`, `{"text":"{\"queryType\":null}"}`},
		{"api.audit_saved_graphql_directive_locations", `{"definitions":[{"name":"include","locations":["FIELD","FRAGMENT_SPREAD"]}],"uses":[{"name":"include","location":"FIELD"},{"name":"include","location":"QUERY"},{"name":"other","location":"FIELD"}]}`, `[{"ordinal":1,"declared":true,"location_listed":true},{"ordinal":2,"declared":true,"location_listed":false},{"ordinal":3,"declared":false,"location_listed":false}]`, `{"definitions":[{"name":"include","locations":["FIELD","FIELD"]}],"uses":[]}`},
		{"html.project_authored_integrity_declarations", `{"html":"<link integrity=\"sha384-s3MKKe9Y1hXTefIq0peS2mKUdvuX1Dqt53XjJ9RlzZBy1ONiO4CBrphjpgD4QVq5\"><script integrity=\"sha256-8W0F7GspJI0sYa2x6SY/eOT3us4blVAUotF4cs/kBk0=\"></script>"}`, `[{"ordinal":1,"tag":"link","digest_counts":{"sha256":0,"sha384":1,"sha512":0}},{"ordinal":2,"tag":"script","digest_counts":{"sha256":1,"sha384":0,"sha512":0}}]`, `{"html":"<script integrity=\"sha256-AAAA\"></script>"}`},
		{"html.audit_authored_accesskey_collisions", `{"html":"<button accesskey=\"x\"></button><div accesskey=\"Y x\"></div><a accesskey=\"y\"></a>"}`, `[{"element_ordinal":4,"first_element_ordinal":4,"shared_with_earlier":false},{"element_ordinal":5,"first_element_ordinal":5,"shared_with_earlier":false},{"element_ordinal":5,"first_element_ordinal":4,"shared_with_earlier":true},{"element_ordinal":6,"first_element_ordinal":5,"shared_with_earlier":true}]`, `{"html":"<button accesskey=\"xx\"></button>"}`},
		{"openapi.project_named_schema_read_write_fields", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Row\":{\"type\":\"object\",\"properties\":{\"id\":{\"readOnly\":true},\"note\":{},\"secret\":{\"writeOnly\":true}},\"required\":[\"id\",\"secret\"]}}}}","name":"Row"}`, `[{"field":"id","read_only":true,"write_only":false,"required":true},{"field":"note","read_only":false,"write_only":false,"required":false},{"field":"secret","read_only":false,"write_only":true,"required":true}]`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Row\":{\"type\":\"object\",\"properties\":{\"bad\":{\"readOnly\":true,\"writeOnly\":true}},\"required\":[]}}}}","name":"Row"}`},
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
