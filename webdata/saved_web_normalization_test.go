package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestSavedWebNormalizationFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	name := func(n string) al.Inputs { return al.Inputs{"local": n, "namespace": ""} }
	docs := `{"openapi":"3.1.0","paths":{"/demo":{"post":{"requestBody":{"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"properties":{"n":{"type":"integer","format":"int64"},"ok":{"type":"boolean"}},"required":["n"]}}}}}}}}`
	for _, x := range []struct {
		op   string
		in   al.Inputs
		want any
	}{
		{"openapi.compile_closed_scalar_body_rule", al.Inputs{"text": docs, "method": "POST", "path": "/demo", "body": "request"}, al.Inputs{"type": "object", "allow_extra": false, "fields": al.Inputs{"n": al.Inputs{"type": "int64"}, "ok": al.Inputs{"type": "bool"}}, "required": []any{"n"}}},
		{"html.extract_ordered_list_tree", al.Inputs{"html": `<ol><li>Outer<ol><li>Inner</li></ol></li><li>Next</li></ol>`}, []any{al.Inputs{"ordinal": int64(1), "parent_item": nil, "text": "Outer"}, al.Inputs{"ordinal": int64(2), "parent_item": int64(1), "text": "Inner"}, al.Inputs{"ordinal": int64(3), "parent_item": nil, "text": "Next"}}},
		{"html.project_picture_source_sets", al.Inputs{"html": `<picture><source media="(min-width: 20px)" srcset="tiny.png 1x"><img src="fallback.png"></picture>`}, []any{al.Inputs{"sources": []any{al.Inputs{"srcset": "tiny.png 1x", "sizes": nil, "type": nil, "media": "(min-width: 20px)"}}, "fallback": al.Inputs{"src": "fallback.png", "srcset": nil, "sizes": nil}}}},
		{"xml.project_relative_leaf_paths", al.Inputs{"text": "<r><p><a><b>007</b></a><b>ignore</b></p><p><a><b/></a></p><p/></r>", "parent": name("p"), "columns": []any{al.Inputs{"path": []any{name("a"), name("b")}, "output": "id"}}}, []any{al.Inputs{"id": "007"}, al.Inputs{"id": ""}, al.Inputs{"id": nil}}},
		{"http.resolve_saved_byte_range_request", al.Inputs{"values": []any{"bytes=2-999"}, "complete_length": int64(12)}, al.Inputs{"satisfiable": true, "start": int64(2), "end_exclusive": int64(12), "byte_count": int64(10)}},
		{"http.resolve_saved_byte_range_request", al.Inputs{"values": []any{"bytes=-1"}, "complete_length": int64(math.MaxInt64)}, al.Inputs{"satisfiable": true, "start": int64(math.MaxInt64 - 1), "end_exclusive": int64(math.MaxInt64), "byte_count": int64(1)}},
		{"http.resolve_saved_byte_range_request", al.Inputs{"values": []any{"bytes=12-"}, "complete_length": int64(12)}, al.Inputs{"satisfiable": false, "start": nil, "end_exclusive": nil, "byte_count": int64(0)}},
		{"http.reconcile_saved_cache_age", al.Inputs{"clock": al.Inputs{"sent": int64(20), "received": int64(25), "as_of": int64(29), "date": int64(10), "age": int64(7)}}, al.Inputs{"apparent_age": int64(15), "response_delay": int64(5), "resident_time": int64(4), "corrected_initial_age": int64(15), "current_age": int64(19)}},
		{"http.reconcile_saved_cache_age", al.Inputs{"clock": al.Inputs{"sent": int64(20), "received": int64(25), "as_of": int64(29), "date": nil, "age": int64(7)}}, al.Inputs{"apparent_age": nil, "response_delay": int64(5), "resident_time": int64(4), "corrected_initial_age": int64(12), "current_age": int64(16)}},
	} {
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", x.in, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, x.want) {
			t.Fatalf("%s got %v want %v err %v", x.op, got, x.want, e)
		}
	}
}
func TestSavedWebNormalizationRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{compileLocalOpenAPIBody, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"post":{"requestBody":{"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"properties":{"x":{"type":"string","minLength":1}}}}}}}}}}`, "method": "POST", "path": "/", "body": "request"}, al.Invalid},
		{extractLocalOrderedItems, al.Inputs{"html": "<ol><li>\x00</li></ol>"}, al.Invalid},
		{projectLocalPictureSets, al.Inputs{"html": "<picture><img><source></picture>"}, al.Invalid},
		{projectLocalXMLPaths, al.Inputs{"text": "<p><a/><a/></p>", "parent": al.Inputs{"local": "p", "namespace": ""}, "columns": []any{al.Inputs{"path": []any{al.Inputs{"local": "a", "namespace": ""}}, "output": "x"}}}, al.Conflict},
		{resolveLocalByteRequest, al.Inputs{"complete_length": int64(100), "values": []any{"bytes=2-4,5-9"}}, al.Invalid},
		{reconcileLocalCacheAge, al.Inputs{"clock": al.Inputs{"sent": int64(0), "received": int64(1), "as_of": int64(1), "date": nil, "age": int64(math.MaxInt64)}}, al.Limit},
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
