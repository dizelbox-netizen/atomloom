package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedWebObservationFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"openapi.audit_saved_scalar_response_header_inputs", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"get\":{\"responses\":{\"200\":{\"headers\":{\"X-Count\":{\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}},\"X-Other\":{\"required\":true,\"schema\":{\"type\":\"boolean\"}}}}}}}}}","method":"GET","path":"/a","status_selector":"200","observations":[{"name":"X-COUNT","value":"9223372036854775807"},{"name":"x-extra","value":"private-marker"}]}`, `{"valid_declared":1,"invalid_declared":0,"unlisted_names":1,"missing_required":1,"consistent":false}`, `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"get\":{\"responses\":{\"200\":{\"headers\":{\"X-Count\":{\"required\":true,\"schema\":{\"type\":\"integer\",\"format\":\"int64\"}},\"X-Other\":{\"required\":true,\"schema\":{\"type\":\"boolean\"}}}}}}}}}","method":"GET","path":"/a","status_selector":"200","observations":[{"name":"X-COUNT","value":"1"},{"name":"x-count","value":"2"}]}`},
		{"http.decode_saved_cache_status", `{"values":["\"private cache\";hit;ttl=2;detail=\"not returned\", edge;fwd=miss;stored=?1;collapsed=?0"]}`, `[{"ordinal":1,"hit":true,"forward":null,"ttl_seconds":2,"stored":false,"collapsed":false,"detail_present":true},{"ordinal":2,"hit":false,"forward":"miss","ttl_seconds":null,"stored":true,"collapsed":false,"detail_present":false}]`, `{"values":["edge;hit;fwd=miss"]}`},
		{"xml.project_namespace_declaration_scopes", `{"text":"<r xmlns=\"urn:a\" xmlns:p=\"urn:p\"><p:x xmlns=\"\"/><y xmlns:p=\"urn:q\"/></r>"}`, `[{"element_ordinal":1,"prefix":"","namespace":"urn:a","clears_default":false},{"element_ordinal":1,"prefix":"p","namespace":"urn:p","clears_default":false},{"element_ordinal":2,"prefix":"","namespace":"","clears_default":true},{"element_ordinal":3,"prefix":"p","namespace":"urn:q","clears_default":false}]`, `{"text":"<p:x/>"}`},
		{"html.project_resource_declarations", `{"html":"<head><script src=\"/app.js\" defer></script><link rel=\"stylesheet\" href=\"/app.css\" media=\"screen\"></head><script>ignored</script>"}`, `[{"ordinal":1,"kind":"script","target":"/app.js","media":null,"declared_type":null,"async_attribute":false,"defer_attribute":true},{"ordinal":2,"kind":"stylesheet","target":"/app.css","media":"screen","declared_type":null,"async_attribute":false,"defer_attribute":false}]`, `{"html":"<script src=\"\"></script>"}`},
		{"html.project_image_map_regions", `{"html":"<map name=\"demo\"><area shape=\"rect\" coords=\"0, 0, 10, 20\" alt=\"Box\"><area shape=\"circle\" coords=\"-1,0,3\"><area shape=\"default\"></map>","name":"demo"}`, `[{"ordinal":1,"shape":"rect","coordinates":[0,0,10,20],"authored_alt":"Box"},{"ordinal":2,"shape":"circle","coordinates":[-1,0,3],"authored_alt":null},{"ordinal":3,"shape":"default","coordinates":[],"authored_alt":null}]`, `{"html":"<map name=\"demo\"><area shape=\"rect\" coords=\"20,0,10,3\"></map>","name":"demo"}`},
		{"http.compare_saved_header_occurrence_profiles", `{"before":"X-A: 1\r\nX-A: 2\r\nX-B: 3\r\n\r\n","after":"X-C: 4\r\nx-a: changed\r\n\r\n"}`, `{"added":["x-c"],"removed":["x-b"],"changed_counts":[{"name":"x-a","before":2,"after":1}],"same_profile":false}`, `{"before":"X-A: x\r\n\r\nbody","after":"X-C: 4\r\nx-a: changed\r\n\r\n"}`},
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
		bad, e := al.Decode([]byte(x.bad))
		if e != nil {
			t.Fatal(e)
		}
		if got, e := c.Invoke(t.Context(), x.op+"@1.0.0", bad.(al.Inputs), al.Limits{}); got != nil || e == nil {
			t.Fatal("whole refusal", got, e)
		}
		ctx, stop := context.WithCancel(t.Context())
		stop()
		if got, e := c.Invoke(ctx, x.op+"@1.0.0", v.(al.Inputs), al.Limits{}); got != nil || !al.Is(e, al.Canceled) {
			t.Fatal("cancel", got, e)
		}
	}
}
