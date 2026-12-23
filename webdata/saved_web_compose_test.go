package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebComposeOracle(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	doc := `{"openapi":"3.1.0","paths":{"/a":{"get":{"responses":{"201":{},"2XX":{},"default":{}}}}}}`
	for _, x := range []struct {
		op   string
		in   al.Inputs
		want any
	}{
		{"openapi.resolve_declared_status_selector", al.Inputs{"text": doc, "method": "GET", "path": "/a", "status": int64(201)}, al.Inputs{"selector": "201", "basis": "exact"}},
		{"openapi.resolve_declared_status_selector", al.Inputs{"text": doc, "method": "GET", "path": "/a", "status": int64(204)}, al.Inputs{"selector": "2XX", "basis": "range"}},
		{"openapi.resolve_declared_status_selector", al.Inputs{"text": doc, "method": "GET", "path": "/a", "status": int64(503)}, al.Inputs{"selector": "default", "basis": "default"}},
		{"openapi.bind_declared_path_segments", al.Inputs{"template": "/inventory/{item}/v1", "parameters": al.Inputs{"item": "0007"}}, "/inventory/0007/v1"},
		{"openapi.match_saved_path_segments", al.Inputs{"template": "/inventory/{item}/v1", "path": "/inventory/0007/v1"}, al.Inputs{"matched": true, "parameters": al.Inputs{"item": "0007"}}},
		{"openapi.match_saved_path_segments", al.Inputs{"template": "/inventory/{item}/v1", "path": "/inventory/0007/v2"}, al.Inputs{"matched": false, "parameters": al.Inputs{}}},
		{"html.project_table_body_records", al.Inputs{"html": `<table><thead><tr><th>Code</th><th>Level</th></tr></thead><tbody><tr><td rowspan=2>0007</td><td>low</td></tr><tr><td>high</td></tr></tbody></table>`, "index": int64(0), "skip_rows": int64(1), "columns": []any{"code", "level"}}, []any{al.Inputs{"code": "0007", "level": "low"}, al.Inputs{"code": "0007", "level": "high"}}},
		{"xml.project_expanded_tree_index", al.Inputs{"text": `<r xmlns="urn:x"><a><z xmlns=""/></a><b/></r>`}, []any{al.Inputs{"ordinal": int64(1), "parent_ordinal": nil, "sibling_ordinal": int64(1), "local": "r", "namespace": "urn:x"}, al.Inputs{"ordinal": int64(2), "parent_ordinal": int64(1), "sibling_ordinal": int64(1), "local": "a", "namespace": "urn:x"}, al.Inputs{"ordinal": int64(3), "parent_ordinal": int64(2), "sibling_ordinal": int64(1), "local": "z", "namespace": ""}, al.Inputs{"ordinal": int64(4), "parent_ordinal": int64(1), "sibling_ordinal": int64(2), "local": "b", "namespace": "urn:x"}}},
		{"http.choose_offered_content_coding", al.Inputs{"values": []any{"gzip;q=0, *;q=0.7, identity;q=0.4"}, "offers": []any{"gzip", "br", "identity"}}, al.Inputs{"selected": true, "offer_index": int64(1), "quality_milli": int64(700)}},
		{"http.choose_offered_content_coding", al.Inputs{"values": []any{""}, "offers": []any{"br", "identity"}}, al.Inputs{"selected": true, "offer_index": int64(1), "quality_milli": int64(1000)}},
		{"http.choose_offered_content_coding", al.Inputs{"values": []any{"*;q=0"}, "offers": []any{"br", "identity"}}, al.Inputs{"selected": false, "offer_index": nil, "quality_milli": nil}},
	} {
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", x.in, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, x.want) {
			t.Fatalf("%s got %#v want %#v, %v", x.op, got, x.want, e)
		}
	}
}
func TestSavedWebComposeRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{resolveLocalStatusSelector, al.Inputs{"status": int64(600)}, al.Invalid},
		{bindLocalPathSegments, al.Inputs{"template": "/{x}", "parameters": al.Inputs{"x": ".."}}, al.Invalid},
		{matchLocalPathSegments, al.Inputs{"template": "/{x}", "path": "/x%2fy"}, al.Invalid},
		{projectLocalTableBody, al.Inputs{"html": "<table><tr><th>x</th></tr></table>", "index": int64(0), "skip_rows": int64(0), "columns": []any{"x"}}, al.Invalid},
		{projectLocalXMLIndex, al.Inputs{"text": "<p:a/>"}, al.Invalid},
		{chooseLocalCoding, al.Inputs{"values": []any{"Gzip,gzip"}, "offers": []any{"gzip"}}, al.Conflict},
	} {
		if v, e := x.fn(t.Context(), x.in); v != nil || !al.Is(e, x.code) {
			t.Fatal("whole refusal mismatch", v, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if v, e := x.fn(ctx, x.in); v != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel mismatch", v, e)
		}
	}
}
