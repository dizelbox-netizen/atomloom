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
	fixture "github.com/dizelbox-netizen/atomloom/examples/reconcile-three-csv"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioThreeCSVMergeManagedFixture(t *testing.T) {
	const id = "three-csv-merge"
	source, inputs := fixture.Fixture()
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

	const plan = "4a69388c1f26e658151a37fb9e1a2f340f6df8b64c84c98122ccf9a9b126c99a"
	listed := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	wantMeta := al.Inputs{"id": id, "label": "Сверить три версии CSV",
		"kind": "Контроль данных · текст .loom", "description": "Сравнивает исходный CSV и две изменённые версии, не меняя файлы.",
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
	if check := post(running, "/api/preview", req); check["outputs"] != nil || check["hash"] != plan {
		t.Fatal("Inspect did not return the known plan without outputs")
	}

	req["execute"] = true
	run := post(running, "/api/preview", req)
	wire, ok := run["outputs"].(string)
	if !ok || run["hash"] != plan {
		t.Fatal("unexpected reviewed result")
	}
	got, e := al.Decode([]byte(wire))
	if e != nil {
		t.Fatal(e)
	}
	want, e := al.Decode([]byte(`{"review":{"status":"merged","rows":[{"sku":"0001","quantity":0,"note":"comma, kept","active":true},{"sku":"0007","quantity":9223372036854775807,"note":"","active":false}]}}`))
	if e != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("Preview differs from written synthetic golden", e)
	}
}
