package textdsl

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestRenderJSONPreservesControlsAndExplicitDependencies(t *testing.T) {
	source := `loom 1;
formula check;
input values: array;
let seed = test.identity@1.0.0(n = -9223372036854775808);
if choose when true then test.identity@1.0.0 else test.second@1.0.0(n = 1) after seed;
assert require when $steps.choose then test.identity@1.0.0(n = 2);
switch select when "blue" default test.identity@1.0.0 case blue = test.second@1.0.0(n = 3) after require, seed;
map batch workers 2 batch 10 rate 9 collect then test.identity@1.0.0(items = $inputs.values);
parallel both workers 2 first test.identity@1.0.0 case other = test.second@1.0.0(n = 5);
timeout deadline within_ms 100 then test.identity@1.0.0(n = 6);
retry repeat attempts 2 delay_ms 5 then test.identity@1.0.0(n = 7);
fallback backup first test.identity@1.0.0 else test.second@1.0.0(n = 8);
iterate loop limit 7 then test.identity@1.0.0(n = 9);
cache reuse then test.identity@1.0.0(n = 10);
attempt isolate then test.identity@1.0.0(n = 11);
output final = $steps.isolate;`
	f, e := Parse([]byte(source))
	if e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(f)
	if e != nil {
		t.Fatal(e)
	}
	rendered, e := RenderDocumentJSON(raw)
	if e != nil || !strings.Contains(string(rendered), "after require, seed") {
		t.Fatalf("render: %s %v", rendered, e)
	}
	out, e := Parse(rendered)
	if e != nil || !reflect.DeepEqual(out, f) {
		t.Fatalf("structural difference: %s %v", rendered, e)
	}
}

func TestRenderJSONBundleRunParity(t *testing.T) {
	raw, e := os.ReadFile("../examples/bundle-http-capacity/capacity.loom")
	if e != nil {
		t.Fatal(e)
	}
	b, e := ParseBundle(raw)
	if e != nil {
		t.Fatal(e)
	}
	r := std.Registry()
	c := al.Compiler{Atoms: r.Snapshot()}
	want, e := b.Compile(c)
	if e != nil {
		t.Fatal(e)
	}
	envelope, e := want.PortableJSON()
	if e != nil {
		t.Fatal(e)
	}
	text, e := RenderDocumentJSON(envelope)
	if e != nil {
		t.Fatal(e)
	}
	b, e = ParseBundle(text)
	if e != nil || len(b.Definitions) != 1 {
		t.Fatalf("nested definitions: %s %v", text, e)
	}
	got, e := b.Compile(c)
	if e != nil || got.Hash() != want.Hash() {
		t.Fatalf("compiled plan identity changed: %s %v", text, e)
	}
	in := al.Inputs{"workers": int64(1), "per_worker": int64(9223372036854775807), "demand": int64(9223372036854775807)}
	wanted, e := want.Run(context.Background(), in)
	out, e2 := got.Run(context.Background(), in)
	if e != nil || e2 != nil || !reflect.DeepEqual(out, wanted) {
		t.Fatalf("results differ: %#v %#v %v %v", out, wanted, e, e2)
	}
}

func TestRenderJSONRejectsMalformedTransport(t *testing.T) {
	for _, raw := range []string{
		`{"schema":1,"name":"check","inputs":{},"steps":[],"outputs":{"n":{"value":1}},"unknown":true}`,
		`{"schema":1,"entry":null,"definitions":{}}`,
		`{"schema":1,"schema":1}`,
	} {
		if out, e := RenderDocumentJSON([]byte(raw)); e == nil || len(out) != 0 {
			t.Fatalf("invalid JSON produced editable source %s", out)
		}
	}
}
