package studio

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/textdsl"
)

func TestStudioInspectPortableBundleSectionControlRoles(t *testing.T) {
	const origin = "http://127.0.0.1:7071"
	const name = "local.shared@1.0.0"
	const body = `loom bundle 1;
def local.shared@1.0.0 {
  loom 1; formula shared; input item: object;
  let echo = sample.observe_record@1.0.0(items=$inputs.item);
  output result=$steps.echo;
}
entry {
  loom 1; formula root; input items: object; input rows: records; input choice: string;
  map each workers 2 batch 2 then local.shared@1.0.0(items=$inputs.rows);
  switch selected when $inputs.choice default local.shared@1.0.0
    case alternate=local.shared@1.0.0(item=$inputs.items);
  output each=$steps.each; output selected=$steps.selected;
}`
	var r al.Registry
	var calls atomic.Int64
	for _, spec := range []al.Spec{
		{Name: "sample.observe_record", Version: "1.0.0", Inputs: al.Ports{"items": al.Object}, Output: al.Object, Effect: al.Pure},
		{Name: "sample.observe_external", Version: "1.0.0", Inputs: al.Ports{"items": al.Object},
			Output: al.Object, Effect: al.Read, Capabilities: []string{"sample.read"}},
	} {
		err := r.Register(al.Func{Descriptor: spec, Apply: func(_ context.Context, in al.Inputs) (any, error) {
			calls.Add(1)
			return in["items"], nil
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	snapshot := r.Snapshot()
	wb := &local{snapshot: snapshot, slots: make(chan struct{}, 1)}
	pack := func(source string, mayDeny bool) (string, string) {
		t.Helper()
		b, err := textdsl.ParseBundle([]byte(source))
		if err != nil {
			t.Fatal(err)
		}
		p, err := b.Compile(al.Compiler{Atoms: snapshot})
		pin := strings.Repeat("1", 64)
		var raw []byte
		if err == nil {
			pin = p.Hash()
			raw, err = json.Marshal(b.JSONDocument(p))
		} else if mayDeny && al.Is(err, al.Denied) {
			raw, err = json.Marshal(al.Inputs{"schema": int64(1), "entry": b.Entry, "definitions": b.Definitions})
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(raw), pin
	}
	request := func(raw, entry string, path []any, want int) al.Inputs {
		t.Helper()
		return sendVisualIterateRequest(t, wb, "authoring", origin, al.Inputs{
			"action": "inspect_portable_bundle_section", "formula": raw,
			"expected_source": visualBundleIdentity(raw), "expected_entry": entry, "path": path,
		}, want)
	}
	edge := func(step, role string) al.Inputs { return al.Inputs{"step": step, "role": role, "operation": name} }
	raw, pin := pack(body, false)
	var childPin any
	for _, e := range []al.Inputs{edge("each", "main"), edge("selected", "main"), edge("selected", "alternate")} {
		out := request(raw, pin, []any{e}, 200)
		graph := out["graph"].(al.Inputs)
		if out["section"] != name || out["entry_plan_sha256"] != pin ||
			!reflect.DeepEqual(out["children"], []any{}) ||
			!reflect.DeepEqual(graph["inputs"], al.Inputs{"item": "object"}) ||
			!reflect.DeepEqual(graph["outputs"], al.Inputs{"result": "object"}) {
			t.Fatal("wrong MAP or SWITCH child graph")
		}
		if childPin != nil && out["section_plan_sha256"] != childPin {
			t.Fatal("each control role points to the same declared child")
		}
		childPin = out["section_plan_sha256"]
	}
	request(raw, pin, []any{edge("each", "alternate")}, 422)
	request(raw, pin, []any{edge("selected", "default")}, 422)
	tooDeep := make([]any, 9)
	for i := range tooDeep {
		tooDeep[i] = edge("each", "main")
	}
	request(raw, pin, tooDeep, 413)

	// A top-level effect may compile as a plan, but section inspection
	// must reject its authority even if the selected child alone is pure.
	effect := strings.Replace(body, "  output each=", "  let delegated=sample.observe_external@1.0.0(items=$inputs.items);\n  output delegated=$steps.delegated;\n  output each=", 1)
	bad, badPin := pack(effect, true)
	failure := request(bad, badPin, []any{edge("each", "main")}, 422)
	if !reflect.DeepEqual(failure, al.Inputs{"error": al.Inputs{"code": "policy_denied"}}) || calls.Load() != 0 {
		t.Fatal("unsupported effect exposed details or applied an operation")
	}
}
