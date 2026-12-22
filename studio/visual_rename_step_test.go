package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioVisualRenameStepExactAndPinned(t *testing.T) {
	const source = "loom 1;\r\nformula rename_step;\ninput old: int64;\n" +
		"# old $steps.old после old\n" +
		"let old = integer.add@1.0.0(left = $inputs.old, right = 0);\n" +
		"let second = integer.add@1.0.0(left = $steps.old, right = 1) after old;\n" +
		"output old = $steps.old;\noutput literal = \"Ёж $steps.old\";\n"
	expected := strings.NewReplacer("let old =", "let renewed =", "left = $steps.old,", "left = $steps.renewed,", "after old;", "after renewed;", "output old = $steps.old;", "output old = $steps.renewed;").Replace(source)
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	plan, err := wb.compileVisualFlat([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	body := al.Inputs{"action": "visual_rename_step", "formula": source, "expected_plan": plan.Hash(), "old": "old", "new": "renewed"}
	call := func(m al.Inputs, origin string, status int) al.Inputs {
		t.Helper()
		raw, _ := json.Marshal(m)
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%d want %d: %s", w.Code, status, w.Body.String())
		}
		result, err := al.Decode(w.Body.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return result.(al.Inputs)
	}
	descriptor := call(al.Inputs{"action": "visual_describe", "formula": source}, "", 200)
	if descriptor["rename_steps"] != true || descriptor["hash"] != plan.Hash() {
		t.Fatal("missing pure flat descriptor")
	}
	result := call(body, "", 200)
	if result["formula"] != expected || result["hash"] == plan.Hash() {
		t.Fatal("not exact", result)
	}
	newPlan, err := wb.compileVisualFlat([]byte(expected))
	if err != nil || result["hash"] != newPlan.Hash() {
		t.Fatal("invalid output plan", err)
	}
	graph, err := compiledGraph(newPlan, newPlan.Canonical())
	if err != nil || graph.Inputs["old"] != al.Int || graph.Outputs["old"] != al.Int || graph.OutputRefs["old"] != "steps.renewed" {
		t.Fatal("graph/interface drift", err)
	}
	var second stepView
	for _, step := range graph.Steps {
		if step.ID == "second" {
			second = step
		}
	}
	if len(second.Dependencies) != 1 || second.Dependencies[0] != "renewed" {
		t.Fatal("stale dependency", second)
	}
	call(body, "http://127.0.0.1:7072", 403)
	body["new"] = "second"
	call(body, "", 422)
	body["new"] = "renewed"
	body["old"] = "missing"
	call(body, "", 422)
	body["old"] = "old"
	body["expected_plan"] = strings.Repeat("0", 64)
	call(body, "", 422)
	body["expected_plan"] = plan.Hash()
	body["section"] = "local.fake@1.0.0"
	call(body, "", 400)
}
