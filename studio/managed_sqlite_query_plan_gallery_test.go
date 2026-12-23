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
	fixture "github.com/dizelbox-netizen/atomloom/examples/sqlite-query-plan-review"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioSQLiteQueryPlanManagedFixture(t *testing.T) {
	const id = "sqlite-query-plan-review"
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
	if source != read("flow.loom", "40fa4186570ab6d55efa7e3b9c2c30ad316176ea5e048950669f78098b9a4d65") ||
		inputs != read("input.json", "59fa219c29da45feb1485f246ce416de2d2c20e41cfc5b4bc2c5b49ce6608e04") {
		t.Fatal("embedded sample not exact")
	}
	golden := read("expected.json", "6c701152bc6d69c5aac0af8f73bd9a46f28203e2c2d47aa298adbf08238a610c")
	jsonFormula := read("flow.loom.json", "0a2dae8125cd751808b538bba3f5207346ac121f7bd6abc1590f746f9723a530")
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
		"id": id, "label": "Сравнить сохранённые планы SQLite",
		"kind":        "Контроль данных · текст .loom",
		"description": "Показывает дерево строк EXPLAIN QUERY PLAN и различия буквальных меток, без выполнения SQL.",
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
	if !strings.Contains(help, "Вымышленные") || !strings.Contains(help, "не выполняет SQL") || !strings.Contains(help, "не оценка скорости") {
		t.Fatal("missing saved synthetic/no execution boundary")
	}

	runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
	inspect := post(runner, "/api/preview", req, 200)
	graph := inspect["graph"].(al.Inputs)
	steps := graph["steps"].([]any)
	ops := map[string]string{
		"old":        "sql.sqlite_query_plan_projection@1.0.0",
		"new":        "sql.sqlite_query_plan_projection@1.0.0",
		"old_labels": "records.project@1.0.0",
		"new_labels": "records.project@1.0.0",
		"changed":    "records.multiset_diff@1.0.0",
	}
	wantPorts := al.Inputs{"baseline": "records", "candidate": "records", "changed_labels": "records"}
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

	// Edit only one literal diagnostic detail, not an SQL query or DB.
	edited := decode(inputs)
	candidate := edited["candidate"].([]any)[0].(al.Inputs)
	candidate["detail"] = "SCAN inventory"
	want := decode(golden)
	projected := want["candidate"].([]any)[0].(al.Inputs)
	projected["detail"], projected["kind"] = "SCAN inventory", "scan"
	// Original scan and search label changes cancel; only the original
	// TEMP B-TREE label remains absent. Full baseline and auxiliary values
	// must be identical to the pinned result.
	want["changed_labels"] = []any{want["changed_labels"].([]any)[1]}
	req["inputs"] = marshal(edited)
	run(want)

	for _, tc := range []struct {
		name string
		edit func(al.Inputs)
	}{
		{"cycle", func(bad al.Inputs) {
			rows := bad["baseline"].([]any)
			rows[0].(al.Inputs)["parent"] = rows[1].(al.Inputs)["id"]
			rows[1].(al.Inputs)["parent"] = rows[0].(al.Inputs)["id"]
		}},
		{"missing parent", func(bad al.Inputs) {
			bad["candidate"].([]any)[0].(al.Inputs)["parent"] = int64(999)
		}},
	} {
		t.Logf("checking malformed forest: %s", tc.name)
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
			t.Fatalf("%s: malformed forest returned a partial result", tc.name)
		}
	}
	if so, in := fixture.Fixture(); so != source || in != inputs {
		t.Fatal("editing mutated the embedded example")
	}
	t.Logf("plan %s: five visible pure steps, exact text/JSON Preview, one-detail edit and two forest refusals", inspect["hash"])
}
