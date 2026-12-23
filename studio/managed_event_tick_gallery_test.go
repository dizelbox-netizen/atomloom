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
	fixture "github.com/dizelbox-netizen/atomloom/examples/event-tick-reconciliation"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioEventTickManagedFixture(t *testing.T) {
	const id = "event-tick-reconciliation"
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
	if source != read("flow.loom", "894978df526fc7f308ad627aeec4149a37c8e74ae51f39e6932a2f1936ff36f2") ||
		inputs != read("input.json", "6298c73676b31301547ac986e346d9e7c4d354a6b1441eace8fbe901e9cb3d00") {
		t.Fatal("embedded sample not exact")
	}
	golden := read("expected.json", "4153323cb7e925bc4021d18c1b8eac89585542721ec15b228df59f1910a8d436")
	jsonFormula := read("flow.loom.json", "0c23372016735fc5c57f266f9be821a3921c797094bc2dbcad183986ba17548a")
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
		"id": id, "label": "Сверить ожидаемые и наблюдаемые события",
		"kind":        "Контроль данных · текст .loom",
		"description": "Сопоставляет отсортированные моменты событий по одному разу, с допусками раннего и позднего наблюдения.",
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
	if !strings.Contains(help, "Вымышленные") || !strings.Contains(help, "События не запускаются") || !strings.Contains(help, "не доказательство выполнения") {
		t.Fatal("missing saved synthetic/no execution boundary")
	}

	runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
	inspect := post(runner, "/api/preview", req, 200)
	graph := inspect["graph"].(al.Inputs)
	steps := graph["steps"].([]any)
	ops := map[string]string{
		"matching":      "time.match_event_ticks_int@1.0.0",
		"pairs":         "object.get_records@1.0.0",
		"missing":       "object.get_records@1.0.0",
		"extra":         "object.get_records@1.0.0",
		"matched_count": "records.count@1.0.0",
		"missing_count": "records.count@1.0.0",
		"extra_count":   "records.count@1.0.0",
	}
	wantPorts := al.Inputs{"matching": "object", "matched_count": "int64", "unmatched_expected_count": "int64", "unmatched_observed_count": "int64"}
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

	// Move the observation exactly one tick outside the inclusive late bound.
	edited := decode(inputs)
	edited["observed"].([]any)[5] = int64(146)
	want := decode(golden)
	matching := want["matching"].(al.Inputs)
	matching["pairs"] = matching["pairs"].([]any)[:4]
	matching["unmatched_expected"] = append(matching["unmatched_expected"].([]any), al.Inputs{"index": int64(5), "tick": int64(140)})
	extra := matching["unmatched_observed"].([]any)
	matching["unmatched_observed"] = []any{extra[0], al.Inputs{"index": int64(5), "tick": int64(146)}, extra[1]}
	want["matched_count"], want["unmatched_expected_count"], want["unmatched_observed_count"] = int64(4), int64(2), int64(3)
	req["inputs"] = marshal(edited)
	run(want)

	for _, tc := range []struct {
		name string
		edit func(al.Inputs)
	}{
		{"unsorted", func(bad al.Inputs) {
			bad["observed"].([]any)[2] = int64(101)
		}},
		{"negative tolerance", func(bad al.Inputs) {
			bad["early"] = int64(-1)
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
	t.Logf("plan %s: seven visible pure steps, exact text/JSON Preview (5/1/2), one-tick edit (4/2/3) and two input refusals", inspect["hash"])
}
