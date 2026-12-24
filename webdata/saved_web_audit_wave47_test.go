package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebAuditWave47Fixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"http.audit_saved_set_cookie_name_repetitions", `{"text":"{\"set_cookie\":[\"fixture=a; Path=/\",\"Fixture=b\",\"fixture=c; Secure\",\"other=d\",\"fixture=e; Path=/x\"]}"}`, `[{"ordinal":1,"first_name_ordinal":1,"name_occurrence":1},{"ordinal":2,"first_name_ordinal":2,"name_occurrence":1},{"ordinal":3,"first_name_ordinal":1,"name_occurrence":2},{"ordinal":4,"first_name_ordinal":4,"name_occurrence":1},{"ordinal":5,"first_name_ordinal":1,"name_occurrence":3}]`, `{"text":"{\"set_cookie\":[\"bad name=a\"]}"}`},
		{"api.audit_saved_graphql_error_location_bounds", `{"text":"{\"errors\":[{\"locations\":[{\"line\":1,\"column\":5},{\"line\":2,\"column\":4}]},{},{\"locations\":[{\"line\":3,\"column\":1}]}],\"max_columns\":[5,3]}"}`, `[{"error_ordinal":1,"location_ordinal":1,"line":1,"column":5,"state":"within_supplied_bounds"},{"error_ordinal":1,"location_ordinal":2,"line":2,"column":4,"state":"column_outside"},{"error_ordinal":3,"location_ordinal":1,"line":3,"column":1,"state":"line_outside"}]`, `{"text":"{\"errors\":[{\"locations\":[{\"line\":0,\"column\":1}]}],\"max_columns\":[5]}"}`},
		{"html.audit_authored_script_attribute_conflicts", `{"html":"<script src='/fixture.js' async></script><script src='/other.js'></script><script src='/fixture.js' defer type=module></script><script src='/fixture.js' async></script><script src='/fixture.js' async nomodule></script>"}`, `[{"script_ordinal":3,"first_same_src_ordinal":1,"different_authored_attributes":["async","defer","type"]},{"script_ordinal":5,"first_same_src_ordinal":1,"different_authored_attributes":["nomodule"]}]`, `{"html":"<script src=''></script>"}`},
		{"openapi.audit_named_example_required_coverage", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Fixture\":{\"type\":\"object\",\"required\":[\"zero\",\"absent\",\"null\",\"false\"],\"example\":{\"zero\":0,\"null\":null,\"false\":false}}}}}","name":"Fixture"}`, `[{"ordinal":1,"member":"zero","example_member_present":true,"example_member_null":false},{"ordinal":2,"member":"absent","example_member_present":false,"example_member_null":false},{"ordinal":3,"member":"null","example_member_present":true,"example_member_null":true},{"ordinal":4,"member":"false","example_member_present":true,"example_member_null":false}]`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Fixture\":{\"type\":\"object\",\"required\":[\"a\",\"a\"],\"example\":{\"a\":1}}}}}","name":"Fixture"}`},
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
