package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebPostprocessingFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want string }{
		{"html.project_jsonld_named_properties", `{"html":"<script type=\"application/ld+json\">{\"@graph\":[{\"@type\":[\"Thing\",\"Article\"],\"name\":\"Example\",\"version\":9223372036854775807},{\"@type\":\"Other\"}]}</script>","type":"Article","fields":["name","version","absent"]}`, `[{"name":"Example","version":9223372036854775807,"absent":null}]`},
		{"html.project_authored_download_links", `{"html":"<a href=\"/sample\" download=\"\">File</a><a href=\"/x\">ignored</a>"}`, `[{"ordinal":1,"href":"/sample","suggested_name":""}]`},
		{"http.compare_saved_media_parameters", `{"before":["TEXT/plain;charset=UTF-8;note=a;legacy=1"],"after":["text/plain;charset=UTF-8;note=b;new=1"]}`, `{"same_media_type":true,"unchanged_parameters":1,"changed_parameters":1,"removed_parameters":1,"added_parameters":1,"same_declaration":false}`},
		{"http.audit_saved_method_status_body", `{"method":"CONNECT","status":200,"body_bytes":4}`, `{"basis":"tunnel_not_body","body_allowed":false,"consistent":false}`},
		{"openapi.project_declared_operation_links", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"get\":{\"responses\":{\"200\":{\"links\":{\"metadata\":{\"operationId\":\"describe\"}}}}}},\"/b\":{\"get\":{\"operationId\":\"describe\"}}}}","method":"GET","path":"/a","status_selector":"200"}`, `[{"name":"metadata","operation_id":"describe","method":"GET","path":"/b"}]`},
		{"feed.normalize_enclosure_declarations", `{"rows":[{"id":"0007","length":"0009","media":"IMAGE/PNG; note=fictional"},{"id":"0011","length":null,"media":null}]}`, `[{"id":"0007","declared_bytes":9,"media_type":"image/png"},{"id":"0011","declared_bytes":null,"media_type":null}]`},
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
func TestSavedWebPostprocessingRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{projectSavedJSONLDProperties, al.Inputs{"html": `<script type="application/ld+json">{"@type":"Thing","value":[]}</script>`, "type": "Thing", "fields": []any{"value"}}, al.Invalid},
		{projectSavedDownloadLinks, al.Inputs{"html": `<a download>Missing</a>`}, al.Invalid},
		{compareSavedMediaParams, al.Inputs{"before": []any{"text/html;tail=x;TAIL=y"}, "after": []any{"text/html"}}, al.Invalid},
		{auditSavedGenericBody, al.Inputs{"method": "GET", "status": int64(600), "body_bytes": int64(0)}, al.Invalid},
		{projectSavedOperationLinks, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/":{"get":{"responses":{"200":{"links":{"x":{"operationId":"missing"}}}}}}}}`, "method": "GET", "path": "/", "status_selector": "200"}, al.Unavailable},
		{normalizeSavedEnclosureRecords, al.Inputs{"rows": []any{al.Inputs{"id": "x", "length": "9223372036854775808", "media": nil}}}, al.Limit},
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
