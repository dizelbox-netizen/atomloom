package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioDuplicatePureStep(t *testing.T) {
	const declared = "let # внутренняя помета\r\n chosen = test.never@1.0.0(number=9223372036854775807, text=\"chosen $steps.chosen Ё\") after first;"
	const source = "loom 1;\r\nformula sample;\r\nlet first = integer.add@1.0.0(left=1,right=2);\r\n" + declared + " # внешний\r\noutput final = $steps.first;\r\n# EOF без перевода"
	reg := std.Registry()
	calls := 0
	spy := func(context.Context, al.Inputs) (any, error) { calls++; return nil, al.Reject(al.Failed) }
	for _, spec := range []al.Spec{
		{Name: "test.never", Version: "1.0.0", Inputs: al.Ports{"number": al.Int, "text": al.String}, Output: al.Int, Effect: al.Pure},
		{Name: "test.reader", Version: "1.0.0", Inputs: al.Ports{"number": al.Int, "text": al.String}, Output: al.Int, Effect: al.Read, Capabilities: []string{"test.read"}},
	} {
		if e := reg.Register(al.Func{Descriptor: spec, Apply: spy}); e != nil {
			t.Fatal(e)
		}
	}
	wb := local{snapshot: reg.Snapshot(), slots: make(chan struct{}, 1)}
	call := func(body al.Inputs, origin string, status int) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		if w.Code != status || calls != 0 {
			t.Fatalf("status %d want %d, calls %d: %s", w.Code, status, calls, w.Body.String())
		}
		decoded, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		out := decoded.(al.Inputs)
		if status != 200 && out["formula"] != nil {
			t.Fatal("refusal returned a draft")
		}
		return out
	}
	describe := func(s string) al.Inputs { return call(al.Inputs{"action": "visual_describe", "formula": s}, "", 200) }
	plan, e := wb.compileVisualFlat([]byte(source))
	if e != nil {
		t.Fatal(e)
	}
	info := describe(source)
	if info["duplicate_steps"] != true || info["hash"] != plan.Hash() || info["remove_steps"] == nil {
		t.Fatal("descriptor drift")
	}
	req := func(s, id, next, pin string) al.Inputs {
		return al.Inputs{"action": "visual_duplicate_step", "formula": s, "expected_plan": pin, "id": id, "new": next}
	}
	result := call(req(source, "chosen", "copy", plan.Hash()), "", 200)
	expected := source + "\n" + strings.Replace(declared, " chosen =", " copy =", 1) + "\n"
	if result["formula"] != expected || result["hash"] == plan.Hash() {
		t.Fatal("unexpected exact edit")
	}
	updated, e := wb.compileVisualFlat([]byte(expected))
	if e != nil || updated.Hash() != result["hash"] {
		t.Fatalf("updated plan: %v", e)
	}
	graph, e := compiledGraph(updated, updated.Canonical())
	if e != nil || graph.OutputRefs["final"] != "steps.first" {
		t.Fatal("output was rewired", e)
	}
	foundCopy := false
	for _, step := range graph.Steps {
		if step.ID == "copy" {
			foundCopy = true
			if len(step.Dependencies) != 1 || step.Dependencies[0] != "first" {
				t.Fatal("after lost")
			}
		}
	}
	if !foundCopy {
		t.Fatal("cloned node missing")
	}
	call(req(source, "chosen", "copy", strings.Repeat("0", 64)), "", 422)
	call(req(source, "chosen", "first", plan.Hash()), "", 422)
	call(req(source, "chosen", "chosen", plan.Hash()), "", 422)
	call(req(source, "missing", "copy", plan.Hash()), "", 422)
	call(req(source, "chosen", "invalid.name", plan.Hash()), "", 400)
	call(req(source, "chosen", "copy", plan.Hash()), "http://127.0.0.1:7072", 403)
	call(req(strings.Replace(source, "test.never", "test.reader", 1), "chosen", "copy", plan.Hash()), "", 422)
	call(req("loom bundle 1; entry {\n"+source+"\n}", "chosen", "copy", plan.Hash()), "", 400)
	control := strings.Replace(source, "let first =", "timeout first within_ms 90 then", 1)
	cp, e := wb.compileVisualFlat([]byte(control))
	if e != nil {
		t.Fatal(e)
	}
	if describe(control)["duplicate_steps"] != nil {
		t.Fatal("control profile enabled")
	}
	call(req(control, "chosen", "copy", cp.Hash()), "", 422)
	one := "loom 1; formula one; let only = integer.add@1.0.0(left=1,right=2); output value = $steps.only;"
	op, e := wb.compileVisualFlat([]byte(one))
	if e != nil {
		t.Fatal(e)
	}
	if info := describe(one); info["duplicate_steps"] != true {
		t.Fatal("single editable step should duplicate")
	}
	call(req(one, "only", "copy", op.Hash()), "", 200)
	call(req(source+strings.Repeat(" ", maxFormula), "chosen", "copy", plan.Hash()), "", 413)
	var big strings.Builder
	big.WriteString("loom 1; formula capped; ")
	for i := range maxSteps {
		fmt.Fprintf(&big, "let node%d = integer.add@1.0.0(left=1,right=2); ", i)
	}
	big.WriteString("output result = $steps.node0;")
	bp, e := wb.compileVisualFlat([]byte(big.String()))
	if e != nil {
		t.Fatal(e)
	}
	if describe(big.String())["duplicate_steps"] != nil {
		t.Fatal("full profile enabled")
	}
	call(req(big.String(), "node0", "copy", bp.Hash()), "", 422)

}
