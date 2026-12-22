package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioBundleEntryStepDetailScoped(t *testing.T) {
	const secret = "unrelated-terminal-secret"
	const source = `loom bundle 1;
 def local.child@1.0.0 {
   loom 1; formula child;
   input x: int64;
   let pick = test.pick@1.0.0(x=$inputs.x);
   output number = $steps.pick;
 }
 def local.unused@1.0.0 {
   loom 1; formula unused;
   let ignored = integer.add@1.0.0(left=1,right=1);
   output number = $steps.ignored;
 }
 entry {
   loom 1; formula main;
   input extra:string;
   let composed = local.child@1.0.0(x=9223372036854775807);
   let other = local.child@1.0.0(x=-11);
   let pick = test.root@1.0.0(x=$steps.composed, label="решение") after other;
   let late = test.later@1.0.0(x=$steps.pick);
   output chosen=$steps.pick; output hidden=$inputs.extra;
 }`
	const inputs = `{"extra":"` + secret + `"}`
	r := std.Registry()
	children, roots, late := 0, 0, 0
	add := func(name string, in al.Ports, kind al.Kind, effect al.Effect, apply func(context.Context, al.Inputs) (any, error)) {
		t.Helper()
		spec := al.Spec{Name: name, Version: "1.0.0", Inputs: in, Output: kind, Effect: effect}
		if effect != al.Pure {
			spec.Capabilities = []string{"test.write"}
		}
		if e := r.Register(al.Func{Descriptor: spec, Apply: apply}); e != nil {
			t.Fatal(e)
		}
	}
	add("test.pick", al.Ports{"x": al.Int}, al.Int, al.Pure, func(_ context.Context, in al.Inputs) (any, error) { children++; return in["x"], nil })
	add("test.root", al.Ports{"x": al.Object, "label": al.String}, al.Int, al.Pure, func(_ context.Context, in al.Inputs) (any, error) { roots++; return in["x"].(al.Inputs)["number"], nil })
	add("test.later", al.Ports{"x": al.Int}, al.Int, al.Pure, func(_ context.Context, in al.Inputs) (any, error) { late++; return in["x"], nil })
	add("test.fail", al.Ports{"x": al.Int}, al.Int, al.Pure, func(_ context.Context, in al.Inputs) (any, error) { late++; return nil, al.Reject(al.Invalid) })
	add("test.effect", al.Ports{"left": al.Int, "right": al.Int}, al.Int, al.Write, func(context.Context, al.Inputs) (any, error) { t.Fatal("effect dispatched"); return nil, nil })
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	post := func(m al.Inputs, status int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071/api/preview", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("status=%d want %d: %s", w.Code, status, w.Body.String())
		}
		if _, ok := m["step_detail"]; ok && strings.Contains(w.Body.String(), secret) {
			t.Fatal("unrelated result disclosed")
		}
		v, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		out := v.(al.Inputs)
		if status != 200 && (len(out) != 1 || out["error"] == nil) {
			t.Fatal("partial result")
		}
		return out
	}
	pin := func(s string) string {
		t.Helper()
		p, e := wb.compileOneStepEntryBundle(s)
		if e != nil {
			t.Fatal(e)
		}
		return p.Hash()
	}
	selectStep := func(s, id, p, b string) al.Inputs {
		return al.Inputs{"formula": s, "inputs": inputs, "execute": true, "step_detail": al.Inputs{"id": id, "expected_plan": p, "expected_bundle": b}}
	}
	planPin, bundlePin := pin(source), visualBundleIdentity(source)
	stale := strings.Replace(source, "formula unused;", "formula unused; ", 1)
	if pin(stale) != planPin {
		t.Fatal("trivia changed entry plan")
	}
	post(selectStep(stale, "pick", planPin, bundlePin), 422)
	post(selectStep(source, "pick", strings.Repeat("0", 64), bundlePin), 422)
	post(selectStep(source, "composed", planPin, bundlePin), 422)
	post(selectStep(source, "composed.main.pick", planPin, bundlePin), 400)
	post(selectStep(source, "missing", planPin, bundlePin), 422)
	eff := strings.Replace(source, "let ignored = integer.add", "let ignored = test.effect", 1)
	post(selectStep(eff, "pick", planPin, visualBundleIdentity(eff)), 422)
	invalid := strings.Replace(source, "let ignored = integer.add", "let ignored = test.missing", 1)
	post(selectStep(invalid, "pick", planPin, visualBundleIdentity(invalid)), 422)
	control := strings.Replace(source, "let late = test.later", "timeout late within_ms 100 then test.later", 1)
	post(selectStep(control, "pick", pin(control), visualBundleIdentity(control)), 422)
	if children+roots+late != 0 {
		t.Fatal("unsupported dispatched")
	}
	selected := post(selectStep(source, "pick", planPin, bundlePin), 200)
	d := selected["step_detail"].(al.Inputs)
	if len(selected) != 1 || d["id"] != "pick" ||
		d["args"].(al.Inputs)["json"] != `{"label":"решение","x":{"number":9223372036854775807}}` ||
		d["result"].(al.Inputs)["json"] != "9223372036854775807" ||
		roots != 1 || children != 2 || late != 1 {
		t.Fatalf("bad scoped capture %v, %d %d %d", selected, roots, children, late)
	}
	failed := strings.Replace(source, "let late = test.later", "let late = test.fail", 1)
	post(selectStep(failed, "pick", pin(failed), visualBundleIdentity(failed)), 422)
	if roots != 2 || children != 4 || late != 2 {
		t.Fatal("late failure did not run once")
	}
	ordinary := post(al.Inputs{"formula": source, "inputs": inputs, "execute": true}, 200)
	if ordinary["step_detail"] != nil || ordinary["bundle"] != true || !strings.Contains(ordinary["outputs"].(string), secret) {
		t.Fatal("ordinary preview changed")
	}
}
