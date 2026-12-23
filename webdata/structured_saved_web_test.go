package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestStructuredSavedWebFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	n := func(local, ns string) al.Inputs { return al.Inputs{"local": local, "namespace": ns} }
	span := func(a, b int64, s any) al.Inputs { return al.Inputs{"first": a, "end_exclusive": b, "selector": s} }
	for _, x := range []struct {
		op   string
		in   al.Inputs
		want any
	}{
		{"html.extract_heading_sections", al.Inputs{"html": `<p>Ignored</p><h2>First</h2><p>one <em>two</em></p><h4>Second</h4><template>ignored</template>`}, []any{al.Inputs{"ordinal": int64(1), "level": int64(2), "heading": "First", "body": "one two"}, al.Inputs{"ordinal": int64(2), "level": int64(4), "heading": "Second", "body": ""}}},
		{"html.evaluate_selector_contract", al.Inputs{"html": `<main><i class=x title=secret></i><i></i></main>`, "rules": []any{al.Inputs{"name": "one", "selector": ".x", "min": int64(1), "max": int64(1)}, al.Inputs{"name": "three", "selector": "main i", "min": int64(3), "max": int64(4)}}}, []any{al.Inputs{"ordinal": int64(1), "name": "one", "matches": int64(1), "within": true}, al.Inputs{"ordinal": int64(2), "name": "three", "matches": int64(2), "within": false}}},
		{"xml.project_expanded_ancestor_paths", al.Inputs{"text": `<r xmlns="outer"><a><b xmlns=""><x/></b></a><b xmlns=""/></r>`, "target": n("b", "")}, []any{al.Inputs{"occurrence": int64(1), "ancestors": []any{n("r", "outer"), n("a", "outer")}}, al.Inputs{"occurrence": int64(2), "ancestors": []any{n("r", "outer")}}}},
		{"openapi.project_response_status_intervals", al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"get":{"responses":{"201":{},"2XX":{},"402":{}}}}}}`, "method": "GET", "path": "/"}, []any{span(100, 200, nil), span(200, 201, "2XX"), span(201, 202, "201"), span(202, 300, "2XX"), span(300, 402, nil), span(402, 403, "402"), span(403, 600, nil)}},
		{"http.project_cache_control_budget", al.Inputs{"values": []any{"max-age=90, s-maxage=4, no-store, ignored=opaque"}, "scope": "shared"}, al.Inputs{"declared_budget_seconds": int64(4), "basis": "s-maxage", "no_store": true, "no_cache": false, "private": false, "must_revalidate": false}},
		{"http.project_cache_control_budget", al.Inputs{"values": []any{"max-age=90, s-maxage=4, no-cache, private, must-revalidate"}, "scope": "private"}, al.Inputs{"declared_budget_seconds": int64(90), "basis": "max-age", "no_store": false, "no_cache": true, "private": true, "must_revalidate": true}},
		{"http.project_link_relation_targets", al.Inputs{"value": `</a>; rel=first, </b>; rel="next alternate", </b>; rel=next; type="text/html"`, "relation": "next"}, []any{al.Inputs{"field_ordinal": int64(2), "href": "/b", "media_type": ""}, al.Inputs{"field_ordinal": int64(3), "href": "/b", "media_type": "text/html"}}},
	} {
		v, e := c.Invoke(t.Context(), x.op+"@1.0.0", x.in, al.Limits{})
		if e != nil || !reflect.DeepEqual(v, x.want) {
			t.Fatalf("%s got %v want %v err %v", x.op, v, x.want, e)
		}
	}
}
func TestStructuredSavedWebRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{extractSavedHeadingSections, al.Inputs{"html": "<h1>\x00</h1>"}, al.Invalid},
		{evaluateSavedSelectors, al.Inputs{"html": "", "rules": []any{al.Inputs{"name": "r", "selector": "div", "min": int64(2), "max": int64(1)}}}, al.Invalid},
		{projectSavedAncestorPaths, al.Inputs{"text": "<undeclared:x/>", "target": al.Inputs{"local": "x", "namespace": ""}}, al.Invalid},
		{projectSavedStatusIntervals, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"get":{"responses":{"20X":{}}}}}}`, "method": "GET", "path": "/"}, al.Invalid},
		{projectSavedCacheBudget, al.Inputs{"values": []any{"max-age=10, MAX-AGE=10"}, "scope": "shared"}, al.Conflict},
		{projectSavedRelations, al.Inputs{"value": "</a>; rel=next", "relation": "not-supported"}, al.Invalid},
	} {
		if v, e := x.fn(t.Context(), x.in); v != nil || !al.Is(e, x.code) {
			t.Fatal("whole refusal", v, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if v, e := x.fn(ctx, x.in); v != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancellation", v, e)
		}
	}
}
