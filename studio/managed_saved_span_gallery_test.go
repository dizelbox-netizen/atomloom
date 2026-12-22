//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"

	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	savedspan "github.com/dizelbox-netizen/atomloom/examples/saved-span-review"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioSavedSpanReviewManagedFixture(t *testing.T) {
	const id = "saved-span-review"
	source, inputs := savedspan.Fixture()
	post := func(wb local, path string, body al.Inputs) al.Inputs {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		wb.ServeHTTP(w, req)
		v, e := al.Decode(w.Body.Bytes())
		if w.Code != 200 || e != nil {
			t.Fatal(w.Code, e)
		}
		return v.(al.Inputs)
	}
	inert := local{slots: make(chan struct{}, 1)}

	const plan = "1773f742e2bd12ed8bc7690a0e2773b8d5349631f1df98847c5403bbf1739f2f"
	listed := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	wantMeta := al.Inputs{"id": id, "label": "Посчитать покрытие дочерними шагами",
		"kind": "Контроль данных · текст .loom", "description": "Считает длительность шага и время, покрытое наблюдаемыми дочерними шагами.",
		"format": "loom"}
	if !reflect.DeepEqual(listed, al.Inputs{"items": []any{wantMeta}, "next_cursor": nil}) {
		t.Fatal("discovery should return just one metadata item")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != inputs ||
		loaded["meta"].(al.Inputs)["format"] != "loom" {
		t.Fatal("wrong closed hydration receipt")
	}
	running := local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
	check := post(running, "/api/preview", req)
	if check["outputs"] != nil || check["hash"] != plan {
		t.Fatal("Inspect did not return the known plan without outputs")
	}
	graph := check["graph"].(al.Inputs)["steps"].([]any)
	if len(graph) != 3 {
		t.Fatal("wrong atom count")
	}
	for i, key := range []string{"records.concat@1.0.0", "trace.span_wall_time_int@1.0.0", "records.sort_by@1.0.0"} {
		if graph[i].(al.Inputs)["operation"] != key {
			t.Fatal("wrong inspected atom", i)
		}
	}
	req["execute"] = true
	result := post(running, "/api/preview", req)
	wire, ok := result["outputs"].(string)
	if !ok || result["hash"] != plan {
		t.Fatal("wrong Preview binding")
	}
	v, err := al.Decode([]byte(wire))
	if err != nil {
		t.Fatal(err)
	}
	out := v.(al.Inputs)
	if len(out) != 2 {
		t.Fatal("expected both reports")
	}
	spans := out["spans"].([]any)
	ranked := out["least_uncovered_first"].([]any)
	ids := []string{"a", "b", "c", "lookup", "root"}
	expected := [][3]int64{{5, 0, 5}, {4, 1, 3}, {1, 0, 1}, {1, 0, 1}, {10, 8, 2}}
	if len(spans) != len(ids) || len(ranked) != len(ids) {
		t.Fatal("wrong report rows")
	}
	ordered := map[any]al.Inputs{}
	for i, item := range spans {
		row := item.(al.Inputs)
		if row["span_id"] != ids[i] || row["wall_ticks"] != expected[i][0] ||
			row["child_union_ticks"] != expected[i][1] || row["uncovered_ticks"] != expected[i][2] {
			t.Fatal("incorrect exact observed coverage", i)
		}
		ordered[row["span_id"]] = row
	}
	var prior int64 = -1
	for _, item := range ranked {
		row := item.(al.Inputs)
		id := row["span_id"]
		tick := row["uncovered_ticks"].(int64)
		if !reflect.DeepEqual(row, ordered[id]) || tick < prior {
			t.Fatal("incorrect ranked coverage")
		}
		delete(ordered, id)
		prior = tick
	}
}
