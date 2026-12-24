package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebAuditWave45Fixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"http.audit_saved_connection_option_coverage", `{"text":"{\"headers\":[{\"name\":\"Connection\",\"value\":\"X-Trace, close, x-trace\"},{\"name\":\"X-Trace\",\"value\":\"a\"},{\"name\":\"x-trace\",\"value\":\"b\"}]}"}`, `[{"ordinal":1,"option":"x-trace","field_occurrences":2,"repeated_option":false},{"ordinal":2,"option":"close","field_occurrences":0,"repeated_option":false},{"ordinal":3,"option":"x-trace","field_occurrences":2,"repeated_option":true}]`, `{"text":"{\"headers\":[{\"name\":\"Connection\",\"value\":\"x,,close\"}]}"}`},
		{"api.project_saved_graphql_directive_argument_shapes", `{"text":"{\"directives\":[{\"name\":\"fixture\",\"args\":[{\"name\":\"name\",\"type\":{\"kind\":\"SCALAR\"},\"defaultValue\":null},{\"name\":\"n\",\"type\":{\"kind\":\"NON_NULL\"},\"defaultValue\":\"3\"},{\"name\":\"list\",\"type\":{\"kind\":\"LIST\"}}]}]}"}`, `[{"directive":"fixture","argument":"name","argument_ordinal":1,"outer_kind":"SCALAR","default_field_present":true,"default_non_null":false},{"directive":"fixture","argument":"n","argument_ordinal":2,"outer_kind":"NON_NULL","default_field_present":true,"default_non_null":true},{"directive":"fixture","argument":"list","argument_ordinal":3,"outer_kind":"LIST","default_field_present":false,"default_non_null":false}]`, `{"text":"{\"directives\":[{\"name\":\"fixture\",\"args\":[{\"name\":\"name\",\"type\":{\"kind\":\"OBJECT\"}}]}]}"}`},
		{"api.project_saved_jsonapi_pagination_link_shapes", `{"text":"{\"links\":{\"first\":\"/fixture?page=1\",\"prev\":null,\"next\":{\"href\":\"/fixture?page=2\",\"meta\":{}},\"self\":\"ignored\"}}"}`, `[{"slot":"first","shape":"string","meta_present":false},{"slot":"prev","shape":"null","meta_present":false},{"slot":"next","shape":"object","meta_present":true}]`, `{"text":"{\"links\":{\"next\":{\"meta\":{}}}}"}`},
		{"openapi.project_named_numeric_bound_presence", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Measure\":{\"type\":\"number\",\"minimum\":-5,\"exclusiveMaximum\":10,\"multipleOf\":2}}}}","name":"Measure"}`, `{"dialect":"3.1","minimum":-5,"maximum":null,"multipleOf":2,"exclusiveMinimum":null,"exclusiveMaximum":10}`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Measure\":{\"type\":\"number\",\"exclusiveMaximum\":true}}}}","name":"Measure"}`},
		{"html.project_authored_aria_pressed_states", `{"html":"<button aria-pressed=true></button><div role=button aria-pressed=mixed></div><span aria-pressed=undefined></span>"}`, `[{"element_ordinal":4,"declared_state":"true","native_button_tag":true,"explicit_button_role":false},{"element_ordinal":5,"declared_state":"mixed","native_button_tag":false,"explicit_button_role":true},{"element_ordinal":6,"declared_state":"undefined","native_button_tag":false,"explicit_button_role":false}]`, `{"html":"<button aria-pressed=maybe></button>"}`},
		{"xml.project_selected_leaf_qname_shapes", `{"text":"<r><kind> ns:Item </kind><other>ignore</other><kind>Root</kind></r>","name":{"namespace":"","local":"kind"}}`, `[{"element_ordinal":2,"prefix":"ns","local":"Item","prefix_present":true},{"element_ordinal":4,"prefix":"","local":"Root","prefix_present":false}]`, `{"text":"<r><kind>ns:a:b</kind></r>","name":{"namespace":"","local":"kind"}}`},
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
