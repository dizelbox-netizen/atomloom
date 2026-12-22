package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioRemoveUnusedPureStep(t *testing.T) {
	r := std.Registry()
	calls := 0
	if err := r.Register(al.Func{Descriptor: al.Spec{Name: "test.never", Version: "1.0.0", Inputs: al.Ports{"value": al.Int}, Output: al.Int, Effect: al.Pure}, Apply: func(context.Context, al.Inputs) (any, error) { calls++; return nil, al.Reject(al.Invalid) }}); err != nil {
		t.Fatal(err)
	}
	wb := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	prefix := "loom 1;\nformula example;\ninput number: int64;\r\n# Сохрани $steps.unused\r\n"
	victim := "let unused = test.never@1.0.0(value = $inputs.number);"
	suffix := " # сохранить\r\nlet used = integer.add@1.0.0(left = $inputs.number, right = 0);\noutput number = $steps.used;\noutput literal = \"$steps.unused\";\n"
	source := prefix + victim + suffix
	plan, err := wb.compileVisualFlat([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	call := func(body al.Inputs, origin string, status int) al.Inputs {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%d want %d: %s", w.Code, status, w.Body.String())
		}
		if calls != 0 {
			t.Fatal("authoring dispatched atom")
		}
		result, err := al.Decode(w.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return result.(al.Inputs)
	}
	describe := func(s string) al.Inputs {
		return call(al.Inputs{"action": "visual_describe", "formula": s}, "", 200)
	}
	if got := describe(source)["remove_steps"]; !reflect.DeepEqual(got, []any{"unused"}) {
		t.Fatalf("eligibility %v", got)
	}
	apply := func(s, id, pin string, status int) al.Inputs {
		return call(al.Inputs{"action": "visual_remove_step", "formula": s, "expected_plan": pin, "id": id}, "", status)
	}
	res := apply(source, "unused", plan.Hash(), 200)
	edited := prefix + suffix
	fixed, e := wb.compileVisualFlat([]byte(edited))
	if e != nil || res["formula"] != edited || res["hash"] != fixed.Hash() || fixed.Hash() == plan.Hash() {
		t.Fatalf("exact edit failed: %v", e)
	}
	result, e := fixed.Execute(t.Context(), al.Inputs{"number": int64(-9223372036854775808)}, al.Limits{})
	if e != nil || result["number"] != int64(-9223372036854775808) {
		t.Fatalf("execution failed: %v", e)
	}
	check := func(s, id, pin, stage string) {
		t.Helper()
		resp := apply(s, id, pin, 422)
		if resp["formula"] != nil || resp["error"].(al.Inputs)["stage"] != "remove_step_"+stage {
			t.Fatalf("bad refusal: %v", resp)
		}
	}
	check(source, "unused", strings.Repeat("0", 64), "stale")
	check(source, "does_not_exist", plan.Hash(), "unknown")
	check(source, "used", plan.Hash(), "referenced")
	check(edited, "used", fixed.Hash(), "last")
	if got := describe(edited)["remove_steps"]; !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("last eligibility %v", got)
	}
	bound := strings.Replace(source, "right = 0", "right = $steps.unused", 1)
	check(bound, "unused", mustRemovePlan(t, &wb, bound), "referenced")
	ordered := strings.Replace(source, "right = 0);", "right = 0) after unused;", 1)
	check(ordered, "unused", mustRemovePlan(t, &wb, ordered), "referenced")
	if got := describe(ordered)["remove_steps"]; !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("eligibility %v", got)
	}
	control := strings.Replace(source, "let used = integer.add@1.0.0", "timeout used within_ms 5 then integer.add@1.0.0", 1)
	check(control, "unused", mustRemovePlan(t, &wb, control), "unsupported")
	if _, ok := describe(control)["remove_steps"]; ok {
		t.Fatal("control enabled removal")
	}
	body := al.Inputs{"action": "visual_remove_step", "formula": source, "expected_plan": plan.Hash(), "id": "unused"}
	call(body, "http://127.0.0.1:7072", 403)
	body["extra"] = true
	call(body, "", 400)
}

func mustRemovePlan(t *testing.T, wb *local, s string) string {
	t.Helper()
	p, e := wb.compileVisualFlat([]byte(s))
	if e != nil {
		t.Fatal(e)
	}
	return p.Hash()
}
