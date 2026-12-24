package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebStructuresFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"http.project_saved_har_size_accounting", `{"text":"{\"request\":{\"headersSize\":10,\"bodySize\":-1},\"response\":{\"headersSize\":20,\"bodySize\":30,\"content\":{\"size\":50,\"compression\":19}}}"}`, `{"request_total":null,"response_total":50,"response_content_minus_body":20,"compression_matches":false}`, `{"text":"{\"request\":{\"headersSize\":-2,\"bodySize\":0},\"response\":{\"headersSize\":20,\"bodySize\":1,\"content\":{\"size\":1,\"compression\":0}}}"}`},
		{"api.project_saved_graphql_field_deprecations", `{"text":"{\"kind\":\"OBJECT\",\"fields\":[{\"name\":\"ready\",\"isDeprecated\":false,\"deprecationReason\":null,\"args\":[]},{\"name\":\"old\",\"isDeprecated\":true,\"deprecationReason\":\"sample reason\",\"args\":[{\"name\":\"x\"}]},{\"name\":\"unknown\",\"isDeprecated\":false,\"deprecationReason\":null}]}"}`, `[{"ordinal":1,"field":"ready","deprecated":false,"reason_present":false,"argument_count":0},{"ordinal":2,"field":"old","deprecated":true,"reason_present":true,"argument_count":1},{"ordinal":3,"field":"unknown","deprecated":false,"reason_present":false,"argument_count":null}]`, `{"text":"{\"kind\":\"OBJECT\",\"fields\":[{\"name\":\"dup\",\"isDeprecated\":false,\"deprecationReason\":null},{\"name\":\"dup\",\"isDeprecated\":true,\"deprecationReason\":null}]}"}`},
		{"api.audit_saved_graphql_page_overlap", `{"before":["a","b","c"],"after":["b","d","a"]}`, `{"shared":[{"before_ordinal":1,"after_ordinal":3},{"before_ordinal":2,"after_ordinal":1}],"before_only":[3],"after_only":[2]}`, `{"before":["a","a"],"after":[]}`},
		{"html.project_authored_radio_groups", `{"html":"<form id=f><input type=radio name=a checked required><input type=radio name=b><input type=radio name=a checked></form><input type=radio name=b form=f required><input type=radio name=a form=other checked>","form_id":"f"}`, `[{"group_ordinal":1,"members":2,"checked_authored":2,"required_authored":1},{"group_ordinal":2,"members":2,"checked_authored":0,"required_authored":1}]`, `{"html":"<form id=f></form><div id=f></div>","form_id":"f"}`},
		{"xml.project_selected_leaf_int64", `{"text":"<r><tick> -9223372036854775808 </tick><other>ignored</other><tick>9223372036854775807</tick></r>","name":{"namespace":"","local":"tick"}}`, `[{"element_ordinal":2,"value":-9223372036854775808},{"element_ordinal":4,"value":9223372036854775807}]`, `{"text":"<r><tick>01</tick></r>","name":{"namespace":"","local":"tick"}}`},
		{"openapi.project_named_additional_properties_profile", `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Map\":{\"type\":\"object\",\"additionalProperties\":{\"type\":\"integer\"}}}}}","name":"Map"}`, `{"declared":true,"mode":"typed","value_type":"integer"}`, `{"text":"{\"openapi\":\"3.1.0\",\"components\":{\"schemas\":{\"Map\":{\"type\":\"object\",\"additionalProperties\":{\"type\":\"integer\",\"minimum\":0}}}}}","name":"Map"}`},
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
