package webdata

import (
	"context"
	al "github.com/dizelbox-netizen/atomloom"
	"reflect"
	"testing"
)

func TestSavedReplayEvidenceFixtures(t *testing.T) {
	r := new(al.Registry)
	if e := Register(r); e != nil {
		t.Fatal(e)
	}
	c := al.Compiler{Atoms: r.Snapshot()}
	for _, x := range []struct{ op, in, want, bad string }{
		{"http.project_saved_har_timings", `{"text":"{\"log\":{\"version\":\"1.2\",\"entries\":[{\"time\":14,\"timings\":{\"blocked\":-1,\"dns\":1,\"connect\":5,\"send\":1,\"wait\":7,\"receive\":1,\"ssl\":3},\"request\":{\"url\":\"https://fixture.invalid/private-marker\"}}]}}"}`, `[{"ordinal":1,"total_ms":14,"phases_ms":{"blocked":null,"dns":1,"connect":5,"send":1,"wait":7,"receive":1,"ssl":3}}]`, `{"text":"{\"log\":{\"version\":\"1.2\",\"entries\":[{\"time\":1,\"timings\":{\"send\":0,\"wait\":-1,\"receive\":0}}]}}"}`},
		{"http.group_saved_content_type_observations", `{"rows":[{"values":["TEXT/plain;charset=UTF-8"]},{"values":[]},{"values":["image/png"]},{"values":["text/plain"]}]}`, `{"absent":1,"groups":[{"media_type":"text/plain","occurrences":2},{"media_type":"image/png","occurrences":1}]}`, `{"rows":[{"values":["text/plain","text/plain"]}]}`},
		{"openapi.audit_saved_operation_observations", `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"get\":{\"responses\":{\"204\":{},\"2XX\":{}}}}}}","rows":[{"method":"GET","path":"/a","status":204},{"method":"GET","path":"/a","status":299},{"method":"GET","path":"/a","status":400},{"method":"POST","path":"/a","status":200}]}`, `[{"ordinal":1,"basis":"exact","operation_declared":true,"status_declared":true},{"ordinal":2,"basis":"range","operation_declared":true,"status_declared":true},{"ordinal":3,"basis":"status_absent","operation_declared":true,"status_declared":false},{"ordinal":4,"basis":"operation_absent","operation_declared":false,"status_declared":false}]`, `{"text":"{\"openapi\":\"3.1.0\",\"paths\":{\"/a\":{\"get\":{\"responses\":{\"204\":{},\"2XX\":{}}}}}}","rows":[{"method":"GET","path":"/a?ambiguous","status":200}]}`},
		{"api.audit_saved_replay_outcomes", `{"expected":[{"case":"one","status":200,"min_bytes":0,"max_bytes":0},{"case":"two","status":201,"min_bytes":2,"max_bytes":3},{"case":"three","status":204,"min_bytes":0,"max_bytes":0}],"observed":[{"case":"two","status":201,"body_bytes":0},{"case":"one","status":200,"body_bytes":0},{"case":"extra","status":200,"body_bytes":1}]}`, `{"passed":1,"missing":1,"mismatched":1,"unexpected":1,"rows":[{"ordinal":1,"observed":true,"status_matches":true,"body_in_range":true},{"ordinal":2,"observed":true,"status_matches":true,"body_in_range":false},{"ordinal":3,"observed":false,"status_matches":null,"body_in_range":null}]}`, `{"expected":[{"case":"one","status":200,"min_bytes":0,"max_bytes":0},{"case":"two","status":201,"min_bytes":2,"max_bytes":3},{"case":"three","status":204,"min_bytes":0,"max_bytes":0}],"observed":[{"case":"one","status":200,"body_bytes":0},{"case":"one","status":200,"body_bytes":1}]}`},
		{"html.project_saved_text_blocks", `{"html":"<h1>Title</h1><blockquote><p>Quote</p></blockquote><template><p>Ignore</p></template><p>Last</p>"}`, `[{"ordinal":1,"tag":"h1","text":"Title"},{"ordinal":2,"tag":"blockquote","text":"Quote"},{"ordinal":3,"tag":"p","text":"Last"}]`, `{"html":"<p>\u0000</p>"}`},
		{"xml.project_qualified_path_attribute_presence", `{"text":"<r><a flag=\"\"/><a/><a flag=\"private-marker\"/><b><a flag=\"ignored\"/></b></r>","path":[{"local":"r","namespace":""},{"local":"a","namespace":""}],"columns":[{"attribute":{"local":"flag","namespace":""},"output":"marker"}]}`, `[{"marker":"empty"},{"marker":"absent"},{"marker":"present"}]`, `{"text":"<r><a flag=\"\"/><a/><a flag=\"private-marker\"/><b><a flag=\"ignored\"/></b></r>","path":[],"columns":[{"attribute":{"local":"flag","namespace":""},"output":"marker"}]}`},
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
