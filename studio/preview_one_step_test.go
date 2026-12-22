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

func TestStudioSelectedStepDetailActualClosedProjection(t *testing.T) {
	const secret = "synthetic-unrelated-value"
	const source = `loom 1; formula fixture;
 input other: string;
 let sibling = test.sibling@1.0.0(value = $inputs.other);
 let prior = integer.add@1.0.0(left = 9223372036854775806, right = 1);
 let seen = test.selected@1.0.0(value = {"mutate":"кириллица"}, n = $steps.prior);
 let halt = test.later@1.0.0(value = $steps.seen);
 output chosen = $steps.seen;
 output unrelated = $steps.sibling;`
	const sample = `{"other":"` + secret + `"}`
	selected, other, later := 0, 0, 0
	r := std.Registry()
	add := func(name string, inputs al.Ports, output al.Kind, effect al.Effect, apply func(context.Context, al.Inputs) (any, error)) {
		t.Helper()
		spec := al.Spec{Name: name, Version: "1.0.0", Inputs: inputs, Output: output, Effect: effect}
		if effect != al.Pure {
			spec.Capabilities = []string{"test.write"}
		}
		if e := r.Register(al.Func{Descriptor: spec, Apply: apply}); e != nil {
			t.Fatal(e)
		}
	}
	add("test.sibling", al.Ports{"value": al.String}, al.String, al.Pure, func(_ context.Context, in al.Inputs) (any, error) { other++; return in["value"], nil })
	add("test.selected", al.Ports{"value": al.Object, "n": al.Int}, al.Int, al.Pure, func(_ context.Context, in al.Inputs) (any, error) {
		selected++
		in["value"].(al.Inputs)["mutate"] = "mutated handler argument"
		return in["n"], nil
	})
	add("test.later", al.Ports{"value": al.Int}, al.Int, al.Pure, func(_ context.Context, in al.Inputs) (any, error) { later++; return in["value"], nil })
	add("test.fail", al.Ports{"value": al.Int}, al.Int, al.Pure, func(_ context.Context, in al.Inputs) (any, error) { later++; return nil, al.Reject(al.Invalid) })
	add("test.write", al.Ports{"value": al.Int}, al.Int, al.Write, func(_ context.Context, in al.Inputs) (any, error) { t.Fatal("write dispatched"); return nil, nil })
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	post := func(path string, m al.Inputs, origin string, status int) al.Inputs {
		t.Helper()
		encoded, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest("POST", "http://127.0.0.1:7071"+path, bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d/%d; %s", w.Code, status, w.Body.String())
		}
		if _, ok := m["step_detail"]; ok && strings.Contains(w.Body.String(), secret) {
			t.Fatal("sentinel disclosed")
		}
		res, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		out := res.(al.Inputs)
		if status != 200 && (len(out) != 1 || out["error"] == nil) {
			t.Fatal("unexpected diagnostics")
		}
		return out
	}
	getPin := func(s string) string {
		t.Helper()
		p, _, e := wb.compilePreviewDocument(s)
		if e != nil {
			t.Fatal(e)
		}
		return p.Hash()
	}
	req := func(s, id, pin string) al.Inputs {
		return al.Inputs{"formula": s, "inputs": sample, "execute": true, "step_detail": al.Inputs{"id": id, "expected_plan": pin}}
	}
	pin := getPin(source)
	post("/api/preview", req(source, "seen", strings.Repeat("0", 64)), "", 422)
	post("/api/preview", req(source, "missing", pin), "", 422)
	post("/api/preview-stream", req(source, "seen", pin), "", 400)
	post("/api/preview?", req(source, "seen", pin), "", 400)
	post("/api/preview", req(source, "seen", pin), "http://127.0.0.1:7072", 403)
	mixed := req(source, "seen", pin)
	mixed["step_values"] = true
	post("/api/preview", mixed, "", 400)
	bad := req(source, "seen", pin)
	bad["execute"] = false
	post("/api/preview", bad, "", 400)
	eff := strings.Replace(source, "test.later", "test.write", 1)
	post("/api/preview", req(eff, "seen", pin), "", 422)
	control := strings.Replace(source, "let prior =", "timeout prior within_ms 100 then", 1)
	post("/api/preview", req(control, "seen", getPin(control)), "", 422)
	bundle := "loom bundle 1; entry {\n" + source + "\n}"
	post("/api/preview", req(bundle, "seen", getPin(bundle)), "", 422)
	if selected+other+later != 0 {
		t.Fatal("invalid profile dispatched")
	}
	out := post("/api/preview", req(source, "seen", pin), "http://127.0.0.1:7071", 200)
	detail := out["step_detail"].(al.Inputs)
	args := detail["args"].(al.Inputs)
	result := detail["result"].(al.Inputs)
	if len(out) != 1 || len(detail) != 3 || detail["id"] != "seen" || args["status"] != "shown" ||
		args["json"] != `{"n":9223372036854775807,"value":{"mutate":"кириллица"}}` ||
		result["json"] != "9223372036854775807" || result["status"] != "shown" || selected != 1 || other != 1 || later != 1 {
		t.Fatalf("wrong detail %v and calls %d/%d/%d", out, selected, other, later)
	}
	failed := strings.Replace(source, "test.later", "test.fail", 1)
	if got := post("/api/preview", req(failed, "seen", getPin(failed)), "", 422); got["step_detail"] != nil || selected != 2 || later != 2 {
		t.Fatal("partial detail after failure or failed to execute")
	}
	ordinary := post("/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true}, "", 200)
	if ordinary["step_detail"] != nil || !strings.Contains(ordinary["outputs"].(string), secret) {
		t.Fatal("ordinary preview drift")
	}
	huge := req(source, "sibling", pin)
	huge["inputs"] = `{"other":"` + strings.Repeat("<", 900) + `"}`
	sized := post("/api/preview", huge, "", 200)["step_detail"].(al.Inputs)
	for _, k := range []string{"args", "result"} {
		v := sized[k].(al.Inputs)
		if v["status"] != "too_large" || v["json"] != nil {
			t.Fatal("did not safely omit escaped payload")
		}
	}
}
