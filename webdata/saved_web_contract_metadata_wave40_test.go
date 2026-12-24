package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebMetadataWave40Fixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"api.project_saved_graphql_possible_types", `{"text":"{\"kind\":\"UNION\",\"possibleTypes\":[{\"name\":\"Alpha\",\"kind\":\"OBJECT\"},{\"name\":\"Beta\",\"kind\":\"OBJECT\"}]}"}`, `[{"ordinal":1,"name":"Alpha"},{"ordinal":2,"name":"Beta"}]`, `{"text":"{\"kind\":\"UNION\",\"possibleTypes\":[{\"name\":\"Same\",\"kind\":\"OBJECT\"},{\"name\":\"Same\",\"kind\":\"OBJECT\"}]}"}`},
		{"api.project_saved_graphql_input_defaults", `{"text":"{\"kind\":\"INPUT_OBJECT\",\"inputFields\":[{\"name\":\"one\",\"type\":{\"kind\":\"NON_NULL\"},\"defaultValue\":null},{\"name\":\"two\",\"type\":{\"kind\":\"NON_NULL\"},\"defaultValue\":\"5\"},{\"name\":\"three\",\"type\":{\"kind\":\"SCALAR\"},\"defaultValue\":null}]}"}`, `[{"ordinal":1,"name":"one","outer_non_null":true,"default_present":false,"required_by_declaration":true},{"ordinal":2,"name":"two","outer_non_null":true,"default_present":true,"required_by_declaration":false},{"ordinal":3,"name":"three","outer_non_null":false,"default_present":false,"required_by_declaration":false}]`, `{"text":"{\"kind\":\"INPUT_OBJECT\",\"inputFields\":[{\"name\":\"bad\",\"type\":{\"kind\":\"OBJECT\"},\"defaultValue\":null}]}"}`},
		{"html.project_authored_select_selection", `{"html":"<select id=s><option selected>one</option><option>two</option><optgroup label=x><option selected>three</option></optgroup></select>","select_id":"s"}`, `{"multiple_authored":false,"option_count":3,"selected_ordinals":[1,3],"multiple_selected_without_multiple":true}`, `{"html":"<select id=s></select><div id=s></div>","select_id":"s"}`},
		{"openapi.project_named_pattern_property_shapes", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Map\":{\"type\":\"object\",\"patternProperties\":{\"^a\":{\"type\":\"integer\"},\"^b\":false,\"^c\":{}}}}}}","name":"Map"}`, `[{"ordinal":1,"pattern":"^a","shape":"object","declared_type":"integer"},{"ordinal":2,"pattern":"^b","shape":"false","declared_type":null},{"ordinal":3,"pattern":"^c","shape":"object","declared_type":null}]`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Map\":{\"type\":\"object\",\"patternProperties\":{\"^a\":{\"type\":[\"string\",\"null\"]}}}}}}","name":"Map"}`},
		{"http.compare_saved_validator_profiles", `{"before":{"etag":"W/\"key\"","last_modified":"Sun, 06 Nov 1994 08:49:37 GMT"},"after":{"etag":"\"key\"","last_modified":null}}`, `{"before_tag_present":true,"after_tag_present":true,"same_exact_tag":false,"same_opaque_tag":true,"before_date_present":true,"after_date_present":false,"same_last_modified":null}`, `{"before":{"etag":"*","last_modified":"Sun, 06 Nov 1994 08:49:37 GMT"},"after":{"etag":null,"last_modified":null}}`},
		{"http.audit_saved_preference_application", `{"requested":[{"name":"Return","value":"minimal"},{"name":"respond-async","value":null},{"name":"wait","value":"5"}],"applied":[{"name":"WAIT","value":"10"},{"name":"return","value":"minimal"},{"name":"other","value":null}]}`, `{"matched":[{"requested_ordinal":1,"applied_ordinal":2,"value_matches":true},{"requested_ordinal":3,"applied_ordinal":1,"value_matches":false}],"requested_only":[2],"applied_only":[3]}`, `{"requested":[{"name":"return","value":null},{"name":"RETURN","value":null}],"applied":[]}`},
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
