package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebReferenceFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"api.audit_saved_graphql_batch_shape", `{"text":"[{\"data\":{\"ok\":true}},{\"data\":null,\"errors\":[{\"message\":\"synthetic only\"}]},{\"errors\":[{\"message\":\"also synthetic\"}],\"extensions\":{}}]","expected_count":4}`, `{"expected_count":4,"observed_count":3,"count_matches":false,"rows":[{"ordinal":1,"data":"object","error_count":0,"extensions_present":false},{"ordinal":2,"data":"null","error_count":1,"extensions_present":false},{"ordinal":3,"data":"absent","error_count":1,"extensions_present":true}]}`, `{"text":"[{\"data\":{\"ok\":true}},{\"errors\":[]}]","expected_count":2}`},
		{"http.project_saved_alt_svc_metadata", `{"values":["h3=\":443\";ma=42;persist=1","h2=\"example.invalid:8443\""]}`, `{"clear":false,"alternatives":[{"ordinal":1,"protocol":"h3","authority_omitted":true,"max_age":42,"persist":true},{"ordinal":2,"protocol":"h2","authority_omitted":false,"max_age":86400,"persist":false}]}`, `{"values":["h3=\":443\";ma=1;ma=2"]}`},
		{"html.project_authored_iframe_sandbox_profile", `{"html":"<iframe sandbox=\"ALLOW-FORMS allow-scripts\" src=\"/synthetic\"></iframe><iframe srcdoc=\"private-fixture\"></iframe><iframe sandbox></iframe>"}`, `[{"ordinal":1,"sandbox_present":true,"tokens":["allow-forms","allow-scripts"],"src_present":true,"srcdoc_present":false},{"ordinal":2,"sandbox_present":false,"tokens":[],"src_present":false,"srcdoc_present":true},{"ordinal":3,"sandbox_present":true,"tokens":[],"src_present":false,"srcdoc_present":false}]`, `{"html":"<iframe sandbox=\"allow-forms ALLOW-FORMS\"></iframe>"}`},
		{"xml.project_base_declaration_trails", `{"text":"<r xml:base=\"https://example.invalid/demo/\"><a><b xml:base=\"../v2/\"><c xml:base=\"\"/></b></a><d xml:base=\"//other.example.invalid/file\"/></r>"}`, `[{"element_ordinal":1,"depth":0,"kind":"absolute","prior_declaration_ordinal":null},{"element_ordinal":3,"depth":2,"kind":"relative","prior_declaration_ordinal":1},{"element_ordinal":4,"depth":3,"kind":"empty","prior_declaration_ordinal":2},{"element_ordinal":5,"depth":1,"kind":"network_path","prior_declaration_ordinal":1}]`, `{"text":"<r xml:base=\"file:///tmp/fixture\"/>"}`},
		{"openapi.audit_saved_discriminator_mapping", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Event\":{\"discriminator\":{\"propertyName\":\"type\",\"mapping\":{\"a\":\"#/components/schemas/Reading\",\"b\":\"Missing\",\"c\":\"Event\"}}},\"Reading\":{\"type\":\"object\"}}}}","name":"Event"}`, `{"declared":true,"mappings":[{"ordinal":1,"local_pointer":true,"target_exists":true,"self_target":false},{"ordinal":2,"local_pointer":false,"target_exists":false,"self_target":false},{"ordinal":3,"local_pointer":false,"target_exists":true,"self_target":true}]}`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Event\":{\"discriminator\":{\"propertyName\":\"type\",\"mapping\":{\"x\":\"https://example.invalid/schema.json\"}}},\"Reading\":{\"type\":\"object\"}}}}","name":"Event"}`},
		{"http.audit_saved_etag_variants", `{"observations":[{"variant":"a","etag":"\"x\""},{"variant":"b","etag":"W/\"x\""},{"variant":"a","etag":"\"y\""},{"variant":"b","etag":"\"x\""},{"variant":"a","etag":"\"x\""}]}`, `{"variant_count":2,"rows":[{"ordinal":1,"variant_first_ordinal":1,"same_exact_tag_as_first":true,"weak":false,"strong_token_seen_first_on_other_variant":false},{"ordinal":2,"variant_first_ordinal":2,"same_exact_tag_as_first":true,"weak":true,"strong_token_seen_first_on_other_variant":false},{"ordinal":3,"variant_first_ordinal":1,"same_exact_tag_as_first":false,"weak":false,"strong_token_seen_first_on_other_variant":false},{"ordinal":4,"variant_first_ordinal":2,"same_exact_tag_as_first":false,"weak":false,"strong_token_seen_first_on_other_variant":true},{"ordinal":5,"variant_first_ordinal":1,"same_exact_tag_as_first":true,"weak":false,"strong_token_seen_first_on_other_variant":false}]}`, `{"observations":[{"variant":"a","etag":"\"x\""},{"variant":"b","etag":"*"}]}`},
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
