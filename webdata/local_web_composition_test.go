package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestLocalWebCompositionFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want string }{
		{"openapi.prepare_local_request_record", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/items/{id}\":{\"post\":{\"parameters\":[{\"name\":\"id\",\"in\":\"path\",\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}},{\"name\":\"label\",\"in\":\"query\",\"required\":false,\"schema\":{\"type\":\"string\"}}],\"requestBody\":{\"content\":{\"application/json\":{\"schema\":{\"type\":\"object\",\"additionalProperties\":false,\"properties\":{\"count\":{\"type\":\"integer\",\"format\":\"int64\"},\"active\":{\"type\":\"boolean\"}},\"required\":[\"count\"]}}}}}}}}","method":"POST","template":"/items/{id}","path_values":{"id":-1},"query_values":{"label":"A+B C"}}`, `{"method":"POST","target":"/items/-1?label=A%2BB+C"}`},
		{"openapi.bind_saved_json_request_body", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/items/{id}\":{\"post\":{\"parameters\":[{\"name\":\"id\",\"in\":\"path\",\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}},{\"name\":\"label\",\"in\":\"query\",\"required\":false,\"schema\":{\"type\":\"string\"}}],\"requestBody\":{\"content\":{\"application/json\":{\"schema\":{\"type\":\"object\",\"additionalProperties\":false,\"properties\":{\"count\":{\"type\":\"integer\",\"format\":\"int64\"},\"active\":{\"type\":\"boolean\"}},\"required\":[\"count\"]}}}}}}}}","method":"POST","path":"/items/{id}","body":"{\"count\":9223372036854775807,\"active\":false}"}`, `{"count":9223372036854775807,"active":false}`},
		{"html.project_svg_viewbox_records", `{"html":"<svg viewBox=\"-1 0 24 48\" aria-label=\"Synthetic\"><path/></svg><svg></svg>"}`, `[{"ordinal":1,"x":-1,"y":0,"width":24,"height":48,"authored_label":"Synthetic"}]`},
		{"html.project_media_track_records", `{"html":"<audio></audio><video><track kind=\"captions\" src=\"/demo.vtt\" srclang=\"en\" default><track src=\"/more.vtt\"></video>"}`, `[{"media_ordinal":2,"media_tag":"video","src":"/demo.vtt","kind":"captions","language":"en","label":null,"default_attribute":true},{"media_ordinal":2,"media_tag":"video","src":"/more.vtt","kind":null,"language":null,"label":null,"default_attribute":false}]`},
		{"xml.project_repeated_child_values", `{"text":"<r><p><c>007</c><c/><skip><c>Ignored</c></skip></p><p/></r>","parent":{"local":"p","namespace":""},"child":{"local":"c","namespace":""}}`, `[{"parent_ordinal":1,"values":["007",""]},{"parent_ordinal":2,"values":[]}]`},
		{"http.project_saved_robots_directives", `{"values":["none, NoArchive","all,nosnippet"]}`, `{"noindex":true,"nofollow":true,"noarchive":true,"nosnippet":true,"noimageindex":false,"notranslate":false}`},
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
func TestLocalWebCompositionRefusals(t *testing.T) {
	for _, x := range []struct {
		fn   func(context.Context, al.Inputs) (any, error)
		in   al.Inputs
		code al.Code
	}{
		{prepareLocalRequestRecord, al.Inputs{"text": "{}", "method": "GET", "template": "/{id}", "path_values": al.Inputs{"id": ".."}, "query_values": al.Inputs{}}, al.Invalid},
		{bindLocalJSONBody, al.Inputs{"text": `{"openapi":"3.1.0","paths":{"/items/{id}":{"post":{"parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"integer","format":"int64"}},{"name":"label","in":"query","required":false,"schema":{"type":"string"}}],"requestBody":{"content":{"application/json":{"schema":{"type":"object","additionalProperties":false,"properties":{"count":{"type":"integer","format":"int64"},"active":{"type":"boolean"}},"required":["count"]}}}}}}}}`, "method": "POST", "path": "/items/{id}", "body": `{"count":"7"}`}, al.Invalid},
		{projectLocalSVGViewboxes, al.Inputs{"html": `<svg viewBox="0 0 0 20"></svg>`}, al.Invalid},
		{projectLocalMediaTracks, al.Inputs{"html": `<video><track kind=captions></video>`}, al.Invalid},
		{projectLocalRepeatedLeaves, al.Inputs{"text": "<p><v><z/></v></p>", "parent": al.Inputs{"local": "p", "namespace": ""}, "child": al.Inputs{"local": "v", "namespace": ""}}, al.Invalid},
		{projectLocalRobotsDirectives, al.Inputs{"values": []any{"agent:noindex"}}, al.Invalid},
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
