package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestWebDocumentContractReceipts(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	spec := `{"openapi":"3.1.0","paths":{"/p":{"post":{"requestBody":{"required":true,"content":{"TEXT/PLAIN":{},"application/json":{}}},"responses":{"201":{"content":{"Application/JSON":{}}},"204":{}}}}}}`
	name := func(local, ns string) al.Inputs { return al.Inputs{"local": local, "namespace": ns} }
	for _, x := range []struct {
		op   string
		in   al.Inputs
		want any
	}{
		{"openapi.project_declared_request_media", al.Inputs{"text": spec, "method": "POST", "path": "/p"}, al.Inputs{"declared": true, "required": true, "media_types": []any{"application/json", "text/plain"}}},
		{"openapi.project_declared_response_media", al.Inputs{"text": spec, "method": "POST", "path": "/p", "status_selector": "201"}, al.Inputs{"has_content": true, "media_types": []any{"application/json"}}},
		{"openapi.project_declared_response_media", al.Inputs{"text": spec, "method": "POST", "path": "/p", "status_selector": "204"}, al.Inputs{"has_content": false, "media_types": []any{}}},
		{"xml.project_direct_child_attributes", al.Inputs{"text": `<r xmlns:k="urn:k"><p><i k:x="first" x="second"/><i x=""/><wrap><i x="ignored"/></wrap></p><i x="ignored"/></r>`, "parent": name("p", ""), "child": name("i", ""), "columns": []any{al.Inputs{"name": name("x", "urn:k"), "output": "qualified"}, al.Inputs{"name": name("x", ""), "output": "literal"}}}, []any{al.Inputs{"qualified": "first", "literal": "second"}, al.Inputs{"qualified": nil, "literal": ""}}},
		{"html.project_table_header_keys", al.Inputs{"html": `<table><thead><tr><th rowspan=2>Site</th><th colspan=2>Measure</th></tr><tr><th>Low</th><th>High</th></tr></thead><tbody><tr><td>I</td><td>0</td><td>1</td></tr></tbody></table>`, "index": int64(0), "header_rows": int64(2)}, []any{al.Inputs{"column": int64(0), "key": "Site"}, al.Inputs{"column": int64(1), "key": "Measure / Low"}, al.Inputs{"column": int64(2), "key": "Measure / High"}}},
		{"http.decode_cross_origin_isolation_metadata", al.Inputs{"coop": []any{" same-origin "}, "coep": []any{"credentialless"}}, al.Inputs{"coop": "same-origin", "coep": "credentialless", "declares_isolating_pair": true}},
		{"http.decode_cross_origin_isolation_metadata", al.Inputs{"coop": []any{"same-origin-allow-popups"}, "coep": []any{}}, al.Inputs{"coop": "same-origin-allow-popups", "coep": nil, "declares_isolating_pair": false}},
		{"http.decode_referrer_policy_tokens", al.Inputs{"values": []any{"no-referrer, unknown-secret", "strict-origin, no-referrer"}}, al.Inputs{"recognized": []any{"no-referrer", "strict-origin", "no-referrer"}, "ignored_count": int64(1), "last_recognized": "no-referrer"}},
	} {
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", x.in, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, x.want) {
			t.Fatalf("%s got %v want %v err %v", x.op, got, x.want, e)
		}
	}
}
func TestWebDocumentContractRefusesWhole(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{projectDeclaredRequestMedia, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"post":{"requestBody":{"content":{"application/json":{},"Application/JSON":{}}}}}}}`, "method": "POST", "path": "/"}, al.Conflict},
		{projectDeclaredResponseMedia, al.Inputs{"text": "", "method": "GET", "path": "/", "status_selector": "999"}, al.Invalid},
		{projectDirectChildAttrs, al.Inputs{"text": "<a/>", "parent": al.Inputs{"local": "p", "namespace": ""}, "child": al.Inputs{"local": "x", "namespace": ""}, "columns": []any{}}, al.Invalid},
		{projectTableHeaderKeys, al.Inputs{"html": "<table><tr><th>X</th><th>X</th></tr></table>", "index": int64(0), "header_rows": int64(1)}, al.Conflict},
		{decodeIsolationDeclarations, al.Inputs{"coop": []any{"same-origin", "same-origin"}, "coep": []any{}}, al.Invalid},
		{decodeReferrerPolicies, al.Inputs{"values": []any{"same-origin, "}}, al.Invalid},
	} {
		if v, e := x.fn(t.Context(), x.in); v != nil || !al.Is(e, x.code) {
			t.Fatal("whole refusal", v, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if v, e := x.fn(ctx, x.in); v != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel", v, e)
		}
	}
}
