package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"math"
	"reflect"
	"testing"
)

func TestSavedFieldTransformFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	queryDoc := `{"openapi":"3.1.0","paths":{"/q":{"parameters":[{"in":"query","name":"n","required":true,"schema":{"type":"integer","format":"int64"}}],"get":{"parameters":[{"in":"query","name":"ok","schema":{"type":"boolean"}},{"in":"query","name":"ref","schema":{"type":"string"}}]}}}}`
	for _, x := range []struct {
		op   string
		in   al.Inputs
		want any
	}{
		{"html.project_selected_text_fields", al.Inputs{"html": `<main><p>Visible <b>text</b></p></main>`, "fields": []any{al.Inputs{"name": "label", "selector": "main > p", "required": true}, al.Inputs{"name": "extra", "selector": ".missing", "required": false}}}, al.Inputs{"label": "Visible text", "extra": nil}},
		{"html.project_named_meta_fields", al.Inputs{"html": `<head><meta name=Source content="A"><meta name=source><meta name=source content=""><meta property=source content=ignored></head><body><meta name=source content=ignored></body>`, "names": []any{"Source", "absent"}}, al.Inputs{"source": []any{"A", nil, ""}, "absent": []any{}}},
		{"html.extract_hreflang_alternates", al.Inputs{"html": `<head><link rel=alternate hreflang=en-US href="/en"><link rel="alternate other" hreflang=x-default href="/"></head>`}, []any{al.Inputs{"language": "en-us", "href": "/en"}, al.Inputs{"language": "x-default", "href": "/"}}},
		{"xml.project_scalar_content_runs", al.Inputs{"text": `<r xmlns:p="urn:p"><a>one<!-- ignore -->&amp;<p:b>ignored</p:b>two</a><a/></r>`, "target": al.Inputs{"local": "a", "namespace": ""}}, []any{al.Inputs{"occurrence": int64(1), "runs": []any{al.Inputs{"kind": "text", "text": "one&"}, al.Inputs{"kind": "element", "local": "b", "namespace": "urn:p"}, al.Inputs{"kind": "text", "text": "two"}}}, al.Inputs{"occurrence": int64(2), "runs": []any{}}}},
		{"openapi.bind_saved_scalar_query_inputs", al.Inputs{"text": queryDoc, "method": "GET", "path": "/q", "query": "n=-9223372036854775808&ok=false&ref=0007"}, al.Inputs{"n": int64(math.MinInt64), "ok": false, "ref": "0007"}},
		{"http.audit_saved_if_range_response", al.Inputs{"condition": []any{`"saved"`}, "current_etag": []any{`"saved"`}, "last_modified": al.Inputs{"unix": nil, "strong": false}, "status": int64(206)}, al.Inputs{"basis": "etag", "matched": true, "expected_status": int64(206), "status_consistent": true}},
		{"http.audit_saved_if_range_response", al.Inputs{"condition": []any{`W/"saved"`}, "current_etag": []any{`"saved"`}, "last_modified": al.Inputs{"unix": nil, "strong": false}, "status": int64(206)}, al.Inputs{"basis": "etag", "matched": false, "expected_status": int64(200), "status_consistent": false}},
		{"http.audit_saved_if_range_response", al.Inputs{"condition": []any{"Thu, 01 Jan 1970 00:00:00 GMT"}, "current_etag": []any{}, "last_modified": al.Inputs{"unix": int64(0), "strong": true}, "status": int64(206)}, al.Inputs{"basis": "date", "matched": true, "expected_status": int64(206), "status_consistent": true}},
	} {
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", x.in, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, x.want) {
			t.Fatalf("%s got %v want %v err %v", x.op, got, x.want, e)
		}
	}
}
func TestSavedFieldTransformRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{projectSavedTextFields, al.Inputs{"html": "<p>a</p><p>b</p>", "fields": []any{al.Inputs{"name": "v", "selector": "p", "required": false}}}, al.Conflict},
		{projectSavedMetaFields, al.Inputs{"html": "", "names": []any{"A", "a"}}, al.Conflict},
		{extractSavedAlternates, al.Inputs{"html": `<head><link rel=alternate hreflang=en href="/a"><link rel=alternate hreflang=EN href="/b"></head>`}, al.Conflict},
		{projectSavedXMLRuns, al.Inputs{"text": "<p:a/>", "target": al.Inputs{"local": "a", "namespace": ""}}, al.Invalid},
		{projectSavedXMLRuns, al.Inputs{"text": `<?xml version="1.0"?><a>plain</a>`, "target": al.Inputs{"local": "a", "namespace": ""}}, al.Invalid},
		{bindSavedOpenAPIQuery, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"get":{"parameters":[{"in":"query","name":"n","schema":{"type":"integer","format":"int64"}}]}}}}`, "method": "GET", "path": "/", "query": "n=007"}, al.Invalid},
		{auditSavedIfRange, al.Inputs{"condition": []any{"Thu, 01 Jan 1970 00:00:00 GMT"}, "current_etag": []any{}, "last_modified": al.Inputs{"unix": nil, "strong": true}, "status": int64(206)}, al.Invalid},
	} {
		if v, e := x.fn(t.Context(), x.in); v != nil || !al.Is(e, x.code) {
			t.Fatal("full refusal mismatch", v, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if v, e := x.fn(ctx, x.in); v != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel mismatch", v, e)
		}
	}
}
