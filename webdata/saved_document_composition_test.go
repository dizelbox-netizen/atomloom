package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestSavedDocumentCompositionOracle(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct {
		op   string
		in   al.Inputs
		want any
	}{
		{"html.extract_definition_list_groups", al.Inputs{"index": int64(0), "html": `<dl><dt>One</dt><dt>Uno</dt><dd>First</dd><dd>Early</dd><dt>Two</dt><dd><b>Next</b></dd></dl>`}, []any{al.Inputs{"terms": []any{"One", "Uno"}, "definitions": []any{"First", "Early"}}, al.Inputs{"terms": []any{"Two"}, "definitions": []any{"Next"}}}},
		{"html.build_heading_hierarchy", al.Inputs{"html": `<h2>A</h2><h4>B</h4><h3>C</h3><h1>D</h1>`}, []any{al.Inputs{"ordinal": int64(1), "level": int64(2), "text": "A", "parent_ordinal": nil}, al.Inputs{"ordinal": int64(2), "level": int64(4), "text": "B", "parent_ordinal": int64(1)}, al.Inputs{"ordinal": int64(3), "level": int64(3), "text": "C", "parent_ordinal": int64(1)}, al.Inputs{"ordinal": int64(4), "level": int64(1), "text": "D", "parent_ordinal": nil}}},
		{"http.decode_accept_language_ranges", al.Inputs{"values": []any{"EN-us;q=0.025, zh-Hant;q=1.0", "*;q=0"}}, []any{al.Inputs{"range": "en-us", "quality_milli": int64(25)}, al.Inputs{"range": "zh-hant", "quality_milli": int64(1000)}, al.Inputs{"range": "*", "quality_milli": int64(0)}}},
		{"http.evaluate_saved_retry_window", al.Inputs{"values": []any{"5"}, "reference_unix": int64(100), "earliest": int64(104), "deadline": int64(105)}, al.Inputs{"within_window": true, "earliest_admissible_unix": int64(105)}},
		{"http.evaluate_saved_retry_window", al.Inputs{"values": []any{"5"}, "reference_unix": int64(math.MaxInt64 - 1), "earliest": int64(math.MaxInt64), "deadline": int64(math.MaxInt64)}, al.Inputs{"within_window": false, "earliest_admissible_unix": nil}},
		{"openapi.project_declared_response_headers", al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/demo":{"get":{"responses":{"200":{"headers":{"X-Z":{},"X-A":{"required":true,"example":"not emitted"}}}}}}}}`, "method": "GET", "path": "/demo", "status_selector": "200"}, []any{al.Inputs{"name": "x-a", "required": true}, al.Inputs{"name": "x-z", "required": false}}},
		{"xml.project_expanded_child_sequence", al.Inputs{"text": `<r xmlns:q="fixture"><p><q:z/><a/><q:z/></p><p/></r>`, "parent": al.Inputs{"local": "p", "namespace": ""}}, []any{al.Inputs{"parent_ordinal": int64(1), "children": []any{al.Inputs{"local": "z", "namespace": "fixture"}, al.Inputs{"local": "a", "namespace": ""}, al.Inputs{"local": "z", "namespace": "fixture"}}}, al.Inputs{"parent_ordinal": int64(2), "children": []any{}}}},
	} {
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", x.in, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, x.want) {
			t.Fatalf("%s got %v want %v err %v", x.op, got, x.want, e)
		}
	}
}
func TestSavedDocumentCompositionRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{extractDefinitionGroups, al.Inputs{"html": "<dl><dd>orphan</dd></dl>", "index": int64(0)}, al.Invalid},
		{buildHeadingHierarchy, al.Inputs{"html": "<h1>\x00</h1>"}, al.Invalid},
		{decodeSavedLanguageRanges, al.Inputs{"values": []any{"en;q=1.01"}}, al.Invalid},
		{decodeSavedLanguageRanges, al.Inputs{"values": []any{"en,EN"}}, al.Conflict},
		{evaluateSavedRetryWindow, al.Inputs{"values": []any{"4"}, "reference_unix": int64(8), "earliest": int64(7), "deadline": int64(9)}, al.Invalid},
		{projectSavedResponseHeaders, al.Inputs{"text": "{}", "method": "GET", "path": "/", "status_selector": "9XX"}, al.Invalid},
		{projectExpandedChildren, al.Inputs{"text": "<f:p/>", "parent": al.Inputs{"local": "p", "namespace": ""}}, al.Invalid},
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
