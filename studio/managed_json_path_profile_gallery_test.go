//go:build !atomloom_experimental_minimal_managed_gallery

package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	al "github.com/dizelbox-netizen/atomloom"
	fixture "github.com/dizelbox-netizen/atomloom/examples/json-path-profile"
	"github.com/dizelbox-netizen/atomloom/std"
)

func TestStudioManagedJSONPathProfile(t *testing.T) {
	const id = "json-path-profile"
	source, sample := fixture.Fixture()
	post := func(wb *local, path string, body al.Inputs) al.Inputs {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:7071"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:7071")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		reply := httptest.NewRecorder()
		wb.ServeHTTP(reply, req)
		obj, err := al.Decode(reply.Body.Bytes())
		if reply.Code != 200 || err != nil {
			t.Fatalf("managed route failed: %d %v", reply.Code, err)
		}
		return obj.(al.Inputs)
	}
	inert := &local{slots: make(chan struct{}, 1)}
	page := httptest.NewRecorder()
	inert.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:7071/", nil))
	_, boot, marker := strings.Cut(page.Body.String(), `<script id="embedded-example-data" type="application/json">`)
	boot, _, closed := strings.Cut(boot, "</script>")
	if page.Code != 200 || !marker || !closed || strings.Contains(boot, id) || strings.Contains(boot, "explore_saved_json_paths") {
		t.Fatal("managed case must not enter boot payload")
	}
	metadata := post(inert, "/api/authoring", al.Inputs{"action": "gallery_list_v1", "q": id})
	items, ok := metadata["items"].([]any)
	if !ok || len(items) != 1 || items[0].(al.Inputs)["id"] != id || metadata["next_cursor"] != nil {
		t.Fatal("expected one bounded metadata descriptor")
	}
	meta := items[0].(al.Inputs)
	if meta["format"] != "loom" || meta["label"] != "Посмотреть пути и типы в JSON" || meta["formula"] != nil || meta["inputs"] != nil {
		t.Fatal("managed discovery must be metadata only")
	}
	loaded := post(inert, "/api/authoring", al.Inputs{"action": "gallery_item_v1", "id": id})
	if len(loaded) != 4 || loaded["id"] != id || loaded["formula"] != source || loaded["inputs"] != sample {
		t.Fatal("wrong exact lazy-loaded fixture")
	}
	runner := &local{snapshot: std.Registry().Snapshot(), slots: make(chan struct{}, 1)}
	inspect := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": "", "execute": false})
	graph := inspect["graph"].(al.Inputs)
	steps := graph["steps"].([]any)
	ports := graph["outputs"].(al.Inputs)
	if inspect["outputs"] != nil || len(steps) != 1 || ports["paths"] != "records" ||
		steps[0].(al.Inputs)["operation"] != "json.profile_paths@1.0.0" {
		t.Fatal("Inspect must show the explicit JSON path profiler without executing")
	}
	run := post(runner, "/api/preview", al.Inputs{"formula": source, "inputs": sample, "execute": true})
	raw := run["outputs"].(string)
	if strings.Contains(raw, "hidden-value") || strings.Contains(raw, "9223372036854775807") {
		t.Fatal("profile echoed fixture content")
	}
	got, err := al.Decode([]byte(raw))
	want, err2 := al.Decode([]byte(`{"paths":[{"index":1,"parent":0,"edge":"root","key":null,"occurrences":1,"kinds":{"object":1,"array":0,"null":0,"string":0,"int64":0,"bool":0}},{"index":2,"parent":1,"edge":"member","key":"","occurrences":1,"kinds":{"object":1,"array":0,"null":0,"string":0,"int64":0,"bool":0}},{"index":3,"parent":1,"edge":"member","key":"*","occurrences":1,"kinds":{"object":0,"array":0,"null":0,"string":0,"int64":1,"bool":0}},{"index":4,"parent":1,"edge":"member","key":"z","occurrences":1,"kinds":{"object":0,"array":1,"null":0,"string":0,"int64":0,"bool":0}},{"index":5,"parent":4,"edge":"item","key":null,"occurrences":5,"kinds":{"object":2,"array":2,"null":1,"string":0,"int64":0,"bool":0}},{"index":6,"parent":5,"edge":"member","key":"","occurrences":1,"kinds":{"object":0,"array":0,"null":0,"string":0,"int64":0,"bool":1}},{"index":7,"parent":5,"edge":"member","key":"*","occurrences":2,"kinds":{"object":0,"array":0,"null":0,"string":1,"int64":1,"bool":0}},{"index":8,"parent":5,"edge":"item","key":null,"occurrences":1,"kinds":{"object":0,"array":0,"null":0,"string":0,"int64":0,"bool":1}}]}`))
	if err != nil || err2 != nil || !reflect.DeepEqual(got, want) || inspect["hash"] != run["hash"] {
		t.Fatalf("wrong typed paths, parent order, or occurrence counts: %v / %v", err, err2)
	}
}
