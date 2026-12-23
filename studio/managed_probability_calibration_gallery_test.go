//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/probability-calibration-review"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioProbabilityCalibrationManagedFixture(t *testing.T) {
	const id = "probability-calibration-review"
	source, inputs := fixture.Fixture()
	pin := func(s, want string) {
		t.Helper()
		if fmt.Sprintf("%x", sha256.Sum256([]byte(s))) != want {
			t.Fatal("fixture differs from the verified CLI example")
		}
	}
	read := func(name, sha string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "examples", id, name))
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		pin(s, sha)
		return s
	}
	if source != read("flow.loom", "de06f59026f89be143b6eb1d606e59ceaca0b862c458f620e9dce1ee3fcd5095") ||
		inputs != read("input.json", "c239b9996da7ad552de43a0b3800d500467ad2d2da6685119a3999cd4528e6bc") {
		t.Fatal("embedded sample not exact")
	}
	golden := read("expected.json", "8b057c0102816e49e1a95083aca917ac2a6358a0d0e0b0317fdaf45f33463b48")
	jsonFormula := read("flow.loom.json", "0fec80affe2c4fcae391cbbde1d2ce89a00683e25ace98491479feb9c18995f5")
	decode := func(s string) al.Inputs {
		t.Helper()
		v, err := al.Decode([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v.(al.Inputs)
	}
	marshal := func(v any) string {
		t.Helper()
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	post := func(wb *local, path string, args al.Inputs, status int) al.Inputs {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewBufferString(marshal(args)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("HTTP %d, expected %d: %s", w.Code, status, w.Body.String())
		}
		return decode(w.Body.String())
	}

	// Neither listing nor hydration needs a compiler or evaluator.
	inert := &local{slots: make(chan struct{}, 1)}
	meta := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id}, 200)
	wantMeta := al.Inputs{
		"id": id, "label": "Сравнить оценки вероятностей",
		"kind":        "Анализ данных · текст .loom",
		"description": "Сравнивает ранжирование (AUC) и среднюю квадратичную ошибку вероятностей (Brier) по сохранённым исходам.",
		"format":      "loom",
	}
	if !reflect.DeepEqual(meta, al.Inputs{"items": []any{wantMeta}, "next_cursor": nil}) {
		t.Fatal("metadata list is not closed and inert")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id}, 200)
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != inputs {
		t.Fatal("incorrect lazy hydration")
	}
	help := loaded["meta"].(al.Inputs)["help"].(string)
	if !strings.Contains(help, "Вымышленные") || !strings.Contains(help, "не обучение или выбор победителя") || !strings.Contains(help, "не прогноз доходности") {
		t.Fatal("missing saved synthetic/no execution boundary")
	}

	runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
	inspect := post(runner, "/api/preview", req, 200)
	graph := inspect["graph"].(al.Inputs)
	steps := graph["steps"].([]any)
	ops := map[string]string{
		"baseline_calibration":  "metrics.binary_probability_calibration_int@1.0.0",
		"candidate_calibration": "metrics.binary_probability_calibration_int@1.0.0",
		"baseline_auc":          "metrics.binary_score_auc_int@1.0.0",
		"candidate_auc":         "metrics.binary_score_auc_int@1.0.0",
	}
	wantPorts := al.Inputs{"baseline_calibration": "object", "candidate_calibration": "object", "baseline_auc": "object", "candidate_auc": "object"}
	if inspect["outputs"] != nil || inspect["hash"] == nil || len(steps) != len(ops) || !reflect.DeepEqual(graph["outputs"], wantPorts) {
		t.Fatal("invalid Inspect result")
	}
	for _, raw := range steps {
		step := raw.(al.Inputs)
		key := step["id"].(string)
		op, ok := ops[key]
		if !ok || step["operation"] != op || step["effect"] != "pure" {
			t.Fatal("missing exact visible pure operation", step)
		}
		delete(ops, key)
	}
	req["formula"] = jsonFormula
	other := post(runner, "/api/preview", req, 200)
	if other["outputs"] != nil || other["hash"] != inspect["hash"] || other["canonical"] != inspect["canonical"] {
		t.Fatal("JSON and text Inspect differ")
	}
	req["execute"] = true
	run := func(want al.Inputs) {
		t.Helper()
		v := post(runner, "/api/preview", req, 200)
		wire, ok := v["outputs"].(string)
		if !ok || v["hash"] != inspect["hash"] || !reflect.DeepEqual(decode(wire), want) {
			t.Fatal("wrong exact Preview result")
		}
	}
	run(decode(golden))
	req["formula"] = source
	run(decode(golden))

	// Move one candidate forecast across the exact bin boundary, while
	// preserving ranking and all original outcomes.
	edited := decode(inputs)
	edited["candidate"].([]any)[0].(al.Inputs)["score"] = int64(50)
	want := decode(golden)
	candidate := want["candidate_calibration"].(al.Inputs)
	candidate["brier"] = al.Inputs{"numerator": "41", "denominator": "200"}
	bins := candidate["bins"].([]any)
	bins[1] = al.Inputs{"index": int64(1), "count": int64(0), "positive_count": int64(0), "predicted_sum": "0", "mean_predicted_probability": nil, "observed_positive_fraction": nil}
	bins[2] = al.Inputs{"index": int64(2), "count": int64(2), "positive_count": int64(1), "predicted_sum": "110", "mean_predicted_probability": al.Inputs{"numerator": "11", "denominator": "20"}, "observed_positive_fraction": al.Inputs{"numerator": "1", "denominator": "2"}}
	req["inputs"] = marshal(edited)
	run(want)

	for _, tc := range []struct {
		name string
		edit func(al.Inputs)
	}{
		{"probability outside scale", func(bad al.Inputs) {
			bad["candidate"].([]any)[0].(al.Inputs)["score"] = int64(101)
		}},
		{"wrong label type", func(bad al.Inputs) {
			bad["candidate"].([]any)[0].(al.Inputs)["actual"] = "false"
		}},
	} {
		t.Logf("checking malformed input: %s", tc.name)
		bad := decode(inputs)
		tc.edit(bad)
		req["inputs"], req["execute"] = marshal(bad), false
		static := post(runner, "/api/preview", req, 200)
		if static["outputs"] != nil || static["hash"] != inspect["hash"] {
			t.Fatalf("%s: Inspect executed or changed plan", tc.name)
		}
		req["execute"] = true
		refusal := post(runner, "/api/preview", req, 422)
		if refusal["outputs"] != nil {
			t.Fatalf("%s: malformed input returned a partial result", tc.name)
		}
	}
	if so, in := fixture.Fixture(); so != source || in != inputs {
		t.Fatal("editing mutated the embedded example")
	}
	t.Logf("plan %s: four pure steps; equal AUC1, Brier1/25 vs4/25; one-score edit41/200 with exact bins; two whole-result refusals", inspect["hash"])
}
