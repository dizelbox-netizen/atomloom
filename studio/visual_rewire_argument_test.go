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

func TestVisualRewireArgumentExactScopedAndNoCycles(t *testing.T) {
	const source = "loom 1;\r\nformula wire;\r\ninput first: int64;\r\ninput second: int64;\r\ninput label: string;\r\n" +
		"let initial = integer.add@1.0.0(left = # $inputs.first русский\r\n $inputs.first, right = -9223372036854775808);\r\n" +
		"let ordered = integer.add@1.0.0(left = $inputs.first, right = 0) after initial;\r\n" +
		"let last = integer.multiply@1.0.0(left = $steps.ordered, right = 2);\r\n" +
		"output count = $steps.last;\r\noutput notes = \"$inputs.first\";\r\n"
	wb := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	p, _, e := wb.compilePreviewDocument(source)
	if e != nil {
		t.Fatal(e)
	}
	body := al.Inputs{"action": "visual_rewire_argument", "formula": source, "expected_plan": p.Hash(), "step": "initial", "port": "left", "ref": "$inputs.second"}
	call := func(origin string, status int) al.Inputs {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071/api/authoring", bytes.NewReader(raw))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%d vs %d: %s", w.Code, status, w.Body.String())
		}
		got, e := al.Decode(w.Body.Bytes())
		if e != nil {
			t.Fatal(e)
		}
		return got.(al.Inputs)
	}
	got := call("http://127.0.0.1:7071", 200)
	want := strings.Replace(source, "\r\n $inputs.first, right", "\r\n $inputs.second, right", 1)
	if got["formula"] != want || got["hash"] == p.Hash() || len(got) != 2 {
		t.Fatal(got)
	}
	for _, candidate := range []string{"$steps.ordered", "$steps.last", "$steps.initial", "$inputs.label", "$inputs.missing", "$inputs.first"} {
		body["ref"] = candidate
		if got := call("", 422); got["formula"] != nil {
			t.Fatal(candidate, got)
		}
	}
	body["ref"] = "$inputs.second"
	body["port"] = "right"
	call("", 422)
	body["port"] = "left"
	body["expected_plan"] = strings.Repeat("0", 64)
	call("", 422)
	body["expected_plan"] = p.Hash()
	call("http://127.0.0.1:7072", 403)
	mixed := strings.Replace(source, "output count = ", "if extra when true then integer.add@1.0.0 else integer.multiply@1.0.0(left = 2, right = 2);\noutput count = ", 1)
	mixedPlan, _, err := wb.compilePreviewDocument(mixed)
	if err != nil {
		t.Fatal(err)
	}
	body["formula"], body["expected_plan"] = mixed, mixedPlan.Hash()
	if got := call("", 422); got["formula"] != nil || got["error"].(al.Inputs)["code"] != string(al.Denied) {
		t.Fatal(got)
	}
	body["formula"] = "loom bundle 1;\nentry {\n" + source + "}\n"
	call("", 400)
}
