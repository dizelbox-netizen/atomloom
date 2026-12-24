package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebOrderFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"api.audit_saved_graphql_connection_edges", `{"text":"{\"edges\":[{\"cursor\":\"a\",\"node\":{}},{\"cursor\":\"b\",\"node\":{}}],\"pageInfo\":{\"startCursor\":\"a\",\"endCursor\":\"c\",\"hasNextPage\":true,\"hasPreviousPage\":false}}"}`, `{"edge_count":2,"start_matches":true,"end_matches":false,"has_next":true,"has_previous":false}`, `{"text":"{\"edges\":[{\"cursor\":\"a\",\"node\":{}},{\"cursor\":\"a\",\"node\":{}}],\"pageInfo\":{\"startCursor\":\"a\",\"endCursor\":\"a\",\"hasNextPage\":true,\"hasPreviousPage\":false}}"}`},
		{"api.project_saved_graphql_type_wrappers", `{"text":"{\"kind\":\"NON_NULL\",\"name\":null,\"ofType\":{\"kind\":\"LIST\",\"name\":null,\"ofType\":{\"kind\":\"NON_NULL\",\"name\":null,\"ofType\":{\"kind\":\"SCALAR\",\"name\":\"Int\",\"ofType\":null}}}}"}`, `{"wrappers":["NON_NULL","LIST","NON_NULL"],"terminal_kind":"SCALAR","terminal_name":"Int"}`, `{"text":"{\"kind\":\"NON_NULL\",\"name\":null,\"ofType\":{\"kind\":\"NON_NULL\",\"name\":null,\"ofType\":{\"kind\":\"SCALAR\",\"name\":\"Int\",\"ofType\":null}}}"}`},
		{"http.audit_saved_strong_etag_lengths", `{"observations":[{"variant":"x","etag":"\"one\"","body_bytes":3},{"variant":"x","etag":"\"one\"","body_bytes":4},{"variant":"y","etag":"\"one\"","body_bytes":4},{"variant":"x","etag":"W/\"one\"","body_bytes":99}]}`, `[{"ordinal":1,"weak":false,"first_strong_ordinal":1,"length_matches_first":true},{"ordinal":2,"weak":false,"first_strong_ordinal":1,"length_matches_first":false},{"ordinal":3,"weak":false,"first_strong_ordinal":3,"length_matches_first":true},{"ordinal":4,"weak":true,"first_strong_ordinal":null,"length_matches_first":null}]`, `{"observations":[{"variant":"x","etag":"\"one\"","body_bytes":-1}]}`},
		{"openapi.project_named_array_constraints", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Rows\":{\"type\":\"array\",\"items\":{\"type\":\"string\"},\"minItems\":1,\"maxItems\":4,\"uniqueItems\":true}}}}","name":"Rows"}`, `{"min_items":1,"max_items":4,"unique_items":true,"item_type":"string"}`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Rows\":{\"type\":\"array\",\"items\":{\"type\":\"string\"},\"minItems\":5,\"maxItems\":4}}}}","name":"Rows"}`},
		{"html.project_authored_tabindex_bands", `{"html":"<button tabindex=2></button><div tabindex=\"-1\"></div><a tabindex=\"0\"></a>"}`, `[{"element_ordinal":4,"tag":"button","tabindex":2,"band":"positive"},{"element_ordinal":5,"tag":"div","tabindex":-1,"band":"negative"},{"element_ordinal":6,"tag":"a","tabindex":0,"band":"zero"}]`, `{"html":"<button tabindex=\"32768\"></button>"}`},
		{"xml.audit_selected_child_order", `{"text":"<r><group><a/><c/></group><group><a/><b/><d/></group></r>","parent":{"namespace":"","local":"group"},"expected":[{"namespace":"","local":"a"},{"namespace":"","local":"b"}]}`, `[{"element_ordinal":2,"child_count":2,"mismatch_ordinals":[2]},{"element_ordinal":5,"child_count":3,"mismatch_ordinals":[3]}]`, `{"text":"<r/>","parent":{"namespace":"","local":""},"expected":[]}`},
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
