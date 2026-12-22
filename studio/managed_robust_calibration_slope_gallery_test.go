//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/robust-calibration-slope"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioRobustCalibrationSlopeManagedFixture(t *testing.T) {
	const id = "robust-calibration-slope"
	source, inputs := fixture.Fixture()
	if fmt.Sprintf("%x", sha256.Sum256([]byte(source))) != "1c7a7d1d93bc8f628322df3c6d5c4c083e6e5f580f79c277ca42473a95ed236a" ||
		fmt.Sprintf("%x", sha256.Sum256([]byte(inputs))) != "f0c6a069291a2edcac03f24e37468459609187ec59914287f9a0f36a00c999e0" {
		t.Fatal("fixture bytes differ from the verified Workspace")
	}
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

	const plan = "e1dc22b13cc76c975881038b82c010999bc58068058a9bff8fd065d4b140dfd6"
	listed := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	wantMeta := al.Inputs{"id": id, "label": "Сравнить два способа расчёта наклона",
		"kind": "Анализ данных · текст .loom", "description": "Сравнивает медиану попарных наклонов с методом наименьших квадратов.",
		"format": "loom"}
	if !reflect.DeepEqual(listed, al.Inputs{"items": []any{wantMeta}, "next_cursor": nil}) {
		t.Fatal("discovery should return just one metadata item")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != inputs ||
		loaded["meta"].(al.Inputs)["format"] != "loom" {
		t.Fatal("wrong closed hydration receipt")
	}
	r := std.Registry()
	running := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
	check := post(running, "/api/preview", req)
	if check["outputs"] != nil || check["hash"] != plan {
		t.Fatal("Inspect did not return the known plan without outputs")
	}
	graph := check["graph"].(al.Inputs)["steps"].([]any)
	if len(graph) != 2 {
		t.Fatal("wrong atom count")
	}
	operations := map[string]string{
		"ordinary": "metrics.linear_fit_int@1.0.0",
		"robust":   "metrics.theil_sen_slope_int@1.0.0",
	}
	for _, value := range graph {
		node := value.(al.Inputs)
		id, ok := node["id"].(string)
		if !ok || operations[id] == "" || node["operation"] != operations[id] || node["effect"] != "pure" {
			t.Fatal("expected exact pure atom", id)
		}
		delete(operations, id)
	}
	req["execute"] = true
	result := post(running, "/api/preview", req)
	wire, ok := result["outputs"].(string)
	if !ok || result["hash"] != plan {
		t.Fatal("wrong Preview binding")
	}
	actual, err := al.Decode([]byte(wire))
	if err != nil {
		t.Fatal(err)
	}
	const golden = `{"ordinary":{"count":5,"intercept":{"denominator":"5","numerator":"-92"},"slope":{"denominator":"5","numerator":"102"}},"robust":{"count":5,"pair_count":10,"slope":{"denominator":"1","numerator":"2"}}}`
	want, err := al.Decode([]byte(golden))
	if err != nil || !reflect.DeepEqual(actual, want) {
		t.Fatal("unexpected exact slope comparison receipt", err)
	}
}
