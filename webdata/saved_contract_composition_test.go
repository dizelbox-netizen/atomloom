package webdata

import (
	"context"
	"encoding/base64"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedContractCompositionFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want string }{
		{"openapi.prepare_saved_scalar_query", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/demo\":{\"post\":{\"parameters\":[{\"name\":\"count\",\"in\":\"query\",\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}},{\"name\":\"label\",\"in\":\"query\",\"schema\":{\"type\":\"string\"}}],\"requestBody\":{\"required\":true,\"content\":{\"application/json\":{}}}}}}}","method":"POST","path":"/demo","values":{"label":"hello world+1","count":-9223372036854775808}}`, `"count=-9223372036854775808&label=hello+world%2B1"`},
		{"openapi.audit_declared_request_media", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/demo\":{\"post\":{\"parameters\":[{\"name\":\"count\",\"in\":\"query\",\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}},{\"name\":\"label\",\"in\":\"query\",\"schema\":{\"type\":\"string\"}}],\"requestBody\":{\"required\":true,\"content\":{\"application/json\":{}}}}}}}","method":"POST","path":"/demo","content_type":["Application/JSON;charset=UTF-8"],"body_present":true}`, `{"body_declared":true,"body_required":true,"body_present":true,"content_type_present":true,"media_type_declared":true,"consistent":true}`},
		{"http.decode_saved_sse_events", `{"text":"event: update\r\nid: 0007\r\ndata: A\r\ndata: B\r\n\r\n: keepalive\r\ndata:\r\n\r\n"}`, `[{"ordinal":1,"event":"update","id":"0007","retry_ms":null,"data":"A\nB"},{"ordinal":2,"event":null,"id":null,"retry_ms":null,"data":""}]`},
		{"http.decode_saved_chunked_body", `{"wire_base64":"Mg0KAEENCjMNCkINCg0KMA0KDQo="}`, `{"body_base64":"AEFCDQo=","body_bytes":5,"chunks":2}`},
		{"http.choose_saved_language_offer", `{"values":["en;q=0.5,en-US;q=0,fr;q=0.750,*;q=0.1"],"offers":["en-US","en-GB","fr-CA"]}`, `{"selected":true,"offer_index":2,"quality_milli":750}`},
		{"html.project_table_header_associations", `{"html":"<table><tr><th id=\"region\">Region</th><th id=\"metric\">Metric</th></tr><tr><td headers=\"region metric\">7</td><td>8</td></tr></table>","index":0}`, `[{"cell_ordinal":1,"headers_attribute":true,"header_labels":["Region","Metric"]},{"cell_ordinal":2,"headers_attribute":false,"header_labels":[]}]`},
	} {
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
			t.Fatalf("%s got %v want %v err %v", x.op, got, want, e)
		}
	}
}
func TestSavedContractCompositionRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{prepareSavedScalarQuery, al.Inputs{"values": al.Inputs{"nested": al.Inputs{}}}, al.Invalid},
		{auditSavedRequestMedia, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"get":{}}}}`, "method": "GET", "path": "/", "content_type": []any{"text/plain", "text/plain"}, "body_present": true}, al.Invalid},
		{decodeSavedSSE, al.Inputs{"text": "data: unfinished\n"}, al.Invalid},
		{decodeSavedChunkFraming, al.Inputs{"wire_base64": base64.StdEncoding.EncodeToString([]byte("1\r\nA\r\n0\r\nTrailer: x\r\n\r\n"))}, al.Invalid},
		{chooseSavedLanguage, al.Inputs{"values": []any{"en"}, "offers": []any{"EN", "en"}}, al.Conflict},
		{projectSavedHeaderAssociations, al.Inputs{"html": `<table><tr><td headers="missing">v</td></tr></table>`, "index": int64(0)}, al.Invalid},
	} {
		if v, e := x.fn(t.Context(), x.in); v != nil || !al.Is(e, x.code) {
			t.Fatal("full refusal", v, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if v, e := x.fn(ctx, x.in); v != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel", v, e)
		}
	}
}
