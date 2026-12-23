package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebIntakeTypedReceipts(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, input, want string }{
		{"html.project_selected_data_records", `{"html":"<article data-id=\"0007\" data-state=\"\"></article><article data-id=\"0010\"></article>","selector":"article","columns":[{"attribute":"data-id","output":"id"},{"attribute":"data-state","output":"state"}]}`, `[{"id":"0007","state":""},{"id":"0010","state":null}]`},
		{"xml.project_named_leaf_values", `{"text":"<root><item>007</item><wrap><item/></wrap></root>","target":{"namespace":"","local":"item"}}`, `[{"ordinal":1,"depth":1,"text":"007"},{"ordinal":2,"depth":2,"text":""}]`},
		{"http.normalize_saved_deprecation_window", `{"deprecation":["@-1"],"sunset":["Thu, 01 Jan 1970 00:00:00 GMT"],"as_of":-1}`, `{"deprecation_unix":-1,"sunset_unix":0,"ordered":true,"deprecation_reached":true,"sunset_reached":false}`},
		{"http.audit_saved_partial_content_window", `{"content_range":["bytes 10-19/100"],"complete_length":100,"start":10,"end_exclusive":20,"body_bytes":9}`, `{"same_window":true,"complete_length_known":true,"same_complete_length":true,"body_matches_declaration":false,"body_matches_expected_window":false}`},
		{"openapi.bind_saved_scalar_path_inputs", `{"text":"{\"openapi\":\"3.1.0\",\"servers\":[{\"url\":\"https://{region}.example.invalid/{version}\",\"variables\":{\"region\":{\"default\":\"eu\",\"enum\":[\"us\",\"eu\"]},\"version\":{\"default\":\"v1\"}}}],\"paths\":{\"/items/{id}\":{\"get\":{\"parameters\":[{\"in\":\"path\",\"name\":\"id\",\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}}]}}}}","method":"GET","template":"/items/{id}","saved_path":"/items/-9223372036854775808"}`, `{"id":-9223372036854775808}`},
		{"openapi.project_declared_server_template_variables", `{"text":"{\"openapi\":\"3.1.0\",\"servers\":[{\"url\":\"https://{region}.example.invalid/{version}\",\"variables\":{\"region\":{\"default\":\"eu\",\"enum\":[\"us\",\"eu\"]},\"version\":{\"default\":\"v1\"}}}],\"paths\":{\"/items/{id}\":{\"get\":{\"parameters\":[{\"in\":\"path\",\"name\":\"id\",\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}}]}}}}"}`, `[{"server_ordinal":1,"name":"region","enum_count":2,"default_enum_index":1},{"server_ordinal":1,"name":"version","enum_count":0,"default_enum_index":null}]`},
	} {
		in, e := al.Decode([]byte(x.input))
		if e != nil {
			t.Fatal(e)
		}
		want, e := al.Decode([]byte(x.want))
		if e != nil {
			t.Fatal(e)
		}
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", in.(al.Inputs), al.Limits{})
		if e != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s got %v want %v err %v", x.op, got, want, e)
		}
	}
}
func TestSavedWebIntakeRefusal(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{projectSavedDataRecords, al.Inputs{"html": "", "selector": "p", "columns": []any{al.Inputs{"attribute": "href", "output": "bad"}}}, al.Invalid},
		{projectSavedNamedLeaves, al.Inputs{"text": "<a><b/></a>", "target": al.Inputs{"local": "a", "namespace": ""}}, al.Invalid},
		{normalizeSavedDeprecation, al.Inputs{"deprecation": []any{"@01"}, "sunset": []any{}, "as_of": int64(0)}, al.Invalid},
		{auditSavedPartialWindow, al.Inputs{"content_range": []any{"bytes */8"}, "complete_length": int64(8), "start": int64(0), "end_exclusive": int64(2), "body_bytes": int64(2)}, al.Invalid},
		{bindSavedScalarPath, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/{n}":{"get":{"parameters":[{"name":"n","in":"path","required":true,"schema":{"type":"integer","format":"int64"}}]}}}}`, "method": "GET", "template": "/{n}", "saved_path": "/007"}, al.Invalid},
		{projectSavedServerVariables, al.Inputs{"text": `{"openapi":"3.1.0","paths":{},"servers":[{"url":"https://{region}.example.invalid"}]}`}, al.Invalid},
	} {
		if got, e := x.fn(t.Context(), x.in); got != nil || !al.Is(e, x.code) {
			t.Fatal("whole refusal", got, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if got, e := x.fn(ctx, x.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel", got, e)
		}
	}
}
