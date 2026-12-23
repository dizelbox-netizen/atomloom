package webdata

import (
	"context"
	"math"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
)

func TestSavedWebTransformRegisteredOracles(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	xmlName := func(s string) al.Inputs { return al.Inputs{"namespace": "urn:demo", "local": s} }
	for _, x := range []struct {
		op   string
		in   al.Inputs
		want any
	}{
		{"http.decode_accept_ranges", al.Inputs{"values": []any{" TEXT/html;q=0.025, text/*;q=1.000", "*/*;q=0."}}, []any{al.Inputs{"type": "text", "subtype": "html", "quality_milli": int64(25)}, al.Inputs{"type": "text", "subtype": "*", "quality_milli": int64(1000)}, al.Inputs{"type": "*", "subtype": "*", "quality_milli": int64(0)}}},
		{"http.choose_offered_media_type", al.Inputs{"values": []any{"text/html;q=0,text/*;q=0.5,application/json;q=0.5,*/*;q=0.9"}, "offers": []any{"text/html", "text/plain", "APPLICATION/JSON", "image/png"}}, al.Inputs{"selected": true, "offer_index": int64(3), "quality_milli": int64(900), "specificity": int64(0)}},
		{"http.choose_offered_media_type", al.Inputs{"values": []any{"text/html;q=0,*/*"}, "offers": []any{"text/html"}}, al.Inputs{"selected": false, "offer_index": nil, "quality_milli": nil, "specificity": nil}},
		{"http.choose_offered_media_type", al.Inputs{"values": []any{"text/*;q=0.5,application/json;q=0.5"}, "offers": []any{"text/plain", "application/json"}}, al.Inputs{"selected": true, "offer_index": int64(1), "quality_milli": int64(500), "specificity": int64(2)}},
		{"http.normalize_rate_limit_counters", al.Inputs{"limit": int64(12), "remaining": int64(4), "reset": int64(1), "reference_unix": int64(math.MaxInt64 - 1), "reset_kind": "delay_seconds"}, al.Inputs{"limit": int64(12), "remaining": int64(4), "used": int64(8), "reset_unix": int64(math.MaxInt64), "seconds_until_reset": int64(1), "reset_reached": false}},
		{"html.extract_time_values", al.Inputs{"html": `<time datetime="2024-02-29">secret</time><template><time>hidden</time></template><time>secret</time><time datetime="2025-01-01T03:04:05Z"></time>`}, []any{al.Inputs{"kind": "date", "value": "2024-02-29"}, al.Inputs{"kind": "unspecified", "value": nil}, al.Inputs{"kind": "utc_second", "value": "2025-01-01T03:04:05Z"}}},
		{"html.extract_schema_type_records", al.Inputs{"html": `<div itemscope itemtype="http://schema.org/Thing https://schema.org/Product" itemid=secret><div itemscope></div></div>`}, []any{al.Inputs{"scope_ordinal": int64(1), "types": []any{"Thing", "Product"}}, al.Inputs{"scope_ordinal": int64(2), "types": []any{}}}},
		{"xml.project_direct_child_text", al.Inputs{"text": `<r xmlns:p="urn:demo"><p:item><p:a> A &amp; B </p:a></p:item><p:item><p:b/></p:item></r>`, "parent": xmlName("item"), "columns": []any{al.Inputs{"name": xmlName("a"), "output": "first"}, al.Inputs{"name": xmlName("b"), "output": "second"}}}, []any{al.Inputs{"first": " A & B ", "second": nil}, al.Inputs{"first": nil, "second": ""}}},
	} {
		got, e := c.Invoke(t.Context(), x.op+"@1.0.0", x.in, al.Limits{})
		if e != nil || !reflect.DeepEqual(got, x.want) {
			t.Fatalf("%s got %v want %v err %v", x.op, got, x.want, e)
		}
	}
}
func TestSavedWebTransformRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{decodeSavedAcceptRanges, al.Inputs{"values": []any{"text/html;q=1.001"}}, al.Invalid},
		{decodeSavedAcceptRanges, al.Inputs{"values": []any{"text/html, TEXT/html"}}, al.Conflict},
		{chooseSavedMediaOffer, al.Inputs{"values": []any{"*/*"}, "offers": []any{"text/html", "TEXT/HTML"}}, al.Conflict},
		{normalizeSavedRateCounters, al.Inputs{"limit": int64(1), "remaining": int64(1), "reset": int64(1), "reference_unix": int64(math.MaxInt64), "reset_kind": "delay_seconds"}, al.Limit},
		{extractSavedHTMLTimes, al.Inputs{"html": `<time datetime="2023-02-29"></time>`}, al.Invalid},
		{extractSavedSchemaTypes, al.Inputs{"html": `<div itemscope itemtype="https://other.invalid/Item"></div>`}, al.Invalid},
		{projectXMLChildText, al.Inputs{"text": "<p><x/><x/></p>", "parent": al.Inputs{"local": "p", "namespace": ""}, "columns": []any{al.Inputs{"name": al.Inputs{"local": "x", "namespace": ""}, "output": "x"}}}, al.Conflict},
	} {
		if got, e := x.fn(t.Context(), x.in); got != nil || !al.Is(e, x.code) {
			t.Fatal("full refusal mismatch", got, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if got, e := x.fn(ctx, x.in); got != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancellation mismatch", got, e)
		}
	}
}
