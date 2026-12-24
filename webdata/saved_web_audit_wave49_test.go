package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebAuditWave49Fixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"http.audit_saved_accept_patch_media_coverage", `{"values":["application/json-patch+json, Application/Merge-Patch+JSON","application/json-patch+json"],"required":["application/json-patch+json","application/merge-patch+json","application/json"]}`, `{"advertised_count":3,"distinct_advertised_count":2,"duplicate_advertised_count":1,"covered_required_count":2,"required_count":3,"coverage":[{"required_ordinal":1,"advertised_occurrences":2,"covered":true},{"required_ordinal":2,"advertised_occurrences":1,"covered":true},{"required_ordinal":3,"advertised_occurrences":0,"covered":false}]}`, `{"values":["application/*"],"required":[]}`},
		{"api.audit_saved_jsonapi_relationship_cardinality", `{"text":"{\"data\":{\"type\":\"fixture\",\"id\":\"one\",\"relationships\":{\"owner\":{\"data\":null},\"members\":{\"data\":{\"type\":\"fixture\",\"id\":\"two\"}},\"linked\":{\"links\":{}},\"empty\":{\"data\":[]}}}}","rules":[{"relationship":"owner","cardinality":"to_one"},{"relationship":"members","cardinality":"to_many"},{"relationship":"linked","cardinality":"to_one"},{"relationship":"missing","cardinality":"to_many"},{"relationship":"empty","cardinality":"to_many"}]}`, `[{"ordinal":1,"relationship":"owner","expected":"to_one","state":"null","link_count":0,"matches":true},{"ordinal":2,"relationship":"members","expected":"to_many","state":"object","link_count":1,"matches":false},{"ordinal":3,"relationship":"linked","expected":"to_one","state":"data_absent","link_count":null,"matches":null},{"ordinal":4,"relationship":"missing","expected":"to_many","state":"relationship_absent","link_count":null,"matches":null},{"ordinal":5,"relationship":"empty","expected":"to_many","state":"array","link_count":0,"matches":true}]`, `{"text":"{\"data\":{\"type\":\"fixture\",\"id\":\"one\",\"relationships\":{\"owner\":{\"data\":null},\"members\":{\"data\":{\"type\":\"fixture\",\"id\":\"two\"}},\"linked\":{\"links\":{}},\"empty\":{\"data\":[]}}}}","rules":[{"relationship":"owner","cardinality":"to_one"},{"relationship":"owner","cardinality":"to_one"}]}`},
		{"html.audit_authored_meta_charset_conflicts", `{"html":"<html><head><meta charset='UTF-8'><meta http-equiv='Content-Type' content='text/html; charset=ISO-8859-1'><meta http-equiv='content-type' content='text/html'><meta charset='utf-8'></head><body></body></html>"}`, `[{"meta_ordinal":1,"kind":"direct","in_head":true,"charset_present":true,"matches_first":true},{"meta_ordinal":2,"kind":"legacy","in_head":true,"charset_present":true,"matches_first":false},{"meta_ordinal":3,"kind":"legacy","in_head":true,"charset_present":false,"matches_first":null},{"meta_ordinal":4,"kind":"direct","in_head":true,"charset_present":true,"matches_first":true}]`, `{"html":"<meta charset=''>"}`},
		{"openapi.audit_named_read_write_observation_direction", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Fixture\":{\"type\":\"object\",\"properties\":{\"id\":{\"readOnly\":true},\"secret\":{\"writeOnly\":true},\"note\":{}},\"required\":[\"id\",\"secret\",\"note\"]}}}}","name":"Fixture","request":{"id":"fixture","note":null},"response":{"secret":"synthetic","note":false}}`, `[{"field":"id","request_present":true,"response_present":false,"missing_required_request":false,"missing_required_response":true,"read_only_in_request":true,"write_only_in_response":false},{"field":"note","request_present":true,"response_present":true,"missing_required_request":false,"missing_required_response":false,"read_only_in_request":false,"write_only_in_response":false},{"field":"secret","request_present":false,"response_present":true,"missing_required_request":true,"missing_required_response":false,"read_only_in_request":false,"write_only_in_response":true}]`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Fixture\":{\"type\":\"object\",\"properties\":{\"bad\":{\"readOnly\":true,\"writeOnly\":true}}}}}}","name":"Fixture","request":{"id":"fixture","note":null},"response":{"secret":"synthetic","note":false}}`},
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
