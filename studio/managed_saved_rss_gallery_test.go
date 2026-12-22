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
	savedrss "github.com/dizelbox-netizen/atomloom/examples/saved-rss-capture-compare"
	"github.com/dizelbox-netizen/atomloom/std"
	"github.com/dizelbox-netizen/atomloom/webdata"
)

func TestStudioSavedRSSCaptureCompareManagedFixture(t *testing.T) {
	const id = "saved-rss-capture-compare"
	source, inputs := savedrss.Fixture()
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
			t.Fatal(w.Code, e, w.Body.String())
		}
		return v.(al.Inputs)
	}
	inert := local{slots: make(chan struct{}, 1)}

	const plan = "340c4f194bbf55ff90d984b1b436c91bfe0c071d3b3ad8f18bc4f44646d20392"
	listed := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	wantMeta := al.Inputs{"id": id, "label": "Сравнить два снимка RSS",
		"kind": "Контроль данных · текст .loom", "description": "Сравнивает две сохранённые копии RSS по точным GUID.",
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
	if err := webdata.Register(r); err != nil {
		t.Fatal(err)
	}
	running := local{snapshot: r.Snapshot(), slots: make(chan struct{}, 1)}
	req := al.Inputs{"formula": source, "inputs": inputs, "execute": false}
	check := post(running, "/api/preview", req)
	if check["outputs"] != nil || check["hash"] != plan {
		t.Fatal("Inspect did not return the known plan without outputs")
	}
	graph := check["graph"].(al.Inputs)["steps"].([]any)
	if len(graph) != 3 {
		t.Fatal("wrong atom count")
	}
	for i, key := range []string{"rss.decode@1.0.0", "rss.decode@1.0.0", "records.snapshot_diff@1.0.0"} {
		node := graph[i].(al.Inputs)
		if node["operation"] != key || node["effect"] != "pure" {
			t.Fatal("expected exact pure atom", i)
		}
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
	const golden = `{
  "capture_differences": [
    {
      "after": {
        "id": "fresh",
        "published": "",
        "source": "fixture-release-notes",
        "text": "",
        "title": "Fresh observation",
        "url": "https://example.org/shared"
      },
      "before": null,
      "id": "fresh"
    },
    {
      "after": {
        "id": "retained",
        "published": "",
        "source": "fixture-release-notes",
        "text": "",
        "title": "Revised \u0026 literal",
        "url": "https://example.org/shared"
      },
      "before": {
        "id": "retained",
        "published": "",
        "source": "fixture-release-notes",
        "text": "",
        "title": "Old \u0026 literal",
        "url": "https://example.org/shared"
      },
      "id": "retained"
    },
    {
      "after": null,
      "before": {
        "id": "only-before",
        "published": "",
        "source": "fixture-release-notes",
        "text": "",
        "title": "Previous capture",
        "url": "https://example.org/shared"
      },
      "id": "only-before"
    }
  ]
}`
	want, err := al.Decode([]byte(golden))
	if err != nil || !reflect.DeepEqual(actual, want) {
		t.Fatal("unexpected saved RSS capture differences", err)
	}
}
