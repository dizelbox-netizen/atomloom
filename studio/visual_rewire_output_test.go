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

func TestVisualRewireOutputExactSpanAndPin(t *testing.T) {
	const source = "loom 1;\r\nformula rewire;\ninput count: int64;\ninput other: int64;\ninput text: string;\n" +
		"let first = integer.add@1.0.0(left = $inputs.count, right = -9223372036854775808);\n" +
		"output label = \"Кириллица $steps.first\";\n" +
		"output result \t= # keep $inputs.other здесь\n  $steps.first # сохранить $steps.first\n  ; # конец\n"
	const before = "\n  $steps.first # сохранить"
	const after = "\n  $inputs.other # сохранить"
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	plan, _, err := wb.compilePreviewDocument(source)
	if err != nil {
		t.Fatal(err)
	}
	call := func(body al.Inputs, status int) al.Inputs {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		r := httptest.NewRecorder()
		wb.ServeHTTP(r, req)
		if r.Code != status {
			t.Fatalf("got %d want %d %s", r.Code, status, r.Body.String())
		}
		value, e := al.Decode(r.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return value.(al.Inputs)
	}
	desc := call(al.Inputs{"action": "visual_describe", "formula": source}, 200)
	if desc["hash"] != plan.Hash() {
		t.Fatal("missing pin")
	}
	for _, item := range desc["statements"].([]any) {
		row := item.(al.Inputs)
		switch row["name"] {
		case "result":
			if row["output_ref"] != "$steps.first" {
				t.Fatal("missing descriptor", row)
			}
		case "label":
			if _, ok := row["output_ref"]; ok {
				t.Fatal("unexpected literal output eligibility")
			}
		}
	}
	body := al.Inputs{"action": "visual_rewire_output", "formula": source, "expected_plan": plan.Hash(), "output": "result", "ref": "$inputs.other"}
	result := call(body, 200)
	if result["formula"] != strings.Replace(source, before, after, 1) || result["hash"] == plan.Hash() {
		t.Fatal("not exact", result)
	}
	for _, wrong := range []string{"$inputs.text", "$steps.first", "$steps.x", "$steps.a;"} {
		body["ref"] = wrong
		status := 422
		if strings.HasSuffix(wrong, ";") {
			status = 400
		}
		call(body, status)
	}
	body["ref"] = "$inputs.other"
	body["output"] = "label"
	call(body, 422)
	body["output"] = "result"
	body["expected_plan"] = strings.Repeat("0", 64)
	call(body, 422)
	body["expected_plan"] = plan.Hash()
	body["profile"] = "kirov-live"
	call(body, 400)
}
